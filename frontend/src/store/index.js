// Vuex Store 主入口，组合 8 个模块和 2 个插件，含根级状态与动作
//
// [IN]  modules/*（8 个业务模块）
// [IN]  plugins/persistence（localStorage 持久化）
// [IN]  plugins/websocket（WebSocket 事件桥接）
// [IN]  services/ApiService（REST API 调用）
// [OUT] main.js（全局 Store 注入）
// [POS] 前端状态管理中枢，所有组件通过 Store 共享状态

import Vue from "vue";
import Vuex from "vuex";

// Modules
import game from "./modules/game";
import players from "./modules/players";
import annotations from "./modules/annotations";
import chat from "./modules/chat";
import timeline from "./modules/timeline";
import night from "./modules/night";
import vote from "./modules/vote";
import ui from "./modules/ui";
import voice from "./modules/voice";

// Plugins
import persistence from "./plugins/persistence";
import websocket from "./plugins/websocket";

// Services
import apiService, { parseRoomHash } from "../services/ApiService";
import { syncRoomState, recordRoomSeq } from "./plugins/ws_state_sync";

// Game data
import editionJSON from "../editions.json";
import rolesJSON from "../roles.json";
import fabledJSON from "../fabled.json";
import { IMPLEMENTED_ROLE_IDS } from "../jinxes";

Vue.use(Vuex);

// Build lookup maps
const editionsByKey = new Map(editionJSON.map(e => [e.id, e]));
const rolesByKey = new Map(rolesJSON.map(r => [r.id, r]));
const fabledByKey = new Map(fabledJSON.map(f => [f.id, f]));
const SUPPORTED_EDITION_IDS = new Set(['tb', 'bmr', 'snv', 'bc', 'ud', 'cf']);
const supportedEditions = editionJSON.filter(e => SUPPORTED_EDITION_IDS.has(e.id));

const getRolesByEdition = (edition) => {
  if (!edition) return new Map();
  return new Map(
    rolesJSON
      .filter(r => r.edition === edition.id || (edition.roles && edition.roles.includes(r.id)))
      .sort((a, b) => b.team.localeCompare(a.team))
      .map(r => [r.id, r])
  );
};

