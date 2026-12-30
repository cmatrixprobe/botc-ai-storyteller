// WebSocket 状态同步：REST 拉取完整房间状态后同步到 Vuex
//
// [IN]  websocket.js（WebSocketManager 调用）
// [OUT] store modules（通过 store.commit 更新状态）
// [POS] 初次连接或重连后同步完整游戏状态
import apiService from "../../services/ApiService";
import i18n from "../../i18n";

const _roomMaxSeq = {};

export function recordRoomSeq(roomId, seq) {
  if (!roomId || !seq) return;
  const n = Number(seq) || 0;
  if (n > (_roomMaxSeq[roomId] || 0)) {
    _roomMaxSeq[roomId] = n;
  }
}

export function resetRoomSeq(roomId) {
  if (roomId) {
    delete _roomMaxSeq[roomId];
  }
}

/**
 * Sync full room state from REST API response into Vuex store.
 * Ignores stale out-of-order HTTP responses older than already-applied events/updates.
 * @param {object} state - Backend room state object
 * @param {object} store - Vuex store instance
 */
export function syncRoomState(state, store, { adoptRoomId = false } = {}) {
  if (!state) return;

  const rid = state.room_id || (store.state && store.state.roomId) || '';
  const incomingSeq = Number(state.last_seq) || 0;
  if (rid && incomingSeq > 0 && _roomMaxSeq[rid] && incomingSeq < _roomMaxSeq[rid]) {
    // Discard stale in-flight /state response so e.g. max_players=6 never gets overwritten back to 7!
    return;
  }
  if (rid && incomingSeq > 0) {
    _roomMaxSeq[rid] = incomingSeq;
  }
  const notOnHome = store.state && store.state.ui && store.state.ui.screen !== 'home';
  if (state.room_id && store.state && !store.state.roomId && (adoptRoomId || notOnHome)) {
    store.commit('setRoomId', state.room_id);
  }

  if (typeof state.owner_id === 'string' && state.owner_id) {
    store.commit('setIsRoomOwner', state.owner_id === apiService.userId);
  }

  let dmUserId = '';
  let dmName = '';
  if (state.players && typeof state.players === 'object') {
    Object.entries(state.players).forEach(([uid, p]) => {
      if (p && p.is_dm) {
        dmUserId = uid;
        dmName = p.name || '说书人';
      }
    });
  }
  const isMeDM = dmUserId !== '' && dmUserId === apiService.userId;
  store.commit('setDMInfo', { isDM: isMeDM, dmUserId, dmName });
  if (isMeDM) {
    store.commit('setDMSnapshot', state);
    store.commit('setPendingRuling', state.pending_ruling || null);
  } else {
    store.commit('setDMSnapshot', null);
    store.commit('setPendingRuling', null);
  }

  if (state.players) {
    syncPlayers(state.players, store);
  }

  if (state.phase) {
    store.commit('game/setPhase', state.phase);
    if (state.phase === 'lobby') {
      store.commit('ui/setScreen', 'lobby');
    } else if (state.phase === 'ended') {
      store.commit('ui/setScreen', 'end');
      if (state.winner) store.commit('game/setWinner', state.winner);
      if (state.win_reason) store.commit('game/setWinReason', state.win_reason);
      if (state.game_recap) store.commit('game/setRecap', state.game_recap);
    } else {
      store.commit('ui/setScreen', 'game');
    }
  }

  if (state.day_count !== undefined) {
    store.commit('game/setDayCount', state.day_count);
  }
  if (state.edition) {
    store.commit('setEdition', state.edition);
  }
  if (state.max_players) {
    store.commit('setSeatCount', state.max_players);
  }
  if (state.config && state.config.discussion_duration_sec !== undefined) {
    store.commit('setDiscussionDurationSec', state.config.discussion_duration_sec || 0);
  }
  if (state.phase_ends_at !== undefined) {
    store.commit('game/setPhaseDeadline', state.phase_ends_at || 0);
  }

  syncVoteState(state, store);
  syncOwnRole(state.players, store);
  syncEvilTeamInfo(state, store);

  // Feedback #3: Restore NightOverlay when player reloads / reconnects via REST during first_night or night
  // (e.g. WeChat / mobile refresh for passive roles like Undertaker on First Night), AND recover the viewer's
  // own currently-active night prompt so refreshes or dropped WS frames never strand them on "夜幕降临…".
  const mySeat = store.state && store.state.seatIndex;
  const nightStep = store.state && store.state.night && store.state.night.step;
  if (!isMeDM && mySeat >= 1) {
    if (state.phase === 'first_night' || state.phase === 'night') {
      if (nightStep === 'idle') {
        if (state.phase === 'first_night') {
          store.commit('night/showRoleReveal');
        } else {
          store.commit('night/setStep', 'sleeping');
        }
      }
      if (state.pending_night_prompt && state.pending_night_prompt.role_id) {
        const curStep = store.state && store.state.night && store.state.night.step;
        if (['role_reveal', 'team_reveal', 'sleeping', 'waiting'].includes(curStep)) {
          const pending = store.state.night.pendingPrompt;
          const samePending = pending &&
            pending.roleId === state.pending_night_prompt.role_id &&
            pending.actionType === (state.pending_night_prompt.action_type || 'passive');
          if (!samePending && (curStep === 'sleeping' || curStep === 'waiting' || !pending)) {
            syncPendingNightPrompt(state.pending_night_prompt, store);
          }
        }
      }
    } else if (state.phase === 'day' || state.phase === 'nomination' || state.phase === 'voting') {
      // Only defer night reset while actively reading a role/team/result card;
      // never trap sleeping/waiting/woken/selecting screens once the server is already in Day!
      const readingCard = store._pendingNightReset && ['role_reveal', 'team_reveal', 'result'].includes(nightStep);
      if (!readingCard && nightStep && nightStep !== 'idle') {
        store._pendingNightReset = false;
        store.commit('night/reset');
      }
    }
  }
}

