// Vuex 插件：WebSocket 连接管理、命令发送、重连
//
// [IN]  services/ApiService（REST 状态同步与认证）
// [IN]  ws_game_events.js（事件处理）
// [IN]  ws_state_sync.js（状态同步）
// [OUT] store/index.js（插件注册）
// [POS] 前后端实时通信桥梁

/**
 * WebSocket plugin for Vuex
 * Bridges WebSocket events to store mutations.
 *
 * Backend protocol:
 *   - Connect: ws://host/ws?token=<jwt>
 *   - Subscribe: { type: "subscribe", payload: { room_id, last_seq } }
 *   - Command:   { type: "command",   payload: { command_id, room_id, type, data } }
 *   - Ping:      { type: "ping" }
 *
 * Backend events arrive as:
 *   { type: "event", payload: { event_type, data, seq, server_ts } }
 */

import apiService from "../../services/ApiService";
import voiceService from "../../services/VoiceService";
import { processGameEvent, clearProcessedSeqs } from "./ws_game_events";
import { syncRoomState, recordRoomSeq, resetRoomSeq } from "./ws_state_sync";

const USE_SAME_ORIGIN =
  process.env.VUE_APP_SAME_ORIGIN === 'true' || process.env.NODE_ENV === 'production';
const WS_PORT = process.env.VUE_APP_API_PORT || '18080';
const DEFAULT_WS_URL = USE_SAME_ORIGIN
  ? (typeof window !== 'undefined' && window.location && window.location.host
      ? `${window.location.protocol === 'https:' ? 'wss:' : 'ws:'}//${window.location.host}/ws`
      : 'ws://localhost:8080/ws')
  : (typeof window !== 'undefined' && window.location && window.location.hostname
      ? `${window.location.protocol === 'https:' ? 'wss:' : 'ws:'}//${window.location.hostname}:${WS_PORT}/ws`
      : `ws://localhost:${WS_PORT}/ws`);
const WS_URL = process.env.VUE_APP_WS_URL || DEFAULT_WS_URL;

const PING_INTERVAL_MS = 18000;
const PONG_TIMEOUT_MS = 9000;
const RESUME_PROBE_TIMEOUT_MS = 4000;
const CONNECT_TIMEOUT_MS = 8000;
const INITIAL_RECONNECT_DELAY_MS = 1000;
const MAX_RECONNECT_DELAY_MS = 30000;

export class WebSocketManager {
  constructor(store) {
    this._store = store;
    this._socket = null;
    this._pingTimer = null;
    this._pongTimeoutTimer = null;
    this._pongDeadlineAt = 0;
    this._connectTimer = null;
    this._reconnectTimer = null;
    this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
    this._maxReconnectDelay = MAX_RECONNECT_DELAY_MS;
    this._lastSeq = 0;
    this._isReplaying = false;
    this._consecutiveHandshakeFailures = 0;
    this._pingInterval = PING_INTERVAL_MS;
    this._pongTimeoutMs = PONG_TIMEOUT_MS;
    this._resumeProbeTimeoutMs = RESUME_PROBE_TIMEOUT_MS;
    this._roomId = null;
    this._isOffline = typeof navigator !== 'undefined' && navigator.onLine === false;
    this._pendingRequests = {};
    this._outboundQueue = [];
    this._bindForegroundResume();
  }

  _bindForegroundResume() {
    if (typeof document === 'undefined' || typeof window === 'undefined') return;
    const probeOrReconnect = () => {
      if (!this._roomId) return;
      this._fetchRoomState();
      if (!this._socket || this._socket.readyState !== WebSocket.OPEN) {
        this._clearReconnectTimer();
        this.connect(this._roomId, { preserveSeq: true });
        return;
      }
      // Socket claims OPEN after mobile background/network switch: immediately probe with short pong timeout
      this._sendPing(this._resumeProbeTimeoutMs);
    };
    const onResume = () => {
      if (document.visibilityState && document.visibilityState !== 'visible') return;
      if (typeof navigator !== 'undefined' && navigator.onLine === false) return;
      this._isOffline = false;
      probeOrReconnect();
    };
    const onOnline = () => {
      this._isOffline = false;
      probeOrReconnect();
    };
    const onOffline = () => {
      this._isOffline = true;
      this._clearReconnectTimer();
      this._clearPongTimeout();
      if (this._roomId) {
        this._store.commit('setReconnecting', true);
      }
    };
    const onPageHide = () => {
      // Gracefully send WS close frame when closing tab or backgrounding PWA so server drops online_count immediately
      if (this._socket && this._socket.readyState === WebSocket.OPEN) {
        const sock = this._socket;
        this._socket = null;
        sock.onopen = null;
        sock.onmessage = null;
        sock.onclose = null;
        sock.onerror = null;
        this._stopPing();
        try { sock.close(1000); } catch (_e) { /* ignore */ }
      }
    };
    document.addEventListener('visibilitychange', onResume);
    window.addEventListener('pageshow', onResume);
    window.addEventListener('pagehide', onPageHide);
    window.addEventListener('online', onOnline);
    window.addEventListener('offline', onOffline);
  }

