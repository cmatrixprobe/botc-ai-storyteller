<!-- LobbyScreen 大厅：房间码、座位格、游戏配置
  [IN]  LobbyPlayerGrid（座位格）
  [IN]  EditionPicker（剧本选择）
  [OUT] App.vue（屏幕路由）
  [POS] 游戏开始前的等待与配置画面 -->
<template>
  <div class="lobby-screen">
    <!-- Room code & QR invite display -->
    <div class="lobby-screen__room-info">
      <div class="lobby-screen__room-code">
        <span class="lobby-screen__room-label">{{ $t('lobby.roomCode') }}:</span>
        <span class="lobby-screen__room-value" :title="roomId">{{ shortRoomId }}</span>
      </div>
      <div class="lobby-screen__invite-actions">
        <button
          class="lobby-screen__copy-btn"
          @click="copyRoomId"
        >
          <font-awesome-icon icon="copy" />
          {{ copyLabel }}
        </button>
        <button
          class="lobby-screen__copy-btn"
          @click="showQR = !showQR"
        >
          <font-awesome-icon icon="link" />
          {{ showQR ? '收起二维码' : '扫码进房' }}
        </button>
      </div>
      <div v-if="showQR && qrDataUrl" class="lobby-screen__qr-box">
        <img :src="qrDataUrl" alt="扫码进房" class="lobby-screen__qr-img" />
        <div class="lobby-screen__qr-url">{{ inviteUrl }}</div>
      </div>
    </div>

    <!-- Nickname quick editor -->
    <div class="lobby-screen__nickname-row">
      <input
        class="lobby-screen__nickname-input"
        v-model="myNickname"
        @keydown.enter="saveNickname"
        placeholder="设置你的昵称..."
        maxlength="20"
      />
      <button class="lobby-screen__copy-btn" @click="saveNickname">
        {{ nicknameSaved ? '已保存' : '改昵称' }}
      </button>
    </div>

    <!-- Status message -->
    <div class="lobby-screen__status">
      <p v-if="!isSeated" class="lobby-screen__hint pulse">
        {{ $t('lobby.clickToSeat') }}
      </p>
      <p v-else-if="!isRoomOwner" class="lobby-screen__hint pulse">
        {{ $t('lobby.waitingForStart') }}
      </p>
    </div>

    <!-- Seat grid -->
    <LobbyPlayerGrid
      @seat-down="seatDown"
      @leave-seat="confirmLeaveSeat"
      @kick-player="kickPlayer"
    />

    <!-- Spectator count -->
    <div class="lobby-screen__spectators" v-if="spectatorCount > 0">
      {{ $t('lobby.spectators', { count: spectatorCount }) }}
    </div>

    <!-- Room Owner: Game config -->
    <div class="lobby-screen__config" v-if="isRoomOwner">
      <!-- Seat count adjuster -->
      <div class="lobby-screen__seat-count">
        <span class="lobby-screen__divider">{{ $t('lobby.seatCount') }}</span>
        <div class="lobby-screen__counter">
          <button
            class="lobby-screen__counter-btn"
            :class="{ disabled: seatCount <= 5 }"
            @click="adjustSeatCount(-1)"
          >-</button>
          <span class="lobby-screen__counter-value">{{ seatCount }}</span>
          <button
            class="lobby-screen__counter-btn"
            :class="{ disabled: seatCount >= 15 }"
            @click="adjustSeatCount(1)"
          >+</button>
        </div>
      </div>

      <div class="lobby-screen__divider">{{ $t('lobby.edition') }}</div>
      <EditionPicker @change="onEditionChange" />

      <div class="lobby-screen__team-preview" v-if="teamPreview">
        <span class="lobby-screen__divider">{{ $t('lobby.expectedTeams') }}</span>
        <p class="lobby-screen__teams">{{ teamPreview }}</p>
      </div>

      <!-- Add bots controls -->
      <div class="lobby-screen__bot-actions">
        <button
          class="button lobby-screen__bot-btn"
          :class="{ disabled: addingBots || remainingSeats <= 0 }"
          @click="addBots(1)"
        >
          <font-awesome-icon :icon="addingBots ? 'spinner' : 'plus-circle'" :spin="addingBots" />
          +1 机器人
        </button>
        <button
          class="button lobby-screen__bot-btn"
          :class="{ disabled: addingBots || remainingSeats <= 0 }"
          @click="addBots(remainingSeats)"
        >
          <font-awesome-icon :icon="addingBots ? 'spinner' : 'users'" :spin="addingBots" />
          一键补满 ({{ remainingSeats }})
        </button>
      </div>

      <button
        class="button townsfolk lobby-screen__start-btn"
        :class="{ disabled: !canStart || starting }"
        @click="startGame"
      >
        <font-awesome-icon :icon="starting ? 'spinner' : 'dice'" :spin="starting" />
        {{ starting ? $t('lobby.startingGame') : $t('lobby.startGame') }}
      </button>
      <p class="lobby-screen__min-players" v-if="!canStart">
        {{ $t('lobby.minPlayers') }}
      </p>
    </div>

    <!-- Bottom action -->
    <div class="lobby-screen__bottom-actions">
      <button
        v-if="isSeated"
        class="button lobby-screen__action-btn"
        @click="confirmLeaveSeat"
      >
        {{ $t('lobby.leaveSeat') }}
      </button>
      <button
        class="button lobby-screen__action-btn"
        @click="confirmLeaveRoom"
      >
        {{ $t('lobby.leaveRoom') }}
      </button>
    </div>
  </div>
