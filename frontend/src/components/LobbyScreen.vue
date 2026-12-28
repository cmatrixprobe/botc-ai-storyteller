<!-- LobbyScreen 大厅：三段式卡片布局（房间邀请 / 主持与座位 / 剧本与开局）
  [IN]  LobbyPlayerGrid（座位格）
  [IN]  EditionPicker（剧本选择）
  [OUT] App.vue（屏幕路由）
  [POS] 游戏开始前的等待与配置画面 -->
<template>
  <div class="lobby-screen">
    <!-- WeChat anti-accidental-close tip -->
    <div v-if="showWechatTip" class="lobby-wechat-tip">
      <span>💡 微信内防误关：点右上角「···」选<strong>浮窗</strong>或<strong>在默认浏览器打开</strong>，切出回消息不丢房间</span>
      <button class="lobby-wechat-tip__close" @click="showWechatTip = false" aria-label="关闭提示">×</button>
    </div>

    <!-- Card 1: Room code, invite QR, nickname -->
    <section class="lobby-card">
      <div class="lobby-row">
        <div class="lobby-room-code">
          <span class="lobby-label">{{ $t('lobby.roomCode') }}</span>
          <span class="lobby-code-val" :title="roomId">{{ shortRoomId }}</span>
        </div>
        <div class="lobby-btn-group">
          <button class="lobby-pill-btn" @click="copyRoomId">
            <font-awesome-icon icon="copy" />
            <span>{{ copyLabel }}</span>
          </button>
          <button class="lobby-pill-btn" :class="{ active: showQR }" @click="showQR = !showQR">
            <font-awesome-icon icon="link" />
            <span>{{ showQR ? '收起码' : '二维码' }}</span>
          </button>
        </div>
      </div>

      <div v-if="showQR && qrDataUrl" class="lobby-qr-box">
        <img :src="qrDataUrl" alt="扫码进房" class="lobby-qr-img" />
        <div class="lobby-qr-url">{{ inviteUrl }}</div>
        <div v-if="inviteToken" class="lobby-qr-tip">扫码或打开链接免输入访问口令，直接进房</div>
      </div>

      <div class="lobby-divider-line"></div>

      <div class="lobby-nick-row">
        <span class="lobby-label">我的昵称</span>
        <input
          class="lobby-nick-input"
          v-model="myNickname"
          @keydown.enter="saveNickname"
          @blur="saveNickname"
          placeholder="输入昵称（可选）"
          maxlength="20"
        />
        <button class="lobby-pill-btn" @click="saveNickname">
          {{ nicknameSaved ? '已保存' : '保存' }}
        </button>
      </div>
    </section>

    <!-- Card 2: Host mode + Seat Grid + Seat Count & Bot Controls -->
    <section class="lobby-card">
      <div class="lobby-row">
        <div class="lobby-dm-info">
          <span class="lobby-dm-badge" :class="dmUserId ? 'is-human' : 'is-ai'">
            {{ dmUserId ? '真人说书人' : 'AI 自动主持' }}
          </span>
          <span class="lobby-dm-desc">
            {{ dmUserId ? (dmName || '说书人') : '全员下场玩' }}
          </span>
        </div>
        <button v-if="!dmUserId" class="lobby-pill-btn" @click="claimDM">
          我当说书人
        </button>
        <button v-else-if="isDM" class="lobby-pill-btn" @click="leaveDM">
          回座位玩
        </button>
      </div>

      <p v-if="statusHint" class="lobby-hint" :class="{ pulse: !isDM }">
        {{ statusHint }}
      </p>

      <LobbyPlayerGrid
        @seat-down="seatDown"
        @leave-seat="confirmLeaveSeat"
        @kick-player="kickPlayer"
        @transfer-owner="confirmTransferOwner"
      />

      <div class="lobby-spectators" v-if="spectatorCount > 0">
        {{ $t('lobby.spectators', { count: spectatorCount }) }}
      </div>

      <template v-if="canManageRoom">
        <div class="lobby-divider-line"></div>
        <div class="lobby-row">
          <div class="lobby-counter">
            <span class="lobby-label">人数</span>
            <button
              class="lobby-counter-btn"
              :disabled="seatCount <= 5"
              @click="adjustSeatCount(-1)"
              :title="seatCount <= playerCount ? '请先踢出多余玩家再调小人数上限' : ''"
            >−</button>
            <span class="lobby-counter-val">{{ seatCount }}</span>
            <button
              class="lobby-counter-btn"
              :disabled="seatCount >= 15"
              @click="adjustSeatCount(1)"
            >+</button>
          </div>
          <div class="lobby-btn-group">
            <button
              class="lobby-pill-btn"
              :disabled="playerCount < 2"
              @click="shuffleSeats"
              title="随机打乱所有玩家座位顺序"
            >
              <font-awesome-icon icon="dice" />
              <span>洗座位</span>
            </button>
            <button
              class="lobby-pill-btn"
              :disabled="addingBots || remainingSeats <= 0"
              @click="addBots(1)"
            >
              <font-awesome-icon :icon="addingBots ? 'spinner' : 'plus-circle'" :spin="addingBots" />
              <span>+1 机器人</span>
            </button>
            <button
              class="lobby-pill-btn"
              :disabled="addingBots || remainingSeats <= 0"
              @click="addBots(remainingSeats)"
            >
              <font-awesome-icon :icon="addingBots ? 'spinner' : 'users'" :spin="addingBots" />
              <span>补满 ({{ remainingSeats }})</span>
            </button>
          </div>
        </div>
      </template>
    </section>

    <!-- Card 3: Edition Picker + Team Preview + Start Game (Owner / DM) -->
    <section class="lobby-card" v-if="canManageRoom">
      <div class="lobby-row lobby-row--tight">
        <div class="lobby-edition-head">
          <span class="lobby-section-title">选择剧本</span>
          <span class="lobby-teams" v-if="teamPreview">{{ teamPreview }}</span>
        </div>
        <button
          class="lobby-pill-btn lobby-pill-btn--compact"
          :class="{ active: customRoles.length > 0 }"
          @click="showCustomRoles = true"
        >
          <font-awesome-icon icon="sliders-h" />
          <span>{{ customRoles.length > 0 ? `自选 (${customRoles.length})` : '自选板子' }}</span>
        </button>
      </div>

      <EditionPicker @change="onEditionChange" />

      <div class="lobby-divider-line"></div>

      <!-- Discussion Timer (compact single-row layout for mobile) -->
      <div class="lobby-timer-row">
        <span class="lobby-label">讨论计时</span>
        <div class="lobby-timer-group">
          <button
            v-for="opt in timerOptions"
            :key="opt.sec"
            class="lobby-pill-btn lobby-timer-pill"
            :class="{ active: discussionDurationSec === opt.sec }"
            @click="setDiscussionTimerOption(opt.sec)"
          >{{ opt.label }}</button>
        </div>
      </div>
      <p v-if="discussionDurationSec === -1" class="lobby-timer-note">
        动态计时：每天按存活人数 × 1 分钟自动递减（最少 3 分，最多 15 分）
      </p>

      <CustomRolesModal v-if="showCustomRoles" @close="showCustomRoles = false" />

      <button
        class="button townsfolk lobby-start-btn"
        :class="{ disabled: !canStart || starting }"
        :disabled="!canStart || starting"
        @click="startGame"
      >
        <font-awesome-icon :icon="starting ? 'spinner' : 'dice'" :spin="starting" />
        {{ starting ? $t('lobby.startingGame') : $t('lobby.startGame') }}
      </button>
      <p class="lobby-min-tip" v-if="!canStart">
        {{ $t('lobby.minPlayers') }}
      </p>
    </section>

    <!-- Bottom actions (native .button style) -->
    <div class="lobby-footer">
      <button v-if="isSeated" class="button lobby-footer-btn" @click="confirmLeaveSeat">
        {{ $t('lobby.leaveSeat') }}
      </button>
      <button class="button lobby-footer-btn" @click="confirmLeaveRoom">
        {{ $t('lobby.leaveRoom') }}
      </button>
      <button
        v-if="canManageRoom"
        class="button demon lobby-footer-btn"
        :class="{ disabled: destroying }"
        :disabled="destroying"
        @click="confirmDestroyRoom"
      >
        {{ destroying ? '销毁中...' : '销毁房间' }}
      </button>
    </div>
  </div>
