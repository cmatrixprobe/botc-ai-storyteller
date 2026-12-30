// WebSocket 游戏事件处理：将后端 ProjectedEvent 映射到 Vuex mutations
//
// [IN]  websocket.js（WebSocketManager 调用）
// [OUT] store modules（通过 store.commit 更新状态）
// [POS] 处理 25+ 种后端事件类型
import apiService from "../../services/ApiService";
import soundService from "../../services/SoundService";
import voiceService from "../../services/VoiceService";
import i18n from "../../i18n";
import { syncRoomState, buildNightPromptTargets } from "./ws_state_sync";

let _dmRefreshTimer = null;
let _voteCloseTimer = null;
function scheduleDMRefresh(store) {
  if (!store.state.isDM || !store.state.roomId) return;
  clearTimeout(_dmRefreshTimer);
  _dmRefreshTimer = setTimeout(() => {
    if (!store.state.roomId) return;
    apiService.getRoomState(store.state.roomId).then(st => {
      syncRoomState(st, store);
    }).catch(() => {});
  }, 150);
}

// 已处理事件的 seq 去重集合，防止 WS 订阅追赶与广播重叠导致重复处理
const _processedSeqs = new Set();
const MAX_DEDUP_SIZE = 500;

export function clearProcessedSeqs() {
  _processedSeqs.clear();
}

/**
 * Process a ProjectedEvent from the backend.
 * @param {object} pe - ProjectedEvent { event_type, data, seq, server_ts, actor_user_id }
 * @param {object} store - Vuex store instance
 * @param {object} [options] - { isReplay: boolean } true during initial full historical catch-up
 */