  connect(roomId, { preserveSeq = false } = {}) {
    if (!preserveSeq && this._roomId === roomId && this._socket &&
        (this._socket.readyState === WebSocket.OPEN || this._socket.readyState === WebSocket.CONNECTING)) {
      return;
    }
    this._clearReconnectTimer();
    this._clearConnectTimer();
    this.disconnect({ preserveSeq });
    const token = apiService.token;
    if (!token) {
      // Wait for auth to recover instead of staying silently stuck on "未连接"
      this._roomId = roomId;
      this._store.commit('setReconnecting', true);
      apiService.ensureAuth().then(() => {
        if (this._roomId === roomId && apiService.token) {
          this.connect(roomId, { preserveSeq: true });
        }
      }).catch(() => {
        this._scheduleReconnect();
      });
      return;
    }

    this._roomId = roomId;
    this._store.commit('setReconnecting', true);
    const wsUrl = `${WS_URL}?token=${encodeURIComponent(token)}`;
    const ws = new WebSocket(wsUrl);
    this._socket = ws;
    let opened = false;

    // Guard against iOS Safari / WeChat / reverse-proxy wedged CONNECTING handshakes on refresh
    this._connectTimer = setTimeout(() => {
      this._connectTimer = null;
      if (this._socket === ws && ws.readyState === WebSocket.CONNECTING) {
        this._forceReconnect();
      }
    }, CONNECT_TIMEOUT_MS);

    ws.onopen = () => {
      if (this._socket !== ws) return;
      opened = true;
      this._clearConnectTimer();
      this._consecutiveHandshakeFailures = 0;
      this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
      this._isOffline = false;
      this._store.commit('setConnected', true);
      this._store.commit('setReconnecting', false);
      // Mark full historical catch-up (last_seq === 0 on page reload / room entry) so past events
      // reconstruct state/chat/logs silently without replaying stale TTS, chimes, or night popups.
      this._isReplaying = this._lastSeq === 0;
      this._send('subscribe', { room_id: roomId, last_seq: this._lastSeq });
      this._startPing();
    };

    ws.onmessage = (event) => {
      if (this._socket !== ws) return;
      this._handleMessage(event.data);
    };

    ws.onclose = () => {
      if (this._socket !== ws) return;
      this._clearConnectTimer();
      this._socket = null;
      this._stopPing();
      this._pendingRequests = {};
      this._store.commit('setConnected', false);
      this._store.commit('vote/setVotePending', false);
      // Intentional disconnect() detaches onclose before closing, so ANY onclose reaching here
      // while _roomId is active (even code 1000 from Caddy/iOS reload) MUST auto-reconnect!
      if (this._roomId) {
        this._store.commit('setReconnecting', true);
        if (!opened) {
          this._consecutiveHandshakeFailures++;
          if (this._consecutiveHandshakeFailures >= 2) {
            // Probe REST /state so an expired/invalid JWT auto-refreshes via ApiService._fetch 401 handler
            this._consecutiveHandshakeFailures = 0;
            this._fetchRoomState();
          }
        }
        this._scheduleReconnect();
      }
    };

    ws.onerror = () => {
      if (this._socket !== ws) return;
    };
  }

