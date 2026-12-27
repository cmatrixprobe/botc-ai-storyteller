// 音频与说书人语音播报服务（Web Audio + HTML5 Audio + 本地 Web Speech 三级播放）
//
// [IN]  services/ApiService（/v1/tts 服务端代理与缓存 MP3）
// [OUT] App.vue / SettingsPanel.vue / VoiceBar.vue / NightOverlay.vue / ws_game_events.js
// [POS] 解决 Mac Chrome 谷歌语音被墙、Mac/iOS Safari 与微信 WebView 异步 speechSynthesis 静音、以及与 WebRTC 语音通话冲突问题

import apiService from "./ApiService";

// 44-byte valid silent WAV used solely to unlock iOS/macOS Safari <audio> on the first user tap.
const SILENT_WAV_DATA_URI =
  "data:audio/wav;base64,UklGRigAAABXQVZFZm10IBIAAAABAAEARKwAAIhYAQACABAAAABkYXRhAgAAAAEA";

const MAX_TTS_CACHE_ITEMS = 40;
const PENDING_SPEECH_MAX_AGE_MS = 15000;

class SoundService {
  constructor() {
    this.sounds = {};
    this.muted = false; // Controls SFX only (countdown, wake chime); TTS has its own ttsEnabled toggle
    this.volume = 0.5;
    this.ttsEnabled = true;
    this.ttsRate = 1.0;
    this._preloaded = false;

    this._audioCtx = null;
    this._audioCtxUnlocked = false;
    this._ttsAudio = null;
    this._htmlAudioUnlocked = false;
    this._playingHtmlAudio = false;
    this._activeBlobUrl = "";
    this._activeSource = null;

    this._ttsBufferCache = new Map();
    this._speakSeq = 0;
    this._pendingSpeech = null;

    this._activeUtterance = null;
    this._speakTimer = null;
  }

  preload() {
    if (this._preloaded) return;

    const soundFiles = {
      countdown: require("../assets/sounds/countdown.mp3")
    };

    for (const [name, src] of Object.entries(soundFiles)) {
      try {
        const audio = new Audio(src);
        audio.preload = "auto";
        audio.volume = this.volume;
        this.sounds[name] = audio;
      } catch (_e) {
        // Sound loading failed
      }
    }

    this._installAudioUnlock();
    this._preloaded = true;
  }

  _isIOS() {
    if (typeof navigator === "undefined") return false;
    const ua = navigator.userAgent || "";
    return /iPhone|iPad|iPod/i.test(ua) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  }

  _ensureAudioContext() {
    if (typeof window === "undefined") return null;
    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    if (!AudioCtx) return null;
    if (!this._audioCtx) {
      try {
        this._audioCtx = new AudioCtx();
      } catch (_e) {
        return null;
      }
    }
    return this._audioCtx;
  }

  _ensureTTSAudioElement() {
    if (typeof Audio === "undefined") return null;
    if (!this._ttsAudio) {
      const el = new Audio();
      el.preload = "auto";
      el.playsInline = true;
      try {
        el.setAttribute("playsinline", "");
        el.setAttribute("webkit-playsinline", "");
      } catch (_e) { /* ignore */ }
      this._ttsAudio = el;
    }
    return this._ttsAudio;
  }

  /**
   * Synchronously unlocks Web Audio API and a persistent <audio> element inside a user gesture
   * so subsequent async WebSocket announcements (dawn, dusk, voting) play reliably on Mac & iOS.
   */
  _unlockAudioSync({ flushPending = true } = {}) {
    try {
      const ctx = this._ensureAudioContext();
      if (ctx) {
        if (ctx.state === "suspended") {
          ctx.resume().catch(() => {});
        }
        if (!this._audioCtxUnlocked) {
          try {
            const buf = ctx.createBuffer(1, 1, 22050);
            const src = ctx.createBufferSource();
            src.buffer = buf;
            src.connect(ctx.destination);
            src.start(0);
            this._audioCtxUnlocked = true;
          } catch (_e) { /* ignore */ }
        }
      }
    } catch (_e) { /* ignore */ }

    try {
      if (!this._htmlAudioUnlocked && !this._playingHtmlAudio) {
        const el = this._ensureTTSAudioElement();
        if (el) {
          el.volume = 0;
          el.src = SILENT_WAV_DATA_URI;
          const p = el.play();
          if (p && typeof p.then === "function") {
            p.then(() => {
              if (!this._playingHtmlAudio) {
                el.pause();
                el.currentTime = 0;
              }
              this._htmlAudioUnlocked = true;
            }).catch(() => {});
          } else {
            this._htmlAudioUnlocked = true;
          }
        }
      }
    } catch (_e) { /* ignore */ }

    // Flush any announcement that arrived before the user's very first tap
    if (flushPending && this._pendingSpeech && this.ttsEnabled) {
      const pending = this._pendingSpeech;
      this._pendingSpeech = null;
      if (Date.now() - pending.at <= PENDING_SPEECH_MAX_AGE_MS) {
        this.speak(pending.text, { fromUserGesture: true });
      }
    }
  }

