// REST API 客户端：JWT 认证、房间管理、事件查询、AI 助手
//
// [OUT] store/index.js（根级 actions 调用）
// [OUT] store/plugins/websocket.js（状态同步）
// [POS] 前端与后端 REST API 的唯一通信通道

/**
 * ApiService - REST API client for the BOTC backend
 * Handles JWT authentication, room management, and game commands.
 *
 * Uses sessionStorage so each browser tab gets its own player identity.
 * This enables multi-player testing with multiple tabs.
 */

const USE_SAME_ORIGIN =
  process.env.VUE_APP_SAME_ORIGIN === 'true' || process.env.NODE_ENV === 'production';
const API_PORT = process.env.VUE_APP_API_PORT || '18080';
const DEFAULT_API_BASE = USE_SAME_ORIGIN
  ? ''
  : (typeof window !== 'undefined' && window.location && window.location.hostname
      ? `${window.location.protocol}//${window.location.hostname}:${API_PORT}`
      : `http://localhost:${API_PORT}`);
const API_BASE = process.env.VUE_APP_API_URL || DEFAULT_API_BASE;
const TOKEN_KEY = 'botc_token';
const USER_ID_KEY = 'botc_user_id';
const NICKNAME_KEY = 'botc_nickname';
const PASSCODE_KEY = 'botc_passcode';
const ROOM_SESSIONS_KEY = 'botc_room_sessions_v1';
const SESSION_MAX_AGE_MS = 3 * 60 * 60 * 1000; // 3 hours (prevents stale rooms from earlier sessions resurfacing)

/**
 * Parse a room hash, invite URL, or plain room code into { roomId, inviteToken }.
 * Examples:
 *   "#482910?inv=a1b2c3d4e5f60718" -> { roomId: "482910", inviteToken: "a1b2c3d4e5f60718" }
 *   "https://host/#482910?inv=..." -> { roomId: "482910", inviteToken: "..." }
 *   "482910"                       -> { roomId: "482910", inviteToken: "" }
 */
export function parseRoomHash(input) {
  let raw = String(input || '').trim();
  if (!raw) return { roomId: '', inviteToken: '' };
  const hashIdx = raw.indexOf('#');
  if (hashIdx >= 0) {
    raw = raw.slice(hashIdx + 1).trim();
  }
  let roomId = raw;
  let inviteToken = '';
  const qIdx = raw.indexOf('?');
  if (qIdx >= 0) {
    roomId = raw.slice(0, qIdx).trim();
    try {
      const params = new URLSearchParams(raw.slice(qIdx + 1));
      inviteToken = String(params.get('inv') || '').trim();
    } catch (_e) { /* ignore malformed query */ }
  }
  return { roomId, inviteToken };
}

/**
 * Decode JWT payload claims client-side (unverified) to inspect scope, room_id, and exp.
 */
export function parseJwtClaims(token) {
  if (!token || typeof token !== 'string') return null;
  const parts = token.split('.');
  if (parts.length < 2) return null;
  try {
    let b64 = parts[1].replace(/-/g, '+').replace(/_/g, '/');
    while (b64.length % 4) b64 += '=';
    let jsonStr = '';
    if (typeof window !== 'undefined' && typeof window.atob === 'function') {
      jsonStr = window.atob(b64);
    } else if (typeof Buffer !== 'undefined') {
      jsonStr = Buffer.from(b64, 'base64').toString('utf8');
    } else {
      return null;
    }
    const parsed = JSON.parse(jsonStr);
    return parsed && typeof parsed === 'object' ? parsed : null;
  } catch (_e) {
    return null;
  }
}