</template>

<script>
import { mapState, mapGetters } from "vuex";
import QRCode from "qrcode";
import LobbyPlayerGrid from "./LobbyPlayerGrid";
import EditionPicker from "./EditionPicker";
import apiService from "../services/ApiService";

export default {
  name: "LobbyScreen",
  components: { LobbyPlayerGrid, EditionPicker },
  data() {
    return {
      spectatorCount: 0,
      copyLabel: this.$t('lobby.copyLink'),
      copyTimer: null,
      starting: false,
      addingBots: false,
      showQR: true,
      lanHost: "",
      qrDataUrl: "",
      myNickname: apiService.displayName || "",
      nicknameSaved: false
    };
  },
  computed: {
    ...mapState(["roomId", "isRoomOwner", "seatIndex", "edition", "seatCount"]),
    ...mapGetters(["isSeated"]),
    ...mapGetters("players", ["playerCount"]),
    inviteUrl() {
      const proto = window.location.protocol;
      const port = window.location.port ? `:${window.location.port}` : '';
      const host = this.lanHost || window.location.hostname;
      return `${proto}//${host}${port}/#${this.roomId}`;
    },
    shortRoomId() {
      if (!this.roomId) return '';
      return this.roomId.length > 8 ? this.roomId.substr(0, 8) + '...' : this.roomId;
    },
    canStart() {
      return this.playerCount >= 5;
    },
    remainingSeats() {
      return Math.max(0, Math.min(14, this.seatCount - this.playerCount));
    },
    teamPreview() {
      if (!this.edition) return '';
      const count = this.playerCount || this.seatCount;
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
      if (!cfg) return '';
      return `${cfg.t}${this.$t('teams.townsfolk')} ${cfg.o}${this.$t('teams.outsider')} ${cfg.m}${this.$t('teams.minion')} ${cfg.d}${this.$t('teams.demon')}`;
    }
  },
  mounted() {
    this.resolveLanAndQR();
  },
  watch: {
    roomId() {
      this.generateQR();
    }
  },
  methods: {
    async resolveLanAndQR() {
      const curHost = window.location.hostname;
      if (curHost === 'localhost' || curHost === '127.0.0.1') {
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
          color: { dark: '#111118', light: '#ffffff' }
        });
      } catch (_e) {
        this.qrDataUrl = '';
      }
    },
    saveNickname() {
      const name = (this.myNickname || '').trim();
      if (!name) return;
      apiService.setDisplayName(name);
      this.$store.commit('sendCommand', {
        type: 'set_name',
        data: { name }
      });
      this.nicknameSaved = true;
      setTimeout(() => { this.nicknameSaved = false; }, 1800);
    },
    kickPlayer(userId) {
      if (!this.isRoomOwner || !userId) return;
      this.$store.commit('sendCommand', {
        type: 'kick_player',
        data: { user_id: userId }
      });
    },
    seatDown(seatIndex) {
      if (this.isSeated) return;
      this.$store.dispatch("seatDown", seatIndex);
    },
    confirmLeaveSeat() {
      this.$store.commit("ui/openModal", {
        modal: "confirm",
        data: {
          message: this.$t("confirm.leaveSeat"),
          onConfirm: () => {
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
      try {
        await apiService.addBots(this.roomId, count);
      } catch (e) {
        this.$store.commit("ui/showToast", {
          message: e.message || "添加机器人失败",
          type: "error"
        });
      } finally {
        this.addingBots = false;
      }
    },
    startGame() {
      if (!this.canStart || this.starting) return;
      this.starting = true;
      this.$store.dispatch("startGame");
      this._startingTimer = setTimeout(() => { this.starting = false; }, 20000);
    },
    onEditionChange(ed) {
      // Send to backend
      this.$store.dispatch("updateRoomSettings", { edition: ed.id });
    },
    adjustSeatCount(delta) {
      const newCount = this.seatCount + delta;
      if (newCount < 5 || newCount > 15) return;
      this.$store.commit("setSeatCount", newCount);
      // Send to backend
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
      // Show feedback
      this.copyLabel = this.$t('toast.copied');
      clearTimeout(this.copyTimer);
      this.copyTimer = setTimeout(() => {
        this.copyLabel = this.$t('lobby.copyLink');
      }, 2000);
    }
  },
  beforeDestroy() { clearTimeout(this.copyTimer); clearTimeout(this._startingTimer); }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.lobby-screen {
  padding: 20px 16px;
  max-width: 480px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 20px;
  min-height: 100%;

  &__room-info {
    text-align: center;
  }
  &__room-code {
    margin-bottom: 8px;
  }

  &__room-label {
    font-size: 0.8rem;
    opacity: 0.5;
  }
  &__room-value {
    font-family: monospace;
    font-size: 1.4rem;
    letter-spacing: 4px;
    margin-left: 8px;
    font-weight: bold;
  }

  &__invite-actions {
    display: flex;
    justify-content: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  &__qr-box {
    margin: 12px auto 0;
    padding: 10px;
    border-radius: 12px;
    background: rgba(0, 0, 0, 0.45);
    border: 1px solid rgba(255, 255, 255, 0.14);
    display: inline-flex;
    flex-direction: column;
    align-items: center;
    gap: 6px;
  }

  &__qr-img {
    width: 148px;
    height: 148px;
    border-radius: 8px;
    display: block;
  }

  &__qr-url {
    font-family: monospace;
    font-size: 0.7rem;
    opacity: 0.7;
    word-break: break-all;
  }

  &__nickname-row {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    max-width: 280px;
    width: 100%;
    margin: 0 auto;
  }

  &__nickname-input {
    flex: 1;
    min-width: 0;
    background: rgba(255, 255, 255, 0.07);
    border: 1px solid rgba(255, 255, 255, 0.2);
    border-radius: 6px;
    padding: 6px 10px;
    color: #fff;
    font-size: 0.8rem;
    outline: none;

    &:focus {
      border-color: $townsfolk;
    }
  }

  &__copy-btn {
    background: none;
    border: 1px solid rgba(255, 255, 255, 0.2);
    border-radius: 6px;
    color: white;
    padding: 6px 12px;
    font-size: 0.75rem;
    cursor: pointer;
    transition: all 200ms;
    display: inline-flex;
    align-items: center;
    gap: 6px;

    &:hover {
      border-color: rgba(255, 255, 255, 0.4);
    }

    &:active {
      transform: scale(0.95);
    }
  }

  &__status {
    text-align: center;
  }
  &__hint {
    font-size: 0.85rem;
    opacity: 0.6;
    margin: 0;

    &.pulse {
      animation: lobby-pulse 2s ease-in-out infinite;
    }
  }

  &__spectators {
    text-align: center;
    font-size: 0.75rem;
    opacity: 0.4;
  }
  &__config {
    display: flex;
    flex-direction: column;
    gap: 16px;
    align-items: center;
  }

  &__divider {
    font-size: 0.75rem;
    opacity: 0.4;
    text-transform: uppercase;
    letter-spacing: 2px;
    text-align: center;
  }

  &__seat-count {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
  }
  &__counter {
    display: flex;
    align-items: center;
    gap: 16px;
  }

  &__counter-btn {
    width: 36px;
    height: 36px;
    border: 2px solid rgba(255, 255, 255, 0.3);
    border-radius: 50%;
    background: rgba(255, 255, 255, 0.05);
    color: white;
    font-size: 1.2rem;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    transition: all 200ms;

    &:hover:not(.disabled) {
      border-color: $townsfolk;
      background: rgba($townsfolk, 0.1);
    }

    &:active:not(.disabled) {
      transform: scale(0.9);
    }

    &.disabled {
      opacity: 0.3;
      cursor: default;
    }
  }

  &__counter-value {
    font-size: 1.4rem;
    font-weight: bold;
    min-width: 30px;
    text-align: center;
  }
  &__team-preview {
    text-align: center;
  }

  &__teams {
    font-size: 0.8rem;
    opacity: 0.7;
    margin: 4px 0 0;
  }
  &__bot-actions {
    display: flex;
    gap: 10px;
    width: 100%;
    max-width: 280px;
  }

  &__bot-btn {
    flex: 1;
    font-size: 0.85rem;
    padding: 6px 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
  }

  &__start-btn {
    width: 100%;
    max-width: 280px;
    font-size: 1rem;
    padding: 6px 0;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
  }

  &__min-players {
    font-size: 0.7rem;
    opacity: 0.4;
    text-align: center;
    margin: 0;
  }
  &__bottom-actions {
    display: flex;
    flex-direction: column;
    gap: 8px;
    align-items: center;
    padding-top: 12px;
    margin-top: auto;
  }

  &__action-btn {
    width: 100%;
    max-width: 280px;
    font-size: 0.85rem;
  }
}
@keyframes lobby-pulse {
  0%, 100% { opacity: 0.6; }
  50% { opacity: 0.3; }
}
</style>