export function processGameEvent(pe, store, { isReplay = false } = {}) {
  if (!pe || !pe.event_type) return;
  // 按 seq 去重：同一事件只处理一次
  if (pe.seq && _processedSeqs.has(pe.seq)) return;
  if (pe.seq) {
    _processedSeqs.add(pe.seq);
    if (_processedSeqs.size > MAX_DEDUP_SIZE) {
      const arr = Array.from(_processedSeqs);
      arr.splice(0, arr.length - MAX_DEDUP_SIZE / 2).forEach(s => _processedSeqs.delete(s));
    }
  }
  const eventType = pe.event_type;
  let eventData = pe.data;
  if (typeof eventData === 'string') {
    try { eventData = JSON.parse(eventData); } catch (_e) { eventData = {}; }
  }
  if (!eventData) eventData = {};

  switch (eventType) {
    case 'player.joined':
      handlePlayerJoined(pe, eventData, store);
      break;
    case 'player.left':
      handlePlayerLeft(pe, eventData, store);
      break;
    case 'owner.changed': {
      const newOwnerId = eventData.new_owner || '';
      const newOwnerName = eventData.new_owner_name || '新房主';
      if (newOwnerId) {
        store.commit('setIsRoomOwner', newOwnerId === apiService.userId);
        if (!isReplay) {
          store.commit('ui/showToast', {
            message: newOwnerId === apiService.userId
              ? '你已成为新房主！'
              : `房主已转让给 ${newOwnerName}`,
            type: 'info'
          });
        }
      }
      break;
    }
    case 'bot.taken_over': {
      const seatNum = parseInt(eventData.seat_number, 10) || 0;
      const targetName = eventData.target_name || `${seatNum}号玩家`;
      if (!isReplay) {
        if (store.state.roomId) {
          apiService.getRoomState(store.state.roomId).then(st => {
            syncRoomState(st, store);
          }).catch(() => {});
        }
        store.commit('ui/showToast', {
          message: eventData.target_user_id === apiService.userId
            ? `你已接管 ${seatNum}号位，正在同步角色身份！`
            : `${targetName} 已接管 ${seatNum}号机器人座位`,
          type: 'info'
        });
      }
      break;
    }
    case 'seat.rebound': {
      const seatNum = parseInt(eventData.seat_number, 10) || 0;
      const targetName = eventData.name || `${seatNum}号玩家`;
      if (!isReplay) {
        if (store.state.roomId) {
          apiService.getRoomState(store.state.roomId).then(st => {
            syncRoomState(st, store);
          }).catch(() => {});
        }
        store.commit('ui/showToast', {
          message: eventData.new_user_id === apiService.userId
            ? `你已回到 ${seatNum}号位，正在同步角色身份！`
            : `${targetName} 已回到 ${seatNum}号座位`,
          type: 'info'
        });
      }
      break;
    }
    case 'player.proxy.changed': {
      const uid = eventData.user_id || '';
      const enabled = eventData.enabled === 'true';
      store.commit('setPlayerProxy', { userId: uid, enabled });
      if (!isReplay) {
        const seatNum = eventData.seat_number || '';
        const pName = eventData.name || (seatNum ? `${seatNum}号` : '该玩家');
        store.commit('ui/showToast', {
          message: enabled ? `${pName} 已开启 AI 临时托管` : `${pName} 已解除 AI 临时托管`,
          type: 'info'
        });
      }
      break;
    }
    case 'room.destroyed': {
      const destroyedId = eventData.room_id || store.state.roomId;
      if (destroyedId) {
        apiService.clearRoomSession(destroyedId);
      }
      store.dispatch('resetAll');
      store.commit('ui/showToast', {
        message: eventData.reason || '房主已销毁房间',
        type: 'info'
      });
      break;
    }
    case 'player.renamed':
      store.commit('players/renamePlayer', {
        id: eventData.user_id || pe.actor_user_id || '',
        name: eventData.name || ''
      });
      break;
    case 'dm.claimed': {
      const dmUid = eventData.user_id || pe.actor_user_id || '';
      const dmPl = store.state.players.players.find(p => p.id === dmUid);
      if (dmPl) store.commit('players/removePlayer', dmPl.seatIndex);
      if (dmUid === apiService.userId) store.commit('setSeatIndex', -1);
      store.commit('setDMInfo', {
        isDM: dmUid === apiService.userId,
        dmUserId: dmUid,
        dmName: eventData.name || (dmPl && dmPl.name) || '说书人'
      });
      scheduleDMRefresh(store);
      break;
    }
    case 'dm.released': {
      const relUid = eventData.user_id || pe.actor_user_id || '';
      const seatNum = parseInt(eventData.seat_number, 10) || 0;
      store.commit('setDMInfo', { isDM: false, dmUserId: '', dmName: '' });
      store.commit('setDMSnapshot', null);
      store.commit('setPendingRuling', null);
      if (seatNum > 0 && relUid) {
        store.commit('players/seatPlayer', { id: relUid, seatIndex: seatNum });
        if (relUid === apiService.userId) {
          store.commit('setSeatIndex', seatNum);
          store.commit('players/markMe', seatNum);
        }
      }
      break;
    }
    case 'night.ruling.pending': {
      if (eventData.draft) {
        try {
          const parsedDraft = typeof eventData.draft === 'string' ? JSON.parse(eventData.draft) : eventData.draft;
          store.commit('setPendingRuling', parsedDraft);
        } catch (_e) { /* ignore */ }
      }
      if (!isReplay && store.state.isDM) {
        soundService.playWakeChime();
      }
      scheduleDMRefresh(store);
      break;
    }
    case 'dm.player.updated':
      scheduleDMRefresh(store);
      break;
    case 'player.revived': {
      const revUid = eventData.user_id || '';
      const revPlayer = store.state.players.players.find(p => p.id === revUid);
      if (revPlayer) {
        store.commit('players/updatePlayer', { seatIndex: revPlayer.seatIndex, property: 'isAlive', value: true });
      }
      scheduleDMRefresh(store);
      break;
    }
    case 'player.alignment.changed': {
      if (eventData.user_id === apiService.userId && eventData.team) {
        store.commit('players/updateMyRole', { team: eventData.team });
        const teamLabel = eventData.team === 'evil' ? '邪恶阵营' : '善良阵营';
        store.commit('night/pushNightInfo', {
          roleId: 'goon',
          infoType: 'alignment',
          content: { team: eventData.team },
          message: `你的阵营已转变为：${teamLabel}`,
          nightNumber: store.state.game.dayCount + 1
        });
      }
      scheduleDMRefresh(store);
      break;
    }
    case 'seat.claimed':
      handleSeatClaimed(pe, eventData, store);
      break;
    case 'seats.shuffled':
      if (store.state.roomId) {
        apiService.getRoomState(store.state.roomId).then(st => {
          syncRoomState(st, store);
        }).catch(() => {});
      }
      break;
    case 'room.reset':
      store.commit('game/reset');
      store.commit('night/reset');
      store.commit('night/setTeamRecognition', null);
      store.commit('night/clearNightInfoHistory');
      store.commit('night/clearGrimoireHistory');
      store.commit('chat/reset');
      store.commit('timeline/clear');
      store.commit('annotations/clearAll');
      store.commit('vote/endVote');
      store.commit('players/setMyRole', null);
      store.commit('players/setBluffs', []);
      store.commit('setPendingRuling', null);
      store.commit('setCustomRoles', []);
      voiceService.setAutoNightMuted(false);
      store.commit('ui/setScreen', 'lobby');
      if (!isReplay && store.state.roomId) {
        apiService.getRoomState(store.state.roomId).then(st => {
          syncRoomState(st, store);
        }).catch(() => {});
      }
      break;
    case 'role.assigned':
      handleRoleAssigned(eventData, store);
      break;
    case 'role.changed':
      handleRoleAssigned(eventData, store);
      if (!isReplay && eventData.user_id === apiService.userId && eventData.role) {
        const k = 'roles.' + eventData.role;
        const rn = i18n.te(k) ? i18n.t(k) : eventData.role;
        store.commit('ui/showToast', { message: `你的角色已变为【${rn}】！`, type: 'info' });
      }
      break;
    case 'bluffs.assigned':
      handleBluffsAssigned(eventData, store);
      break;
    case 'room.settings.changed':
      if (eventData.edition) {
        store.commit('setEdition', eventData.edition);
        store.commit('setCustomRoles', []);
      }
      if (eventData.max_players) store.commit('setSeatCount', parseInt(eventData.max_players, 10) || 8);
      if (eventData.discussion_duration_sec !== undefined) {
        store.commit('setDiscussionDurationSec', parseInt(eventData.discussion_duration_sec, 10) || 0);
      }
      break;
    case 'game.started':
      store.commit('ui/setScreen', 'game');
      store.commit('chat/reset');
      store.commit('timeline/clear');
      store.commit('night/clearNightInfoHistory');
      store.commit('night/clearGrimoireHistory');
      _processedSeqs.clear();
      break;
    case 'phase.first_night':
      store.commit('game/setPhase', 'first_night');
      store.commit('game/setDayCount', 0);
      store.commit('setPendingRuling', null);
      if (!isReplay) {
        if (!store.state.isDM && store.state.seatIndex >= 1) {
          store.commit('night/showRoleReveal');
          voiceService.setAutoNightMuted(true);
        }
        soundService.speak('首夜降临，天黑请闭眼，请查看你的身份');
      }
      addPhaseTimeline('first_night', store);
      scheduleDMRefresh(store);
      break;
    case 'phase.night':
      store.commit('game/setPhase', 'night');
      store.commit('setPendingRuling', null);
      if (!isReplay) {
        if (!store.state.isDM && store.state.seatIndex >= 1) {
          store.commit('night/setStep', 'sleeping');
          voiceService.setAutoNightMuted(true);
        }
        soundService.speak('夜幕降临，天黑请闭眼');
      }
      store.commit('players/resetNominationFlags');
      if (store.state.players.myRole) {
        store.commit('players/updateMyRole', {
          cerenovusMadRole: '',
          cerenovusChallengePending: false,
          cerenovusCanChallenge: false,
          cerenovusTargetSeat: 0
        });
      }
      addPhaseTimeline('night', store);
      scheduleDMRefresh(store);
      break;
    case 'phase.day':
      store.commit('setPendingRuling', null);
      if (!isReplay) {
        voiceService.setAutoNightMuted(false);
      }
      handlePhaseDay(eventData, store, isReplay);
      scheduleDMRefresh(store);
      break;
    case 'phase.nomination':
      store.commit('game/setPhase', 'nomination');
      addPhaseTimeline('nomination', store);
      break;
    case 'nomination.created':
      handleNominationCreated(eventData, store);
      break;
    case 'defense.progress':
      handleDefenseProgress(eventData, store);
      break;
    case 'defense.ended':
      store.commit('vote/setSubPhase', 'voting');
      if (!isReplay) {
        soundService.speak('发言结束，请按顺时针开始投票');
      }
      break;
    case 'vote.cast':
      handleVoteCast(pe, eventData, store);
      break;
    case 'nomination.resolved':
      handleNominationResolved(eventData, store, isReplay);
      break;
    case 'execution.resolved':
      store.commit('vote/setOnTheBlock', null);
      break;
    case 'time.extended':
      handleTimeExtended(eventData, store);
      break;
    case 'night.action.queued':
      break;
    case 'night.action.prompt':
      handleNightActionPrompt(eventData, store, isReplay);
      break;
    case 'night.action.completed':
      handleNightActionCompleted(pe, eventData, store);
      scheduleDMRefresh(store);
      break;
    case 'night.info':
      handleNightInfo(eventData, store, isReplay);
      scheduleDMRefresh(store);
      break;
    case 'team.recognition':
      handleTeamRecognition(eventData, store, isReplay);
      break;
    case 'player.died':
    case 'player.executed':
      handlePlayerDied(eventData, store);
      scheduleDMRefresh(store);
      break;
    case 'demon.changed':
      scheduleDMRefresh(store);
      break;
    case 'public.chat':
      handlePublicChat(pe, eventData, store);
      break;
    case 'whisper.sent':
      handleWhisperSent(pe, eventData, store);
      break;
    case 'evil_team.chat':
      handleEvilChat(pe, eventData, store);
      break;
    case 'game.ended':
      store.commit('night/reset');
      store.commit('vote/endVote');
      store.commit('game/setPhase', 'ended');
      store.commit('game/setWinner', eventData.winner || '');
      store.commit('game/setWinReason', eventData.reason || '');
      voiceService.setAutoNightMuted(false);
      if (!isReplay) {
        soundService.speak(
          eventData.winner === 'good'
            ? '游戏结束，善良阵营获得胜利！'
            : '游戏结束，邪恶阵营获得胜利！'
        );
      }
      store.commit('ui/setScreen', 'end');
      break;
    case 'game.recap':
      store.commit('game/setRecap', eventData.summary || '');
      break;
    case 'timer.set': {
      const deadline = parseInt(eventData.deadline, 10) || 0;
      store.commit('game/setPhaseDeadline', deadline);
      break;
    }
    case 'red_herring.assigned':
      break;
    case 'reminder.added':
      handleReminderAdded(eventData, store);
      break;
    case 'ai.decision':
      break;
    case 'slayer.shot':
      handleSlayerShot(eventData, store);
      break;
    case 'poison.cleared':
      handlePoisonCleared(store);
      break;
    case 'poison.rollback':
      break;
    case 'player.poisoned':
      handlePlayerPoisoned(eventData, store);
      break;
    case 'player.protected':
    case 'action.requested':
      break;
    default:
      break;
  }
}