class ApiService {
  constructor() {
    const forceNewSession = typeof window !== 'undefined' &&
      /[?&]new_session=1\b/.test(window.location.search || '');
    this._isolatedTab = !!forceNewSession;
    this._token = sessionStorage.getItem(TOKEN_KEY) || '';
    this._userId = sessionStorage.getItem(USER_ID_KEY) || '';
    try {
      // Persist device identity across iOS PWA / Safari / WeChat closes (where sessionStorage is wiped)
      if (!this._isolatedTab && (!this._token || !this._userId)) {
        const persistedToken = localStorage.getItem(TOKEN_KEY) || '';
        const persistedUid = localStorage.getItem(USER_ID_KEY) || '';
        if (persistedToken && persistedUid) {
          this._token = persistedToken;
          this._userId = persistedUid;
          sessionStorage.setItem(TOKEN_KEY, this._token);
          sessionStorage.setItem(USER_ID_KEY, this._userId);
        }
      }
      this._displayName = localStorage.getItem(NICKNAME_KEY) || '';
      this._passcode = localStorage.getItem(PASSCODE_KEY) || '';
    } catch (_e) {
      this._displayName = '';
      this._passcode = '';
    }
  }

  _persistIdentity(token, userId) {
    this._token = token || '';
    this._userId = userId || '';
    try {
      if (this._token) {
        sessionStorage.setItem(TOKEN_KEY, this._token);
      } else {
        sessionStorage.removeItem(TOKEN_KEY);
      }
      if (this._userId) {
        sessionStorage.setItem(USER_ID_KEY, this._userId);
      } else {
        sessionStorage.removeItem(USER_ID_KEY);
      }
      if (!this._isolatedTab) {
        if (this._token) {
          localStorage.setItem(TOKEN_KEY, this._token);
        } else {
          localStorage.removeItem(TOKEN_KEY);
        }
        if (this._userId) {
          localStorage.setItem(USER_ID_KEY, this._userId);
        } else {
          localStorage.removeItem(USER_ID_KEY);
        }
      }
    } catch (_e) { /* ignore storage errors */ }
  }

  /** Returns true if we have a stored JWT token */
  get isAuthenticated() {
    return !!this._token;
  }

  /** Returns the current JWT token */
  get token() {
    return this._token;
  }

  /** Returns the current user ID */
  get userId() {
    return this._userId;
  }

  /** Returns saved player display name */
  get displayName() {
    return this._displayName;
  }

  setDisplayName(name) {
    this._displayName = String(name || '').trim().slice(0, 20);
    try {
      localStorage.setItem(NICKNAME_KEY, this._displayName);
    } catch (_e) { /* ignore storage errors */ }
  }

  get passcode() {
    return this._passcode;
  }

  setPasscode(code) {
    this._passcode = String(code || '').trim();
    try {
      localStorage.setItem(PASSCODE_KEY, this._passcode);
    } catch (_e) { /* ignore storage errors */ }
  }

  _readRoomSessions() {
    try {
      const raw = localStorage.getItem(ROOM_SESSIONS_KEY);
      if (!raw) return {};
      const parsed = JSON.parse(raw);
      return parsed && typeof parsed === 'object' ? parsed : {};
    } catch (_e) {
      return {};
    }
  }

  _writeRoomSessions(map) {
    try {
      localStorage.setItem(ROOM_SESSIONS_KEY, JSON.stringify(map));
    } catch (_e) { /* ignore storage errors */ }
  }

  saveRoomSession(roomId, seatRecoveryToken = '') {
    const rid = String(roomId || '').trim();
    if (!rid || !this._token || !this._userId) return;
    const map = this._readRoomSessions();
    const now = Date.now();
    // Prune expired sessions
    Object.keys(map).forEach(k => {
      if (!map[k] || now - (map[k].savedAt || 0) > SESSION_MAX_AGE_MS) {
        delete map[k];
      }
    });
    const prev = map[rid] || {};
    map[rid] = {
      roomId: rid,
      token: this._token,
      userId: this._userId,
      seatRecoveryToken: seatRecoveryToken || prev.seatRecoveryToken || '',
      savedAt: now
    };
    this._writeRoomSessions(map);
  }

