<!-- ChatView 多频道聊天（公共/密语/邪恶/AI 助手）
  [OUT] GameScreen.vue（主布局子组件）
  [POS] 游戏内通信核心，支持四种聊天频道 -->
<template>
  <div class="chat-view">
    <!-- Channel tabs -->
    <div class="chat-view__tabs">
      <button
        class="chat-view__tab"
        :class="{ active: activeChannel === 'public' }"
        @click="switchChannel('public')"
      >
        {{ $t('chat.public') }}
        <span class="chat-view__badge" v-if="channels.public.unread">{{ channels.public.unread }}</span>
      </button>
      <button
        class="chat-view__tab"
        :class="{ active: activeChannel === 'whisper' }"
        @click="switchChannel('whisper')"
      >
        {{ $t('chat.whisper') }}
        <span class="chat-view__badge" v-if="whisperUnread">{{ whisperUnread }}</span>
      </button>
      <button
        v-if="hasEvilChannel"
        class="chat-view__tab evil"
        :class="{ active: activeChannel === 'evil' }"
        @click="switchChannel('evil')"
      >
        {{ $t('chat.evil') }}
        <span class="chat-view__badge" v-if="channels.evil.unread">{{ channels.evil.unread }}</span>
      </button>
      <button
        v-if="assistantAvailable"
        class="chat-view__tab assistant"
        :class="{ active: activeChannel === 'assistant' }"
        @click="switchChannel('assistant')"
      >
        {{ $t('chat.assistant') }}
        <span class="chat-view__badge" v-if="channels.assistant.unread">{{ channels.assistant.unread }}</span>
      </button>
    </div>

    <!-- Whisper target selector -->
    <div class="chat-view__whisper-select" v-if="activeChannel === 'whisper'">
      <div class="chat-view__unread-whispers" v-if="unreadWhisperSeats.length">
        <button
          v-for="item in unreadWhisperSeats"
          :key="item.seatIndex"
          class="chat-view__unread-pill"
          @click="selectWhisperSeat(item.seatIndex)"
        >
          {{ item.seatIndex }}号
          <span class="chat-view__badge">{{ item.unread }}</span>
        </button>
      </div>
      <select v-model="whisperTarget" @change="onWhisperTargetChange">
        <option :value="null" disabled>{{ $t('chat.selectTarget') }}</option>
        <option
          v-for="p in otherPlayers"
          :key="p.seatIndex"
          :value="p.seatIndex"
        >{{ $t('chat.whisperTo', { n: p.seatIndex }) }}{{ whisperSeatUnread(p.seatIndex) ? ` (${whisperSeatUnread(p.seatIndex)}条未读)` : '' }}</option>
      </select>
    </div>

    <!-- AI Assistant quick actions -->
    <div class="chat-view__quick-actions" v-if="activeChannel === 'assistant' && messages.length === 0">
      <p class="chat-view__assistant-hint">{{ $t('chat.assistantHint') }}</p>
      <button
        v-for="(label, key) in quickActions"
        :key="key"
        class="chat-view__quick-btn"
        @click="sendAssistantMessage(label)"
      >{{ label }}</button>
    </div>

    <!-- Message list -->
    <div class="chat-view__messages" ref="messageList">
      <div v-if="messages.length === 0" class="chat-view__empty">
        {{ $t('chat.empty') }}
      </div>
      <div
        v-for="msg in messages"
        :key="msg.id"
        class="chat-view__message"
        :class="{
          'is-me': msg.isMe,
          'is-system': msg.isSystem
        }"
      >
        <span class="chat-view__msg-seat" v-if="!msg.isMe && !msg.isSystem">
          {{ msg.seatIndex > 0 ? $t('square.seat', { n: msg.seatIndex }) : 'AI' }}
        </span>
        <div class="chat-view__msg-bubble" :class="{ me: msg.isMe, system: msg.isSystem }">
          <template v-if="parseVoiceMemo(msg.text)">
            <div class="chat-view__voice-pill">
              <button class="chat-view__voice-play" @click="playVoiceMemo(parseVoiceMemo(msg.text))">
                <font-awesome-icon :icon="playingMemoId === parseVoiceMemo(msg.text).id ? 'stop' : 'play'" />
                <span>语音 {{ parseVoiceMemo(msg.text).duration }}&Prime;</span>
              </button>
            </div>
          </template>
          <template v-else>{{ msg.text }}</template>
        </div>
        <span class="chat-view__msg-time">
          {{ formatTime(msg.timestamp) }}
        </span>
      </div>
    </div>

    <!-- Loading indicator for AI assistant -->
    <div class="chat-view__loading" v-if="assistantLoading">
      <div class="chat-view__typing-dots">
        <span></span><span></span><span></span>
      </div>
    </div>

    <!-- Input -->
    <div class="chat-view__input-area">
      <button
        v-if="activeChannel !== 'assistant'"
        class="chat-view__mic-btn"
        :class="{ 'is-recording': isRecording }"
        @click="toggleVoiceRecording"
        :title="isRecording ? '点击停止并发送语音条' : '点击录制短语音条（最长 15 秒）'"
      >
        <font-awesome-icon :icon="isRecording ? 'stop' : 'microphone'" />
        <span v-if="isRecording" class="chat-view__rec-sec">{{ recordingSec }}s</span>
      </button>
      <input
        class="chat-view__input"
        v-model="inputText"
        :placeholder="isRecording ? '正在录制语音条，点击左侧红色停止发送...' : (activeChannel === 'assistant' ? $t('chat.assistantPlaceholder') : $t('chat.placeholder'))"
        @keydown.enter="sendMessage"
      />
      <button
        class="chat-view__send-btn"
        :class="{ disabled: !inputText.trim() }"
        @click="sendMessage"
      >
        <font-awesome-icon icon="vote-yea" />
      </button>
    </div>
    <p class="chat-view__voice-err" v-if="voiceError">{{ voiceError }}</p>
  </div>