function handlePlayerJoined(pe, d, store) {
  const seatNum = parseInt(d.seat_number, 10) || 0;
  const actorId = pe.actor_user_id || d.user_id || '';
  if (seatNum > 0 && actorId) {
    store.commit('players/seatPlayer', { id: actorId, seatIndex: seatNum, name: d.name || '' });
    if (actorId === apiService.userId) {
      store.commit('setSeatIndex', seatNum);
      store.commit('players/markMe', seatNum);
    }
  }
}

function handlePlayerLeft(pe, d, store) {
  const leftActorId = d.user_id || pe.actor_user_id || '';
  if (leftActorId) {
    const leftPlayer = store.state.players.players.find(p => p.id === leftActorId);
    if (leftPlayer) store.commit('players/removePlayer', leftPlayer.seatIndex);
    if (leftActorId === apiService.userId) {
      store.commit('setSeatIndex', -1);
      if (d.kicked === 'true') {
        if (store.state.roomId) {
          apiService.clearRoomSession(store.state.roomId);
        }
        store.dispatch('resetAll');
        store.commit('ui/showToast', {
          message: '你已被房主移出房间',
          type: 'error'
        });
      }
    }
  } else {
    store.commit('players/removePlayer', parseInt(d.seat_number, 10) || 0);
  }
}