function isNightActionTargetAllowed(roleId, player) {
  if (!player) return false;
  if (roleId === 'imp' || roleId === 'pithag' || roleId === 'cerenovus' ||
      roleId === 'barber_swap' || roleId === 'fortuneteller' || roleId === 'ravenkeeper') {
    return true;
  }
  if (roleId === 'poisoner' || roleId === 'butler' ||
      roleId === 'pukka' || roleId === 'shabaloth' || roleId === 'po' ||
      roleId === 'zombuul' || roleId === 'assassin' || roleId === 'godfather' ||
      roleId === 'fanggu' || roleId === 'vigormortis' || roleId === 'nodashii' || roleId === 'vortox' ||
      roleId === 'witch' || roleId === 'dreamer' || roleId === 'seamstress') {
    return !player.isMe;
  }
  if (roleId === 'innkeeper' || roleId === 'devilsadvocate') {
    return player.isAlive;
  }
  return !player.isMe && player.isAlive;
}

export function buildNightPromptTargets(nightRoleId, actionType, players) {
  const list = Array.isArray(players) ? players : [];
  if (actionType === 'select_one' || actionType === 'select_two' || actionType === 'select_three' || actionType === 'select_one_and_role') {
    return list
      .filter(p => isNightActionTargetAllowed(nightRoleId, p))
      .sort((a, b) => a.seatIndex - b.seatIndex)
      .map(p => ({ seatIndex: p.seatIndex, id: p.id }));
  }
  if (actionType === 'select_dead') {
    return list
      .filter(p => p && !p.isAlive && !p.isMe)
      .sort((a, b) => a.seatIndex - b.seatIndex)
      .map(p => ({ seatIndex: p.seatIndex, id: p.id }));
  }
  return [];
}

function syncPendingNightPrompt(prompt, store) {
  const nightRoleId = prompt.role_id || '';
  if (!nightRoleId) return;
  const nightRoleData = store.getters && store.getters.rolesByKey ? store.getters.rolesByKey.get(nightRoleId) : null;
  const roleName = i18n.te('roles.' + nightRoleId) ? i18n.t('roles.' + nightRoleId) : (nightRoleData ? nightRoleData.name : nightRoleId);
  const abilityText = i18n.te('roles.' + nightRoleId + '_ability') ? i18n.t('roles.' + nightRoleId + '_ability') : (nightRoleData ? nightRoleData.ability : '');
  const actionType = prompt.action_type || 'passive';
  const targets = buildNightPromptTargets(nightRoleId, actionType, store.state.players.players);
  store.commit('night/queuePrompt', { roleId: nightRoleId, roleName, abilityText, actionType, targets });
}

function syncEvilTeamInfo(state, store) {
  const me = state.players && state.players[apiService.userId];
  if (!me || me.team !== 'evil') return;
  if (state.demon_id || (Array.isArray(state.minion_ids) && state.minion_ids.length > 0)) {
    store.commit('night/setTeamRecognition', {
      team: 'evil',
      demonId: state.demon_id || '',
      minionIds: Array.isArray(state.minion_ids) ? state.minion_ids : [],
      bluffs: Array.isArray(state.bluff_roles) ? state.bluff_roles : []
    });
  }
  if (Array.isArray(state.bluff_roles) && state.bluff_roles.length > 0) {
    store.commit('players/setBluffs', state.bluff_roles);
  }
}

function syncPlayers(playersMap, store) {
  const playersList = [];
  const entries = typeof playersMap === 'object' && !Array.isArray(playersMap)
    ? Object.entries(playersMap) : [];

  let mySeatIndex = -1;
  entries.forEach(([userId, p]) => {
    if (p && p.is_dm) return;
    const seatIndex = p.seat_number || 0;
    const isMe = userId === apiService.userId;
    playersList.push({
      id: userId,
      name: p.name || '',
      seatIndex,
      isAlive: p.alive !== undefined ? p.alive : true,
      hasGhostVote: p.has_ghost_vote !== undefined ? p.has_ghost_vote : true,
      isNominatedToday: p.was_nominated || false,
      hasNominatedToday: p.has_nominated || false,
      isPoisoned: false,
      reminders: isMe && Array.isArray(p.reminders) ? p.reminders : [],
      isMe
    });
    if (isMe && seatIndex > 0) mySeatIndex = seatIndex;
  });

  playersList.sort((a, b) => a.seatIndex - b.seatIndex);

  store.commit('players/setPlayers', playersList);
  store.commit('setSeatIndex', mySeatIndex);
}

