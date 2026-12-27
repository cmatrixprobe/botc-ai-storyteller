<!-- VoiceBar 实时多人语音房与「小黑屋」私聊控制台
  [IN]  services/VoiceService（WebRTC Mesh 引擎）
  [IN]  store/modules/voice（房间语音状态与通道成员）
  [OUT] App.vue（通过 TopBar 语音按钮展开/收起）
  [POS] 大厅与游戏中通用的语音连麦、小黑屋私聊、按住说话与说书人全员闭麦面板 -->
<template>
  <div class="voice-root">
    <!-- Floating 1-click Small Dark Room invite banner (visible even when VoiceBar is collapsed) -->
    <transition name="voice-slide">
      <div class="voice-invite-banner" v-if="incomingInvite && roomId">
        <div class="voice-invite-banner__shell">
          <span class="voice-invite-banner__text">
            🚪 <strong>{{ inviteSenderLabel }}</strong> 邀请你进入「{{ channelLabel(incomingInvite.channel) }}」私聊
          </span>
          <div class="voice-invite-banner__actions">
            <button type="button" class="voice-ctrl is-primary" @click="acceptInvite">同意进入</button>
            <button type="button" class="voice-ctrl" @click="dismissInvite">婉拒</button>
          </div>
        </div>
      </div>
    </transition>

    <transition name="voice-slide">
      <div class="voice-bar" v-if="panelOpen && roomId">
      <div class="voice-bar__shell">
        <!-- Header row -->
        <div class="voice-bar__head">
          <div class="voice-bar__title-wrap">
            <font-awesome-icon icon="headphones" class="voice-bar__icon" />
            <span class="voice-bar__title">实时语音房 & 小黑屋</span>
            <span class="voice-bar__status" v-if="inVoice">
              已接入 · {{ channelLabel(myChannel) }}
              <template v-if="autoNightMuted">（天黑自动闭麦）</template>
              <template v-else-if="forceMuted && !isDM">（说书人全员闭麦）</template>
            </span>
            <span class="voice-bar__status is-idle" v-else>
              点击下方频道即可开麦加入（在线 {{ peers.length }} 人）
            </span>
          </div>
          <button class="voice-bar__close" @click="closePanel" aria-label="收起语音面板">
            <font-awesome-icon icon="times" />
          </button>
        </div>

        <!-- Channel selector: Square + 4 Small Dark Rooms -->
        <div class="voice-bar__channels">
          <button
            v-for="ch in channelList"
            :key="ch.id"
            class="voice-ch"
            :class="{
              'is-active': inVoice && myChannel === ch.id,
              'is-occupied': ch.peers.length > 0,
              'is-cabin': ch.id !== 'square'
            }"
            @click="selectChannel(ch.id)"
          >
            <div class="voice-ch__top">
              <font-awesome-icon :icon="ch.id === 'square' ? 'users' : 'door-open'" />
              <span>{{ ch.label }}</span>
              <span class="voice-ch__count" v-if="ch.peers.length > 0">{{ ch.peers.length }}</span>
            </div>
            <div class="voice-ch__members" v-if="ch.peers.length > 0">
              {{ formatPeerNames(ch.peers) }}
            </div>
          </button>
        </div>

        <!-- Active voice controls -->
        <div class="voice-bar__controls">
          <template v-if="inVoice">
            <button
              class="voice-ctrl"
              :class="{ 'is-muted': muted }"
              :disabled="pttMode || autoNightMuted || (forceMuted && !isDM)"
              @click="toggleMute"
            >
              <font-awesome-icon :icon="muted ? 'microphone-slash' : 'microphone'" />
              <span>{{ muted ? '已闭麦' : '开麦中' }}</span>
            </button>
            <button
              class="voice-ctrl"
              :class="{ 'is-on': pttMode }"
              @click="togglePTT"
            >
              <span>{{ pttMode ? '按住说话' : '自由麦' }}</span>
            </button>
            <button class="voice-ctrl is-danger" @click="leaveVoice">
              <span>退出语音</span>
            </button>
          </template>
          <button v-else class="voice-ctrl is-primary" @click="selectChannel('square')">
            <font-awesome-icon icon="microphone" />
            <span>加入大广场语音</span>
          </button>

          <button
            class="voice-ctrl"
            :class="{ 'is-on': ttsEnabled }"
            @click="toggleTTS"
            title="AI 说书人阶段语音播报"
          >
            <font-awesome-icon :icon="ttsEnabled ? 'volume-up' : 'volume-mute'" />
            <span>{{ ttsEnabled ? '播报开' : '播报关' }}</span>
          </button>

          <button
            v-if="canManageRoom"
            class="voice-ctrl"
            :class="{ 'is-danger': forceMuted }"
            @click="toggleForceMuteAll"
          >
            <font-awesome-icon icon="microphone-slash" />
            <span>{{ forceMuted ? '解除全员闭麦' : '全员闭麦' }}</span>
          </button>
        </div>

        <!-- Push-To-Talk big thumb button -->
        <button
          v-if="inVoice && pttMode"
          class="voice-ptt-btn"
          :class="{ 'is-holding': pttHolding }"
          :disabled="autoNightMuted || (forceMuted && !isDM)"
          @mousedown="setHolding(true)"
          @mouseup="setHolding(false)"
          @mouseleave="setHolding(false)"
          @touchstart.prevent="setHolding(true)"
          @touchend.prevent="setHolding(false)"
          @touchcancel.prevent="setHolding(false)"
        >
          <font-awesome-icon :icon="pttHolding ? 'microphone' : 'microphone-slash'" />
          <span>{{ pttHolding ? '正在说话（松开闭麦）' : '按住此处说话' }}</span>
        </button>

        <!-- Current channel peers with live speaking indicators -->
        <div class="voice-bar__peers" v-if="currentChannelPeers.length > 0">
          <span
            v-for="p in currentChannelPeers"
            :key="p.user_id"
            class="voice-peer"
            :class="{
              'is-speaking': p.speaking && !p.muted,
              'is-muted': p.muted
            }"
          >
            <font-awesome-icon :icon="p.muted ? 'microphone-slash' : 'microphone'" />
            <span>{{ p.is_dm ? '说书人' : (p.seat_number > 0 ? `${p.seat_number}号 ` : '') }}{{ p.name || '玩家' }}</span>
          </span>
        </div>

        <p class="voice-bar__error" v-if="error">{{ error }}</p>
      </div>
    </div>
    </transition>
  </div>
