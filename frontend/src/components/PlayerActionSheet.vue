<!-- PlayerActionSheet 玩家操作底部面板（标注角色、笔记、提名）
  [IN]  RoleAnnotator（角色猜测选择器）
  [OUT] SquareView.vue（广场子组件）
  [POS] 点击玩家后弹出的操作菜单 -->
<template>
  <transition name="slide-up">
    <div class="action-sheet-overlay" v-if="isOpen" @click.self="close">
      <div class="action-sheet">
        <div class="action-sheet__handle" @click="close"></div>

        <!-- Player header -->
        <div class="action-sheet__header">
          <div class="action-sheet__player-info">
            <span class="action-sheet__seat">{{ $t('square.seat', { n: targetSeatIndex }) }}</span>
            <span class="action-sheet__status" :class="{ dead: !isAlive }">
              {{ isAlive ? '' : '☠️ ' + $t('square.ghost') }}
            </span>
          </div>
          <button class="action-sheet__close-btn" @click="close">
            <font-awesome-icon icon="times" />
          </button>
        </div>

        <!-- Current annotation display -->
        <div class="action-sheet__current" v-if="annotation && (annotation.guessedRoleId || annotation.guessedTeam || annotation.note)">
          <span class="action-sheet__current-label">
            {{ annotationRoleLabel }}
          </span>
          <span class="action-sheet__current-note" v-if="annotation.note">
            {{ annotation.note }}
          </span>
        </div>

        <!-- Quick inference tag chips (1-tap multi-select, persisted per room) -->
        <div v-if="mode === 'default'" class="action-sheet__tags">
          <button
            v-for="tag in quickTags"
            :key="tag.id"
            type="button"
            class="action-sheet__tag"
            :class="{ active: hasTag(tag.id) }"
            @click="toggleTag(tag.id)"
          >{{ tag.icon }} {{ tag.id }}</button>
        </div>

        <!-- Action mode: default -->
        <div v-if="mode === 'default'" class="action-sheet__actions">
          <button class="action-sheet__action" @click="mode = 'annotate'">
            <font-awesome-icon icon="user-edit" />
            <span>{{ $t('square.annotateRole') }}</span>
          </button>
          <button class="action-sheet__action" @click="mode = 'note'">
            <font-awesome-icon icon="clipboard" />
            <span>{{ $t('square.addNote') }}</span>
          </button>
          <button
            class="action-sheet__action cabin"
            v-if="canInviteCabin"
            @click="inviteToCabin"
          >
            <font-awesome-icon icon="door-open" />
            <span>约进小黑屋私聊（语音+私信）</span>
          </button>
          <button
            class="action-sheet__action nominate"
            v-if="canNominate"
            @click="nominate"
          >
            <font-awesome-icon icon="exclamation-triangle" />
            <span>{{ $t('square.nominatePlayer') }}</span>
          </button>

          <!-- Owner / DM controls: Bot takeover by late-arriving spectator OR Temporary AI proxy -->
          <button
            class="action-sheet__action manage"
            v-if="canManageTargetBot"
            @click="openTakeoverPicker"
          >
            <font-awesome-icon icon="users" />
            <span>让晚到好友接管此机器人座位</span>
          </button>
          <button
            class="action-sheet__action manage"
            v-if="canManageOfflineSeat"
            @click="openTakeoverPicker"
          >
            <font-awesome-icon icon="users" />
            <span>重新分配此座位（原玩家离线时可用）</span>
          </button>
          <button
            class="action-sheet__action manage"
            v-if="canToggleTargetProxy"
            :disabled="proxyBusy"
            @click="toggleTargetProxy"
          >
            <font-awesome-icon icon="bolt" />
            <span>{{ isTargetProxied ? '解除该玩家的 AI 临时托管' : '开启 AI 临时托管（暂离不卡局）' }}</span>
          </button>
          <button
            class="action-sheet__action manage"
            v-if="canTransferOwner"
            @click="confirmTransferOwner"
          >
            <font-awesome-icon icon="crown" />
            <span>将房主转让给该玩家</span>
          </button>

          <button
            class="action-sheet__action clear"
            v-if="hasAnyAnnotation"
            @click="clearAnnotation"
          >
            <font-awesome-icon icon="times-circle" />
            <span>{{ $t('square.clearAnnotation') }}</span>
          </button>
        </div>

        <!-- Action mode: Bot Takeover picker (Owner / DM) -->
        <div v-if="mode === 'takeover'" class="action-sheet__takeover">
          <button class="action-sheet__back" @click="mode = 'default'">
            ← 返回
          </button>
          <p class="action-sheet__takeover-hint">
            选择当前房间里正在观战的好友，立即接管 {{ targetSeatIndex }}号{{ isTargetBot ? '机器人' : '离线' }}座位（继承角色、生死与投票权）：
          </p>
          <div v-if="loadingSpectators" class="action-sheet__takeover-empty">正在读取在线观战列表...</div>
          <div v-else-if="spectatorsError" class="action-sheet__takeover-error">
            <div>读取失败：{{ spectatorsError }}</div>
            <button type="button" class="action-sheet__takeover-refresh" @click="openTakeoverPicker">
              重新读取
            </button>
          </div>
          <div v-else-if="spectators.length === 0" class="action-sheet__takeover-empty">
            <div>暂无在线观战好友。请让好友先通过首页「活跃房间 → 观战」或扫码进入本房间，再点此分配座位。</div>
            <button type="button" class="action-sheet__takeover-refresh" @click="openTakeoverPicker">
              刷新列表
            </button>
          </div>
          <div v-else class="action-sheet__spectator-list">
            <button
              v-for="sp in spectators"
              :key="sp.user_id"
              type="button"
              class="action-sheet__action manage"
              :disabled="takeoverBusy"
              @click="confirmTakeover(sp)"
            >
              <font-awesome-icon icon="user" />
              <span>分配给：{{ sp.name }}</span>
            </button>
            <button type="button" class="action-sheet__takeover-refresh" @click="openTakeoverPicker">
              刷新列表
            </button>
          </div>
        </div>

        <!-- Action mode: annotate role -->
        <div v-if="mode === 'annotate'" class="action-sheet__annotate">
          <button class="action-sheet__back" @click="mode = 'default'">
            ← {{ $t('annotation.cancel') }}
          </button>
          <RoleAnnotator
            :currentRoleId="annotation ? annotation.guessedRoleId : ''"
            :currentTeam="annotation ? annotation.guessedTeam : ''"
            @select="onRoleSelect"
          />
        </div>

        <!-- Action mode: note -->
        <div v-if="mode === 'note'" class="action-sheet__note">
          <button class="action-sheet__back" @click="mode = 'default'">
            ← {{ $t('annotation.cancel') }}
          </button>
          <textarea
            ref="noteInput"
            class="action-sheet__note-input"
            v-model="noteText"
            :placeholder="$t('annotation.notePlaceholder')"
            rows="3"
          ></textarea>
          <button class="button townsfolk action-sheet__save-btn" @click="saveNote">
            {{ $t('annotation.save') }}
          </button>
        </div>
      </div>
    </div>
  </transition>
