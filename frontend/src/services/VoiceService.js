// VoiceService — 基于 WebRTC Mesh + 现有 WebSocket 信令的实时多人语音房与小黑屋私聊引擎
//
// 特性：
//   - 复用 /ws 转发 SDP Offer / Answer / ICE Candidate（零外部媒体服务器依赖）
//   - 支持大广场 (square) + 4 个私聊小黑屋 (cabin-1..4) 无缝切换
//   - 确定性 offerer 规则 (userId 字典序较小一方发起 offer) 彻底消除 glare 冲突
//   - 内置 AudioContext 音量检测驱动实时发言光环，支持天黑自动闭麦与按住说话 (PTT)

import apiService from "./ApiService";

const DEFAULT_ICE_SERVERS = [
  { urls: ["stun:stun.l.google.com:19302", "stun:stun.cloudflare.com:3478"] }
];

class VoiceService {
  constructor() {
    this._store = null;
    this._sendRaw = null;
    this._localStream = null;
    this._peers = new Map(); // remoteUserId -> { pc, audioEl, pendingIce: [] }
    this._iceServers = DEFAULT_ICE_SERVERS;
    this._iceLoaded = false;

    this._roomId = "";
    this._channel = "";
    this._userMuted = false;
    this._autoNightMuted = false;
    this._forceMuted = false;
    this._pttMode = false;
    this._pttHolding = false;

    // Speaking detector
    this._audioCtx = null;
    this._analyser = null;
    this._speakTimer = null;
    this._isSpeaking = false;
  }

  init(store) {
    this._store = store;
  }

  setTransport(sendRawFn) {
    this._sendRaw = sendRawFn;
  }

  get inVoice() {
    return !!this._localStream && !!this._channel;
  }

  get effectiveMuted() {
    if (this._forceMuted) return true;
    if (this._autoNightMuted) return true;
    if (this._pttMode) return !this._pttHolding;
    return this._userMuted;
  }

  async _ensureIceServers() {
    if (this._iceLoaded) return this._iceServers;
    try {
      const cfg = await apiService.getVoiceIceConfig();
      if (cfg && Array.isArray(cfg.ice_servers) && cfg.ice_servers.length > 0) {
        this._iceServers = cfg.ice_servers;
      }
      this._iceLoaded = true;
    } catch (_e) {
      this._iceServers = DEFAULT_ICE_SERVERS;
    }
    return this._iceServers;
  }