export default new Vuex.Store({
  modules: {
    game,
    players,
    annotations,
    chat,
    timeline,
    night,
    vote,
    ui,
    voice
  },

  state: {
    roomId: '',
    inviteToken: '',
    role: 'spectator', // 'player' | 'spectator'
    isRoomOwner: false,
    isDM: false,
    dmUserId: '',
    dmName: '',
    dmSnapshot: null,
    pendingRuling: null,
    playerId: apiService.userId || '',
    seatIndex: -1, // -1 = not seated (backend uses 1-indexed seats)
    edition: editionsByKey.get('tb') || null,
    roles: getRolesByEdition(editionsByKey.get('tb')),
    fabled: fabledByKey,
    connected: false,
    reconnecting: false,
    latencyMs: 0,
    seatCount: 7, // configurable seat count for lobby (backend default is also 7)
    discussionDurationSec: 0, // 0 = unlimited, >0 = daytime countdown timer seconds
    customRoles: [], // optional manual Storyteller role board for start_game
    proxyUserIds: [], // human user IDs currently controlled by temporary AI proxy
    assistantAvailable: false
  },

  getters: {
    isSeated: state => state.seatIndex >= 1,
    isPlayer: state => state.role === 'player',
    isSpectator: state => state.role === 'spectator',
    rolesByKey: () => rolesByKey,
    allImplementedRoles: () => rolesJSON.filter(r => IMPLEMENTED_ROLE_IDS.has(r.id)),
    editionsByKey: () => editionsByKey,
    editionList: () => supportedEditions,
    currentRoles: state => state.roles,
    seatLabel: () => (seatIndex) => `${seatIndex}号`
  },

  mutations: {
    setRoomId(state, roomId) {
      state.roomId = roomId;
    },
    setInviteToken(state, token) {
      state.inviteToken = token || '';
    },
    setRole(state, role) {
      state.role = role;
    },
    setIsRoomOwner(state, isOwner) {
      state.isRoomOwner = isOwner;
    },
    setDMInfo(state, { isDM, dmUserId, dmName }) {
      state.isDM = !!isDM;
      state.dmUserId = dmUserId || '';
      state.dmName = dmName || '';
    },
    setDMSnapshot(state, snap) {
      state.dmSnapshot = snap || null;
    },
    setPendingRuling(state, draft) {
      state.pendingRuling = draft || null;
    },
    setPlayerId(state, id) {
      state.playerId = id;
    },
    setSeatIndex(state, index) {
      state.seatIndex = index;
      state.role = index >= 1 ? 'player' : 'spectator';
    },
    setEdition(state, edition) {
      const resolveSupportedEdition = (value) => {
        if (!value) return state.edition;
        const id = typeof value === 'string' ? value : value.id;
        if (!SUPPORTED_EDITION_IDS.has(id)) {
          return state.edition;
        }
        return editionsByKey.get(id) || state.edition;
      };

      if (typeof edition === 'string') {
        state.edition = resolveSupportedEdition(edition);
      } else if (edition && edition.id) {
        state.edition = resolveSupportedEdition(edition);
      }
      state.roles = getRolesByEdition(state.edition);
    },
    setSeatCount(state, count) {
      state.seatCount = count;
    },
    setDiscussionDurationSec(state, sec) {
      const parsed = parseInt(sec, 10);
      state.discussionDurationSec = parsed === -1 ? -1 : Math.max(0, parsed || 0);
    },
    setCustomRoles(state, roles) {
      state.customRoles = Array.isArray(roles) ? [...roles] : [];
    },
    setProxyUserIds(state, ids) {
      state.proxyUserIds = Array.isArray(ids) ? [...ids] : [];
    },
    setPlayerProxy(state, { userId, enabled }) {
      if (!userId) return;
      const set = new Set(state.proxyUserIds || []);
      if (enabled) set.add(userId);
      else set.delete(userId);
      state.proxyUserIds = Array.from(set);
    },
    setConnected(state, connected) {
      state.connected = connected;
      if (connected) {
        state.reconnecting = false;
      }
    },
    setReconnecting(state, reconnecting) {
      state.reconnecting = reconnecting;
    },
    setLatency(state, ms) {
      state.latencyMs = ms;
    },
    setAssistantAvailable(state, available) {
      state.assistantAvailable = !!available;
    },
    resetRoom(state) {
      state.roomId = '';
      state.inviteToken = '';
      state.role = 'spectator';
      state.isRoomOwner = false;
      state.isDM = false;
      state.dmUserId = '';
      state.dmName = '';
      state.dmSnapshot = null;
      state.pendingRuling = null;
      state.seatIndex = -1;
      state.seatCount = 7;
      state.discussionDurationSec = 0;
      state.customRoles = [];
      state.proxyUserIds = [];
      state.connected = false;
      state.reconnecting = false;
      state.latencyMs = 0;
    },
    /**
     * Proxy mutation — no-op on state, exists solely so the WebSocket
     * plugin's store.subscribe() callback fires and sends the command.
     * Vuex 3 silently drops commits for undefined mutations AND skips
     * subscriber notifications, so this stub MUST exist.
     */
    // eslint-disable-next-line no-unused-vars
    sendCommand(state, payload) { /* handled by websocket plugin subscriber */ }
  },

  actions: {
    /**
     * Ensure we have a valid JWT token before any API calls.
     * Uses quick login (no username/password needed).
     */
    async ensureAuth({ commit }, invite = null) {
      await apiService.ensureAuth(invite);
      commit('setPlayerId', apiService.userId);
    },

    /**
     * Create a new game room via REST API (with JWT auth).
     */
    async createRoom({ commit, dispatch, state, getters }) {
      await dispatch('ensureAuth', { requireFull: true });
      const data = await apiService.createRoom();
      commit('setPlayerId', apiService.userId);
      apiService.saveRoomSession(data.room_id);
      commit('setInviteToken', data.invite_token || '');
      commit('setIsRoomOwner', true);
      try {
        const initialState = await apiService.getRoomState(data.room_id);
        syncRoomState(initialState, { state, getters, commit }, { adoptRoomId: true });
      } catch (_e) {
        commit('ui/setScreen', 'lobby');
      }
      commit('setRoomId', data.room_id);
      dispatch('refreshAssistantAvailability');
      return data;
    },

    /**
     * Join an existing room via REST API (with JWT auth or room-scoped QR invite token).
     * Fetches authoritative room state BEFORE connecting WS so spectators & reconnecting
     * players land directly on GameScreen/EndScreen with zero race back to LobbyScreen.
     */
    async joinRoom(context, target) {
      const { commit, dispatch } = context;
      let code = '';
      let inviteToken = '';
      if (target && typeof target === 'object') {
        code = String(target.roomId || '').trim();
        inviteToken = String(target.inviteToken || '').trim();
      } else {
        const parsed = parseRoomHash(target);
        code = parsed.roomId;
        inviteToken = parsed.inviteToken;
      }
      await apiService.tryRestoreInGameSession(code);
      await dispatch('ensureAuth', code ? { roomId: code, inviteToken } : null);
      const res = await apiService.joinRoom(code, inviteToken);
      commit('setPlayerId', apiService.userId);
      const resolvedRoomId = (res && res.room_id) || code;
      commit('setInviteToken', (res && res.invite_token) || inviteToken || '');
      commit('setIsRoomOwner', false);
      if (res && res.seat_error) {
        commit('ui/showToast', {
          message: res.seat_error,
          type: 'error'
        });
      }
      try {
        const initialState = await apiService.getRoomState(resolvedRoomId);
        // Only persist room session when in lobby or actually seated/DM, so spectating never overwrites a seated token
        const isSeatedOrLobby = !initialState || initialState.phase === 'lobby' ||
          !!(initialState.players && initialState.players[apiService.userId]);
        if (isSeatedOrLobby) {
          apiService.saveRoomSession(resolvedRoomId);
        }
        syncRoomState(initialState, { state: context.state, getters: context.getters, commit }, { adoptRoomId: true });
      } catch (_e) {
        apiService.saveRoomSession(resolvedRoomId);
        commit('ui/setScreen', 'lobby');
      }
      commit('setRoomId', resolvedRoomId);
      dispatch('refreshAssistantAvailability');
    },

    /**
     * Explicitly recover a previously saved room session (e.g. after mobile Safari killed the tab).
     */
    async rejoinSavedRoom(context, session) {
      const { commit, dispatch } = context;
      if (!session || !session.roomId || !session.token || !session.userId) return;
      apiService.adoptSession(session);
      commit('setPlayerId', session.userId);
      const res = await apiService.joinRoom(session.roomId);
      const resolvedRoomId = (res && res.room_id) || session.roomId;
      apiService.saveRoomSession(resolvedRoomId);
      commit('setInviteToken', (res && res.invite_token) || '');
      commit('setIsRoomOwner', false);
      try {
        const initialState = await apiService.getRoomState(resolvedRoomId);
        syncRoomState(initialState, { state: context.state, getters: context.getters, commit }, { adoptRoomId: true });
      } catch (_e) {
        commit('ui/setScreen', 'lobby');
      }
      commit('setRoomId', resolvedRoomId);
      dispatch('refreshAssistantAvailability');
    },

    async refreshAssistantAvailability({ commit }) {
      try {
        const health = await apiService.getLLMHealth();
        commit('setAssistantAvailable', !!(health && health.enabled));
      } catch (_err) {
        commit('setAssistantAvailable', false);
      }
    },

    /**
     * Claim or directly switch to an empty seat in the lobby.
     * Backend command: "claim_seat" with { seat_number: "N" }
     */
    seatDown({ commit }, seatIndex) {
      commit('sendCommand', {
        type: 'claim_seat',
        data: {
          seat_number: String(seatIndex),
          name: apiService.displayName || 'Player'
        }
      });
    },

    /**
     * Leave current seat.
     * Backend command: "leave"
     */
    leaveSeat({ commit }) {
      commit('setSeatIndex', -1);
      commit('sendCommand', {
        type: 'leave',
        data: {}
      });
    },

    /**
     * Leave the room entirely.
     * Backend command: "leave"
     */
    leaveRoom({ commit, dispatch, state }) {
      if (state.roomId) {
        apiService.clearRoomSession(state.roomId);
      }
      commit('sendCommand', { type: 'leave', data: {} });
      dispatch('resetAll');
    },

    /**
     * Permanently destroy the current room and kick all clients back to Home (owner or DM).
     */
    async destroyRoom({ dispatch, state }) {
      const targetId = state.roomId;
      if (!targetId) return;
      await apiService.destroyRoom(targetId);
      apiService.clearRoomSession(targetId);
      dispatch('resetAll');
    },

    /**
     * Reset an ended room back to lobby for a rematch (owner or DM).
     */
    resetRoomForRematch({ commit }) {
      commit('sendCommand', { type: 'reset_room', data: {} });
    },

    /**
     * Randomly shuffle all seated players in lobby (owner or DM).
     */
    shuffleSeats({ commit }) {
      commit('sendCommand', { type: 'shuffle_seats', data: {} });
    },

    /**
     * Transfer room ownership to another human player in the room (current owner only).
     */
    transferOwner({ commit }, targetUserId) {
      if (!targetUserId) return;
      commit('sendCommand', {
        type: 'transfer_owner',
        data: { target_user_id: targetUserId }
      });
    },

    /**
     * Start the game (room owner only).
     * Backend command: "start_game" with { edition }
     */
    startGame({ commit, state }) {
      if (!state.isRoomOwner && !state.isDM) return;
      const data = {
        edition: state.edition ? state.edition.id : 'tb'
      };
      if (Array.isArray(state.customRoles) && state.customRoles.length > 0) {
        data.custom_roles = JSON.stringify(state.customRoles);
      }
      commit('sendCommand', {
        type: 'start_game',
        data
      });
    },

    /**
     * Set or clear daytime countdown timer (owner or DM).
     */
    setDiscussionTimer({ commit }, durationSec) {
      commit('sendCommand', {
        type: 'set_timer',
        data: {
          timer_type: 'discussion',
          duration_sec: String(Math.max(0, parseInt(durationSec, 10) || 0))
        }
      });
    },

    /**
     * Extend current daytime countdown timer (+2 minutes).
     */
    extendDiscussionTimer({ commit }) {
      commit('sendCommand', {
        type: 'extend_time',
        data: { duration_sec: '120' }
      });
    },

    /**
     * Update room settings (edition, max_players, discussion_duration_sec).
     * Uses authoritative synchronous HTTP REST endpoint so changes never vanish when WS is connecting/reconnecting.
     */
    async updateRoomSettings({ state, commit }, settings) {
      if (!state.roomId) return;
      try {
        const res = await apiService.updateRoomSettings(state.roomId, settings);
        if (res && res.last_seq) {
          recordRoomSeq(state.roomId, res.last_seq);
        }
        if (res && res.max_players) {
          commit('setSeatCount', res.max_players);
        }
        if (res && res.edition) {
          commit('setEdition', res.edition);
        }
        if (res && res.discussion_duration_sec !== undefined) {
          commit('setDiscussionDurationSec', res.discussion_duration_sec);
        }
      } catch (err) {
        const msg = (err && err.message) ? err.message.replace(/^API error \d+:\s*/, '') : '修改房间设置失败';
        commit('ui/showToast', { message: msg, type: 'error' });
        try {
          const fresh = await apiService.getRoomState(state.roomId);
          syncRoomState(fresh, { state, getters: this.getters, commit });
        } catch (_e) { /* ignore */ }
      }
    },

    /**
     * Send a chat message.
     * Backend commands: "public_chat", "whisper", "evil_team_chat"
     */
    sendChat({ commit, state, rootState }, { text, channel }) {
      if (!text) return;
      const msg = {
        seatIndex: state.seatIndex,
        text,
        isMe: true,
        timestamp: Date.now()
      };

      if (channel === 'whisper') {
        const target = rootState.chat.activeWhisperTarget;
        commit('chat/addWhisperMessage', { targetSeat: target, data: msg });
        // Backend whisper requires to_user_id — find the user ID for the target seat
        const targetPlayer = rootState.players.players.find(p => p.seatIndex === target);
        if (targetPlayer) {
          commit('sendCommand', {
            type: 'whisper',
            data: { to_user_id: targetPlayer.id, message: text }
          });
        }
      } else if (channel === 'evil') {
        commit('chat/addEvilMessage', msg);
        commit('sendCommand', {
          type: 'evil_team_chat',
          data: { message: text }
        });
      } else {
        commit('chat/addPublicMessage', msg);
        commit('sendCommand', {
          type: 'public_chat',
          data: { message: text }
        });
      }
    },

    /**
     * Send night action (ability use).
     * Backend command: "ability.use" with { targets, target_role? }
     */
    sendNightAction({ commit }, { targets, targetRole }) {
      commit('night/setStep', 'waiting');
      // Extract user IDs and JSON-stringify for backend map[string]string format
      const targetIds = (targets || []).map(t => t.id || String(t));
      const data = { targets: JSON.stringify(targetIds) };
      if (targetRole) {
        data.target_role = targetRole;
      }
      commit('sendCommand', {
        type: 'ability.use',
        data
      });
    },

    /**
     * BMR: Publicly make a Gossip daytime statement.
     */
    sendGossipClaim({ commit }, statement) {
      const text = String(statement || '').trim();
      if (!text) throw new Error('请输入造谣声明内容');
      commit('sendCommand', {
        type: 'gossip_claim',
        data: { statement: text }
      });
    },

    /**
     * BMR: Dead player publicly chooses an alive player for Moonchild.
     */
    sendMoonchildChoose({ commit, rootState }, targetSeat) {
      const targetPlayer = rootState.players.players.find(p => p.seatIndex === targetSeat);
      if (!targetPlayer) throw new Error('无效的目标座位');
      commit('sendCommand', {
        type: 'moonchild_choose',
        data: { target: targetPlayer.id }
      });
    },

    /** SnV: Savant visits the Storyteller for 2 private statements (1 true, 1 false). */
    sendSavantVisit({ commit }) {
      commit('sendCommand', { type: 'savant_visit', data: {} });
    },

    /** SnV: Artist asks the Storyteller 1 private yes/no question. */
    sendArtistAsk({ commit }, question) {
      const q = String(question || '').trim();
      if (!q) throw new Error('请输入要询问的是非问题');
      commit('sendCommand', { type: 'artist_ask', data: { question: q } });
    },

    /** SnV: Juggler publicly guesses up to 5 seat-role pairs on Day 1. */
    sendJugglerGuess({ commit, rootState }, guesses) {
      const mapped = (guesses || []).map(g => {
        const p = rootState.players.players.find(pl => pl.seatIndex === g.seatIndex);
        return p && g.roleId ? { user_id: p.id, role_id: g.roleId } : null;
      }).filter(Boolean);
      if (!mapped.length) throw new Error('请至少添加 1 条有效猜测');
      commit('sendCommand', { type: 'juggler_guess', data: { guesses: mapped } });
    },

    /** SnV: Dead Klutz publicly chooses 1 alive player. */
    sendKlutzChoose({ commit, rootState }, targetSeat) {
      const targetPlayer = rootState.players.players.find(p => p.seatIndex === targetSeat);
      if (!targetPlayer) throw new Error('无效的目标座位');
      commit('sendCommand', { type: 'klutz_choose', data: { target: targetPlayer.id } });
    },

    /** Experimental: Amnesiac privately guesses their hidden ability once per day. */
    sendAmnesiacGuess({ commit }, guess) {
      const g = String(guess || '').trim();
      if (!g) throw new Error('请输入你猜测的能力描述');
      commit('sendCommand', { type: 'amnesiac_guess', data: { guess: g } });
    },
    sendBreakMadness({ commit }) {
      commit('players/updateMyRole', { cerenovusChallengePending: false });
      commit('sendCommand', { type: 'break_madness', data: {} });
    },
    sendCerenovusChallenge({ commit }) {
      commit('sendCommand', { type: 'cerenovus_challenge', data: {} });
    },
    sendDismissMadnessChallenge({ commit }) {
      commit('players/updateMyRole', { cerenovusChallengePending: false });
      commit('sendCommand', { type: 'dismiss_madness_challenge', data: {} });
    },
    sendMezephelesConfirm({ commit, state }, targetSeat) {
      const target = state.players.players.find(p => p.seatIndex === targetSeat);
      if (!target || !target.id) throw new Error('请选择有效的目标玩家');
      commit('sendCommand', { type: 'mezepheles_confirm', data: { target: target.id } });
    },

    /**
     * Cast a vote on a nomination.
     * Backend command: "vote" with { vote: "yes"|"no" }
     */
    sendVote({ commit }, vote) {
      // No optimistic write — wait for server vote.cast confirmation
      commit('sendCommand', {
        type: 'vote',
        data: { vote: vote ? 'yes' : 'no' }
      });
    },

    /**
     * End the defense phase of a nomination.
     * Backend command: "end_defense"
     */
    sendEndDefense({ commit }) {
      commit('sendCommand', {
        type: 'end_defense',
        data: {}
      });
    },

    /**
     * Advance to the next phase (room owner / autodm).
     * Backend command: "advance_phase" with { phase }
     */
    advancePhase({ commit }, phase) {
      commit('sendCommand', {
        type: 'advance_phase',
        data: { phase }
      });
    },

    /**
     * Nominate a player.
     * Backend command: "nominate" with { nominee: user_id }
     */
    nominate({ commit, rootState }, nomineeSeat) {
      // Find the user_id for the nominee seat
      const nomineePlayer = rootState.players.players.find(p => p.seatIndex === nomineeSeat);
      if (!nomineePlayer) return;
      commit('sendCommand', {
        type: 'nominate',
        data: { nominee: nomineePlayer.id }
      });
    },

    /**
     * Publicly claim to use the Slayer ability against a target seat.
     * Backend command: "slayer_shot" with { target }
     */
    useSlayerShot({ commit, rootState }, targetSeat) {
      const targetPlayer = rootState.players.players.find(player => player.seatIndex === targetSeat);
      if (!targetPlayer) {
        throw new Error('invalid slayer target');
      }
      commit('sendCommand', {
        type: 'slayer_shot',
        data: { target: targetPlayer.id }
      });
    },

    /**
     * Ask AI assistant a question.
     * Calls backend askAssistant REST endpoint.
     */
    async askAssistant({ state }, { question, context }) {
      if (!state.assistantAvailable) {
        throw new Error('assistant unavailable');
      }
      return apiService.askAssistant(state.roomId, question, context);
    },

    resetAll({ commit }) {
      commit('resetRoom');
      commit('game/reset');
      commit('players/reset');
      commit('annotations/clearAll');
      commit('chat/reset');
      commit('timeline/clear');
      commit('night/reset');
      commit('night/clearNightInfoHistory');
      commit('night/clearGrimoireHistory');
      commit('vote/reset');
      commit('voice/reset');
      commit('ui/reset');
      commit('ui/setScreen', 'home');
    }
  },

  plugins: [persistence, websocket]
});