function handleSeatClaimed(pe, d, store) {
  const seatNum = parseInt(d.seat_number, 10) || 0;
  const actorId = pe.actor_user_id || '';
  if (!actorId || seatNum < 1) return;
  const oldEntry = store.state.players.players.find(p => p.id === actorId);
  const keptName = (oldEntry && oldEntry.name) || '';
  if (oldEntry && oldEntry.seatIndex !== seatNum) store.commit('players/removePlayer', oldEntry.seatIndex);
  store.commit('players/seatPlayer', { id: actorId, seatIndex: seatNum, name: keptName });
  if (actorId === apiService.userId) {
    store.commit('setSeatIndex', seatNum);
    store.commit('players/markMe', seatNum);
  }
}

function handleRoleAssigned(d, store) {
  // 防御性校验：只接受属于自己的角色分配事件
  if (d.user_id && d.user_id !== apiService.userId) {
    return;
  }
  const roleId = d.role || '';
  const roleData = store.getters.rolesByKey.get(roleId);
  const localName = i18n.te('roles.' + roleId) ? i18n.t('roles.' + roleId) : (roleData ? roleData.name : roleId);
  const localAbility = i18n.te('roles.' + roleId + '_ability') ? i18n.t('roles.' + roleId + '_ability') : (roleData ? roleData.ability : '');
  store.commit('players/setMyRole', {
    roleId,
    roleName: localName,
    team: d.team || '',
    ability: localAbility,
    isPoisoned: !!d.is_poisoned,
    reminders: Array.isArray(d.reminders) ? d.reminders : []
  });
}

function handleBluffsAssigned(d, store) {
  // 防御性校验：bluffs 只应分配给恶魔玩家自己
  if (d.user_id && d.user_id !== apiService.userId) return;
  let bluffs = d.bluffs;
  if (typeof bluffs === 'string') {
    try { bluffs = JSON.parse(bluffs); } catch (_e) { bluffs = []; }
  }
  store.commit('players/setBluffs', bluffs || []);
}

function handlePhaseDay(d, store, isReplay = false) {
  // A REST snapshot may already include this dawn before its WebSocket event arrives.
  const serverDayCount = Number(d.day_count);
  const currentDayCount = store.state.game.dayCount;
  const newDayCount = Number.isInteger(serverDayCount) && serverDayCount > 0
    ? serverDayCount
    : currentDayCount + (store.state.game.phase === 'day' ? 0 : 1);
  store.commit('game/setPhase', 'day');
  store.commit('game/setDayCount', newDayCount);
  store.commit('players/resetNominationFlags');
  store.commit('vote/setOnTheBlock', null);
  store.commit('vote/endVote');
  if (isReplay) {
    // Historical replay: clear any replayed night prompt/overlay immediately; never queue stale dawn speech
    store._pendingNightReset = false;
    store._pendingMorningSpeech = '';
    store.commit('night/reset');
  } else if (['team_reveal', 'role_reveal', 'result'].includes(store.state.night.step)) {
    // 安全护栏：若正在展示夜晚结果弹窗、身份揭示或邪恶互认界面，延迟到玩家点击确认后再重置夜晚状态
    store._pendingNightReset = true;
  } else {
    store.commit('night/reset');
  }
  store.commit('timeline/addEvent', { type: 'phase_change', dayCount: newDayCount, data: { phase: 'day' } });

  const nightDeaths = parseNightDeaths(d);
  const announcement = buildMorningAnnouncement(nightDeaths);
  const speechText = `第${newDayCount}天天亮了。${announcement}`;
  if (!isReplay) {
    if (store._pendingNightReset) {
      // Player is still reading their night info / role reveal card — speak dawn after they click Confirm
      store._pendingMorningSpeech = speechText;
    } else {
      soundService.speak(speechText);
    }
  }
  store.commit('chat/addPublicMessage', {
    seatIndex: -1,
    text: announcement,
    isSystem: true
  });
}