  disconnect({ preserveSeq = false } = {}) {
    const prevRoomId = this._roomId;
    this._stopPing();
    this._clearConnectTimer();
    this._clearReconnectTimer();
    if (!preserveSeq) {
      if (prevRoomId) {
        voiceService.leave({ notifyServer: true });
        resetRoomSeq(prevRoomId);
      }
      this._lastSeq = 0;
      this._isReplaying = false;
      this._outboundQueue = [];
      this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
      clearProcessedSeqs();
      this._roomId = null;
    }
    this._store.commit('setReconnecting', false);
    if (this._socket) {
      const oldSocket = this._socket;
      this._socket = null;
      // Detach handlers BEFORE closing so async oldSocket.onclose can never clobber a new connection (WS-01)
      oldSocket.onopen = null;
      oldSocket.onmessage = null;
      oldSocket.onclose = null;
      oldSocket.onerror = null;
      try { oldSocket.close(1000); } catch (_e) { /* ignore */ }
    }
    this._store.commit('setConnected', false);
  }

  send(command, data) {
    if (this._socket && this._socket.readyState === WebSocket.OPEN) {
      const requestId = Math.random().toString(36).substr(2);
      this._pendingRequests[requestId] = command;
      this._socket.send(JSON.stringify({
        type: 'command',
        request_id: requestId,
        payload: {
          command_id: Math.random().toString(36).substr(2),
          room_id: this._roomId,
          type: command,
          data: data
        }
      }));
      return;
    }
    // Queue command while socket is connecting/reconnecting instead of silently dropping it
    if (this._roomId && command !== 'join') {
      this._outboundQueue.push({ command, data });
      if (!this._socket || this._socket.readyState === WebSocket.CLOSED) {
        this.connect(this._roomId, { preserveSeq: true });
      }
    }
  }

  _flushOutboundQueue() {
    if (!this._outboundQueue.length) return;
    const queued = this._outboundQueue.splice(0, this._outboundQueue.length);
    queued.forEach(item => this.send(item.command, item.data));
  }

  _send(type, payload) {
    if (this._socket && this._socket.readyState === WebSocket.OPEN) {
      this._socket.send(JSON.stringify({
        type, request_id: Math.random().toString(36).substr(2), payload
      }));
    }
  }

  _handleMessage(raw) {
    this._markAlive();
    let parsed;
    try { parsed = JSON.parse(raw); } catch (_e) { return; }
    const type = parsed.type;

    switch (type) {
      case 'subscribed':
        if (this._isReplaying) {
          this._isReplaying = false;
          this._store._pendingNightReset = false;
          this._store._pendingMorningSpeech = '';
        }
        this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
        this._store.commit('setReconnecting', false);
        this._fetchRoomState();
        if ((!this._store.state.game.phase || this._store.state.game.phase === 'lobby') &&
            !this._store.getters.isSeated && !this._store.state.isDM) {
          this.send('join', { name: apiService.displayName || 'Player' });
        }
        this._flushOutboundQueue();
        voiceService.rejoinIfActive(this._roomId);
        setTimeout(() => this._fetchRoomState(), 400);
        break;
      case 'pong':
        this._handlePong(parsed.payload);
        break;
      case 'error':
        break;
      case 'command_result':
        this._handleCommandResult(parsed);
        break;
      case 'voice_state':
        voiceService.handleVoiceState(
          typeof parsed.payload === 'string' ? JSON.parse(parsed.payload) : parsed.payload
        );
        break;
      case 'voice_signal':
        voiceService.handleSignal(
          typeof parsed.payload === 'string' ? JSON.parse(parsed.payload) : parsed.payload
        );
        break;
      case 'voice_mute_all':
        voiceService.handleForceMuteAll(
          typeof parsed.payload === 'string' ? JSON.parse(parsed.payload) : parsed.payload
        );
        break;
      case 'voice_invite':
        voiceService.handleVoiceInvite(
          typeof parsed.payload === 'string' ? JSON.parse(parsed.payload) : parsed.payload
        );
        break;
      case 'event': {
        let pe;
        if (typeof parsed.payload === 'string') {
          try { pe = JSON.parse(parsed.payload); } catch (_e) { return; }
        } else {
          pe = parsed.payload;
        }
        if (pe && pe.seq) {
          this._lastSeq = Math.max(this._lastSeq, pe.seq);
          recordRoomSeq(this._roomId, pe.seq);
        }
        processGameEvent(pe, this._store, { isReplay: this._isReplaying });
        break;
      }
      default:
        break;
    }
  }

