<!-- TopBar 顶部栏：连接状态、阶段信息、房间码、设置
  [OUT] App.vue（全局组件）
  [POS] 全局导航栏，显示连接与游戏状态 -->
<template>
  <header class="top-bar" :class="{ 'in-room': !!roomId, 'is-playing': showPhase }">
    <div class="top-bar__left">
      <span
        v-if="roomId"
        class="top-bar__status"
        :class="statusClass"
        :title="statusTitle"
      >
        <span class="top-bar__dot"></span>
        <span class="top-bar__status-text">{{ statusText }}</span>
      </span>
    </div>
    <div class="top-bar__center">
      <div class="top-bar__phase-wrap" v-if="showPhase">
        <span class="top-bar__phase">{{ phaseText }}</span>
        <span
          v-if="remainingSec > 0"
          class="top-bar__timer"
          :class="{ 'is-urgent': remainingSec <= 10 }"
        >
          <font-awesome-icon icon="clock" />
          {{ formattedTimer }}
        </span>
        <button
          v-if="canControlTimer && remainingSec > 0"
          class="top-bar__timer-btn"
          @click="extendTimer"
          title="延长 2 分钟"
        >+2分</button>
        <button
          v-if="canControlTimer && remainingSec > 0"
          class="top-bar__timer-btn"
          @click="cancelTimer"
          title="取消当前倒计时"
        >×</button>
        <button
          v-else-if="canControlTimer && isDayPhase"
          class="top-bar__timer-btn"
          @click="startQuickTimer"
          title="按当前存活人数开启讨论倒计时"
        >
          <font-awesome-icon icon="clock" />
          计时
        </button>
      </div>
      <span class="top-bar__title" v-else>
        {{ $t('app.title') }}
      </span>
    </div>
    <div class="top-bar__right">
      <button
        class="top-bar__ref-btn"
        :class="{ 'is-open': identityHidden }"
        v-if="showPrivacyToggle"
        @click="toggleIdentityHidden"
        :title="identityHidden ? '已隐藏桌面与底牌身份，点击恢复显示' : '一键隐藏桌面与底牌身份（防旁人偷窥）'"
      >
        <font-awesome-icon :icon="identityHidden ? 'eye-slash' : 'eye'" />
        <span class="top-bar__ref-text">{{ identityHidden ? '已隐藏' : '藏身份' }}</span>
      </button>
      <button
        class="top-bar__ref-btn top-bar__voice-btn"
        :class="{ 'is-live': inVoice, 'is-open': voicePanelOpen }"
        v-if="roomId"
        @click="toggleVoicePanel"
        title="实时语音房与小黑屋私聊"
      >
        <font-awesome-icon :icon="inVoice ? (voiceMuted ? 'microphone-slash' : 'microphone') : 'headphones'" />
        <span class="top-bar__ref-text">语音</span>
        <span v-if="voicePeersCount > 0" class="top-bar__voice-count">{{ voicePeersCount }}</span>
      </button>
      <button
        class="top-bar__ref-btn"
        v-if="roomId"
        @click="$emit('toggle-reference')"
        title="查看剧本角色速查表与夜晚顺序"
      >
        <font-awesome-icon icon="book-open" />
        <span class="top-bar__ref-text">角色表</span>
      </button>
      <span
        class="top-bar__room-code"
        v-if="roomId"
        @click="copyRoomCode"
        :title="$t('lobby.copyLink')"
      >
        {{ shortRoomId }}
        <font-awesome-icon icon="copy" class="top-bar__copy-icon" />
      </span>
      <button
        class="top-bar__settings-btn"
        @click="$emit('toggle-settings')"
      >
        <font-awesome-icon icon="cog" />
      </button>
    </div>
  </header>
</template>

<script>
import { mapState, mapGetters } from "vuex";
import soundService from "../services/SoundService";