function parseNightDeaths(d) {
  if (!d || !d.night_deaths) return [];
  if (Array.isArray(d.night_deaths)) return d.night_deaths.map(n => parseInt(n, 10)).filter(n => n > 0);

  try {
    const parsed = JSON.parse(d.night_deaths);
    if (!Array.isArray(parsed)) return [];
    return parsed.map(n => parseInt(n, 10)).filter(n => n > 0);
  } catch (_e) {
    return [];
  }
}

function buildMorningAnnouncement(nightDeaths) {
  if (!nightDeaths.length) {
    return i18n.t('game.peacefulNightAnnouncement');
  }

  const seats = [...nightDeaths]
    .sort((a, b) => a - b)
    .map(seat => `${seat}号`)
    .join('、');

  return i18n.t('game.morningDeathAnnouncement', { seats });
}

function addPhaseTimeline(phase, store) {
  store.commit('timeline/addEvent', { type: 'phase_change', dayCount: store.state.game.dayCount, data: { phase } });
}

function handleNominationCreated(d, store) {
  clearTimeout(_voteCloseTimer);
  _voteCloseTimer = null;
  const nominatorSeat = parseInt(d.nominator_seat, 10) || 0;
  const nomineeSeat = parseInt(d.nominee_seat, 10) || 0;
  const alivePlayers = store.state.players.players.filter(p => p.isAlive);
  const requiredMajority = Math.ceil(alivePlayers.length / 2);
  // Parse sequential vote order (seat numbers, clockwise from nominee+1)
  let voteOrder = [];
  if (d.vote_order) {
    try { voteOrder = JSON.parse(d.vote_order); } catch (_e) { voteOrder = []; }
  }
  store.commit('vote/startNomination', {
    nominatorSeat,
    nomineeSeat,
    nominatorId: d.nominator_user_id || '',
    nomineeId: d.nominee || '',
    requiredMajority,
    voteOrder
  });
  store.commit('players/updatePlayer', { seatIndex: nominatorSeat, property: 'hasNominatedToday', value: true });
  store.commit('players/updatePlayer', { seatIndex: nomineeSeat, property: 'isNominatedToday', value: true });
}

function handleDefenseProgress(d, store) {
  if (!d || !d.user_id) return;
  store.commit('vote/markDefenseProgress', d.user_id);
}

function handleVoteCast(pe, d, store) {
  const voterSeat = parseInt(d.voter_seat, 10) || 0;
  const voteValue = d.vote === 'yes';
  store.commit('vote/castVote', { seatIndex: voterSeat, vote: voteValue });
  // Dead player casting a "yes" vote consumes their one-time ghost vote
  if (voteValue && voterSeat > 0) {
    const voter = store.state.players.players.find(p => p.seatIndex === voterSeat);
    if (voter && !voter.isAlive && voter.hasGhostVote) {
      store.commit('players/updatePlayer', {
        seatIndex: voterSeat,
        property: 'hasGhostVote',
        value: false
      });
    }
  }
  // Note: castVote already advances currentVoterSeatIndex to the next voter
  if (pe.actor_user_id === apiService.userId) {
    store.commit('vote/setMyVote', voteValue);
    store.commit('vote/setVotePending', false);
  }
}

function handleNominationResolved(d, store, isReplay = false) {
  if (d.result === 'cancelled') {
    clearTimeout(_voteCloseTimer);
    store.commit('vote/endVote');
    return;
  }
  let result;
  switch (d.result) {
    case 'on_the_block': result = 'on_the_block'; break;
    case 'tied': result = 'tied'; break;
    case 'executed': result = 'executed'; break; // legacy compat
    default: result = 'safe';
  }
  if (isReplay) {
    clearTimeout(_voteCloseTimer);
    store.commit('vote/endVote');
  } else {
    store.commit('vote/setSubPhase', 'resolved');
    store.commit('vote/setVotePending', false);
    store.commit('vote/setResult', result);

    // Auto-close VoteOverlay after 3 seconds (only if no newer nomination started meanwhile)
    clearTimeout(_voteCloseTimer);
    _voteCloseTimer = setTimeout(() => {
      if (store.state.vote.subPhase === 'resolved') {
        store.commit('vote/endVote');
      }
    }, 3000);
  }

  const yesCount = parseInt(d.votes_for, 10) || parseInt(d.yes_votes, 10) || store.state.vote.currentYesCount;

  // Update on-the-block status banner in SquareView immediately
  const nomineeSeatForBlock = parseInt(d.nominee_seat, 10) || (store.state.vote.nominee ? store.state.vote.nominee.seatIndex : 0);
  if (result === 'on_the_block' && nomineeSeatForBlock > 0) {
    store.commit('vote/setOnTheBlock', {
      userId: d.nominee || (store.state.vote.nominee ? store.state.vote.nominee.id : ''),
      seatNumber: nomineeSeatForBlock,
      votesFor: yesCount
    });
  } else if (result === 'tied') {
    store.commit('vote/setOnTheBlock', null);
  }

  // 优化播报：x提x，投票玩家xxxxx
  const nominatorSeat = store.state.vote.nominator ? store.state.vote.nominator.seatIndex : -1;
  const nomineeSeat = store.state.vote.nominee ? store.state.vote.nominee.seatIndex : -1;
  const voters = store.state.vote.votes
    .filter(v => v.vote)
    .map(v => `${v.seatIndex}号`)
    .join('、');
  
  const summary = i18n.t('vote.summary', {
    nominator: nominatorSeat > 0 ? nominatorSeat : '?',
    nominee: nomineeSeat > 0 ? nomineeSeat : '?',
    voters: voters || i18n.t('vote.noVoters'),
    count: yesCount
  });

  store.commit('chat/addPublicMessage', { 
    seatIndex: -1, 
    text: summary, 
    isSystem: true 
  });
}