</template>

<script>
import { mapState, mapGetters } from "vuex";
import RoleAnnotator from "./RoleAnnotator";
import apiService from "../services/ApiService";
import voiceService from "../services/VoiceService";

const QUICK_TAGS = [
  { id: "疑醉/毒", icon: "🧪" },
  { id: "双跳", icon: "⚔️" },
  { id: "已查好", icon: "✅" },
  { id: "自称善良", icon: "🕊️" },
  { id: "未交信息", icon: "❓" },
  { id: "高危怀疑", icon: "⚠️" }
];

export default {
  name: "PlayerActionSheet",
  components: { RoleAnnotator },
  data() {
    return {
      mode: "default", // 'default' | 'annotate' | 'note' | 'takeover'
      noteText: "",
      quickTags: QUICK_TAGS,
      spectators: [],
      loadingSpectators: false,
      spectatorsError: "",
      spectatorReqSeq: 0,
      takeoverBusy: false,
      proxyBusy: false
    };
  },
  computed: {
    ...mapState(["roomId", "isRoomOwner", "isDM", "seatIndex", "proxyUserIds"]),
    ...mapState("ui", {
      modal: state => state.modals.playerAction
    }),
    ...mapState("game", ["phase"]),
    ...mapState("voice", ["inVoice", "myChannel", "peers"]),
    ...mapGetters("annotations", ["forSeat"]),
    ...mapGetters("players", ["me"]),
    canManageRoom() {
      return !!(this.isRoomOwner || this.isDM);
    },
    isOpen() {
      return this.modal && this.modal.open;
    },
    targetSeatIndex() {
      return this.modal ? this.modal.seatIndex : -1;
    },
    annotation() {
      return this.forSeat(this.targetSeatIndex);
    },
    annotationRoleLabel() {
      if (!this.annotation) return "";
      if (this.annotation.guessedRoleId) {
        const key = "roles." + this.annotation.guessedRoleId;
        return this.$te(key) ? this.$t(key) : this.annotation.guessedRoleId;
      }
      return this.annotation.guessedTeam || "";
    },
    hasAnyAnnotation() {
      if (!this.annotation) return false;
      const hasTags = Array.isArray(this.annotation.tags) && this.annotation.tags.length > 0;
      return !!(this.annotation.guessedRoleId || this.annotation.guessedTeam || this.annotation.note || hasTags);
    },
    targetPlayer() {
      const players = this.$store.state.players.players;
      return players.find(p => p.seatIndex === this.targetSeatIndex);
    },
    isAlive() {
      return this.targetPlayer ? this.targetPlayer.isAlive : true;
    },
    isTargetBot() {
      return !!(this.targetPlayer && this.targetPlayer.id && String(this.targetPlayer.id).startsWith("bot-"));
    },
    isTargetProxied() {
      return !!(this.targetPlayer && Array.isArray(this.proxyUserIds) && this.proxyUserIds.includes(this.targetPlayer.id));
    },
    canManageTargetBot() {
      return this.canManageRoom && this.isTargetBot && this.phase !== "ended";
    },
    canManageOfflineSeat() {
      return !!(
        this.canManageRoom &&
        this.targetPlayer &&
        !this.isTargetBot &&
        !this.targetPlayer.isMe &&
        this.phase !== "ended"
      );
    },
    canToggleTargetProxy() {
      return this.canManageRoom && this.targetPlayer && !this.isTargetBot && this.phase !== "lobby" && this.phase !== "ended";
    },
    canTransferOwner() {
      return !!(this.isRoomOwner && this.targetPlayer && !this.targetPlayer.isMe && !this.isTargetBot);
    },
    canInviteCabin() {
      return !!(
        this.roomId &&
        this.targetPlayer &&
        !this.targetPlayer.isMe &&
        !this.isTargetBot &&
        this.phase !== "first_night" &&
        this.phase !== "night"
      );
    },
    canNominate() {
      if (this.phase !== 'day' && this.phase !== 'nomination') return false;
      if (!this.me) return false;
      if (!this.me.isAlive) return false;
      if (this.me.hasNominatedToday) return false;
      if (!this.targetPlayer) return false;
      if (this.targetPlayer.isNominatedToday) return false;
      return true;
    }
  },
  watch: {
    isOpen(val) {
      if (val) {
        this.mode = "default";
        this.noteText = (this.annotation && this.annotation.note) || "";
      } else {
        this.spectatorReqSeq++;
        this.loadingSpectators = false;
        this.spectatorsError = "";
      }
    },
    mode(val) {
      if (val === "note") {
        this.$nextTick(() => {
          if (this.$refs.noteInput) {
            this.$refs.noteInput.focus();
          }
        });
      }
    }
  },
  methods: {
    close() {
      this.$store.commit("ui/closeModal", "playerAction");
    },
    onRoleSelect({ guessedRoleId, guessedTeam }) {
      this.$store.commit("annotations/setGuessedRole", {
        seatIndex: this.targetSeatIndex,
        guessedRoleId,
        guessedTeam
      });
      this.mode = "default";
    },
    saveNote() {
      this.$store.commit("annotations/updateNote", {
        seatIndex: this.targetSeatIndex,
        note: this.noteText
      });
      this.mode = "default";
    },
    clearAnnotation() {
      this.$store.commit("annotations/clearAnnotation", this.targetSeatIndex);
    },
    confirmTransferOwner() {
      if (!this.canTransferOwner) return;
      const target = this.targetPlayer;
      const label = target.name ? `${target.seatIndex}号 (${target.name})` : `${target.seatIndex}号玩家`;
      this.close();
      this.$store.commit("ui/openModal", {
        modal: "confirm",
        data: {
          message: `确定要将房主权限转让给「${label}」吗？`,
          onConfirm: () => {
            this.$store.dispatch("transferOwner", target.id);
          }
        }
      });
    },
    hasTag(tag) {
      return !!(this.annotation && Array.isArray(this.annotation.tags) && this.annotation.tags.includes(tag));
    },
    toggleTag(tag) {
      this.$store.commit("annotations/toggleTag", {
        seatIndex: this.targetSeatIndex,
        tag
      });
    },
    async inviteToCabin() {
      if (!this.targetPlayer || !this.roomId) return;
      // Pick caller's current cabin if already in one; otherwise choose first empty cabin (or cabin-1)
      let chosen = (this.inVoice && this.myChannel && this.myChannel.startsWith("cabin-")) ? this.myChannel : "";
      if (!chosen) {
        const cabins = ["cabin-1", "cabin-2", "cabin-3", "cabin-4"];
        const occupied = new Set((this.peers || []).map(p => p && p.channel));
        chosen = cabins.find(c => !occupied.has(c)) || "cabin-1";
      }
      try {
        await voiceService.joinChannel({
          roomId: this.roomId,
          channel: chosen,
          name: apiService.displayName || "",
          seatNumber: this.seatIndex > 0 ? this.seatIndex : 0,
          isDM: this.isDM
        });
      } catch (_e) {
        // Still send the cabin invite + open whisper chat even if mic wasn't granted yet
      }
      voiceService.sendCabinInvite(this.roomId, this.targetPlayer.id, chosen);
      const cabinNum = chosen.replace("cabin-", "");
      this.$store.commit("chat/setActiveChannel", "whisper");
      this.$store.commit("chat/setActiveWhisperTarget", this.targetSeatIndex);
      this.$store.commit("ui/showToast", {
        message: `已邀请 ${this.targetSeatIndex}号 进入「${cabinNum}号小黑屋」`,
        type: "info"
      });
      this.close();
    },
    async openTakeoverPicker() {
      const reqId = ++this.spectatorReqSeq;
      this.mode = "takeover";
      this.loadingSpectators = true;
      this.spectatorsError = "";
      try {
        const info = await apiService.getRoomManageInfo(this.roomId);
        if (reqId !== this.spectatorReqSeq) return;
        this.spectators = (info && Array.isArray(info.online_spectators)) ? info.online_spectators : [];
        if (info && Array.isArray(info.proxy_user_ids)) {
          this.$store.commit("setProxyUserIds", info.proxy_user_ids);
        }
      } catch (e) {
        if (reqId !== this.spectatorReqSeq) return;
        this.spectators = [];
        this.spectatorsError = ((e && e.message) ? String(e.message).replace(/^API error \d+:\s*/i, "") : "") || "读取在线观战列表失败";
      } finally {
        if (reqId === this.spectatorReqSeq) {
          this.loadingSpectators = false;
        }
      }
    },
    async confirmTakeover(spectator) {
      if (!this.targetPlayer || !spectator || this.takeoverBusy) return;
      this.takeoverBusy = true;
      try {
        await apiService.takeoverBot(this.roomId, this.targetPlayer.id, spectator.user_id, spectator.name);
        this.close();
      } catch (e) {
        this.$store.commit("ui/showToast", {
          message: (e && e.message) || "分配接管失败",
          type: "error"
        });
      } finally {
        this.takeoverBusy = false;
      }
    },
    async toggleTargetProxy() {
      if (!this.targetPlayer || this.proxyBusy) return;
      this.proxyBusy = true;
      try {
        const res = await apiService.togglePlayerProxy(this.roomId, this.targetPlayer.id, !this.isTargetProxied);
        if (res && Array.isArray(res.proxy_user_ids)) {
          this.$store.commit("setProxyUserIds", res.proxy_user_ids);
        }
        this.close();
      } catch (e) {
        this.$store.commit("ui/showToast", {
          message: (e && e.message) || "切换托管失败",
          type: "error"
        });
      } finally {
        this.proxyBusy = false;
      }
    },
    nominate() {
      this.$store.dispatch("nominate", this.targetSeatIndex);
      this.close();
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.action-sheet-overlay {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background: rgba(0, 0, 0, 0.55);
  display: flex;
  align-items: flex-end;
  justify-content: center;
  z-index: 160;
}

.action-sheet {
  width: 100%;
  max-width: 420px;
  max-height: 82dvh;
  background: rgba(20, 20, 30, 0.97);
  border-top-left-radius: 20px;
  border-top-right-radius: 20px;
  padding: 12px 20px calc(28px + env(safe-area-inset-bottom, 0px));
  border-top: 2px solid rgba(255, 255, 255, 0.15);
  overflow-y: auto;
  -webkit-overflow-scrolling: touch;

  &__handle {
    width: 40px;
    height: 4px;
    background: rgba(255, 255, 255, 0.2);
    border-radius: 2px;
    margin: 0 auto 12px;
    cursor: pointer;
  }

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 12px;
  }

  &__player-info {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  &__seat {
    font-size: 1.1rem;
    font-weight: bold;
    font-family: PiratesBay, sans-serif;
  }

  &__status {
    font-size: 0.75rem;
    opacity: 0.5;

    &.dead {
      color: $demon;
      opacity: 0.8;
    }
  }

  &__close-btn {
    background: none;
    border: none;
    color: white;
    font-size: 1.1rem;
    cursor: pointer;
    opacity: 0.5;
    padding: 4px;

    &:hover { opacity: 1; }
  }

  &__current {
    background: rgba(255, 255, 255, 0.05);
    border-radius: 8px;
    padding: 8px 12px;
    margin-bottom: 12px;
    font-size: 0.8rem;
  }

  &__current-label {
    opacity: 0.7;
  }

  &__current-note {
    display: block;
    margin-top: 4px;
    opacity: 0.5;
    font-style: italic;
  }

  &__actions {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  &__action {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 14px 16px;
    border: none;
    border-radius: 10px;
    background: rgba(255, 255, 255, 0.06);
    color: white;
    font-size: 0.9rem;
    cursor: pointer;
    transition: all 200ms;
    text-align: left;

    &:hover {
      background: rgba(255, 255, 255, 0.1);
    }

    &:active {
      transform: scale(0.98);
    }

    svg {
      width: 18px;
      opacity: 0.6;
    }

    &.nominate {
      color: $demon;
      svg { color: $demon; opacity: 0.8; }
    }

    &.cabin {
      color: #a7d4ff;
      border-color: rgba($townsfolk, 0.35);
      background: rgba($townsfolk, 0.12);
      svg { color: #7ec0ff; opacity: 0.9; }
    }

    &.manage {
      color: #ffe399;
      border-color: rgba($fabled, 0.38);
      background: rgba($fabled, 0.1);
      svg { color: $fabled; opacity: 0.9; }
    }

    &.clear {
      opacity: 0.5;
      font-size: 0.8rem;
    }
  }

  &__tags {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-bottom: 12px;
  }

  &__tag {
    padding: 4px 10px;
    border-radius: 999px;
    border: 1px solid rgba(255, 255, 255, 0.18);
    background: rgba(255, 255, 255, 0.05);
    color: rgba(255, 255, 255, 0.78);
    font-size: 0.74rem;
    cursor: pointer;

    &.active {
      border-color: $townsfolk;
      background: rgba($townsfolk, 0.28);
      color: #fff;
      font-weight: 600;
    }
  }

  &__takeover-hint {
    font-size: 0.78rem;
    opacity: 0.75;
    line-height: 1.45;
    margin: 4px 0 12px;
  }

  &__takeover-empty {
    font-size: 0.78rem;
    opacity: 0.6;
    text-align: center;
    padding: 18px 8px;
    background: rgba(255, 255, 255, 0.04);
    border-radius: 10px;
  }

  &__takeover-error {
    font-size: 0.78rem;
    color: #fca5a5;
    text-align: center;
    padding: 16px 10px;
    background: rgba(239, 68, 68, 0.12);
    border: 1px solid rgba(239, 68, 68, 0.3);
    border-radius: 10px;
    line-height: 1.45;
  }

  &__takeover-refresh {
    margin-top: 10px;
    padding: 6px 14px;
    font-size: 0.76rem;
    color: rgba(255, 255, 255, 0.9);
    background: rgba(255, 255, 255, 0.08);
    border: 1px solid rgba(255, 255, 255, 0.22);
    border-radius: 999px;
    cursor: pointer;
    align-self: center;

    &:active {
      background: rgba(255, 255, 255, 0.16);
    }
  }

  &__spectator-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  &__back {
    background: none;
    border: none;
    color: rgba(255, 255, 255, 0.5);
    font-size: 0.8rem;
    cursor: pointer;
    padding: 4px 0;
    margin-bottom: 8px;

    &:hover { color: white; }
  }

  &__note-input {
    width: 100%;
    background: rgba(255, 255, 255, 0.08);
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 8px;
    padding: 12px;
    color: white;
    font-size: 0.85rem;
    resize: none;
    outline: none;
    font-family: inherit;
    margin-bottom: 12px;

    &:focus {
      border-color: $townsfolk;
    }

    &::placeholder {
      color: rgba(255, 255, 255, 0.2);
    }
  }

  &__save-btn {
    width: 100%;
    font-size: 0.9rem;
  }
}

.slide-up-enter-active,
.slide-up-leave-active {
  transition: opacity 200ms, transform 300ms ease-out;
  .action-sheet {
    transition: transform 300ms ease-out;
  }
}
.slide-up-enter,
.slide-up-leave-to {
  opacity: 0;
  .action-sheet {
    transform: translateY(100%);
  }
}
</style>
