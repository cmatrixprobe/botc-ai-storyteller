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

    this._preloaded = true;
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
    try {
      if (typeof window !== "undefined" && window.speechSynthesis) {
        window.speechSynthesis.cancel();
      }
    } catch (_e) { /* ignore */ }
  }

  /**
   * AI Storyteller Chinese TTS narration via Web Speech API (zero backend cost).
   */
  speak(text) {
    if (this.muted || !this.ttsEnabled || !text) return;
    try {
      if (typeof window === "undefined" || !window.speechSynthesis || typeof SpeechSynthesisUtterance === "undefined") {
        return;
      }
      const synth = window.speechSynthesis;
      synth.cancel();
      const utter = new SpeechSynthesisUtterance(String(text));
      utter.lang = "zh-CN";
      utter.rate = this.ttsRate || 1.0;
      utter.volume = Math.min(1, Math.max(0.2, this.volume * 1.4));
      const voices = synth.getVoices ? synth.getVoices() : [];
      const zhVoice = voices.find(v => v.lang && v.lang.toLowerCase().startsWith("zh-cn"))
        || voices.find(v => v.lang && v.lang.toLowerCase().startsWith("zh"));
      if (zhVoice) utter.voice = zhVoice;
      synth.speak(utter);
    } catch (_e) { /* ignore autoplay/speech errors */ }
  }
}

export const soundService = new SoundService();
export default soundService;