function handleTimeExtended(d, store) {
  const deadline = parseInt(d.deadline, 10) || 0;
  const remaining = parseInt(d.extensions_remaining, 10) || 0;
  store.commit('game/setPhaseDeadline', deadline);
  store.commit('game/setExtensionsUsed', store.state.game.maxExtensions - remaining);
}

function handleNightActionPrompt(d, store, isReplay = false) {
  if (d.user_id !== apiService.userId) return;
  const nightRoleId = d.role_id || '';
  const nightRoleData = store.getters.rolesByKey.get(nightRoleId);
  const roleName = i18n.te('roles.' + nightRoleId) ? i18n.t('roles.' + nightRoleId) : (nightRoleData ? nightRoleData.name : nightRoleId);
  const abilityText = i18n.te('roles.' + nightRoleId + '_ability') ? i18n.t('roles.' + nightRoleId + '_ability') : (nightRoleData ? nightRoleData.ability : '');
  const actionType = d.action_type || 'passive';
  const targets = buildNightPromptTargets(nightRoleId, actionType, store.state.players.players);
  store.commit('night/queuePrompt', { roleId: nightRoleId, roleName, abilityText, actionType, targets });
  if (!isReplay) {
    soundService.playWakeChime();
  }
}

const ACTION_VERB_CN = {
  imp: '攻击', fanggu: '攻击', vigormortis: '攻击', nodashii: '攻击', vortox: '攻击',
  pukka: '毒杀', shabaloth: '吞噬', po: '攻击', zombuul: '攻击',
  poisoner: '下毒', monk: '保护', butler: '指定主人',
  witch: '诅咒', cerenovus: '洗脑', pithag: '变身',
  devilsadvocate: '庇护', assassin: '刺杀', godfather: '杀害',
  exorcist: '驱魔', innkeeper: '庇护', sailor: '邀饮',
  gambler: '赌博猜身份', courtier: '令醉酒', professor: '复活',
  philosopher: '获得能力', snakecharmer: '魅惑',
  fortuneteller: '查验', dreamer: '梦见', seamstress: '查验',
  chambermaid: '查验', ravenkeeper: '查验',
  preacher: '布道', widow: '下毒', barber_swap: '交换角色'
};

function formatSeatWithName(uid, store) {
  const players = (store && store.state && store.state.players && store.state.players.players) || [];
  const p = players.find(pl => pl && pl.id === uid);
  if (!p) return uid;
  const n = (p.name || '').trim();
  const hasNick = n && n !== 'Player' && n !== `玩家${p.seatIndex}`;
  return hasNick ? `${p.seatIndex}号 (${n})` : `${p.seatIndex}号`;
}

function recordOwnNightAction(pe, d, store) {
  const rawResult = d.result || '';
  if (rawResult === '首夜无行动') return;

  let targetIds = [];
  if (d.targets) {
    try {
      const parsed = typeof d.targets === 'string' ? JSON.parse(d.targets) : d.targets;
      if (Array.isArray(parsed)) targetIds = parsed.filter(Boolean);
    } catch (_e) { /* ignore */ }
  }
  const targetRole = String(d.target_role || '').trim();
  const roleId = d.role_id || (store.state.players.myRole && store.state.players.myRole.roleId) || '';

  const isSkipEligible = ['po', 'assassin', 'professor', 'courtier', 'philosopher', 'seamstress', 'barber_swap'].includes(roleId);
  const hasActionDetail = targetIds.length > 0 || targetRole !== '' || rawResult === 'timed_out' || rawResult === 'skipped_by_host' || isSkipEligible;
  if (!hasActionDetail) return;

  const verb = ACTION_VERB_CN[roleId] || '选择';
  let msg = '';
  if (rawResult === 'timed_out') {
    msg = '今晚行动超时，未选择目标';
  } else if (rawResult === 'skipped_by_host') {
    msg = '今晚行动已由房主/说书人跳过';
  } else if (targetIds.length === 0 && !targetRole) {
    msg = '发动技能：今晚选择跳过（未指定目标）';
  } else {
    const parts = [];
    if (targetIds.length > 0) {
      const labels = targetIds.map(id => formatSeatWithName(id, store));
      parts.push(`${verb} ${labels.join('、')}`);
    }
    if (targetRole) {
      const rKey = 'roles.' + targetRole;
      const roleCN = i18n.te(rKey) ? i18n.t(rKey) : targetRole;
      parts.push(`指定角色【${roleCN}】`);
    }
    msg = `发动技能：${parts.join(' · ')}`;
  }

  store.commit('night/pushNightInfo', {
    seq: (pe && pe.seq) || 0,
    roleId,
    infoType: 'action_log',
    content: { targets: targetIds, target_role: targetRole },
    message: msg,
    nightNumber: store.state.game.dayCount + 1
  });
}

