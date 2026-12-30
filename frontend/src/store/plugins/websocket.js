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
const MAX_RECONNECT_DELAY_MS = 8000;

export class WebSocketManager {
  constructor(store) {
    this._store = store;
    this._socket = null;
    this._pingTimer = null;
    this._pongTimeoutTimer = null;
    this._pongDeadlineAt = 0;
    this._connectTimer = null;
    this._reconnectTimer = null;
    this._healthTimer = null;
    this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
    this._maxReconnectDelay = MAX_RECONNECT_DELAY_MS;
    this._lastSeq = 0;
    this._isReplaying = false;
    this._consecutiveHandshakeFailures = 0;
    this._reconnectAttempts = 0;
    this._lastCloseCode = 0;
    this._lastCloseReason = '';
    this._pingInterval = PING_INTERVAL_MS;
    this._pongTimeoutMs = PONG_TIMEOUT_MS;
    this._resumeProbeTimeoutMs = RESUME_PROBE_TIMEOUT_MS;
    this._roomId = null;
    this._isOffline = typeof navigator !== 'undefined' && navigator.onLine === false;
    this._pendingRequests = {};
    this._outboundQueue = [];
    this._bindForegroundResume();
  }

  getDiagnostics() {
    const rs = this._socket ? this._socket.readyState : -1;
    return {
      ws_ready_state: rs,
      ws_reconnecting: !!(this._store && this._store.state && this._store.state.reconnecting),
      ws_connected: !!(this._store && this._store.state && this._store.state.connected),
      ws_offline: !!this._isOffline,
      ws_attempts: this._reconnectAttempts,
      ws_last_close: this._lastCloseCode || 0,
      ws_last_reason: this._lastCloseReason || '',
      page_origin: typeof window !== 'undefined' && window.location ? window.location.origin : ''
    };
  }

