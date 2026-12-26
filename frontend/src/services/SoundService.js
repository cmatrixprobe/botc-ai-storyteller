// HTML5 Audio 音效管理：预加载与并发播放
//
// [OUT] App.vue（音效预加载）
// [OUT] components/SettingsPanel.vue（音量控制）
// [POS] 音效服务，管理游戏音效的加载与播放

/**
 * SoundService - game audio management
 * Wraps existing SoundManager with a cleaner API
 */

class SoundService {
  constructor() {
    this.sounds = {};
    this.muted = false;
    this.volume = 0.5;
    this.ttsEnabled = true;
    this.ttsRate = 1.0;
    this._preloaded = false;
    this._ttsUnlocked = false;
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
      } catch (e) {
        // Sound loading failed
      }
    }

    this._installIOSAudioUnlock();
    this._preloaded = true;
  }

  /**
   * iOS Safari / standalone PWA blocks Web Audio & speechSynthesis from async WebSocket
   * callbacks until unlocked inside a user tap, and re-suspends when returning from background.
   */
  _installIOSAudioUnlock() {
    if (typeof window === "undefined" || typeof document === "undefined") return;
    const unlock = () => {
      try {
        if (this._audioCtx && this._audioCtx.state === "suspended") {
          this._audioCtx.resume().catch(() => {});
        }
      } catch (_e) { /* ignore */ }
      if (!this._ttsUnlocked && window.speechSynthesis && typeof SpeechSynthesisUtterance !== "undefined") {
        try {
          const synth = window.speechSynthesis;
          if (synth.paused) synth.resume();
          const primer = new SpeechSynthesisUtterance(" ");
          primer.lang = "zh-CN";
          primer.volume = 0;
          primer.rate = 2;
          synth.speak(primer);
          this._ttsUnlocked = true;
        } catch (_e) { /* ignore */ }
      }
    };
    ["touchstart", "pointerdown", "click"].forEach(evt => {
      window.addEventListener(evt, unlock, { passive: true });
    });
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") {
        // Re-arm gesture unlock after iOS background suspension
        this._ttsUnlocked = false;
        try {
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
      const AudioCtx = window.AudioContext || window.webkitAudioContext;
      if (!AudioCtx) return;
      if (!this._audioCtx) {
        this._audioCtx = new AudioCtx();
      }
      const ctx = this._audioCtx;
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
    this.muted = muted;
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
    clearTimeout(this._speakTimer);
    this._speakTimer = null;
    this._activeUtterance = null;
    try {
      if (typeof window !== "undefined" && window.speechSynthesis) {
        window.speechSynthesis.cancel();
      }
    } catch (_e) { /* ignore */ }
  }

  /**
   * AI Storyteller Chinese TTS narration via Web Speech API (zero backend cost).
   * Hardened for iOS 16–18 Safari / standalone PWA:
   * - Delays speak() 80ms after cancel() so WebKit's async cancel IPC doesn't swallow the new utterance
   * - Retains strong reference to active utterance to prevent Safari GC cutoff
   * - Prefers local zh-CN voices & resumes paused speech daemon
   */
  speak(text) {
    if (this.muted || !this.ttsEnabled || !text) return;
    try {
      if (typeof window === "undefined" || !window.speechSynthesis || typeof SpeechSynthesisUtterance === "undefined") {
        return;
      }
      const synth = window.speechSynthesis;
      clearTimeout(this._speakTimer);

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
          utter.volume = Math.min(1, Math.max(0.3, this.volume * 1.6));
          const voices = synth.getVoices ? synth.getVoices() : [];
          const zhVoices = voices.filter(v => v && v.lang && v.lang.toLowerCase().startsWith("zh"));
          const preferred = zhVoices.find(v => v.lang.toLowerCase().startsWith("zh-cn") && v.localService)
            || zhVoices.find(v => v.lang.toLowerCase().startsWith("zh-cn"))
            || zhVoices.find(v => v.localService)
            || zhVoices[0];
          if (preferred) utter.voice = preferred;
          // Hold strong ref until utterance ends to prevent iOS Safari GC interruption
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

      if (needCancel) {
        this._speakTimer = setTimeout(doSpeak, 80);
      } else {
        doSpeak();
      }
    } catch (_e) { /* ignore autoplay/speech errors */ }
  }
}

export const soundService = new SoundService();
export default soundService;