  getSavedRoomSession(roomId) {
    const rid = String(roomId || '').trim();
    if (!rid) return null;
    const map = this._readRoomSessions();
    const rec = map[rid];
    if (!rec || !rec.token || !rec.userId) return null;
    if (Date.now() - (rec.savedAt || 0) > SESSION_MAX_AGE_MS) {
      delete map[rid];
      this._writeRoomSessions(map);
      return null;
    }
    return rec;
  }

  getLatestSavedRoomSession() {
    const map = this._readRoomSessions();
    const now = Date.now();
    let best = null;
    Object.values(map).forEach(rec => {
      if (!rec || !rec.roomId || !rec.token || !rec.userId) return;
      if (now - (rec.savedAt || 0) > SESSION_MAX_AGE_MS) return;
      if (!best || rec.savedAt > best.savedAt) {
        best = rec;
      }
    });
    return best;
  }

  clearRoomSession(roomId) {
    const rid = String(roomId || '').trim();
    if (!rid) return;
    const map = this._readRoomSessions();
    if (map[rid]) {
      delete map[rid];
      this._writeRoomSessions(map);
    }
  }

  adoptSession({ token, userId }) {
    if (!token || !userId) return;
    this._persistIdentity(token, userId);
  }

  /**
   * When a freshly opened tab (e.g. mobile Safari/PWA killed background tab) opens an active
   * room link OR taps an active room on HomeScreen, check if this device already holds a seat
   * in that in-progress game and automatically restore the original token/userId (even if
   * App.vue already created a fresh anonymous session on startup).
   * Leaves lobby multi-tab testing unaffected (in lobby, a fresh tab keeps its new identity).
   */
  async tryRestoreInGameSession(roomId) {
    const saved = this.getSavedRoomSession(roomId);
    if (!saved) return false;
    if (this._token && this._userId === saved.userId) return true;
    try {
      const resp = await fetch(`${API_BASE}/v1/rooms/${encodeURIComponent(saved.roomId)}/state`, {
        headers: {
          'Content-Type': 'application/json',
          'Authorization': `Bearer ${saved.token}`
        }
      });
      if (!resp.ok) {
        if (resp.status === 404 || resp.status === 401) {
          this.clearRoomSession(saved.roomId);
        }
        return false;
      }
      const st = await resp.json();
      const isMobileDevice = typeof window !== 'undefined' &&
        ((window.matchMedia && window.matchMedia('(pointer: coarse)').matches) || /Mobi|Android|iPhone|iPad|MicroMessenger/i.test(navigator.userAgent || ''));
      const seatedCount = st && st.players
        ? Object.values(st.players).filter(p => p && !p.is_dm).length
        : 0;
      const lobbyFull = st && st.max_players > 0 && seatedCount >= st.max_players;
      const canRestore = st && st.players && st.players[saved.userId] &&
        ((st.phase && st.phase !== 'lobby') || isMobileDevice || lobbyFull);
      if (canRestore) {
        this.adoptSession(saved);
        return true;
      }
    } catch (_e) { /* ignore network errors */ }
    return false;
  }

  /**
   * Check whether this device has a live, recoverable room session for the HomeScreen quick-rejoin button.
   */
  async checkSavedRoomRecoverable() {
    const saved = this.getLatestSavedRoomSession();
    if (!saved) return null;
    try {
      const resp = await fetch(`${API_BASE}/v1/rooms/${encodeURIComponent(saved.roomId)}/state`, {
        headers: {
          'Content-Type': 'application/json',
          'Authorization': `Bearer ${saved.token}`
        }
      });
      if (!resp.ok) {
        if (resp.status === 404 || resp.status === 401) {
          this.clearRoomSession(saved.roomId);
        }
        return null;
      }
      const st = await resp.json();
      const me = st && st.players && st.players[saved.userId];
      if (!me || st.phase === 'ended') {
        this.clearRoomSession(saved.roomId);
        return null;
      }
      return {
        ...saved,
        phase: st.phase || 'lobby',
        edition: st.edition || 'tb',
        seatNumber: me.seat_number || 0,
        isDM: !!me.is_dm
      };
    } catch (_e) {
      return null;
    }
  }