  _bindForegroundResume() {
    if (typeof document === 'undefined' || typeof window === 'undefined') return;
    const probeOrReconnect = () => {
      const rid = this._roomId || (this._store && this._store.state && this._store.state.roomId);
      if (!rid) return;
      this._roomId = rid;
      this._fetchRoomState();
      if (this._socket && this._socket.readyState === WebSocket.CONNECTING) {
        return;
      }
      if (!this._socket || this._socket.readyState !== WebSocket.OPEN) {
        this._clearReconnectTimer();
        this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
        this.connect(rid, { preserveSeq: true });
        return;
      }
      // Socket claims OPEN after mobile background/network switch: immediately probe with short pong timeout
      this._sendPing(this._resumeProbeTimeoutMs);
    };
    const onResume = () => {
      if (document.visibilityState && document.visibilityState !== 'visible') return;
      if (typeof navigator !== 'undefined' && navigator.onLine === false) return;
      this._isOffline = false;
      if (this._roomId) this._startHealthWatchdog();
      probeOrReconnect();
    };
    const onFocus = () => {
      if (typeof navigator !== 'undefined' && navigator.onLine === false) return;
      this._isOffline = false;
      const rid = this._roomId || (this._store && this._store.state && this._store.state.roomId);
      if (rid && (!this._socket || this._socket.readyState !== WebSocket.OPEN)) {
        probeOrReconnect();
      }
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
      // Gracefully close WS and pause health watchdog so mobile backgrounding stops reconnecting.
      this._stopHealthWatchdog();
      this._clearReconnectTimer();
      this._clearConnectTimer();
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
    window.addEventListener('focus', onFocus);
    window.addEventListener('online', onOnline);
    window.addEventListener('offline', onOffline);
  }

  connect(roomId, { preserveSeq = false } = {}) {
    if (!preserveSeq && this._roomId === roomId && this._socket &&
        (this._socket.readyState === WebSocket.OPEN || this._socket.readyState === WebSocket.CONNECTING)) {
      if (this._socket.readyState === WebSocket.OPEN) {
        this._isOffline = false;
        this._store.commit('setConnected', true);
        this._store.commit('setReconnecting', false);
      }
      return;
    }
    this._clearReconnectTimer();
    this._clearConnectTimer();
    this.disconnect({ preserveSeq });
    this._roomId = roomId;
    this._startHealthWatchdog();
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
    this._reconnectAttempts++;
    this._store.commit('setReconnecting', true);
    // Authenticate via first frame instead of URL query string so JWTs stay out of proxy logs.
    const wsUrl = WS_URL;
    let ws;
    try {
      ws = new WebSocket(wsUrl);
    } catch (err) {
      this._lastCloseCode = -1;
      this._lastCloseReason = (err && err.message) || 'WebSocket constructor error';
      this._scheduleReconnect();
      return;
    }
    this._socket = ws;
    let opened = false;

    // Guard against iOS Safari / WeChat / reverse-proxy wedged CONNECTING handshakes on refresh
    this._connectTimer = setTimeout(() => {
      this._connectTimer = null;
      if (this._socket === ws && ws.readyState === WebSocket.CONNECTING) {
        this._lastCloseCode = 4008;
        this._lastCloseReason = 'handshake_timeout';
        this._forceReconnect();
      }
    }, CONNECT_TIMEOUT_MS);

    ws.onopen = () => {
      if (this._socket !== ws) return;
      opened = true;
      this._clearConnectTimer();
      this._consecutiveHandshakeFailures = 0;
      this._reconnectAttempts = 0;
      this._lastCloseCode = 0;
      this._lastCloseReason = '';
      this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
      this._isOffline = false;
      try {
        ws.send(JSON.stringify({ type: 'auth', token }));
      } catch (_e) {
        this._forceReconnect();
      }
    };

    ws.onmessage = (event) => {
      if (this._socket !== ws) return;
      this._handleMessage(event.data);
    };

    ws.onclose = (ev) => {
      if (this._socket !== ws) return;
      this._clearConnectTimer();
      this._socket = null;
      this._stopPing();
      this._pendingRequests = {};
      this._lastCloseCode = (ev && typeof ev.code === 'number') ? ev.code : 0;
      this._lastCloseReason = (ev && ev.reason) || (opened ? 'closed_after_open' : 'handshake_failed');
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
      this._stopHealthWatchdog();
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
      if (!this._store.state.connected || this._store.state.reconnecting) {
        this._isOffline = false;
        this._store.commit('setConnected', true);
        this._store.commit('setReconnecting', false);
      }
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
    // WebSocket is reconnecting or blocked by a proxy: dispatch immediately via HTTP REST fallback
    // so the player can ALWAYS operate (start game, transfer owner, kick, vote, night action, chat)!
    const rid = this._roomId || (this._store && this._store.state && this._store.state.roomId);
    if (!rid) return;
    if (!this._socket || this._socket.readyState === WebSocket.CLOSED || this._socket.readyState === WebSocket.CLOSING) {
      this._isOffline = false;
      this.connect(rid, { preserveSeq: true });
    }
    if (command === 'join') return;
    apiService.sendRoomCommand(rid, command, data || {}).then(res => {
      if (res && res.state && this._store.state.roomId === rid) {
        syncRoomState(res.state, this._store);
      }
      if (res && res.status === 'rejected') {
        if (command === 'vote') this._store.commit('vote/setVotePending', false);
        const reason = res.reason || '';
        const isBenignAutoJoin = command === 'join' && (reason === 'player already joined' || reason === 'cannot join after game started');
        if (reason && !isBenignAutoJoin) {
          this._store.commit('ui/showToast', { message: reason, type: 'error' });
        }
      }
    }).catch(() => {
      // If REST also fails (e.g. older backend or momentary 502), queue for WS flush once reconnected
      this._outboundQueue.push({ command, data });
    });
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
    if (!this._store.state.connected || this._store.state.reconnecting) {
      this._isOffline = false;
      this._store.commit('setConnected', true);
      this._store.commit('setReconnecting', false);
    }
    let parsed;
    try { parsed = JSON.parse(raw); } catch (_e) { return; }
    const type = parsed.type;

    const parsePayload = (val) => {
      if (typeof val !== 'string') return val;
      try { return JSON.parse(val); } catch (_e) { return null; }
    };

    switch (type) {
      case 'auth_ok':
        this._isOffline = false;
        this._store.commit('setConnected', true);
        this._store.commit('setReconnecting', false);
        this._isReplaying = this._lastSeq === 0;
        if (this._roomId) {
          this._send('subscribe', { room_id: this._roomId, last_seq: this._lastSeq });
        }
        this._startPing();
        break;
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
      case 'error': {
        let errPayload = parsed.payload;
        if (typeof errPayload === 'string') {
          try { errPayload = JSON.parse(errPayload); } catch (_e) { errPayload = {}; }
        }
        if (errPayload && errPayload.code === 'forbidden' && this._roomId && !this._rejoiningForbidden) {
          // Recovered JWT created a fresh user_id not yet registered as room member — rejoin via REST then re-subscribe
          this._rejoiningForbidden = true;
          const rid = this._roomId;
          apiService.joinRoom(rid).then(() => {
            if (this._roomId === rid && this._socket && this._socket.readyState === WebSocket.OPEN) {
              this._send('subscribe', { room_id: rid, last_seq: this._lastSeq });
            }
          }).catch(() => {}).finally(() => {
            this._rejoiningForbidden = false;
          });
        }
        break;
      }
      case 'command_result':
        this._handleCommandResult(parsed);
        break;
      case 'voice_state': {
        const p = parsePayload(parsed.payload);
        if (p) voiceService.handleVoiceState(p);
        break;
      }
      case 'voice_signal': {
        const p = parsePayload(parsed.payload);
        if (p) voiceService.handleSignal(p);
        break;
      }
      case 'voice_mute_all': {
        const p = parsePayload(parsed.payload);
        if (p) voiceService.handleForceMuteAll(p);
        break;
      }
      case 'voice_invite': {
        const p = parsePayload(parsed.payload);
        if (p) voiceService.handleVoiceInvite(p);
        break;
      }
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
      if (cmdType === 'ability.use') this._fetchRoomState();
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
    const rid = this._roomId;
    if (!rid) return;
    apiService.getRoomState(rid).then(state => {
      if (this._roomId !== rid) return;
      syncRoomState(state, this._store);
      // HTTP /state succeeded — prove network is reachable even if navigator.onLine / _isOffline is stale
      if (this._isOffline) {
        this._isOffline = false;
      }
      if ((!this._socket || this._socket.readyState === WebSocket.CLOSED || this._socket.readyState === WebSocket.CLOSING) && !this._reconnectTimer) {
        this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
        this.connect(rid, { preserveSeq: true });
      }
    }).catch(() => {});
    apiService.getRoomManageInfo(rid).then(info => {
      if (this._roomId !== rid) return;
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

  _forceReconnect({ manual = false } = {}) {
    const rid = this._roomId || (this._store && this._store.state && this._store.state.roomId);
    if (!rid) return;
    if (manual) {
      // Never block an explicit user click on stale navigator.onLine / _isOffline flags (common on macOS/VPN)
      this._isOffline = false;
      this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
    } else if (this._isOffline) {
      return;
    }
    this._roomId = rid;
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

  _startHealthWatchdog() {
    if (this._healthTimer) return;
    this._healthTimer = setInterval(() => {
      const rid = this._roomId || (this._store && this._store.state && this._store.state.roomId);
      if (!rid) {
        this._stopHealthWatchdog();
        return;
      }
      if (this._socket && this._socket.readyState === WebSocket.OPEN) {
        if (!this._store.state.connected || this._store.state.reconnecting) {
          this._isOffline = false;
          this._store.commit('setConnected', true);
          this._store.commit('setReconnecting', false);
        }
        return;
      }
      // Keep UI live via REST while WS is reconnecting or blocked by proxy
      this._fetchRoomState();
      // Guarantee reconnect never stalls silently after a container redeploy or transient offline event
      if ((!this._socket || this._socket.readyState === WebSocket.CLOSED || this._socket.readyState === WebSocket.CLOSING) && !this._reconnectTimer) {
        if (typeof navigator === 'undefined' || navigator.onLine !== false) {
          this._isOffline = false;
          this._reconnectDelay = INITIAL_RECONNECT_DELAY_MS;
          this.connect(rid, { preserveSeq: true });
        }
      }
    }, 5000);
  }

  _stopHealthWatchdog() {
    if (this._healthTimer) {
      clearInterval(this._healthTimer);
      this._healthTimer = null;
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