function syncOwnRole(playersMap, store) {
  if (!playersMap) return;
  const meData = playersMap[apiService.userId];
  if (meData && meData.role) {
    const roleData = store.getters.rolesByKey.get(meData.role);
    const localRoleName = i18n.te('roles.' + meData.role)
      ? i18n.t('roles.' + meData.role)
      : (roleData ? roleData.name : meData.role);
    const localAbility = i18n.te('roles.' + meData.role + '_ability')
      ? i18n.t('roles.' + meData.role + '_ability')
      : (roleData ? roleData.ability : '');
    store.commit('players/setMyRole', {
      roleId: meData.role,
      roleName: localRoleName,
      team: meData.team || '',
      ability: localAbility,
      philosopherAbilityRole: meData.philosopher_ability_role || '',
      cerenovusMadRole: meData.cerenovus_mad_role || '',
      cerenovusChallengePending: !!meData.cerenovus_challenge_pending,
      cerenovusCanChallenge: !!meData.cerenovus_can_challenge,
      cerenovusTargetSeat: meData.cerenovus_target_seat || 0,
      mezephelesWord: meData.mezepheles_word || '',
      mezephelesUsed: !!meData.mezepheles_used,
      mezephelesConverted: !!meData.mezepheles_converted,
      isPoisoned: false,
      reminders: Array.isArray(meData.reminders) ? meData.reminders : []
    });
  } else if (!meData || !meData.role) {
    store.commit('players/setMyRole', null);
    store.commit('players/setBluffs', []);
  }
}

function syncVoteState(roomState, store) {
  const nomination = roomState.nomination;
  const playersMap = roomState.players || {};
  // Backend keeps state.Phase = "day" during active nominations & voting (with sub_phase = "defense" | "voting")
  const inDayOrVote = roomState.phase === 'day' || roomState.phase === 'nomination' || roomState.phase === 'voting';

  if (inDayOrVote && roomState.on_the_block && roomState.on_the_block.seat_number > 0) {
    store.commit('vote/setOnTheBlock', {
      userId: roomState.on_the_block.user_id || '',
      seatNumber: roomState.on_the_block.seat_number,
      votesFor: roomState.on_the_block.votes_for || 0
    });
  } else {
    store.commit('vote/setOnTheBlock', null);
  }

  if (!nomination || nomination.resolved || !inDayOrVote) {
    store.commit('vote/endVote');
    return;
  }

  const alivePlayers = Object.values(playersMap).filter(player => player && !player.is_dm && player.alive).length;
  const rawVoteOrder = Array.isArray(nomination.vote_order) ? nomination.vote_order : [];
  const voteOrder = rawVoteOrder
    .map(userId => playersMap[userId] && playersMap[userId].seat_number ? playersMap[userId].seat_number : 0)
    .filter(seat => seat > 0);
  const currentVoterIdx = Number.isInteger(nomination.current_voter_idx) ? nomination.current_voter_idx : -1;
  const currentVoterUserId = currentVoterIdx >= 0 && currentVoterIdx < rawVoteOrder.length
    ? rawVoteOrder[currentVoterIdx]
    : '';
  const currentVoterSeatIndex = currentVoterUserId && playersMap[currentVoterUserId]
    ? playersMap[currentVoterUserId].seat_number
    : -1;
  const votes = Object.entries(nomination.votes || {})
    .map(([userId, vote]) => {
      const player = playersMap[userId];
      if (!player || !player.seat_number) return null;
      return { seatIndex: player.seat_number, vote: !!vote };
    })
    .filter(Boolean);

  let myVote = null;
  if (nomination.votes && Object.prototype.hasOwnProperty.call(nomination.votes, apiService.userId)) {
    myVote = !!nomination.votes[apiService.userId];
  }

  const subPhase = roomState.sub_phase === 'voting' ? 'voting' : 'defense';

  store.commit('vote/startNomination', {
    nominatorSeat: nomination.nominator_seat || 0,
    nomineeSeat: nomination.nominee_seat || 0,
    nominatorId: nomination.nominator || '',
    nomineeId: nomination.nominee || '',
    requiredMajority: nomination.threshold || Math.ceil(alivePlayers / 2),
    voteOrder,
    subPhase,
    currentVoterSeatIndex,
    votes,
    myVote,
    nominatorEnded: !!nomination.nominator_ended,
    nomineeEnded: !!nomination.nominee_ended
  });
}