</template>

<script>
import { mapState } from "vuex";
import voiceService from "../services/VoiceService";
import soundService from "../services/SoundService";
import apiService from "../services/ApiService";

const CHANNELS = [
  { id: "square", label: "大广场" },
  { id: "cabin-1", label: "1号小黑屋" },
  { id: "cabin-2", label: "2号小黑屋" },
  { id: "cabin-3", label: "3号小黑屋" },
  { id: "cabin-4", label: "4号小黑屋" }
];

export default {
  name: "VoiceBar",
  computed: {
    ...mapState(["roomId", "seatIndex", "isRoomOwner", "isDM"]),
    ...mapState("voice", [
      "panelOpen",
      "inVoice",
      "myChannel",
      "muted",
      "autoNightMuted",
      "forceMuted",
      "pttMode",
      "pttHolding",
      "peers",
      "incomingInvite",
      "error"
    ]),
    ...mapState("ui", ["settings"]),
    inviteSenderLabel() {
      if (!this.incomingInvite) return "";
      const seat = this.incomingInvite.fromSeat > 0 ? `${this.incomingInvite.fromSeat}号` : "";
      const name = this.incomingInvite.fromName ? ` ${this.incomingInvite.fromName}` : "";
      return `${seat}${name}`.trim() || "队友";
    },
    canManageRoom() {
      return !!(this.isRoomOwner || this.isDM);
    },
    ttsEnabled() {
      return !!(this.settings && this.settings.ttsEnabled);
    },
    channelList() {
      return CHANNELS.map(ch => ({
        ...ch,
        peers: this.peers.filter(p => p && p.channel === ch.id)
      }));
    },
    currentChannelPeers() {
      const ch = this.inVoice ? this.myChannel : "square";
      return this.peers.filter(p => p && p.channel === ch);
    }
  },
  methods: {
    closePanel() {
      this.$store.commit("voice/togglePanel", false);
    },
    channelLabel(id) {
      const found = CHANNELS.find(c => c.id === id);
      return found ? found.label : id;
    },
    formatPeerNames(list) {
      return list
        .map(p => (p.is_dm ? "说书人" : (p.seat_number > 0 ? `${p.seat_number}号` : (p.name || "观战"))))
        .join("、");
    },
    async selectChannel(channelId) {
      if (!this.roomId) return;
      try {
        await voiceService.joinChannel({
          roomId: this.roomId,
          channel: channelId,
          name: apiService.displayName || "",
          seatNumber: this.seatIndex > 0 ? this.seatIndex : 0,
          isDM: this.isDM
        });
      } catch (_e) {
        // Error already committed to voice/error
      }
    },
    leaveVoice() {
      voiceService.leave({ notifyServer: true });
    },
    toggleMute() {
      voiceService.toggleMute();
    },
    togglePTT() {
      voiceService.setPttMode(!this.pttMode);
    },
    setHolding(val) {
      voiceService.setPttHolding(val);
    },
    toggleTTS() {
      const next = !this.ttsEnabled;
      this.$store.commit("ui/updateSetting", { key: "ttsEnabled", value: next });
      soundService.setTtsEnabled(next);
      if (next) {
        soundService.speak("说书人语音播报已开启", { fromUserGesture: true });
      }
    },
    toggleForceMuteAll() {
      voiceService.sendForceMuteAll(this.roomId, !this.forceMuted);
    },
    dismissInvite() {
      this.$store.commit("voice/clearIncomingInvite");
    },
    async acceptInvite() {
      const inv = this.incomingInvite;
      if (!inv || !this.roomId) return;
      this.$store.commit("voice/clearIncomingInvite");
      await this.selectChannel(inv.channel);
      if (inv.fromSeat > 0) {
        this.$store.commit("chat/setActiveChannel", "whisper");
        this.$store.commit("chat/setActiveWhisperTarget", inv.fromSeat);
      }
      this.$store.commit("voice/togglePanel", true);
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.voice-invite-banner {
  position: fixed;
  top: calc(50px + env(safe-area-inset-top, 0px));
  left: 0;
  right: 0;
  z-index: 135;
  padding: 6px 12px 0;
  pointer-events: none;

  &__shell {
    pointer-events: auto;
    max-width: 520px;
    margin: 0 auto;
    padding: 8px 12px;
    border-radius: 10px;
    background: rgba(20, 20, 30, 0.96);
    border: 2px solid rgba($townsfolk, 0.65);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.65);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
  }

  &__text {
    font-size: 0.78rem;
    color: #dbeafe;
  }

  &__actions {
    display: flex;
    gap: 6px;
  }
}

.voice-bar {
  position: fixed;
  top: calc(48px + env(safe-area-inset-top, 0px));
  left: 0;
  right: 0;
  z-index: 120;
  padding: 8px 12px 0;
  pointer-events: none;

  &__shell {
    pointer-events: auto;
    max-width: 720px;
    margin: 0 auto;
    background: rgba(20, 20, 30, 0.96);
    border: 2px solid rgba(255, 255, 255, 0.16);
    border-radius: 12px;
    padding: 10px 12px;
    box-shadow: 0 8px 28px rgba(0, 0, 0, 0.65);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  &__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  &__title-wrap {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    min-width: 0;
  }

  &__icon { color: $fabled; font-size: 0.9rem; }
  &__title { font-family: PiratesBay, sans-serif; font-size: 0.88rem; letter-spacing: 0.5px; }
  &__status {
    font-size: 0.72rem;
    color: #95f2bc;
    &.is-idle { color: rgba(255, 255, 255, 0.55); }
  }

  &__close {
    background: none;
    border: none;
    color: rgba(255, 255, 255, 0.65);
    cursor: pointer;
    padding: 4px 6px;
    &:hover { color: #fff; }
  }

  &__channels {
    display: flex;
    gap: 6px;
    overflow-x: auto;
    padding-bottom: 2px;
  }

  &__controls {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  &__peers {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    padding-top: 4px;
    border-top: 1px solid rgba(255, 255, 255, 0.08);
  }

  &__error {
    margin: 0;
    font-size: 0.74rem;
    color: #ff9c9c;
  }
}

.voice-ch {
  flex: 0 0 auto;
  min-width: 86px;
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid rgba(255, 255, 255, 0.14);
  border-radius: 8px;
  padding: 6px 9px;
  color: rgba(255, 255, 255, 0.85);
  cursor: pointer;
  text-align: left;
  transition: border-color 150ms, background 150ms;

  &:hover { border-color: rgba($townsfolk, 0.6); }

  &.is-occupied { border-color: rgba($fabled, 0.45); }
  &.is-active {
    background: rgba($townsfolk, 0.24);
    border-color: $townsfolk;
    color: #fff;
  }

  &__top {
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 0.74rem;
    font-weight: 600;
    white-space: nowrap;
  }

  &__count {
    margin-left: auto;
    background: rgba($fabled, 0.25);
    color: $fabled;
    border-radius: 999px;
    padding: 0 5px;
    font-size: 0.66rem;
  }

  &__members {
    margin-top: 3px;
    font-size: 0.66rem;
    opacity: 0.72;
    max-width: 120px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.voice-ctrl {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 10px;
  border-radius: 6px;
  border: 1px solid rgba(255, 255, 255, 0.18);
  background: rgba(255, 255, 255, 0.06);
  color: #fff;
  font-size: 0.74rem;
  cursor: pointer;

  &:disabled { opacity: 0.45; cursor: not-allowed; }
  &.is-primary { background: rgba($townsfolk, 0.3); border-color: $townsfolk; }
  &.is-on { background: rgba($fabled, 0.22); border-color: $fabled; color: $fabled; }
  &.is-muted { background: rgba(255, 255, 255, 0.08); color: rgba(255, 255, 255, 0.65); }
  &.is-danger { background: rgba($demon, 0.28); border-color: $demon; color: #ffb3b3; }
}

.voice-ptt-btn {
  width: 100%;
  padding: 10px;
  border-radius: 8px;
  border: 2px solid rgba($townsfolk, 0.6);
  background: rgba($townsfolk, 0.18);
  color: #fff;
  font-size: 0.85rem;
  font-weight: 600;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  cursor: pointer;
  user-select: none;
  touch-action: none;

  &.is-holding {
    background: rgba(46, 204, 113, 0.35);
    border-color: #2ecc71;
    box-shadow: 0 0 12px rgba(46, 204, 113, 0.4);
  }
}

.voice-peer {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 8px;
  border-radius: 999px;
  font-size: 0.72rem;
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.12);

  &.is-speaking {
    border-color: #2ecc71;
    background: rgba(46, 204, 113, 0.2);
    color: #b7f7cf;
    box-shadow: 0 0 8px rgba(46, 204, 113, 0.45);
  }

  &.is-muted {
    opacity: 0.55;
  }
}

.voice-slide-enter-active,
.voice-slide-leave-active {
  transition: opacity 160ms, transform 160ms;
}
.voice-slide-enter,
.voice-slide-leave-to {
  opacity: 0;
  transform: translateY(-8px);
}
</style>