</template>

<script>
import { mapState, mapGetters } from "vuex";
import QRCode from "qrcode";
import LobbyPlayerGrid from "./LobbyPlayerGrid";
import EditionPicker from "./EditionPicker";
import CustomRolesModal from "./CustomRolesModal";
import apiService from "../services/ApiService";
import { syncRoomState } from "../store/plugins/ws_state_sync";

export default {
  name: "LobbyScreen",
  components: { LobbyPlayerGrid, EditionPicker, CustomRolesModal },
  data() {
    return {
      spectatorCount: 0,
      copyLabel: "复制链接",
      copyTimer: null,
      starting: false,
      destroying: false,
      addingBots: false,
      showQR: false,
      showCustomRoles: false,
      showWechatTip: typeof navigator !== "undefined" && /MicroMessenger/i.test(navigator.userAgent || ""),
      timerOptions: [
        { sec: 0, label: "不限" },
        { sec: -1, label: "动态" },
        { sec: 300, label: "5分" },
        { sec: 480, label: "8分" },
        { sec: 720, label: "12分" }
      ],
      lanHost: "",
      qrDataUrl: "",
      myNickname: apiService.displayName || "",
      nicknameSaved: false,
      lobbySyncTimer: null,
      explicitlyLeftSeat: false
    };
  },
  computed: {
    ...mapState(["roomId", "inviteToken", "isRoomOwner", "isDM", "dmUserId", "dmName", "seatIndex", "edition", "seatCount", "discussionDurationSec", "customRoles"]),
    ...mapGetters(["isSeated"]),
    ...mapGetters("players", ["playerCount"]),
    canManageRoom() {
      return this.isRoomOwner || this.isDM;
    },
    statusHint() {
      if (this.isDM) return "你是真人说书人（不占座位），开局后进入完整魔典。";
      if (!this.isSeated) return this.$t("lobby.clickToSeat");
      if (!this.canManageRoom) return this.$t("lobby.waitingForStart");
      return "";
    },
    inviteUrl() {
      const proto = window.location.protocol;
      const port = window.location.port ? `:${window.location.port}` : "";
      const host = this.lanHost || window.location.hostname;
      const base = `${proto}//${host}${port}/#${this.roomId}`;
      return this.inviteToken ? `${base}?inv=${encodeURIComponent(this.inviteToken)}` : base;
    },
    shortRoomId() {
      if (!this.roomId) return "";
      return this.roomId.length > 8 ? this.roomId.substr(0, 8) + "..." : this.roomId;
    },
    canStart() {
      return this.playerCount >= 5;
    },
    remainingSeats() {
      return Math.max(0, Math.min(14, this.seatCount - this.playerCount));
    },
    teamPreview() {
      if (!this.edition) return "";
      const count = Math.max(5, Math.min(15, Math.max(this.playerCount || 0, this.seatCount || 7)));
      const configs = {
        5: { t: 3, o: 0, m: 1, d: 1 },
        6: { t: 3, o: 1, m: 1, d: 1 },
        7: { t: 5, o: 0, m: 1, d: 1 },
        8: { t: 5, o: 1, m: 1, d: 1 },
        9: { t: 5, o: 2, m: 1, d: 1 },
        10: { t: 7, o: 0, m: 2, d: 1 },
        11: { t: 7, o: 1, m: 2, d: 1 },
        12: { t: 7, o: 2, m: 2, d: 1 },
        13: { t: 9, o: 0, m: 3, d: 1 },
        14: { t: 9, o: 1, m: 3, d: 1 },
        15: { t: 9, o: 2, m: 3, d: 1 }
      };
      const cfg = configs[count];
      if (!cfg) return "";
      return `${cfg.t}镇 · ${cfg.o}外 · ${cfg.m}爪 · ${cfg.d}魔`;
    }
  },
  mounted() {
    this.resolveLanAndQR();
    // Lightweight lobby sync heartbeat so phone/desktop players never miss each other if iOS froze WS
    this.lobbySyncTimer = setInterval(() => {
      const targetRid = this.roomId;
      if (!targetRid) return;
      apiService.getRoomState(targetRid).then(st => {
        if (!st || this.$store.state.roomId !== targetRid) return;
        syncRoomState(st, this.$store);
        // If this player joined the room via REST but iOS dropped the initial WS 'join' frame, retry join once
        const seatedInServer = st.players && st.players[apiService.userId];
        if (st.phase === "lobby" && !this.isDM && !this.explicitlyLeftSeat && !seatedInServer) {
          this.$store.commit("sendCommand", {
            type: "join",
            data: { name: apiService.displayName || "Player" }
          });
        }
      }).catch(() => {});
    }, 3000);
  },
  watch: {
    roomId() {
      this.generateQR();
    },
    inviteToken() {
      this.generateQR();
    }
  },
  methods: {
    async resolveLanAndQR() {
      const curHost = window.location.hostname;
      if (curHost === "localhost" || curHost === "127.0.0.1") {
        try {
          const info = await apiService.getLanInfo();
          if (info && info.primary_ip) {
            this.lanHost = info.primary_ip;
          }
        } catch (_e) { /* keep current host */ }
      }
      await this.generateQR();
    },
    async generateQR() {
      if (!this.roomId) return;
      try {
        this.qrDataUrl = await QRCode.toDataURL(this.inviteUrl, {
          width: 176,
          margin: 2,
          color: { dark: "#111118", light: "#ffffff" }
        });
      } catch (_e) {
        this.qrDataUrl = "";
      }
    },
    saveNickname() {
      const name = (this.myNickname || "").trim();
      if (!name) return;
      apiService.setDisplayName(name);
      this.$store.commit("sendCommand", {
        type: "set_name",
        data: { name }
      });
      this.nicknameSaved = true;
      setTimeout(() => { this.nicknameSaved = false; }, 1800);
    },
    kickPlayer(userId) {
      if (!this.canManageRoom || !userId) return;
      const sendKick = () => {
        this.$store.commit("sendCommand", {
          type: "kick_player",
          data: { user_id: userId }
        });
      };
      // Bots kick immediately; real players prompt to avoid accidental touch taps
      if (String(userId).startsWith("bot-")) {
        sendKick();
        return;
      }
      const pl = (this.$store.state.players.players || []).find(p => p.id === userId);
      const label = (pl && pl.name) ? pl.name : (pl ? `${pl.seatIndex}号玩家` : "该玩家");
      this.$store.commit("ui/openModal", {
        modal: "confirm",
        data: {
          message: `确定要将「${label}」移出当前房间吗？`,
          onConfirm: sendKick
        }
      });
    },
    confirmTransferOwner(userId) {
      if (!this.isRoomOwner || !userId) return;
      const pl = (this.$store.state.players.players || []).find(p => p.id === userId);
      const label = (pl && pl.name) ? `${pl.seatIndex}号 (${pl.name})` : (pl ? `${pl.seatIndex}号玩家` : "该玩家");
      this.$store.commit("ui/openModal", {
        modal: "confirm",
        data: {
          message: `确定要将房主转让给「${label}」吗？`,
          onConfirm: () => {
            this.$store.dispatch("transferOwner", userId);
          }
        }
      });
    },
    confirmDestroyRoom() {
      if (!this.canManageRoom || this.destroying) return;
      this.$store.commit("ui/openModal", {
        modal: "confirm",
        data: {
          message: "确定要销毁当前房间吗？房间内所有玩家将被移出，未完成的对局将无法恢复。",
          onConfirm: async () => {
            this.destroying = true;
            try {
              await this.$store.dispatch("destroyRoom");
            } catch (e) {
              this.$store.commit("ui/showToast", {
                message: (e && e.message) || "销毁房间失败",
                type: "error"
              });
            } finally {
              this.destroying = false;
            }
          }
        }
      });
    },
    claimDM() {
      this.$store.commit("sendCommand", { type: "claim_dm", data: {} });
    },
    leaveDM() {
      this.$store.commit("sendCommand", { type: "leave_dm", data: {} });
    },
    seatDown(seatIndex) {
      if (this.isDM || seatIndex === this.seatIndex) return;
      this.explicitlyLeftSeat = false;
      this.$store.dispatch("seatDown", seatIndex);
    },
    confirmLeaveSeat() {
      this.$store.commit("ui/openModal", {
        modal: "confirm",
        data: {
          message: this.$t("confirm.leaveSeat"),
          onConfirm: () => {
            this.explicitlyLeftSeat = true;
            this.$store.dispatch("leaveSeat");
          }
        }
      });
    },
    confirmLeaveRoom() {
      this.$store.commit("ui/openModal", {
        modal: "confirm",
        data: {
          message: this.$t("confirm.leaveRoom"),
          onConfirm: () => {
            this.$store.dispatch("leaveRoom");
          }
        }
      });
    },
    async addBots(count) {
      if (this.addingBots || !this.roomId || count <= 0) return;
      this.addingBots = true;
      const targetRid = this.roomId;
      try {
        await apiService.addBots(targetRid, count);
        const st = await apiService.getRoomState(targetRid).catch(() => null);
        if (st && this.$store.state.roomId === targetRid) {
          syncRoomState(st, this.$store);
        }
      } catch (e) {
        this.$store.commit("ui/showToast", {
          message: e.message || "添加机器人失败",
          type: "error"
        });
      } finally {
        this.addingBots = false;
      }
    },
    shuffleSeats() {
      if (this.playerCount < 2) return;
      this.$store.dispatch("shuffleSeats");
    },
    startGame() {
      if (!this.canStart || this.starting) return;
      this.starting = true;
      this.$store.dispatch("startGame");
      this._startingTimer = setTimeout(() => { this.starting = false; }, 20000);
    },
    onEditionChange(ed) {
      this.$store.commit("setCustomRoles", []);
      this.$store.dispatch("updateRoomSettings", { edition: ed.id });
    },
    setDiscussionTimerOption(sec) {
      this.$store.commit("setDiscussionDurationSec", sec);
      this.$store.dispatch("updateRoomSettings", { discussion_duration_sec: String(sec) });
    },
    adjustSeatCount(delta) {
      const newCount = this.seatCount + delta;
      if (newCount < 5 || newCount > 15) return;
      if (newCount < this.playerCount) {
        this.$store.commit("ui/showToast", {
          message: `当前已有 ${this.playerCount} 人入座，请先点座位右上角 × 踢出多余玩家/机器人后再减人数`,
          type: "error"
        });
        return;
      }
      this.$store.commit("setSeatCount", newCount);
      this.$store.dispatch("updateRoomSettings", { max_players: String(newCount) });
    },
    async copyRoomId() {
      const inviteUrl = this.inviteUrl;
      try {
        await navigator.clipboard.writeText(inviteUrl);
      } catch (e) {
        const el = document.createElement("textarea");
        el.value = inviteUrl;
        document.body.appendChild(el);
        el.select();
        document.execCommand("copy");
        document.body.removeChild(el);
      }
      this.copyLabel = "已复制";
      clearTimeout(this.copyTimer);
      this.copyTimer = setTimeout(() => {
        this.copyLabel = "复制链接";
      }, 2000);
    }
  },
  beforeDestroy() {
    clearTimeout(this.copyTimer);
    clearTimeout(this._startingTimer);
    clearInterval(this.lobbySyncTimer);
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.lobby-screen {
  padding: 16px 14px 36px;
  max-width: 440px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 100%;
}

.lobby-card {
  background: rgba(20, 20, 30, 0.85);
  border: 2px solid rgba(255, 255, 255, 0.15);
  border-radius: 12px;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.lobby-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;

  &--tight {
    margin-bottom: -2px;
  }
}

.lobby-divider-line {
  height: 1px;
  background: rgba(255, 255, 255, 0.09);
  width: 100%;
}

.lobby-label {
  font-size: 0.74rem;
  opacity: 0.55;
  white-space: nowrap;
}

.lobby-section-title {
  font-size: 0.82rem;
  font-weight: 600;
  color: rgba(255, 255, 255, 0.9);
}

.lobby-room-code {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.lobby-code-val {
  font-family: monospace;
  font-size: 1.35rem;
  font-weight: 700;
  letter-spacing: 3px;
  color: #fff;
}

.lobby-btn-group {
  display: flex;
  align-items: center;
  gap: 6px;
}

.lobby-pill-btn {
  background: rgba(255, 255, 255, 0.07);
  border: 1px solid rgba(255, 255, 255, 0.18);
  border-radius: 8px;
  color: rgba(255, 255, 255, 0.9);
  padding: 5px 10px;
  font-size: 0.74rem;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
  transition: all 160ms;

  &:hover:not(:disabled) {
    border-color: rgba(255, 255, 255, 0.42);
    background: rgba(255, 255, 255, 0.12);
  }

  &.active {
    border-color: $townsfolk;
    background: rgba($townsfolk, 0.2);
    color: #fff;
  }

  &:disabled {
    opacity: 0.35;
    cursor: default;
  }
}

.lobby-qr-box {
  padding: 10px;
  border-radius: 10px;
  background: rgba(0, 0, 0, 0.4);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
}

.lobby-qr-img {
  width: 144px;
  height: 144px;
  border-radius: 8px;
}

.lobby-qr-url {
  font-family: monospace;
  font-size: 0.68rem;
  opacity: 0.65;
  word-break: break-all;
  text-align: center;
}

.lobby-qr-tip {
  font-size: 0.7rem;
  color: $fabled;
  opacity: 0.85;
  text-align: center;
}

.lobby-wechat-tip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 12px;
  border-radius: 10px;
  background: rgba($fabled, 0.14);
  border: 1px solid rgba($fabled, 0.45);
  color: #ffe89e;
  font-size: 0.74rem;
  line-height: 1.45;
  text-align: left;

  &__close {
    background: none;
    border: none;
    color: rgba(255, 255, 255, 0.65);
    font-size: 1rem;
    cursor: pointer;
    padding: 0 4px;
    flex-shrink: 0;
  }
}

.lobby-row--wrap {
  flex-wrap: wrap;
  gap: 8px;
}

.lobby-edition-head {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.lobby-pill-btn--compact {
  padding: 4px 9px;
  font-size: 0.72rem;
}

.lobby-timer-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: nowrap;
}

.lobby-timer-group {
  display: flex;
  align-items: center;
  flex-wrap: nowrap;
  gap: 4px;
  min-width: 0;
}

.lobby-timer-pill {
  padding: 4px 8px;
  font-size: 0.72rem;
  white-space: nowrap;
}

.lobby-timer-note {
  margin: -4px 0 0;
  font-size: 0.72rem;
  color: rgba(142, 193, 255, 0.85);
  text-align: left;
}

.lobby-nick-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.lobby-nick-input {
  flex: 1;
  min-width: 0;
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.16);
  border-radius: 8px;
  padding: 5px 10px;
  color: #fff;
  font-size: 0.8rem;
  outline: none;

  &:focus {
    border-color: $townsfolk;
  }
}

.lobby-dm-info {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 0.78rem;
}

.lobby-dm-badge {
  font-size: 0.68rem;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 999px;

  &.is-ai {
    background: rgba($townsfolk, 0.25);
    color: #8ec1ff;
  }

  &.is-human {
    background: rgba($fabled, 0.2);
    color: $fabled;
  }
}

.lobby-dm-desc {
  opacity: 0.8;
}

.lobby-hint {
  font-size: 0.76rem;
  opacity: 0.65;
  margin: -4px 0 0;
  text-align: center;

  &.pulse {
    animation: lobby-pulse 2s ease-in-out infinite;
  }
}

.lobby-spectators {
  text-align: center;
  font-size: 0.72rem;
  opacity: 0.45;
}

.lobby-counter {
  display: flex;
  align-items: center;
  gap: 8px;
}

.lobby-counter-btn {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  border: 1px solid rgba(255, 255, 255, 0.25);
  background: rgba(255, 255, 255, 0.06);
  color: #fff;
  font-size: 0.95rem;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;

  &:disabled {
    opacity: 0.3;
    cursor: default;
  }
}

.lobby-counter-val {
  font-size: 1rem;
  font-weight: 700;
  min-width: 22px;
  text-align: center;
  font-variant-numeric: tabular-nums;
}

.lobby-teams {
  font-size: 0.74rem;
  opacity: 0.65;
  font-variant-numeric: tabular-nums;
}

.lobby-start-btn {
  width: 100%;
  font-size: 0.96rem;
  padding: 4px 0;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
}

.lobby-min-tip {
  font-size: 0.72rem;
  opacity: 0.5;
  text-align: center;
  margin: -4px 0 0;
}

.lobby-footer {
  display: flex;
  justify-content: center;
  gap: 10px;
  padding-top: 2px;
}

.lobby-footer-btn {
  flex: 1;
  max-width: 160px;
  font-size: 0.82rem;
  padding: 2px 0;
}

@keyframes lobby-pulse {
  0%, 100% { opacity: 0.65; }
  50% { opacity: 0.35; }
}
</style>