export default {
  name: "TopBar",
  data() {
    return {
      nowMs: Date.now(),
      tickHandle: null,
      warnedDeadline: 0
    };
  },
  computed: {
    ...mapState(["roomId", "connected", "reconnecting", "isRoomOwner", "isDM", "seatIndex"]),
    ...mapState("game", ["phase", "dayCount", "phaseDeadline"]),
    ...mapState("ui", ["identityHidden"]),
    ...mapState("voice", {
      voicePanelOpen: "panelOpen",
      inVoice: "inVoice",
      voiceMuted: "muted",
      voicePeers: "peers"
    }),
    ...mapGetters("game", ["isPlaying", "isNight"]),
    showPrivacyToggle() {
      return !!this.roomId && this.isPlaying && !this.isDM && this.seatIndex >= 1;
    },
    voicePeersCount() {
      return Array.isArray(this.voicePeers) ? this.voicePeers.length : 0;
    },
    isDayPhase() {
      return this.phase === "day" || this.phase === "nomination";
    },
    canControlTimer() {
      return !!(this.isRoomOwner || this.isDM) && this.isDayPhase;
    },
    remainingSec() {
      if (!this.isDayPhase || !this.phaseDeadline) return 0;
      const diff = Math.ceil((this.phaseDeadline - this.nowMs) / 1000);
      return diff > 0 ? diff : 0;
    },
    formattedTimer() {
      const m = Math.floor(this.remainingSec / 60);
      const s = this.remainingSec % 60;
      return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
    },
    statusClass() {
      if (this.reconnecting) return "reconnecting";
      if (this.connected) return "connected";
      return "disconnected";
    },
    statusText() {
      if (this.reconnecting) return this.$t("connection.reconnecting");
      if (this.connected) return this.$t("connection.connected");
      return this.$t("connection.disconnected");
    },
    statusTitle() {
      return this.statusText;
    },
    showPhase() {
      return this.isPlaying;
    },
    phaseText() {
      const phase = this.phase;
      if (phase === "day" || phase === "nomination" || phase === "voting") {
        return this.$t("game.dayN", { n: this.dayCount }) + "·" + this.$t("game.phases." + phase);
      }
      if (phase === "night" || phase === "first_night") {
        return this.$t("game.phases." + phase);
      }
      return this.$t("game.phases." + phase);
    },
    shortRoomId() {
      if (!this.roomId) return '';
      // Show first 8 chars of UUID for readability
      return this.roomId.length > 8 ? this.roomId.substr(0, 8) : this.roomId;
    }
  },
  mounted() {
    this.tickHandle = setInterval(() => {
      this.nowMs = Date.now();
      if (this.remainingSec === 10 && this.phaseDeadline && this.warnedDeadline !== this.phaseDeadline) {
        this.warnedDeadline = this.phaseDeadline;
        soundService.play("countdown");
      }
    }, 1000);
  },
  beforeDestroy() {
    clearInterval(this.tickHandle);
  },
  methods: {
    toggleVoicePanel() {
      this.$store.commit("voice/togglePanel");
    },
    toggleIdentityHidden() {
      this.$store.commit("ui/toggleIdentityHidden");
    },
    startQuickTimer() {
      const players = (this.$store.state.players && this.$store.state.players.players) || [];
      const alive = players.filter(p => p && p.isAlive).length;
      const secs = Math.max(180, Math.min(900, (alive || 5) * 60));
      this.$store.dispatch("setDiscussionTimer", secs);
    },
    cancelTimer() {
      this.$store.dispatch("setDiscussionTimer", 0);
    },
    extendTimer() {
      this.$store.dispatch("extendDiscussionTimer");
    },
    async copyRoomCode() {
      try {
        await navigator.clipboard.writeText(this.roomId);
      } catch (e) {
        const el = document.createElement("textarea");
        el.value = this.roomId;
        document.body.appendChild(el);
        el.select();
        document.execCommand("copy");
        document.body.removeChild(el);
      }
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.top-bar {
  position: relative;
  flex-shrink: 0;
  width: 100%;
  min-height: calc(44px + env(safe-area-inset-top, 0px));
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: env(safe-area-inset-top, 0px) 12px 0;
  background: rgba(0, 0, 0, 0.88);
  border-bottom: 1px solid rgba(255, 255, 255, 0.1);
  z-index: 50;
  backdrop-filter: blur(10px);
  -webkit-backdrop-filter: blur(10px);

  &__left,
  &__right {
    display: flex;
    align-items: center;
    min-width: 80px;
  }

  &__right {
    justify-content: flex-end;
  }

  &__center {
    flex: 1;
    min-width: 0;
    padding: 0 6px;
    text-align: center;
    font-family: PiratesBay, sans-serif;
    font-size: 1rem;
    letter-spacing: 1px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  &__status {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 0.7rem;
    opacity: 0.8;
  }

  &__dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: #666;
  }

  &__status-text {
    white-space: nowrap;
  }

  .connected .top-bar__dot {
    background: #4caf50;
  }
  .reconnecting .top-bar__dot {
    background: #ff9800;
    animation: pulse-dot 1s ease-in-out infinite;
  }
  .disconnected .top-bar__dot {
    background: #f44336;
  }

  &__phase-wrap {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    flex-wrap: nowrap;
  }

  &__phase {
    font-size: 0.9rem;
    white-space: nowrap;
  }

  &__timer {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-family: monospace;
    font-size: 0.76rem;
    padding: 2px 6px;
    border-radius: 6px;
    background: rgba($townsfolk, 0.22);
    border: 1px solid rgba($townsfolk, 0.5);
    color: #cde7ff;
    white-space: nowrap;

    &.is-urgent {
      background: rgba($demon, 0.35);
      border-color: $demon;
      color: #ff9c9c;
      animation: pulse-dot 0.9s ease-in-out infinite;
    }
  }

  &__timer-btn {
    background: rgba(255, 255, 255, 0.08);
    border: 1px solid rgba(255, 255, 255, 0.2);
    border-radius: 4px;
    color: rgba(255, 255, 255, 0.85);
    font-size: 0.66rem;
    padding: 2px 6px;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    gap: 3px;
    white-space: nowrap;
    &:hover { border-color: $fabled; color: $fabled; }
  }

  &__voice-btn {
    &.is-live {
      background: rgba(46, 204, 113, 0.22);
      border-color: #2ecc71;
      color: #b7f7cf;
    }
    &.is-open {
      border-color: $fabled;
    }
  }

  &__voice-count {
    background: rgba($fabled, 0.28);
    color: $fabled;
    border-radius: 999px;
    padding: 0 5px;
    font-size: 0.65rem;
    font-weight: 700;
  }

  &__title {
    display: block;
    font-size: 0.85rem;
    opacity: 0.7;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  &__ref-btn {
    background: rgba(255, 255, 255, 0.08);
    border: 1px solid rgba(255, 255, 255, 0.2);
    border-radius: 4px;
    color: #fff;
    font-size: 0.72rem;
    padding: 3px 7px;
    margin-right: 6px;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    white-space: nowrap;

    &:hover {
      border-color: rgba(255, 255, 255, 0.5);
    }
  }

  &__room-code {
    font-family: monospace;
    font-size: 0.8rem;
    letter-spacing: 2px;
    padding: 2px 8px;
    border: 1px solid rgba(255, 255, 255, 0.2);
    border-radius: 4px;
    cursor: pointer;
    transition: all 200ms;
    display: flex;
    align-items: center;
    gap: 6px;

    &:hover {
      border-color: rgba(255, 255, 255, 0.5);
    }

    &:active {
      transform: scale(0.95);
    }
  }

  &__copy-icon {
    font-size: 0.7rem;
    opacity: 0.5;
  }

  &__settings-btn {
    background: none;
    border: none;
    color: white;
    font-size: 1rem;
    padding: 4px 8px;
    cursor: pointer;
    opacity: 0.7;
    margin-left: 8px;

    &:hover {
      opacity: 1;
    }
  }

  @media (max-width: 640px) {
    padding: env(safe-area-inset-top, 0px) 10px 0;

    &__left,
    &__right {
      min-width: auto;
      flex-shrink: 0;
    }

    &.in-room &__title {
      display: none;
    }

    &.in-room &__room-code {
      display: none;
    }

    &.is-playing &__status-text {
      display: none;
    }

    &.is-playing &__ref-text {
      display: none;
    }

    &__phase {
      font-size: 0.82rem;
    }

    &__ref-btn {
      padding: 4px 7px;
      margin-right: 5px;
    }

    &__settings-btn {
      margin-left: 2px;
      padding: 4px 6px;
    }
  }
}

@keyframes pulse-dot {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.3; }
}
</style>