  _installAudioUnlock() {
    if (typeof window === "undefined" || typeof document === "undefined") return;

    try {
      if (window.speechSynthesis && window.speechSynthesis.getVoices) {
        window.speechSynthesis.getVoices();
        window.speechSynthesis.onvoiceschanged = () => {
          try { window.speechSynthesis.getVoices(); } catch (_e) { /* ignore */ }
        };
      }
    } catch (_e) { /* ignore */ }

    const isIOS = this._isIOS();
    const unlock = () => this._unlockAudioSync();
    ["touchstart", "pointerdown", "click", "keydown"].forEach(evt => {
      window.addEventListener(evt, unlock, { passive: true, capture: true });
    });

    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") {
        if (isIOS) {
          this._htmlAudioUnlocked = false;
          this._audioCtxUnlocked = false;
        }
        try {
          if (this._audioCtx && this._audioCtx.state === "suspended") {
            this._audioCtx.resume().catch(() => {});
          }
          if (window.speechSynthesis && window.speechSynthesis.paused) {
            window.speechSynthesis.resume();
          }
        } catch (_e) { /* ignore */ }
      }
    });
  }

  play(name) {
    if (this.muted) return;
    const audio = this.sounds[name];
    if (!audio) return;
    const clone = audio.cloneNode();
    clone.volume = this.volume;
    clone.play().catch(() => {});
  }

  /**
   * Subtle gothic two-note chime + mobile vibration when woken up at night.
   * Uses Web Audio API so zero extra audio files are required.
   */
  playWakeChime() {
    try {
      if (typeof navigator !== "undefined" && typeof navigator.vibrate === "function") {
        navigator.vibrate([120, 60, 120]);
      }
    } catch (_e) { /* ignore vibration restrictions */ }

    if (this.muted || this.volume <= 0) return;
    try {
      const ctx = this._ensureAudioContext();
      if (!ctx) return;
      if (ctx.state === "suspended") {
        ctx.resume().catch(() => {});
      }
      const now = ctx.currentTime;
      const notes = [523.25, 659.25]; // C5 -> E5 soft bell
      notes.forEach((freq, idx) => {
        const osc = ctx.createOscillator();
        const gain = ctx.createGain();
        osc.type = "sine";
        osc.frequency.setValueAtTime(freq, now + idx * 0.14);
        const peak = Math.min(0.22, this.volume * 0.25);
        gain.gain.setValueAtTime(0.0001, now + idx * 0.14);
        gain.gain.exponentialRampToValueAtTime(peak, now + idx * 0.14 + 0.03);
        gain.gain.exponentialRampToValueAtTime(0.0001, now + idx * 0.14 + 0.35);
        osc.connect(gain);
        gain.connect(ctx.destination);
        osc.start(now + idx * 0.14);
        osc.stop(now + idx * 0.14 + 0.38);
      });
    } catch (_e) { /* ignore autoplay / WebAudio errors */ }
  }

  setMuted(muted) {
    this.muted = !!muted;
  }

  setVolume(vol) {
    this.volume = Math.max(0, Math.min(1, vol));
    for (const audio of Object.values(this.sounds)) {
      audio.volume = this.volume;
    }
  }

  setTtsEnabled(enabled) {
    this.ttsEnabled = !!enabled;
    if (!this.ttsEnabled) {
      this._pendingSpeech = null;
      this.stopSpeaking();
    }
  }

  setTtsRate(rate) {
    const r = Number(rate);
    if (!Number.isNaN(r) && r >= 0.6 && r <= 1.6) {
      this.ttsRate = r;
    }
  }

  stopSpeaking() {
    this._speakSeq++;
    clearTimeout(this._speakTimer);
    this._speakTimer = null;
    this._activeUtterance = null;

    if (this._activeSource) {
      try {
        this._activeSource.onended = null;
        this._activeSource.stop(0);
        this._activeSource.disconnect();
      } catch (_e) { /* ignore */ }
      this._activeSource = null;
    }

    if (this._ttsAudio) {
      try {
        this._ttsAudio.pause();
        this._ttsAudio.currentTime = 0;
      } catch (_e) { /* ignore */ }
      this._playingHtmlAudio = false;
    }
    if (this._activeBlobUrl) {
      try {
        URL.revokeObjectURL(this._activeBlobUrl);
      } catch (_e) { /* ignore */ }
      this._activeBlobUrl = "";
    }

    try {
      if (typeof window !== "undefined" && window.speechSynthesis) {
        window.speechSynthesis.cancel();
      }
    } catch (_e) { /* ignore */ }
  }

  async _fetchCachedTTS(cleanText) {
    if (this._ttsBufferCache.has(cleanText)) {
      return this._ttsBufferCache.get(cleanText);
    }
    const buf = await apiService.fetchTTSAudio(cleanText, 5);
    if (this._ttsBufferCache.size >= MAX_TTS_CACHE_ITEMS) {
      const oldestKey = this._ttsBufferCache.keys().next().value;
      if (oldestKey !== undefined) this._ttsBufferCache.delete(oldestKey);
    }
    this._ttsBufferCache.set(cleanText, buf);
    return buf;
  }

  _decodeAudioBuffer(ctx, arrayBuffer) {
    const copy = arrayBuffer.slice(0);
    return new Promise((resolve, reject) => {
      try {
        const ret = ctx.decodeAudioData(copy, resolve, reject);
        if (ret && typeof ret.then === "function") {
          ret.then(resolve, reject);
        }
      } catch (e) {
        reject(e);
      }
    });
  }

  async _playViaWebAudio(buf, seq) {
    const ctx = this._ensureAudioContext();
    if (!ctx) return false;
    if (ctx.state === "suspended") {
      try {
        await Promise.race([
          ctx.resume(),
          new Promise(r => setTimeout(r, 250))
        ]);
      } catch (_e) { /* ignore */ }
    }
    if (ctx.state !== "running" || seq !== this._speakSeq || !this.ttsEnabled) {
      return false;
    }
    const decoded = await this._decodeAudioBuffer(ctx, buf);
    if (seq !== this._speakSeq || !this.ttsEnabled) return true; // superseded cleanly

    const source = ctx.createBufferSource();
    const gain = ctx.createGain();
    source.buffer = decoded;
    source.playbackRate.value = this.ttsRate || 1.0;
    gain.gain.value = Math.min(1.5, Math.max(0.75, (this.volume || 0.5) * 1.9));
    source.connect(gain);
    gain.connect(ctx.destination);
    this._activeSource = source;
    source.onended = () => {
      if (this._activeSource === source) {
        this._activeSource = null;
      }
      try {
        source.disconnect();
        gain.disconnect();
      } catch (_e) { /* ignore */ }
    };
    source.start(0);
    return true;
  }

  async _playViaHtmlAudio(buf, seq) {
    const el = this._ensureTTSAudioElement();
    if (!el || typeof Blob === "undefined" || typeof URL === "undefined") return false;
    if (seq !== this._speakSeq || !this.ttsEnabled) return true;

    const blobUrl = URL.createObjectURL(new Blob([buf], { type: "audio/mpeg" }));
    this._activeBlobUrl = blobUrl;
    this._playingHtmlAudio = true;
    el.src = blobUrl;
    el.volume = Math.min(1, Math.max(0.6, (this.volume || 0.5) * 1.8));
    try {
      el.playbackRate = this.ttsRate || 1.0;
    } catch (_e) { /* ignore */ }
    el.onended = () => {
      this._playingHtmlAudio = false;
      if (this._activeBlobUrl === blobUrl) {
        URL.revokeObjectURL(blobUrl);
        this._activeBlobUrl = "";
      }
    };
    el.onerror = () => {
      this._playingHtmlAudio = false;
      if (this._activeBlobUrl === blobUrl) {
        URL.revokeObjectURL(blobUrl);
        this._activeBlobUrl = "";
      }
    };
    await el.play();
    this._htmlAudioUnlocked = true;
    return true;
  }

  /**
   * Local-only Web Speech API fallback (used only when backend /v1/tts is unreachable, e.g. offline LAN).
   * Explicitly excludes remote Google voices that hang silently in Mainland China on macOS Chrome.
   */
  _speakWithLocalWebSpeech(text, { fromUserGesture = false } = {}) {
    try {
      if (typeof window === "undefined" || !window.speechSynthesis || typeof SpeechSynthesisUtterance === "undefined") {
        return false;
      }
      const synth = window.speechSynthesis;
      const isIOS = this._isIOS();
      const needCancel = synth.speaking || synth.pending || synth.paused;
      if (needCancel) {
        synth.cancel();
      }
      const doSpeak = () => {
        try {
          if (synth.paused) synth.resume();
          const utter = new SpeechSynthesisUtterance(String(text));
          utter.lang = "zh-CN";
          utter.rate = this.ttsRate || 1.0;
          utter.volume = Math.min(1, Math.max(0.6, (this.volume || 0.5) * 1.8));
          const voices = synth.getVoices ? synth.getVoices() : [];
          // Strictly filter out remote Google voices (blocked in CN -> silent failure on Mac Chrome!)
          const safeZhVoices = voices.filter(
            v => v && v.lang && v.lang.toLowerCase().startsWith("zh") && !/google/i.test(v.name || "")
          );
          const preferred =
            safeZhVoices.find(v => v.localService && /ting-?ting|meijia|sinji|xiaoxiao|yating|lili/i.test(v.name || "")) ||
            safeZhVoices.find(v => v.localService && v.lang.toLowerCase().startsWith("zh-cn")) ||
            safeZhVoices.find(v => v.localService) ||
            safeZhVoices[0];
          if (preferred) utter.voice = preferred;
          this._activeUtterance = utter;
          utter.onend = () => {
            if (this._activeUtterance === utter) this._activeUtterance = null;
          };
          utter.onerror = () => {
            if (this._activeUtterance === utter) this._activeUtterance = null;
          };
          synth.speak(utter);
          if (synth.paused) synth.resume();
        } catch (_e) { /* ignore speech errors */ }
      };
      if (isIOS && needCancel && !fromUserGesture) {
        this._speakTimer = setTimeout(doSpeak, 80);
      } else {
        doSpeak();
      }
      return true;
    } catch (_e) {
      return false;
    }
  }

  /**
   * AI Storyteller Chinese voice narration:
   *  1. Primary: real MP3 audio from /v1/tts played via unlocked Web Audio API (works on Mac Chrome/Safari,
   *     iOS Safari/PWA/WeChat, Android WebView, and simultaneously with WebRTC voice chat)
   *  2. Secondary: persistent unlocked <audio> element with Blob URL
   *  3. Offline fallback: local-voice-only Web Speech API (never picks GFW-blocked Google voices)
   */
  speak(text, { fromUserGesture = false } = {}) {
    const cleanText = String(text || "").trim();
    if (!this.ttsEnabled || !cleanText) return;

    this._pendingSpeech = null;
    this.stopSpeaking();
    if (fromUserGesture) {
      this._unlockAudioSync({ flushPending: false });
    }
    const seq = this._speakSeq;

    (async () => {
      try {
        const buf = await this._fetchCachedTTS(cleanText);
        if (seq !== this._speakSeq || !this.ttsEnabled) return;

        // Tier 1: Web Audio API (best iOS/macOS async + WebRTC coexistence)
        try {
          if (await this._playViaWebAudio(buf, seq)) return;
        } catch (_e) {
          // Fall through to HTML5 <audio>
        }

        if (seq !== this._speakSeq || !this.ttsEnabled) return;

        // Tier 2: Persistent HTML5 <audio> element
        try {
          if (await this._playViaHtmlAudio(buf, seq)) return;
        } catch (err) {
          if (err && err.name === "NotAllowedError" && !fromUserGesture) {
            // Browser blocked autoplay prior to first user tap; replay automatically on next tap
            this._pendingSpeech = { text: cleanText, at: Date.now() };
            return;
          }
        }
      } catch (_fetchErr) {
        // Backend /v1/tts unreachable (e.g. air-gapped LAN) -> fall through to local Web Speech
      }

      if (seq !== this._speakSeq || !this.ttsEnabled) return;
      this._speakWithLocalWebSpeech(cleanText, { fromUserGesture });
    })();
  }
}

export const soundService = new SoundService();
export default soundService;