</template>

<script>
import { mapState, mapGetters, mapActions } from "vuex";
import apiService from "../services/ApiService";

const VOICE_MEMO_RE = /^\[voice:([a-zA-Z0-9_-]{6,32}):(\d{1,2})\]$/;

export default {
  name: "ChatView",
  data() {
    return {
      inputText: "",
      whisperTarget: null,
      isRecording: false,
      recordingSec: 0,
      voiceError: "",
      playingMemoId: "",
      mediaRecorder: null,
      mediaStream: null,
      recChunks: [],
      recTimer: null,
      recStartedAt: 0,
      audioPlayer: null
    };
  },
  computed: {
    ...mapState("chat", ["channels", "activeChannel", "activeWhisperTarget", "assistantLoading"]),
    ...mapState(["roomId", "seatIndex", "assistantAvailable"]),
    ...mapState("players", ["players", "myRole"]),
    ...mapGetters("chat", ["activeMessages", "hasEvilChannel", "whisperUnread"]),
    messages() {
      return this.activeMessages;
    },
    unreadWhisperSeats() {
      const whispers = (this.channels && this.channels.whispers) || {};
      return Object.entries(whispers)
        .filter(([, w]) => w && w.unread > 0)
        .map(([seat, w]) => ({ seatIndex: Number(seat), unread: w.unread }))
        .sort((a, b) => a.seatIndex - b.seatIndex);
    },
    otherPlayers() {
      return this.players
        .filter(p => !p.isMe)
        .sort((a, b) => a.seatIndex - b.seatIndex);
    },
    quickActions() {
      return {
        howToPlay: this.$t('chat.quickActions.howToPlay'),
        whoToTrust: this.$t('chat.quickActions.whoToTrust'),
        strategy: this.$t('chat.quickActions.strategy')
      };
    }
  },
  watch: {
    messages() {
      this.$nextTick(() => {
        this.scrollToBottom();
      });
    },
    activeWhisperTarget(val) {
      this.whisperTarget = val;
    },
    assistantAvailable(val) {
      if (!val && this.activeChannel === 'assistant') {
        this.switchChannel('public');
      }
    }
  },
  created() {
    if (!this.assistantAvailable && this.activeChannel === 'assistant') {
      this.switchChannel('public');
    }
    this.$store.dispatch('refreshAssistantAvailability');
  },
  beforeDestroy() {
    this.cleanupRecorder();
    if (this.audioPlayer) {
      try { this.audioPlayer.pause(); } catch (_e) { /* ignore */ }
      this.audioPlayer = null;
    }
  },
  methods: {
    ...mapActions(['askAssistant']),
    parseVoiceMemo(text) {
      const m = VOICE_MEMO_RE.exec(String(text || "").trim());
      if (!m) return null;
      return { id: m[1], duration: parseInt(m[2], 10) || 1 };
    },
    playVoiceMemo(memo) {
      if (!memo || !this.roomId) return;
      if (this.audioPlayer) {
        try { this.audioPlayer.pause(); } catch (_e) { /* ignore */ }
        const wasSame = this.playingMemoId === memo.id;
        this.audioPlayer = null;
        this.playingMemoId = "";
        if (wasSame) return;
      }
      const audio = new Audio(apiService.voiceMemoUrl(this.roomId, memo.id));
      this.audioPlayer = audio;
      this.playingMemoId = memo.id;
      audio.onended = () => {
        this.playingMemoId = "";
        this.audioPlayer = null;
      };
      audio.onerror = () => {
        this.playingMemoId = "";
        this.audioPlayer = null;
      };
      audio.play().catch(() => {
        this.playingMemoId = "";
        this.audioPlayer = null;
      });
    },
    async toggleVoiceRecording() {
      this.voiceError = "";
      if (this.isRecording) {
        if (this.mediaRecorder && this.mediaRecorder.state === "recording") {
          this.mediaRecorder.stop();
        }
        return;
      }
      if (this.activeChannel === "whisper" && !this.whisperTarget) {
        this.voiceError = "请先选择私聊对象再发送语音条";
        return;
      }
      if (typeof MediaRecorder === "undefined" || !navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
        this.voiceError = "当前浏览器不支持语音录制（公网需 HTTPS）";
        return;
      }
      try {
        const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
        this.mediaStream = stream;
        this.recChunks = [];
        const mimeType = MediaRecorder.isTypeSupported("audio/webm;codecs=opus")
          ? "audio/webm;codecs=opus"
          : (MediaRecorder.isTypeSupported("audio/mp4") ? "audio/mp4" : "");
        const rec = mimeType ? new MediaRecorder(stream, { mimeType }) : new MediaRecorder(stream);
        this.mediaRecorder = rec;
        this.recStartedAt = Date.now();
        this.recordingSec = 1;
        this.isRecording = true;

        rec.ondataavailable = (ev) => {
          if (ev.data && ev.data.size > 0) this.recChunks.push(ev.data);
        };
        rec.onstop = async () => {
          const dur = Math.max(1, Math.min(15, Math.round((Date.now() - this.recStartedAt) / 1000)));
          const blob = new Blob(this.recChunks, { type: rec.mimeType || "audio/webm" });
          const targetChannel = this.activeChannel;
          this.cleanupRecorder();
          if (blob.size < 200 || !this.roomId) return;
          try {
            const uploaded = await apiService.uploadVoiceMemo(this.roomId, blob, dur);
            if (uploaded && uploaded.id) {
              this.$store.dispatch("sendChat", {
                text: `[voice:${uploaded.id}:${uploaded.duration_sec || dur}]`,
                channel: targetChannel
              });
            }
          } catch (e) {
            this.voiceError = (e && e.message) || "语音发送失败";
          }
        };

        rec.start();
        this.recTimer = setInterval(() => {
          this.recordingSec = Math.min(15, Math.ceil((Date.now() - this.recStartedAt) / 1000));
          if (this.recordingSec >= 15 && rec.state === "recording") {
            rec.stop();
          }
        }, 500);
      } catch (e) {
        this.cleanupRecorder();
        this.voiceError = "无法访问麦克风，请允许浏览器麦克风权限";
      }
    },
    cleanupRecorder() {
      clearInterval(this.recTimer);
      this.recTimer = null;
      this.isRecording = false;
      this.recordingSec = 0;
      if (this.mediaStream) {
        this.mediaStream.getTracks().forEach(t => { try { t.stop(); } catch (_e) { /* ignore */ } });
        this.mediaStream = null;
      }
      this.mediaRecorder = null;
    },
    switchChannel(channel) {
      if (channel === 'assistant' && !this.assistantAvailable) return;
      this.$store.commit("chat/setActiveChannel", channel);
    },
    onWhisperTargetChange() {
      this.$store.commit("chat/setActiveWhisperTarget", this.whisperTarget);
    },
    whisperSeatUnread(seatIndex) {
      const w = this.channels && this.channels.whispers && this.channels.whispers[seatIndex];
      return w ? w.unread : 0;
    },
    selectWhisperSeat(seatIndex) {
      this.whisperTarget = seatIndex;
      this.$store.commit("chat/setActiveWhisperTarget", seatIndex);
    },
    sendMessage() {
      const text = this.inputText.trim();
      if (!text) return;
      this.inputText = "";

      if (this.activeChannel === 'assistant') {
        this.sendAssistantMessage(text);
      } else {
        this.$store.dispatch("sendChat", {
          text,
          channel: this.activeChannel
        });
      }
    },
    async sendAssistantMessage(text) {
      if (!this.assistantAvailable) {
        this.$store.commit("chat/addAssistantMessage", {
          text: this.$t('errors.assistantUnavailable'),
          isSystem: true,
          seatIndex: -1
        });
        return;
      }
      // Add user message locally
      this.$store.commit("chat/addAssistantMessage", {
        text,
        isMe: true,
        seatIndex: this.seatIndex
      });

      // Call AI assistant via Vuex action
      this.$store.commit("chat/setAssistantLoading", true);
      try {
        const response = await this.askAssistant({
          question: text,
          context: {
            roleId: this.myRole ? this.myRole.roleId : '',
            roleName: this.myRole ? this.myRole.roleName : '',
            team: this.myRole ? this.myRole.team : ''
          }
        });
        this.$store.commit("chat/addAssistantMessage", {
          text: response.answer || response.message || this.$t('errors.noResponse'),
          isSystem: true,
          seatIndex: -1
        });
      } catch (e) {
        this.$store.commit("chat/addAssistantMessage", {
          text: this.$t('errors.assistantUnavailable'),
          isSystem: true,
          seatIndex: -1
        });
      } finally {
        this.$store.commit("chat/setAssistantLoading", false);
      }
    },
    scrollToBottom() {
      const el = this.$refs.messageList;
      if (el) {
        el.scrollTop = el.scrollHeight;
      }
    },
    formatTime(ts) {
      const d = new Date(ts);
      return d.getHours().toString().padStart(2, '0') + ':' +
             d.getMinutes().toString().padStart(2, '0');
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.chat-view {
  height: 100%;
  display: flex;
  flex-direction: column;

  &__tabs {
    display: flex;
    gap: 2px;
    padding: 8px 12px;
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
    flex-shrink: 0;
  }

  &__tab {
    padding: 6px 12px;
    border: none;
    border-radius: 16px;
    background: rgba(255, 255, 255, 0.08);
    color: rgba(255, 255, 255, 0.5);
    font-size: 0.7rem;
    cursor: pointer;
    transition: all 200ms;
    white-space: nowrap;
    display: flex;
    align-items: center;
    gap: 4px;

    &.active {
      background: rgba(255, 255, 255, 0.2);
      color: white;
    }

    &.evil.active {
      background: rgba($demon, 0.3);
      color: $demon;
    }

    &.assistant.active {
      background: rgba($fabled, 0.2);
      color: $fabled;
    }
  }

  &__badge {
    min-width: 16px;
    height: 16px;
    border-radius: 8px;
    background: $demon;
    color: white;
    font-size: 0.55rem;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0 4px;
  }

  &__unread-whispers {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-bottom: 8px;
  }

  &__unread-pill {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 4px 10px;
    border-radius: 999px;
    border: 1px solid rgba($demon, 0.55);
    background: rgba($demon, 0.18);
    color: #fff;
    font-size: 0.74rem;
    cursor: pointer;
  }

  &__whisper-select {
    padding: 0 12px 8px;
    flex-shrink: 0;

    select {
      width: 100%;
      background: rgba(255, 255, 255, 0.08);
      color: white;
      border: 1px solid rgba(255, 255, 255, 0.15);
      border-radius: 8px;
      padding: 8px 12px;
      font-size: 0.8rem;
    }

    option {
      background: #424B54;
      color: white;
    }
  }

  &__quick-actions {
    padding: 16px;
    text-align: center;
  }

  &__assistant-hint {
    font-size: 0.75rem;
    opacity: 0.4;
    margin-bottom: 12px;
  }

  &__quick-btn {
    display: block;
    width: 100%;
    padding: 10px 16px;
    margin-bottom: 8px;
    border: 1px solid rgba($fabled, 0.3);
    border-radius: 8px;
    background: rgba($fabled, 0.05);
    color: $fabled;
    font-size: 0.8rem;
    cursor: pointer;
    text-align: left;
    transition: all 200ms;

    &:active {
      transform: scale(0.98);
      background: rgba($fabled, 0.1);
    }
  }

  &__messages {
    flex: 1;
    overflow-y: auto;
    padding: 8px 12px;
    -webkit-overflow-scrolling: touch;
  }

  &__empty {
    text-align: center;
    opacity: 0.3;
    padding: 40px 0;
    font-size: 0.85rem;
  }

  &__message {
    margin-bottom: 8px;
    display: flex;
    flex-direction: column;

    &.is-me {
      align-items: flex-end;
    }

    &.is-system {
      align-items: center;
    }
  }

  &__msg-seat {
    font-size: 0.6rem;
    opacity: 0.4;
    margin-bottom: 2px;
    padding-left: 8px;
  }

  &__msg-bubble {
    max-width: 80%;
    padding: 8px 14px;
    border-radius: 16px;
    font-size: 0.85rem;
    line-height: 1.4;
    word-break: break-word;
    background: rgba(255, 255, 255, 0.1);

    &.me {
      background: rgba($townsfolk, 0.25);
      border-bottom-right-radius: 4px;
    }

    &.system {
      background: rgba(255, 255, 255, 0.05);
      font-size: 0.75rem;
      opacity: 0.6;
      font-style: italic;
    }
  }

  &__msg-time {
    font-size: 0.5rem;
    opacity: 0.3;
    margin-top: 2px;
    padding: 0 8px;
  }

  &__loading {
    padding: 8px 12px;
    flex-shrink: 0;
  }

  &__typing-dots {
    display: flex;
    gap: 4px;
    padding: 8px 14px;
    background: rgba(255, 255, 255, 0.05);
    border-radius: 16px;
    width: fit-content;

    span {
      width: 6px;
      height: 6px;
      border-radius: 50%;
      background: rgba(255, 255, 255, 0.3);
      animation: typing-bounce 1.4s ease-in-out infinite;

      &:nth-child(2) { animation-delay: 0.2s; }
      &:nth-child(3) { animation-delay: 0.4s; }
    }
  }

  &__mic-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    min-width: 38px;
    height: 38px;
    padding: 0 8px;
    border-radius: 10px;
    border: 1px solid rgba(255, 255, 255, 0.18);
    background: rgba(255, 255, 255, 0.08);
    color: rgba(255, 255, 255, 0.85);
    cursor: pointer;
    flex-shrink: 0;

    &.is-recording {
      background: rgba($demon, 0.4);
      border-color: $demon;
      color: #fff;
    }
  }

  &__rec-sec {
    font-size: 0.72rem;
    font-variant-numeric: tabular-nums;
  }

  &__voice-pill {
    display: inline-flex;
    align-items: center;
  }

  &__voice-play {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    background: rgba(0, 0, 0, 0.28);
    border: 1px solid rgba(255, 255, 255, 0.22);
    border-radius: 999px;
    color: #fff;
    padding: 4px 12px;
    font-size: 0.78rem;
    cursor: pointer;
    &:hover { border-color: $fabled; color: $fabled; }
  }

  &__voice-err {
    margin: 0;
    padding: 0 12px 6px;
    font-size: 0.72rem;
    color: #ff9c9c;
  }

  &__input-area {
    display: flex;
    gap: 8px;
    padding: 8px 12px;
    border-top: 1px solid rgba(255, 255, 255, 0.08);
    flex-shrink: 0;
  }

  &__input {
    flex: 1;
    background: rgba(255, 255, 255, 0.08);
    border: 1px solid rgba(255, 255, 255, 0.12);
    border-radius: 20px;
    padding: 8px 16px;
    color: white;
    font-size: 0.85rem;
    outline: none;
    font-family: inherit;

    &:focus {
      border-color: rgba(255, 255, 255, 0.3);
    }

    &::placeholder {
      color: rgba(255, 255, 255, 0.2);
    }
  }

  &__send-btn {
    width: 38px;
    height: 38px;
    border-radius: 50%;
    border: none;
    background: $townsfolk;
    color: white;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    transition: all 200ms;
    flex-shrink: 0;

    &.disabled {
      opacity: 0.3;
      cursor: default;
    }

    &:active:not(.disabled) {
      transform: scale(0.9);
    }
  }
}

@keyframes typing-bounce {
  0%, 60%, 100% { transform: translateY(0); }
  30% { transform: translateY(-4px); }
}
</style>
