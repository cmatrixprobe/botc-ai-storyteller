<!-- SettingsPanel 设置面板（音效、动画、语言）
  [IN]  services/SoundService（音量控制）
  [OUT] App.vue（全局覆盖层，懒加载）
  [POS] 用户偏好设置界面 -->
<template>
  <div class="settings-overlay" @click.self="$emit('close')">
    <div class="settings-panel">
      <div class="settings-panel__header">
        <h3>{{ $t('settings.title') }}</h3>
        <button class="settings-panel__close" @click="$emit('close')">
          <font-awesome-icon icon="times" />
        </button>
      </div>
      <div class="settings-panel__body">
        <label class="settings-panel__row">
          <span>{{ $t('settings.sound') }}</span>
          <input
            type="checkbox"
            :checked="settings.soundEnabled"
            @change="toggle('soundEnabled')"
          />
        </label>
        <label class="settings-panel__row">
          <span>AI 说书人语音播报 (TTS)</span>
          <input
            type="checkbox"
            :checked="settings.ttsEnabled !== false"
            @change="toggle('ttsEnabled')"
          />
        </label>
        <label class="settings-panel__row" v-if="settings.ttsEnabled !== false">
          <span>播报语速</span>
          <div style="display:flex;align-items:center;gap:6px;">
            <select
              :value="settings.ttsRate || 1.0"
              @change="setTtsRate($event.target.value)"
            >
              <option :value="0.85">慢 (0.85x)</option>
              <option :value="1.0">标准 (1.0x)</option>
              <option :value="1.15">稍快 (1.15x)</option>
            </select>
            <button
              type="button"
              class="settings-panel__test-btn"
              @click.prevent="testTTS"
            >试听</button>
          </div>
        </label>
        <label class="settings-panel__row">
          <span>{{ $t('settings.animations') }}</span>
          <input
            type="checkbox"
            :checked="settings.animationsEnabled"
            @change="toggle('animationsEnabled')"
          />
        </label>

        <!-- Android App Native Settings & Update Check (only visible inside BotcAndroidApp) -->
        <div class="settings-panel__row" v-if="hasAndroidBridge">
          <span>Android App (v{{ androidVersion }})</span>
          <div style="display:flex;align-items:center;gap:6px;">
            <button type="button" class="settings-panel__test-btn" @click="openAndroidServerSettings">切换服务器</button>
            <button type="button" class="settings-panel__test-btn" @click="checkAndroidUpdate">检查更新</button>
          </div>
        </div>

        <!-- User Feedback / Bug Report (captures live room + device diagnostics) -->
        <div class="settings-panel__row">
          <span>问题反馈 / 优化建议</span>
          <button type="button" class="settings-panel__test-btn" @click="openFeedback">
            <font-awesome-icon icon="comment-dots" /> 去反馈
          </button>
        </div>

        <!-- Leave current room back to Home (works even mid-game / stuck zombie room) -->
        <div class="settings-panel__row" v-if="roomId">
          <span>当前房间 #{{ roomId }}</span>
          <button type="button" class="settings-panel__test-btn" @click="leaveCurrentRoom">
            <font-awesome-icon icon="door-open" /> 返回首页
          </button>
        </div>

        <!-- Mid-game Reconnect / Invite QR & Link (for friends who accidentally closed WeChat tab!) -->
        <div class="settings-panel__invite" v-if="roomId">
          <div class="settings-panel__invite-head">
            <span>房间 #{{ roomId }} · 重连 / 邀请码</span>
            <button type="button" class="settings-panel__test-btn" @click="copyInviteLink">
              {{ copyDone ? '已复制' : '复制链接' }}
            </button>
          </div>
          <p class="settings-panel__invite-tip">
            队友误关微信页面找不到入口？让他重新扫此码即可免口令回到原座位！
          </p>
          <div class="settings-panel__qr-wrap" v-if="qrDataUrl">
            <img :src="qrDataUrl" alt="房间重连二维码" class="settings-panel__qr" />
          </div>
        </div>

        <!-- Room Owner / DM Danger Zone: Destroy Room (works in Lobby, Mid-game, or Ended) -->
        <div class="settings-panel__danger" v-if="roomId && canManageRoom">
          <div class="settings-panel__danger-title">房主管理</div>
          <p class="settings-panel__invite-tip">
            销毁房间会立即解散全员并清理当前房间（已完局的历史战绩仍会保留）。
          </p>
          <button
            type="button"
            class="settings-panel__danger-btn"
            :class="{ armed: destroyArmed }"
            :disabled="destroying"
            @click="onDestroyClick"
          >
            {{ destroying ? '正在销毁...' : (destroyArmed ? '再次点击确认销毁房间（不可恢复）' : '销毁当前房间') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import { mapState } from "vuex";
import QRCode from "qrcode";
import soundService from "../services/SoundService";

export default {
  name: "SettingsPanel",
  data() {
    return {
      qrDataUrl: "",
      copyDone: false,
      copyTimer: null,
      destroyArmed: false,
      destroyTimer: null,
      destroying: false
    };
  },
  computed: {
    ...mapState(["roomId", "inviteToken", "isRoomOwner", "isDM"]),
    ...mapState("ui", ["settings"]),
    canManageRoom() {
      return !!(this.isRoomOwner || this.isDM);
    },
    hasAndroidBridge() {
      return typeof window !== "undefined" && !!window.BotcAndroid;
    },
    androidVersion() {
      try {
        return (window.BotcAndroid && window.BotcAndroid.getVersion && window.BotcAndroid.getVersion()) || "1.0";
      } catch (_e) {
        return "1.0";
      }
    },
    inviteUrl() {
      if (!this.roomId) return "";
      const proto = window.location.protocol;
      const port = window.location.port ? `:${window.location.port}` : "";
      const host = window.location.hostname;
      const base = `${proto}//${host}${port}/#${this.roomId}`;
      return this.inviteToken ? `${base}?inv=${encodeURIComponent(this.inviteToken)}` : base;
    }
  },
  mounted() {
    this.buildQR();
  },
  beforeDestroy() {
    clearTimeout(this.copyTimer);
    clearTimeout(this.destroyTimer);
  },
  methods: {
    async buildQR() {
      if (!this.inviteUrl) return;
      try {
        this.qrDataUrl = await QRCode.toDataURL(this.inviteUrl, {
          width: 152,
          margin: 1,
          color: { dark: "#111111", light: "#ffffff" }
        });
      } catch (_e) {
        this.qrDataUrl = "";
      }
    },
    async copyInviteLink() {
      if (!this.inviteUrl) return;
      try {
        await navigator.clipboard.writeText(this.inviteUrl);
      } catch (_e) {
        const el = document.createElement("textarea");
        el.value = this.inviteUrl;
        document.body.appendChild(el);
        el.select();
        document.execCommand("copy");
        document.body.removeChild(el);
      }
      this.copyDone = true;
      clearTimeout(this.copyTimer);
      this.copyTimer = setTimeout(() => { this.copyDone = false; }, 2000);
    },
    toggle(key) {
      const newVal = !this.settings[key];
      this.$store.commit("ui/updateSetting", { key, value: newVal });
      if (key === "soundEnabled") {
        soundService.setMuted(!newVal);
      } else if (key === "ttsEnabled") {
        soundService.setTtsEnabled(newVal);
      }
    },
    setTtsRate(raw) {
      const rate = parseFloat(raw) || 1.0;
      this.$store.commit("ui/updateSetting", { key: "ttsRate", value: rate });
      soundService.setTtsRate(rate);
    },
    testTTS() {
      this.$store.commit("ui/updateSetting", { key: "ttsEnabled", value: true });
      soundService.setTtsEnabled(true);
      soundService.speak("天黑请闭眼，欢迎来到血染钟楼", { fromUserGesture: true });
    },
    openAndroidServerSettings() {
      if (window.BotcAndroid && window.BotcAndroid.openServerSettings) {
        window.BotcAndroid.openServerSettings();
      }
    },
    checkAndroidUpdate() {
      if (window.BotcAndroid && window.BotcAndroid.checkUpdate) {
        window.BotcAndroid.checkUpdate();
      }
    },
    openFeedback() {
      this.$emit("close");
      this.$store.commit("ui/openModal", { modal: "feedback" });
    },
    leaveCurrentRoom() {
      this.$emit("close");
      this.$store.dispatch("leaveRoom");
    },
    async onDestroyClick() {
      if (this.destroying) return;
      if (!this.destroyArmed) {
        this.destroyArmed = true;
        clearTimeout(this.destroyTimer);
        this.destroyTimer = setTimeout(() => { this.destroyArmed = false; }, 5000);
        return;
      }
      this.destroying = true;
      clearTimeout(this.destroyTimer);
      try {
        await this.$store.dispatch("destroyRoom");
        this.$emit("close");
      } catch (e) {
        this.destroyArmed = false;
        this.$store.commit("ui/showToast", {
          message: (e && e.message) || "销毁房间失败",
          type: "error"
        });
      } finally {
        this.destroying = false;
      }
    }
  }
};
</script>

<style lang="scss" scoped>
.settings-overlay {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background: rgba(0, 0, 0, 0.6);
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding-top: calc(60px + env(safe-area-inset-top, 0px));
  z-index: 150;
}

.settings-panel {
  background: rgba(20, 20, 30, 0.95);
  border: 2px solid rgba(255, 255, 255, 0.15);
  border-radius: 12px;
  width: 90%;
  max-width: 360px;
  overflow: hidden;

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 16px 20px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);

    h3 {
      text-align: left;
      font-size: 1rem;
    }
  }

  &__close {
    background: none;
    border: none;
    color: white;
    font-size: 1.1rem;
    cursor: pointer;
    opacity: 0.7;
    padding: 4px;

    &:hover {
      opacity: 1;
    }
  }

  &__test-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    height: 30px;
    min-width: 64px;
    padding: 0 10px;
    background: rgba(255, 255, 255, 0.1);
    border: 1px solid rgba(255, 255, 255, 0.24);
    border-radius: 6px;
    color: #fff;
    font-size: 0.78rem;
    line-height: 1;
    white-space: nowrap;
    flex-shrink: 0;
    cursor: pointer;

    &:hover {
      background: rgba(255, 255, 255, 0.16);
    }
  }

  &__body {
    padding: 12px 20px;
    max-height: 75dvh;
    overflow-y: auto;
  }

  &__invite {
    margin-top: 10px;
    padding-top: 12px;
    border-top: 1px solid rgba(255, 255, 255, 0.12);
    text-align: center;
  }

  &__invite-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 0.84rem;
    font-weight: 600;
    margin-bottom: 6px;
  }

  &__invite-tip {
    margin: 0 0 10px;
    font-size: 0.72rem;
    opacity: 0.7;
    line-height: 1.45;
    text-align: left;
  }

  &__qr-wrap {
    display: inline-flex;
    padding: 8px;
    border-radius: 10px;
    background: #fff;
  }

  &__qr {
    width: 140px;
    height: 140px;
    display: block;
  }

  &__danger {
    margin-top: 12px;
    padding-top: 12px;
    border-top: 1px solid rgba(255, 255, 255, 0.12);
    text-align: left;
  }

  &__danger-title {
    font-size: 0.84rem;
    font-weight: 600;
    color: #ff8e8e;
    margin-bottom: 4px;
  }

  &__danger-btn {
    width: 100%;
    padding: 8px 12px;
    border-radius: 8px;
    border: 1px solid rgba(206, 1, 0, 0.55);
    background: rgba(206, 1, 0, 0.18);
    color: #ffb3b3;
    font-size: 0.82rem;
    font-weight: 600;
    cursor: pointer;

    &.armed {
      background: rgba(206, 1, 0, 0.85);
      border-color: #ff6b6b;
      color: #fff;
    }

    &:disabled {
      opacity: 0.5;
      cursor: default;
    }
  }

  &__row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 12px 0;
    border-bottom: 1px solid rgba(255, 255, 255, 0.05);
    cursor: pointer;

    &:last-child {
      border-bottom: none;
    }

    span {
      font-size: 0.9rem;
    }

    input[type="checkbox"] {
      -webkit-appearance: none;
      appearance: none;
      position: relative;
      width: 40px;
      height: 22px;
      margin: 0;
      border-radius: 999px;
      background: rgba(255, 255, 255, 0.18);
      border: 1px solid rgba(255, 255, 255, 0.22);
      flex-shrink: 0;
      cursor: pointer;
      transition: background 180ms ease, border-color 180ms ease;

      &::after {
        content: "";
        position: absolute;
        top: 2px;
        left: 2px;
        width: 16px;
        height: 16px;
        border-radius: 50%;
        background: #fff;
        transition: transform 180ms ease;
      }

      &:checked {
        background: #2f88ff;
        border-color: #5ea3ff;

        &::after {
          transform: translateX(18px);
        }
      }
    }

    select {
      height: 30px;
      background: rgba(255, 255, 255, 0.1);
      color: white;
      border: 1px solid rgba(255, 255, 255, 0.24);
      border-radius: 6px;
      padding: 0 8px;
      font-size: 0.78rem;
      cursor: pointer;

      option {
        background: #1b1824;
        color: #fff;
      }
    }
  }
}
</style>