  async getAccessStatus() {
    try {
      const response = await fetch(`${API_BASE}/v1/access/status`);
      if (!response.ok) return { passcode_required: false };
      return response.json();
    } catch (_e) {
      return { passcode_required: false };
    }
  }

  /**
   * Quick login — creates a temporary account with just a display name.
   * Accepts either ACCESS_PASSCODE or a room-scoped QR invite token.
   * Backend: POST /v1/auth/quick { name, passcode, invite_room, invite_token }
   * Returns: { token, user_id, name }
   */
  async quickLogin(name, invite = null) {
    const headers = { 'Content-Type': 'application/json' };
    if (this._passcode) {
      headers['X-Access-Passcode'] = this._passcode;
    }
    const body = { name: name || 'Player', passcode: this._passcode || '' };
    if (invite && invite.roomId && invite.inviteToken) {
      body.invite_room = invite.roomId;
      body.invite_token = invite.inviteToken;
      headers['X-Invite-Room'] = invite.roomId;
      headers['X-Invite-Token'] = invite.inviteToken;
    }
    const response = await this._fetchWithTimeout(`${API_BASE}/v1/auth/quick`, {
      method: 'POST',
      headers,
      body: JSON.stringify(body)
    }, 15000);
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `Login failed (${response.status})`);
    }
    const data = await response.json();
    this._persistIdentity(data.token, data.user_id);
    return data;
  }

  /**
   * Ensure we have a valid auth token for the intended room or action.
   * Re-authenticates if there is no token, if the token is expired, or if the
   * stored token is a room-scoped invite JWT (`scope === "invite"`) that does
   * not match the target room or cannot satisfy a full-access action (e.g. createRoom).
   */
  async ensureAuth(invite = null) {
    if (this._token) {
      const claims = parseJwtClaims(this._token);
      const expired = !!(claims && typeof claims.exp === 'number' && claims.exp * 1000 <= Date.now() + 60000);
      const isInviteScoped = !!(claims && claims.scope === 'invite');
      const targetRoomId = invite && invite.roomId ? String(invite.roomId).trim() : '';
      const requireFull = !!(invite && invite.requireFull);
      const roomMismatch = isInviteScoped && !!targetRoomId && String(claims.room_id || '').trim() !== targetRoomId;
      const scopeInsufficient = isInviteScoped && requireFull;
      if (!expired && !roomMismatch && !scopeInsufficient) {
        return;
      }
    }
    const name = this._displayName || ('Player_' + Math.random().toString(36).substr(2, 4));
    await this.quickLogin(name, invite);
  }

  /**
   * Fetch wrapper with AbortController timeout so mobile backgrounding / proxy stalls never hang forever.
   */
  async _fetchWithTimeout(url, options = {}, timeoutMs = 15000) {
    if (timeoutMs > 0 && typeof AbortController !== 'undefined' && !options.signal) {
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), timeoutMs);
      try {
        return await fetch(url, { ...options, signal: controller.signal });
      } catch (err) {
        if (err && err.name === 'AbortError') {
          throw new Error('请求超时，请检查网络连接或稍后重试');
        }
        throw err;
      } finally {
        clearTimeout(timer);
      }
    }
    return fetch(url, options);
  }

  /**
   * Internal fetch wrapper — injects Authorization header.
   */
  async _fetch(path, options = {}) {
    const { timeoutMs = 15000, authContext = null, ...fetchOptions } = options || {};
    await this.ensureAuth(authContext);
    const response = await this._fetchWithTimeout(`${API_BASE}${path}`, {
      ...fetchOptions,
      headers: {
        'Content-Type': 'application/json',
        'Authorization': `Bearer ${this._token}`,
        ...fetchOptions.headers
      }
    }, timeoutMs);
    if (response.status === 401) {
      // Token expired — clear and re-auth
      this._persistIdentity('', '');
      await this.ensureAuth(authContext);
      // Retry once
      const retry = await this._fetchWithTimeout(`${API_BASE}${path}`, {
        ...fetchOptions,
        headers: {
          'Content-Type': 'application/json',
          'Authorization': `Bearer ${this._token}`,
          ...fetchOptions.headers
        }
      }, timeoutMs);
      if (!retry.ok) {
        const text = await retry.text().catch(() => '');
        throw new Error(`API error ${retry.status}: ${text}`);
      }
      return retry.json();
    }
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(`API error ${response.status}: ${text}`);
    }
    return response.json();
  }

  /**
   * Create a new game room.
   * Backend: POST /v1/rooms (auth required)
   * Returns: { room_id }
   */
  async createRoom() {
    const res = await this._fetch('/v1/rooms', {
      method: 'POST',
      authContext: { requireFull: true },
      body: JSON.stringify({ name: this._displayName || 'Player' })
    });
    if (res && res.room_id && res.seat_recovery_token) {
      this.saveRoomSession(res.room_id, res.seat_recovery_token);
    }
    return res;
  }

  /**
   * Join an existing game room.
   * Backend: POST /v1/rooms/{room_id}/join (auth required)
   * Returns: { status: "joined", room_id, invite_token, seat_number, seat_recovery_token, seat_error }
   */
  async joinRoom(roomId, inviteToken = '') {
    const rid = String(roomId || '').trim();
    const saved = this.getSavedRoomSession(roomId);
    const body = { name: this._displayName || 'Player' };
    if (saved && saved.seatRecoveryToken) {
      body.seat_recovery_token = saved.seatRecoveryToken;
    }
    const res = await this._fetch(`/v1/rooms/${roomId}/join`, {
      method: 'POST',
      authContext: rid ? { roomId: rid, inviteToken: String(inviteToken || '').trim() } : null,
      body: JSON.stringify(body)
    });
    if (res && res.room_id && res.seat_recovery_token) {
      this.saveRoomSession(res.room_id, res.seat_recovery_token);
    }
    return res;
  }

  /**
   * Synchronously update lobby settings (max_players, edition, discussion_duration_sec) via REST.
   * Backend: POST /v1/rooms/{room_id}/settings (auth required)
   */
  async updateRoomSettings(roomId, settings) {
    return this._fetch(`/v1/rooms/${roomId}/settings`, {
      method: 'POST',
      body: JSON.stringify(settings || {})
    });
  }

  /**
   * Permanently destroy a room (room owner or DM only).
   * Backend: DELETE /v1/rooms/{room_id} (auth required)
   */
  async destroyRoom(roomId) {
    return this._fetch(`/v1/rooms/${roomId}`, {
      method: 'DELETE'
    });
  }

  /**
   * Add bot players to a room (for solo / quick testing).
   * Backend: POST /v1/rooms/{room_id}/bots (auth required)
   */
  async addBots(roomId, count = 6, personality = 'random') {
    return this._fetch(`/v1/rooms/${roomId}/bots`, {
      method: 'POST',
      body: JSON.stringify({ count, personality })
    });
  }

  /**
   * Force-skip the currently blocking night action via HTTP REST (owner or human DM).
   * Works reliably even if WebSocket is reconnecting, and returns authoritative updated room state.
   * Backend: POST /v1/rooms/{room_id}/force-skip-night
   */
  async forceSkipNight(roomId) {
    return this._fetch(`/v1/rooms/${roomId}/force-skip-night`, {
      method: 'POST',
      body: JSON.stringify({})
    });
  }

  /**
   * HTTP REST fallback for dispatching any room command when WebSocket is reconnecting or blocked by proxy.
   * Backend: POST /v1/rooms/{room_id}/command
   */
  async sendRoomCommand(roomId, type, data = {}) {
    const cmdId = Math.random().toString(36).substr(2) + Date.now().toString(36);
    return this._fetch(`/v1/rooms/${roomId}/command`, {
      method: 'POST',
      timeoutMs: 45000,
      body: JSON.stringify({
        command_id: cmdId,
        idempotency_key: cmdId,
        type,
        data: data || {}
      })
    });
  }

  /**
   * Fetch online spectators & currently AI-proxied human users in a room.
   * Backend: GET /v1/rooms/{room_id}/manage-info
   */
  async getRoomManageInfo(roomId) {
    return this._fetch(`/v1/rooms/${roomId}/manage-info`, { timeoutMs: 10000 });
  }

  /**
   * Replace an in-seat bot with a late-arriving human spectator (owner or DM).
   * Backend: POST /v1/rooms/{room_id}/takeover-bot
   */
  async takeoverBot(roomId, botUserId, targetUserId, targetName = '') {
    return this._fetch(`/v1/rooms/${roomId}/takeover-bot`, {
      method: 'POST',
      body: JSON.stringify({
        bot_user_id: botUserId,
        target_user_id: targetUserId,
        target_name: targetName
      })
    });
  }

  /**
   * Enable or disable temporary AI proxy for a seated human player.
   * Backend: POST /v1/rooms/{room_id}/proxy
   */
  async togglePlayerProxy(roomId, userId, enabled) {
    return this._fetch(`/v1/rooms/${roomId}/proxy`, {
      method: 'POST',
      body: JSON.stringify({ user_id: userId, enabled: !!enabled })
    });
  }

  /**
   * Get current room state.
   * Backend: GET /v1/rooms/{room_id}/state (auth required)
   */
  async getRoomState(roomId) {
    return this._fetch(`/v1/rooms/${roomId}/state`);
  }

  /**
   * Fetch post-game God-view review report (only unlocked after game ends).
   * Backend: GET /v1/rooms/{room_id}/review (auth required)
   */
  async getRoomReview(roomId) {
    return this._fetch(`/v1/rooms/${roomId}/review`);
  }

  /**
   * Fetch events after a given sequence number.
   * Backend: GET /v1/rooms/{room_id}/events?after_seq=N (auth required)
   */
  async getEvents(roomId, afterSeq = 0) {
    return this._fetch(`/v1/rooms/${roomId}/events?after_seq=${afterSeq}`);
  }

  /**
   * Fetch host LAN IPv4 addresses for generating phone-scannable QR codes.
   * Backend: GET /v1/lan-info
   */
  async getLanInfo() {
    const headers = this._token ? { 'Authorization': `Bearer ${this._token}` } : {};
    const response = await fetch(`${API_BASE}/v1/lan-info`, { headers });
    if (!response.ok) return { primary_ip: '', lan_ips: [] };
    return response.json();
  }

  /**
   * Fetch server-side persistent match history & player win-rate leaderboard.
   * Backend: GET /v1/stats/history?nickname=...&edition=...&limit=...
   */
  async getStatsHistory({ nickname = '', edition = '', limit = 100 } = {}) {
    const params = new URLSearchParams();
    if (nickname) params.set('nickname', nickname);
    if (edition) params.set('edition', edition);
    if (limit) params.set('limit', String(limit));
    const qs = params.toString() ? `?${params.toString()}` : '';
    const headers = {};
    if (this._passcode) {
      headers['X-Access-Passcode'] = this._passcode;
    }
    if (this._token) {
      headers['Authorization'] = `Bearer ${this._token}`;
    }
    const response = await fetch(`${API_BASE}/v1/stats/history${qs}`, { headers });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      const err = new Error(text.trim() || `获取历史战绩失败 (${response.status})`);
      err.status = response.status;
      throw err;
    }
    return response.json();
  }

  /**
   * Fetch full God-view Grimoire review for any completed match from StatsModal.
   * Backend: GET /v1/stats/review/{room_id}
   */
  async getStatsReview(roomId) {
    const headers = {};
    if (this._passcode) headers['X-Access-Passcode'] = this._passcode;
    if (this._token) headers['Authorization'] = `Bearer ${this._token}`;
    const response = await fetch(`${API_BASE}/v1/stats/review/${encodeURIComponent(roomId)}`, { headers });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `无法加载该局复盘 (${response.status})`);
    }
    return response.json();
  }

  /**
   * List active lobby & in-progress rooms for quick join or mid-game spectating.
   * Backend: GET /v1/rooms/active
   */
  async getActiveRooms() {
    const headers = {};
    if (this._passcode) headers['X-Access-Passcode'] = this._passcode;
    if (this._token) headers['Authorization'] = `Bearer ${this._token}`;
    const nameQs = this._displayName ? `?nickname=${encodeURIComponent(this._displayName)}` : '';
    const response = await fetch(`${API_BASE}/v1/rooms/active${nameQs}`, { headers });
    if (!response.ok) return { rooms: [] };
    return response.json();
  }

  _authOrPasscodeHeaders(extra = {}) {
    const headers = { ...extra };
    if (this._passcode) headers['X-Access-Passcode'] = this._passcode;
    if (this._token) headers['Authorization'] = `Bearer ${this._token}`;
    return headers;
  }

  /**
   * Merge an alias/old nickname into a canonical target nickname for server-side stats.
   * Backend: POST /v1/stats/aliases { alias, target }
   */
  async addStatsAlias(alias, target) {
    const response = await fetch(`${API_BASE}/v1/stats/aliases`, {
      method: 'POST',
      headers: this._authOrPasscodeHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ alias: String(alias || '').trim(), target: String(target || '').trim() })
    });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `合并别名失败 (${response.status})`);
    }
    return response.json();
  }

  /**
   * Remove a player nickname alias merge rule.
   * Backend: DELETE /v1/stats/aliases?alias=...
   */
  async deleteStatsAlias(alias) {
    const response = await fetch(`${API_BASE}/v1/stats/aliases?alias=${encodeURIComponent(String(alias || '').trim())}`, {
      method: 'DELETE',
      headers: this._authOrPasscodeHeaders()
    });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `撤销别名失败 (${response.status})`);
    }
    return response.json();
  }

  /**
   * Submit a user bug report or feature suggestion.
   * Backend: POST /v1/feedback
   */
  async submitFeedback(payload) {
    const response = await fetch(`${API_BASE}/v1/feedback`, {
      method: 'POST',
      headers: this._authOrPasscodeHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify(payload)
    });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `提交反馈失败 (${response.status})`);
    }
    return response.json();
  }

  /**
   * List persisted user feedback entries newest-first.
   * Backend: GET /v1/feedback
   */
  async listFeedback({ status = 'all', category = 'all', limit = 100 } = {}) {
    const params = new URLSearchParams();
    if (status) params.set('status', status);
    if (category) params.set('category', category);
    if (limit) params.set('limit', String(limit));
    const response = await fetch(`${API_BASE}/v1/feedback?${params.toString()}`, {
      headers: this._authOrPasscodeHeaders()
    });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `加载反馈列表失败 (${response.status})`);
    }
    return response.json();
  }

  /**
   * Toggle a feedback entry status between "open" and "resolved".
   * Backend: PATCH /v1/feedback/{id}
   */
  async updateFeedbackStatus(id, status) {
    const response = await fetch(`${API_BASE}/v1/feedback/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      headers: this._authOrPasscodeHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ status })
    });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `更新反馈状态失败 (${response.status})`);
    }
    return response.json();
  }

  /**
   * Delete a feedback entry.
   * Backend: DELETE /v1/feedback/{id}
   */
  async deleteFeedback(id) {
    const response = await fetch(`${API_BASE}/v1/feedback/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      headers: this._authOrPasscodeHeaders()
    });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `删除反馈失败 (${response.status})`);
    }
    return response.json();
  }

  /**
   * Fetch WebRTC STUN / optional TURN server config.
   * Backend: GET /v1/voice/ice
   */
  async getVoiceIceConfig() {
    const headers = this._token ? { 'Authorization': `Bearer ${this._token}` } : {};
    const response = await fetch(`${API_BASE}/v1/voice/ice`, { headers });
    if (!response.ok) return { ice_servers: [] };
    return response.json();
  }

  /**
   * Upload a short recorded voice memo clip for in-room chat channels.
   * Backend: POST /v1/rooms/{room_id}/voice-memo?duration=N
   */
  async uploadVoiceMemo(roomId, blob, durationSec = 1) {
    await this.ensureAuth();
    const ct = (blob && blob.type) || 'audio/webm';
    const response = await fetch(
      `${API_BASE}/v1/rooms/${encodeURIComponent(roomId)}/voice-memo?duration=${encodeURIComponent(String(Math.max(1, Math.round(durationSec))))}`,
      {
        method: 'POST',
        headers: {
          'Authorization': `Bearer ${this._token}`,
          'Content-Type': ct
        },
        body: blob
      }
    );
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(text.trim() || `语音上传失败 (${response.status})`);
    }
    return response.json();
  }

  async fetchVoiceMemoBlobUrl(roomId, memoId) {
    const response = await fetch(
      `${API_BASE}/v1/rooms/${encodeURIComponent(roomId)}/voice-memo/${encodeURIComponent(memoId)}`,
      { headers: this._token ? { 'Authorization': `Bearer ${this._token}` } : {} }
    );
    if (!response.ok) {
      throw new Error(`voice memo fetch failed (${response.status})`);
    }
    const blob = await response.blob();
    return URL.createObjectURL(blob);
  }

  voiceMemoUrl(roomId, memoId) {
    return `${API_BASE}/v1/rooms/${encodeURIComponent(roomId)}/voice-memo/${encodeURIComponent(memoId)}`;
  }

  /**
   * Fetch cached Chinese TTS MP3 audio bytes from the backend proxy.
   * Backend: GET /v1/tts?text=...&spd=5
   */
  async fetchTTSAudio(text, speed = 5) {
    const q = `text=${encodeURIComponent(String(text || ''))}&spd=${encodeURIComponent(String(speed))}`;
    const response = await fetch(`${API_BASE}/v1/tts?${q}`, {
      headers: this._authOrPasscodeHeaders()
    });
    if (!response.ok) {
      throw new Error(`TTS fetch failed (${response.status})`);
    }
    const buf = await response.arrayBuffer();
    if (!buf || buf.byteLength < 64) {
      throw new Error('TTS returned empty audio');
    }
    return buf;
  }

  /**
   * Get current LLM / assistant health and availability.
   * Backend: GET /v1/llm/health
   */
  async getLLMHealth() {
    const response = await fetch(`${API_BASE}/v1/llm/health`, {
      headers: this._authOrPasscodeHeaders()
    });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      throw new Error(`LLM health failed: ${text}`);
    }
    return response.json();
  }

  /**
   * Ask the AI assistant.
   * Backend: POST /v1/rooms/{room_id}/assistant (may or may not exist yet)
   */
  async askAssistant(roomId, question, context = {}) {
    return this._fetch(`/v1/rooms/${roomId}/assistant`, {
      method: 'POST',
      timeoutMs: 45000,
      body: JSON.stringify({
        question,
        context
      })
    });
  }

  /**
   * Clear stored auth data (for logout / leaving).
   */
  clearAuth() {
    this._token = '';
    this._userId = '';
    this._passcode = '';
    try {
      sessionStorage.removeItem(TOKEN_KEY);
      sessionStorage.removeItem(USER_ID_KEY);
      localStorage.removeItem(TOKEN_KEY);
      localStorage.removeItem(USER_ID_KEY);
      localStorage.removeItem(PASSCODE_KEY);
    } catch (_e) { /* ignore storage errors */ }
  }
}

export const apiService = new ApiService();
export default apiService;