  _handleCommandResult(parsed) {
    let result = parsed.payload;
    if (typeof result === 'string') {
      try { result = JSON.parse(result); } catch (_e) { return; }
    }
    const reqId = parsed.request_id || (result && result.request_id);
    const cmdType = this._pendingRequests[reqId];
    if (reqId) delete this._pendingRequests[reqId];
    if (result && result.status === 'rejected') {
      if (cmdType === 'vote') this._store.commit('vote/setVotePending', false);
      const reason = result.reason || '';
      const isBenignAutoJoin = cmdType === 'join' && (reason === 'player already joined' || reason === 'cannot join after game started');
      if (reason && !isBenignAutoJoin) {
        this._store.commit('ui/showToast', {
          message: reason,
          type: 'error'
        });
      }
    }
  }

  _fetchRoomState() {
    if (!this._roomId) return;
    apiService.getRoomState(this._roomId).then(state => {
      syncRoomState(state, this._store);
    }).catch(() => {});
    apiService.getRoomManageInfo(this._roomId).then(info => {
      if (info && Array.isArray(info.proxy_user_ids)) {
        this._store.commit('setProxyUserIds', info.proxy_user_ids);
      }
    }).catch(() => {});
  }

  _markAlive() {
    this._clearPongTimeout();
  }

  _clearPongTimeout() {
    if (this._pongTimeoutTimer) {
      clearTimeout(this._pongTimeoutTimer);
      this._pongTimeoutTimer = null;
    }
    this._pongDeadlineAt = 0;
  }

  _clearConnectTimer() {
    if (this._connectTimer) {
      clearTimeout(this._connectTimer);
      this._connectTimer = null;
    }
  }

  _clearReconnectTimer() {
    if (this._reconnectTimer) {
      clearTimeout(this._reconnectTimer);
      this._reconnectTimer = null;
    }
  }

  _sendPing(timeoutMs = this._pongTimeoutMs) {
    if (!this._socket || this._socket.readyState !== WebSocket.OPEN) return;
    this._send('ping', { timestamp: Date.now() });
    const deadline = Date.now() + timeoutMs;
    if (this._pongTimeoutTimer && this._pongDeadlineAt > 0 && this._pongDeadlineAt <= deadline) {
      return;
    }
    this._clearPongTimeout();
    this._pongDeadlineAt = deadline;
    this._pongTimeoutTimer = setTimeout(() => {
      this._pongTimeoutTimer = null;
      this._pongDeadlineAt = 0;
      this._forceReconnect();
    }, timeoutMs);
  }

  _forceReconnect() {
    const rid = this._roomId;
    if (!rid || this._isOffline) return;
    this._store.commit('setReconnecting', true);
    this.connect(rid, { preserveSeq: true });
  }

  _startPing() {
    this._stopPing();
    this._pingTimer = setInterval(() => {
      this._sendPing(this._pongTimeoutMs);
    }, this._pingInterval);
  }

  _stopPing() {
    if (this._pingTimer) {
      clearInterval(this._pingTimer);
      this._pingTimer = null;
    }
    this._clearPongTimeout();
  }

  _handlePong(payload) {
    this._markAlive();
    if (payload && payload.timestamp) {
      this._store.commit('setLatency', Date.now() - payload.timestamp);
    }
  }

  _scheduleReconnect() {
    if (this._reconnectTimer || this._isOffline || !this._roomId) return;
    const jitter = Math.floor(Math.random() * 400);
    const delay = Math.min(this._reconnectDelay + jitter, this._maxReconnectDelay);
    this._reconnectDelay = Math.min(this._reconnectDelay * 2, this._maxReconnectDelay);
    this._reconnectTimer = setTimeout(() => {
      this._reconnectTimer = null;
      if (!this._store.state.connected && this._roomId && !this._isOffline) {
        this.connect(this._roomId, { preserveSeq: true });
      }
    }, delay);
  }
}

export default store => {
  const ws = new WebSocketManager(store);
  store.$ws = ws;
  voiceService.init(store);
  voiceService.setTransport((type, payload) => ws._send(type, payload));
  store.subscribe(({ type, payload }) => {
    switch (type) {
      case 'setRoomId':
        if (payload) { ws.connect(payload); } else { ws.disconnect(); }
        break;
      case 'resetRoom':
      case 'disconnect':
        ws.disconnect();
        break;
      case 'sendCommand':
        if (payload && payload.type) ws.send(payload.type, payload.data || {});
        break;
    }
  });
};