function handleNightActionCompleted(pe, d, store) {
  if (d.user_id !== apiService.userId) return;
  // Always record player's own active night skill usage into NightInfoLog (even during WS reconnect replay)
  recordOwnNightAction(pe, d, store);

  // Immediately unlock Philosopher's gained daytime ability in Vuex (D05)
  if (d.role_id === 'philosopher' && d.target_role) {
    const cur = store.state.players.myRole;
    if (cur) {
      store.commit('players/setMyRole', {
        ...cur,
        philosopherAbilityRole: d.target_role
      });
    }
  }
  // Track Cerenovus's chosen target seat so the daytime anonymous madness challenge button is ready at dawn
  if (d.role_id === 'cerenovus' && d.targets && store.state.players.myRole) {
    try {
      const tids = typeof d.targets === 'string' ? JSON.parse(d.targets) : d.targets;
      const tid = Array.isArray(tids) ? tids[0] : '';
      const tp = store.state.players.players.find(pl => pl && pl.id === tid);
      if (tp && tp.seatIndex > 0) {
        store.commit('players/updateMyRole', {
          cerenovusTargetSeat: tp.seatIndex,
          cerenovusCanChallenge: true
        });
      }
    } catch (_e) { /* ignore */ }
  }

  // Skip auto-complete results during game start (e.g. imp first night no_action)
  // to avoid overriding role_reveal or idle state
  const step = store.state.night.step;
  if (step === 'idle' || step === 'role_reveal' || step === 'sleeping') return;
  // night.action.completed 现在只记录意图，不含 result。
  // 信息结果由后续 night.info 事件提供。
  // 只处理 timed_out 的特殊提示。
  const rawResult = d.result || '';
  if (rawResult === 'timed_out') {
    store.commit('night/setResult', i18n.t('night.timedOut'));
  } else {
    // 行动已提交，显示等待状态（等待 night.info）
    store.commit('night/setStep', 'waiting');
  }
}

function handlePlayerDied(d, store) {
  const diedUserId = d.user_id || '';
  const deadPlayer = store.state.players.players.find(p => p.id === diedUserId);
  if (deadPlayer) {
    store.commit('players/killPlayer', deadPlayer.seatIndex);
    if (d.cause !== 'slayer') {
      store.commit('timeline/addEvent', {
        type: 'death', dayCount: store.state.game.dayCount, data: { seatIndex: deadPlayer.seatIndex }
      });
    }
  }
}

function handleReminderAdded(d, store) {
  if (d.user_id !== apiService.userId) return;
  const current = store.state.players.myRole && Array.isArray(store.state.players.myRole.reminders)
    ? store.state.players.myRole.reminders
    : [];
  if (current.includes(d.reminder)) return;
  store.commit('players/updateMyRole', { reminders: [...current, d.reminder] });
}

function handlePlayerPoisoned(d, store) {
  if (d.user_id !== apiService.userId) return;
  store.commit('players/updateMyRole', { isPoisoned: true });
}

function handlePoisonCleared(store) {
  if (!store.state.players.myRole) return;
  store.commit('players/updateMyRole', { isPoisoned: false });
}

function handleSlayerShot(d, store) {
  store.commit('timeline/addEvent', {
    type: 'ability',
    dayCount: store.state.game.dayCount,
    data: {
      ability: 'slayer_shot',
      shooterSeat: parseInt(d.shooter_seat, 10) || 0,
      targetSeat: parseInt(d.target_seat, 10) || 0,
      result: d.result || 'no_effect'
    }
  });
}

function handlePublicChat(pe, d, store) {
  if (pe.actor_user_id === apiService.userId) return;
  store.commit('chat/addPublicMessage', { seatIndex: parseInt(d.sender_seat, 10) || -1, text: d.message || '', isSystem: false });
}

function handleWhisperSent(pe, d, store) {
  if (pe.actor_user_id === apiService.userId) return;
  const senderSeat = parseInt(d.sender_seat, 10) || -1;
  store.commit('chat/addWhisperMessage', { targetSeat: senderSeat, data: { seatIndex: senderSeat, text: d.message || '' } });
}

function handleEvilChat(pe, d, store) {
  if (pe.actor_user_id === apiService.userId) return;
  store.commit('chat/addEvilMessage', { seatIndex: parseInt(d.sender_seat, 10) || -1, text: d.message || '' });
}