  async _ensureMic() {
    if (this._localStream) return this._localStream;
    if (typeof navigator === "undefined" || !navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
      throw new Error("当前浏览器不支持麦克风采集（公网访问需使用 HTTPS 域名）");
    }
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: {
          echoCancellation: true,
          noiseSuppression: true,
          autoGainControl: true
        },
        video: false
      });
      this._localStream = stream;
      this._startSpeakingDetector(stream);
      return stream;
    } catch (e) {
      const msg = e && e.name === "NotAllowedError"
        ? "麦克风权限被拒绝，请在浏览器地址栏允许麦克风权限"
        : (e && e.message) || "无法打开麦克风";
      throw new Error(msg);
    }
  }

  _startSpeakingDetector(stream) {
    this._stopSpeakingDetector();
    try {
      const AudioCtx = window.AudioContext || window.webkitAudioContext;
      if (!AudioCtx) return;
      this._audioCtx = new AudioCtx();
      const src = this._audioCtx.createMediaStreamSource(stream);
      this._analyser = this._audioCtx.createAnalyser();
      this._analyser.fftSize = 256;
      src.connect(this._analyser);
      const buf = new Uint8Array(this._analyser.frequencyBinCount);

      this._speakTimer = setInterval(() => {
        if (!this._analyser || !this.inVoice) return;
        if (this.effectiveMuted) {
          if (this._isSpeaking) {
            this._isSpeaking = false;
            this._emitVoiceUpdate();
          }
          return;
        }
        this._analyser.getByteTimeDomainData(buf);
        let sumSq = 0;
        for (let i = 0; i < buf.length; i++) {
          const v = (buf[i] - 128) / 128;
          sumSq += v * v;
        }
        const rms = Math.sqrt(sumSq / buf.length);
        const nowSpeaking = rms > 0.035;
        if (nowSpeaking !== this._isSpeaking) {
          this._isSpeaking = nowSpeaking;
          this._emitVoiceUpdate();
        }
      }, 220);
    } catch (_e) { /* speaking indicator is best-effort */ }
  }

  _stopSpeakingDetector() {
    clearInterval(this._speakTimer);
    this._speakTimer = null;
    this._isSpeaking = false;
    if (this._audioCtx) {
      try { this._audioCtx.close(); } catch (_e) { /* ignore */ }
      this._audioCtx = null;
      this._analyser = null;
    }
  }

  _applyTrackMute() {
    const muted = this.effectiveMuted;
    if (this._localStream) {
      this._localStream.getAudioTracks().forEach(t => {
        t.enabled = !muted;
      });
    }
    if (muted && this._isSpeaking) {
      this._isSpeaking = false;
    }
    if (this._store) {
      this._store.commit("voice/setLocalStatus", {
        muted,
        userMuted: this._userMuted,
        autoNightMuted: this._autoNightMuted,
        pttMode: this._pttMode,
        pttHolding: this._pttHolding
      });
    }
    this._emitVoiceUpdate();
  }

  _emitVoiceUpdate() {
    if (!this._sendRaw || !this._roomId || !this.inVoice) return;
    this._sendRaw("voice_update", {
      room_id: this._roomId,
      muted: this.effectiveMuted,
      speaking: this._isSpeaking && !this.effectiveMuted
    });
  }

  async joinChannel({ roomId, channel = "square", name = "", seatNumber = 0, isDM = false }) {
    if (!roomId || !this._sendRaw) return;
    if (this._store) this._store.commit("voice/setError", "");
    try {
      await this._ensureIceServers();
      await this._ensureMic();
    } catch (e) {
      if (this._store) this._store.commit("voice/setError", e.message || "麦克风初始化失败");
      throw e;
    }

    const switching = this._channel && this._channel !== channel;
    if (switching) {
      this._closeAllPeers();
    }
    this._roomId = roomId;
    this._channel = channel;
    this._lastJoinMeta = {
      name: name || apiService.displayName || "",
      seatNumber: seatNumber || 0,
      isDM: !!isDM
    };
    this._applyTrackMute();

    if (this._store) {
      this._store.commit("voice/setJoined", { inVoice: true, channel });
    }

    this._sendRaw("voice_join", {
      room_id: roomId,
      channel,
      name: this._lastJoinMeta.name,
      seat_number: this._lastJoinMeta.seatNumber,
      muted: this.effectiveMuted,
      is_dm: this._lastJoinMeta.isDM
    });
  }

  // Re-register in server VoiceHub seamlessly after a WebSocket reconnect without dropping local mic/audio
  rejoinIfActive(roomId) {
    if (!this._roomId || !this._channel || !this._sendRaw) return;
    if (roomId && this._roomId !== roomId) return;
    const meta = this._lastJoinMeta || {};
    const seatNumber = (this._store && this._store.state.seatIndex > 0)
      ? this._store.state.seatIndex
      : (meta.seatNumber || 0);
    const isDM = this._store ? !!this._store.state.isDM : !!meta.isDM;
    this._sendRaw("voice_join", {
      room_id: this._roomId,
      channel: this._channel,
      name: apiService.displayName || meta.name || "",
      seat_number: seatNumber,
      muted: this.effectiveMuted,
      is_dm: isDM
    });
  }

  async switchChannel(channel, meta = {}) {
    if (!this._roomId && !meta.roomId) return;
    return this.joinChannel({
      roomId: meta.roomId || this._roomId,
      channel,
      name: meta.name || "",
      seatNumber: meta.seatNumber || 0,
      isDM: !!meta.isDM
    });
  }

  leave({ notifyServer = true } = {}) {
    const rid = this._roomId;
    this._closeAllPeers();
    this._stopSpeakingDetector();
    if (this._localStream) {
      this._localStream.getTracks().forEach(t => {
        try { t.stop(); } catch (_e) { /* ignore */ }
      });
      this._localStream = null;
    }
    this._channel = "";
    this._pttHolding = false;

    if (notifyServer && rid && this._sendRaw) {
      this._sendRaw("voice_leave", { room_id: rid });
    }
    if (this._store) {
      this._store.commit("voice/setJoined", { inVoice: false, channel: "" });
    }
  }

  toggleMute() {
    this._userMuted = !this._userMuted;
    this._applyTrackMute();
  }

  setPttMode(enabled) {
    this._pttMode = !!enabled;
    this._pttHolding = false;
    this._applyTrackMute();
  }

  setPttHolding(holding) {
    if (!this._pttMode) return;
    this._pttHolding = !!holding;
    this._applyTrackMute();
  }

  setAutoNightMuted(muted) {
    if (this._autoNightMuted === !!muted) return;
    this._autoNightMuted = !!muted;
    this._applyTrackMute();
  }

  sendForceMuteAll(roomId, muted) {
    if (!this._sendRaw || !roomId) return;
    this._sendRaw("voice_mute_all", { room_id: roomId, muted: !!muted });
  }

  sendCabinInvite(roomId, toUserId, channel) {
    if (!this._sendRaw || !roomId || !toUserId || !channel) return;
    this._sendRaw("voice_invite", {
      room_id: roomId,
      to_user_id: toUserId,
      channel
    });
  }

  handleVoiceInvite(payload) {
    if (!payload || !payload.from_user_id || !payload.channel || !this._store) return;
    this._store.commit("voice/setIncomingInvite", {
      fromUserId: payload.from_user_id,
      fromName: payload.from_name || "",
      fromSeat: payload.from_seat || 0,
      channel: payload.channel,
      receivedAt: Date.now()
    });
  }

  handleForceMuteAll(payload) {
    const isDM = !!(this._store && this._store.state.isDM);
    this._forceMuted = !!(payload && payload.muted) && !isDM;
    this._applyTrackMute();
  }

  handleVoiceState(state) {
    if (!state) return;
    const isDM = !!(this._store && this._store.state.isDM);
    this._forceMuted = !!state.force_muted && !isDM;
    if (this._store) {
      this._store.commit("voice/setRoomVoiceState", {
        forceMuted: !!state.force_muted,
        peers: Array.isArray(state.peers) ? state.peers : []
      });
    }
    if (!this.inVoice) return;

    const myId = apiService.userId;
    const sameChannelPeers = (state.peers || []).filter(
      p => p && p.user_id && p.user_id !== myId && p.channel === this._channel
    );
    const activeIds = new Set(sameChannelPeers.map(p => p.user_id));

    // Close connections for peers who left our channel
    for (const remoteId of Array.from(this._peers.keys())) {
      if (!activeIds.has(remoteId)) {
        this._closePeer(remoteId);
      }
    }

    // Open connections to newly arrived peers in the same channel
    // Deterministic offerer: lexicographically smaller userId initiates the WebRTC offer
    sameChannelPeers.forEach(p => {
      if (!this._peers.has(p.user_id)) {
        const shouldOffer = myId < p.user_id;
        this._createPeer(p.user_id, shouldOffer);
      }
    });

    if (this._forceMuted) {
      this._applyTrackMute();
    }
  }

  async handleSignal(sig) {
    if (!sig || !sig.from_user_id || !this.inVoice) return;
    if (sig.channel && sig.channel !== this._channel) return;

    const remoteId = sig.from_user_id;
    let entry = this._peers.get(remoteId);
    if (!entry) {
      entry = this._createPeer(remoteId, false);
    }
    if (!entry || !entry.pc) return;
    const pc = entry.pc;

    try {
      if (sig.signal_type === "offer" && sig.sdp) {
        await pc.setRemoteDescription(new RTCSessionDescription(sig.sdp));
        await this._flushPendingIce(entry);
        const answer = await pc.createAnswer();
        await pc.setLocalDescription(answer);
        this._sendSignal(remoteId, "answer", { sdp: pc.localDescription });
      } else if (sig.signal_type === "answer" && sig.sdp) {
        if (pc.signalingState === "have-local-offer") {
          await pc.setRemoteDescription(new RTCSessionDescription(sig.sdp));
          await this._flushPendingIce(entry);
        }
      } else if (sig.signal_type === "ice" && sig.candidate) {
        if (pc.remoteDescription && pc.remoteDescription.type) {
          await pc.addIceCandidate(new RTCIceCandidate(sig.candidate));
        } else {
          entry.pendingIce.push(sig.candidate);
        }
      }
    } catch (_e) { /* ignore transient WebRTC negotiation races */ }
  }

  async _flushPendingIce(entry) {
    while (entry.pendingIce.length > 0) {
      const cand = entry.pendingIce.shift();
      try {
        await entry.pc.addIceCandidate(new RTCIceCandidate(cand));
      } catch (_e) { /* ignore stale ICE */ }
    }
  }

  _sendSignal(toUserId, signalType, extra) {
    if (!this._sendRaw || !this._roomId) return;
    this._sendRaw("voice_signal", {
      room_id: this._roomId,
      to_user_id: toUserId,
      signal_type: signalType,
      ...extra
    });
  }

  _createPeer(remoteId, shouldOffer) {
    if (typeof RTCPeerConnection === "undefined") return null;
    this._closePeer(remoteId);

    const pc = new RTCPeerConnection({ iceServers: this._iceServers });
    const audioEl = document.createElement("audio");
    audioEl.autoplay = true;
    audioEl.playsInline = true;
    audioEl.style.display = "none";
    document.body.appendChild(audioEl);

    const entry = { pc, audioEl, pendingIce: [] };
    this._peers.set(remoteId, entry);

    if (this._localStream) {
      this._localStream.getTracks().forEach(track => {
        pc.addTrack(track, this._localStream);
      });
    }

    pc.onicecandidate = (ev) => {
      if (ev.candidate) {
        this._sendSignal(remoteId, "ice", { candidate: ev.candidate });
      }
    };

    pc.ontrack = (ev) => {
      if (ev.streams && ev.streams[0]) {
        audioEl.srcObject = ev.streams[0];
        audioEl.play().catch(() => {});
      }
    };

    pc.onconnectionstatechange = () => {
      if (pc.connectionState === "failed" || pc.connectionState === "closed") {
        this._closePeer(remoteId);
      }
    };

    if (shouldOffer) {
      pc.createOffer()
        .then(offer => pc.setLocalDescription(offer))
        .then(() => {
          this._sendSignal(remoteId, "offer", { sdp: pc.localDescription });
        })
        .catch(() => {});
    }

    return entry;
  }

  _closePeer(remoteId) {
    const entry = this._peers.get(remoteId);
    if (!entry) return;
    this._peers.delete(remoteId);
    try { entry.pc.close(); } catch (_e) { /* ignore */ }
    if (entry.audioEl) {
      try {
        entry.audioEl.srcObject = null;
        if (entry.audioEl.parentNode) entry.audioEl.parentNode.removeChild(entry.audioEl);
      } catch (_e) { /* ignore */ }
    }
  }

  _closeAllPeers() {
    for (const remoteId of Array.from(this._peers.keys())) {
      this._closePeer(remoteId);
    }
  }
}

export const voiceService = new VoiceService();
export default voiceService;