function handleNightInfo(d, store, isReplay = false) {
  if (d.user_id !== apiService.userId) return;
  if (d.info_type === 'mezepheles_registration_expired') {
    if (store.state.players.myRole) {
      store.commit('players/updateMyRole', { mezephelesUsed: false });
    }
    return;
  }
  const message = d.message || '';
  // 存储详细信息供 UI 展示
  let content = d.content;
  if (typeof content === 'string') {
    try { content = JSON.parse(content); } catch (_e) { /* keep as string */ }
  }
  const detail = {
    roleId: d.role_id || '',
    infoType: d.info_type || '',
    content,
    message
  };
  const nightNumber = store.state.game.dayCount + 1;
  if (detail.infoType === 'grimoire') {
    store.commit('night/setGrimoireEntry', {
      ...detail,
      nightNumber
    });
    if (isReplay) return;
    // Widow receives Grimoire BEFORE choosing her poison target on First Night (G03):
    // do not clobber role_reveal / team_reveal / woken / selecting steps with step='result'!
    const curStep = store.state.night.step;
    if (detail.roleId === 'widow' && ['idle', 'role_reveal', 'team_reveal', 'sleeping', 'woken', 'selecting'].includes(curStep)) {
      return;
    }
    store.commit('night/setNightInfoDetail', detail);
    store.commit('night/setResult', message);
    return;
  }
  // Sync per-player madness / Mezepheles state into myRole immediately on live night.info
  if (detail.infoType === 'cerenovus_madness' && content && content.mad_role && store.state.players.myRole) {
    store.commit('players/updateMyRole', { cerenovusMadRole: content.mad_role, cerenovusChallengePending: false });
  } else if (detail.infoType === 'cerenovus_challenge' && store.state.players.myRole) {
    const patch = { cerenovusChallengePending: true };
    if (content && content.mad_role) patch.cerenovusMadRole = content.mad_role;
    store.commit('players/updateMyRole', patch);
    if (!isReplay) {
      soundService.playWakeChime();
    }
  } else if (detail.infoType === 'cerenovus_challenge_sent' && store.state.players.myRole) {
    store.commit('players/updateMyRole', { cerenovusCanChallenge: false });
    if (!isReplay) {
      store.commit('ui/showToast', { message: '已匿名向目标发送破疯二次确认提醒', type: 'info' });
    }
  } else if (detail.infoType === 'cerenovus_challenge_reply' && !isReplay) {
    store.commit('ui/showToast', { message: '洗脑目标已确认未打破疯狂，游戏继续', type: 'info' });
  } else if (detail.infoType === 'mezepheles_word' && content && content.word && store.state.players.myRole) {
    store.commit('players/updateMyRole', { mezephelesWord: content.word });
  } else if (detail.infoType === 'mezepheles_completed' && store.state.players.myRole) {
    store.commit('players/updateMyRole', { mezephelesUsed: true, mezephelesConverted: true });
  } else if (detail.infoType === 'mezepheles_confirm' && store.state.players.myRole) {
    store.commit('players/updateMyRole', { mezephelesUsed: true });
  }
  // 追加到历史记录（夜晚编号 = dayCount + 1，因为 night.info 在 phase.day 之前触发）
  store.commit('night/pushNightInfo', {
    ...detail,
    nightNumber
  });
  // During historical page-refresh replay, rebuild the NightInfoLog silently without popping NightOverlay
  if (isReplay) return;
  store.commit('night/setResult', message);
  store.commit('night/setNightInfoDetail', detail);
}

function handleTeamRecognition(d, store, isReplay = false) {
  if (d.user_id !== apiService.userId) return;
  let minionIds = d.minion_ids;
  if (typeof minionIds === 'string') {
    try { minionIds = JSON.parse(minionIds); } catch (_e) { minionIds = []; }
  }
  let bluffs = d.bluffs;
  if (typeof bluffs === 'string') {
    try { bluffs = JSON.parse(bluffs); } catch (_e) { bluffs = []; }
  }
  const data = {
    team: d.team || 'evil',
    demonId: d.demon_id || '',
    minionIds: minionIds || [],
    bluffs: bluffs || []
  };
  store.commit('night/setTeamRecognition', data);
  // 已在 team_reveal 或 sleeping 状态时，确保展示数据（历史回放期间不弹开旧界面）
  if (!isReplay) {
    const curStep = store.state.night.step;
    if (curStep === 'sleeping' || curStep === 'idle') {
      store.commit('night/showTeamReveal');
    }
  }
  // 如果是 team_reveal 状态（数据换到 team_reveal 后才到），无需额外操作，计算属性自动更新

  // 构建队友信息文本追加到夜晚查验历史
  const isDemon = data.bluffs && data.bluffs.length > 0;
  const players = store.state.players.players;
  let message = '';
  if (isDemon) {
    const mNames = data.minionIds.map(id => {
      const p = players.find(pl => pl.id === id);
      return p ? i18n.t('lobby.seat', { n: p.seatIndex }) : id;
    }).join(', ');
    const bNames = data.bluffs.map(b => {
      const key = 'roles.' + b;
      return i18n.te(key) ? i18n.t(key) : b;
    }).join(', ');
    message = i18n.t('teamReveal.demonSummary', { minions: mNames, bluffs: bNames });
  } else {
    const dp = players.find(pl => pl.id === data.demonId);
    const dName = dp ? i18n.t('lobby.seat', { n: dp.seatIndex }) : data.demonId;
    message = i18n.t('teamReveal.minionSummary', { demon: dName });
  }
  store.commit('night/pushNightInfo', {
    roleId: isDemon ? 'imp' : (d.role || 'minion'),
    infoType: 'team_recognition',
    content: data,
    message,
    nightNumber: 1
  });
}
