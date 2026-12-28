<!-- HomeScreen 首页：创建/加入房间入口
  [IN]  JoinRoomSheet（房间号输入面板）
  [OUT] App.vue（屏幕路由）
  [POS] 用户进入游戏的第一个画面 -->
<template>
  <div class="home-screen">
    <div class="home-screen__hero">
      <img
        class="home-screen__logo"
        src="/static/apple-icon.png"
        :alt="$t('app.title')"
      />
      <h1 class="home-screen__title">{{ $t('app.title') }}</h1>
      <p class="home-screen__subtitle">{{ $t('app.subtitle') }}</p>
    </div>

    <div class="home-screen__actions">
      <div class="home-screen__nickname-box">
        <input
          class="home-screen__nickname-input"
          v-model="nickname"
          @input="onNicknameInput"
          placeholder="输入你的昵称（可选）"
          maxlength="20"
          autocomplete="off"
        />
      </div>

      <div class="home-screen__nickname-box" v-if="passcodeRequired && !pendingInviteToken">
        <input
          class="home-screen__nickname-input"
          type="password"
          v-model="passcode"
          @input="onPasscodeInput"
          placeholder="输入访问口令（房主设置）"
          maxlength="64"
          autocomplete="off"
        />
      </div>

      <button
        v-if="showTopRecoverable"
        class="button demon home-screen__btn"
        @click="rejoinSavedRoom"
        :class="{ disabled: loading }"
      >
        <font-awesome-icon icon="redo" />
        {{ recoverableLabel }}
      </button>

      <button
        v-if="pendingHashRoom"
        class="button townsfolk home-screen__btn"
        @click="joinInvitedRoom"
        :class="{ disabled: loading }"
      >
        <font-awesome-icon icon="link" />
        进入邀请房间 {{ pendingHashRoom }}
      </button>

      <button
        class="button townsfolk home-screen__btn"
        @click="createRoom"
        :class="{ disabled: loading }"
      >
        <font-awesome-icon icon="plus-circle" />
        {{ $t('home.createRoom') }}
      </button>

      <button
        class="button home-screen__btn"
        @click="showJoinSheet = true"
      >
        <font-awesome-icon icon="link" />
        {{ $t('home.joinRoom') }}
      </button>

      <button
        class="button home-screen__btn"
        @click="showStatsModal = true"
      >
        <font-awesome-icon icon="book-open" />
        {{ statsButtonLabel }}
      </button>

      <button
        v-if="!isStandaloneApp"
        class="button home-screen__btn"
        @click="showInstallModal = true"
      >
        <font-awesome-icon icon="mobile-alt" />
        安装手机 App
      </button>
    </div>

    <!-- Active Rooms Browser (Quick Join / Mid-Game Spectate) -->
    <div class="home-screen__active-rooms" v-if="activeRooms.length > 0">
      <div class="home-screen__active-head">
        <span>当前活跃房间 ({{ activeRooms.length }})</span>
        <button class="home-screen__refresh-link" @click="loadActiveRooms">刷新</button>
      </div>
      <div class="home-screen__room-list">
        <div v-for="rm in activeRooms" :key="rm.room_id" class="home-screen__room-item">
          <div class="home-screen__room-info">
            <strong>#{{ rm.room_id }}</strong>
            <span class="home-screen__room-tag">{{ editionName(rm.edition) }}</span>
            <span class="home-screen__room-meta">
              {{ rm.player_count }}/{{ rm.max_players }}座 · {{ rm.online_count }}人在线 · {{ roomPhaseLabel(rm) }}
            </span>
          </div>
          <button
            class="home-screen__room-go"
            :class="{ 'is-rejoin': isMyActiveRoom(rm), 'is-spectate': !isMyActiveRoom(rm) && rm.can_spectate }"
            :disabled="loading"
            @click="enterActiveRoom(rm)"
          >
            <font-awesome-icon :icon="isMyActiveRoom(rm) ? 'redo' : (rm.can_spectate ? 'eye' : 'door-open')" />
            {{ isMyActiveRoom(rm) ? '回到房间' : (rm.can_spectate ? '观战' : '加入') }}
          </button>
        </div>
      </div>
    </div>

    <!-- Stats Modal -->
    <StatsModal
      v-if="showStatsModal"
      :defaultNickname="nickname"
      @close="closeStatsModal"
    />

    <!-- Install App (PWA + Android APK) Modal -->
    <InstallAppModal
      v-if="showInstallModal"
      @close="showInstallModal = false"
    />

    <!-- Join Room Bottom Sheet (room code + QR scan entry) -->
    <JoinRoomSheet
      v-if="showJoinSheet"
      @close="showJoinSheet = false"
      @join="joinRoom"
      @scan-qr="openQrScanner"
    />

    <!-- In-App Camera / Gallery QR Scanner -->
    <QrScannerModal
      v-if="showQrScanner"
      @close="showQrScanner = false"
      @scanned="onQrScanned"
    />

    <!-- Error toast -->
    <transition name="fade">
      <div class="home-screen__error" v-if="error">
        {{ error }}
      </div>
    </transition>
  </div>
</template>

<script>
import JoinRoomSheet from "./JoinRoomSheet";
import StatsModal from "./StatsModal";
import InstallAppModal from "./InstallAppModal";
import QrScannerModal from "./QrScannerModal";
import apiService, { parseRoomHash } from "../services/ApiService";
import { fetchServerStats, findPlayerInLeaderboard } from "../services/StatsService";

export default {
  name: "HomeScreen",
  components: { JoinRoomSheet, StatsModal, InstallAppModal, QrScannerModal },
  data() {
    const standalone =
      (typeof window !== "undefined" && window.matchMedia && window.matchMedia("(display-mode: standalone)").matches) ||
      (typeof window !== "undefined" && window.navigator && window.navigator.standalone === true) ||
      (typeof navigator !== "undefined" && /BotcAndroidApp/i.test(navigator.userAgent || ""));
    return {
      nickname: apiService.displayName || "",
      passcode: apiService.passcode || "",
      passcodeRequired: false,
      pendingHashRoom: "",
      pendingInviteToken: "",
      recoverableRoom: null,
      showJoinSheet: false,
      showQrScanner: false,
      showStatsModal: false,
      showInstallModal: false,
      isStandaloneApp: !!standalone,
      statsData: null,
      activeRooms: [],
      activeRoomsTimer: null,
      activeRoomsRetryTimers: [],
      onVisibilityRefresh: null,
      passcodeTimer: null,
      loading: false,
      error: ""
    };
  },
  computed: {
    playerId() {
      return this.$store.state.playerId;
    },
    showTopRecoverable() {
      if (!this.recoverableRoom) return false;
      const rid = this.recoverableRoom.roomId;
      return !this.activeRooms.some(rm => rm && rm.room_id === rid);
    },
    recoverableLabel() {
      if (!this.recoverableRoom) return "";
      const r = this.recoverableRoom;
      const phase = r.phase === "lobby"
        ? "等待中"
        : (r.phase === "first_night" || r.phase === "night" ? "夜晚" : "进行中");
      return `回到房间 #${r.roomId}（${phase}）`;
    },
    statsButtonLabel() {
      if (!this.statsData) return "历史战绩";
      const nick = (this.nickname || "").trim();
      const player = findPlayerInLeaderboard(this.statsData, nick);
      if (player) {
        if (player.played === 0 && player.dm_games > 0) {
          return `历史战绩 · 主持 ${player.dm_games} 局`;
        }
        return `历史战绩 · ${player.played}局 ${player.win_rate}%胜率`;
      }
      return "历史战绩";
    }
  },
  watch: {
    playerId(val) {
      if (val) {
        this.loadActiveRooms();
        this.refreshRecoverableRoom();
      }
    }
  },
  async mounted() {
    const parsed = parseRoomHash(window.location.hash);
    if (parsed.roomId) {
      this.pendingHashRoom = parsed.roomId;
      this.pendingInviteToken = parsed.inviteToken;
    }
    const status = await apiService.getAccessStatus();
    this.passcodeRequired = !!(status && status.passcode_required);
    // Load active rooms, recoverable session, and stats in parallel so reopened apps show rooms immediately
    this.loadStatsPreview();
    await Promise.all([
      this.refreshRecoverableRoom(),
      this.loadActiveRooms()
    ]);
    // Fast cold-start retries if network/auth wasn't ready on first paint (avoids waiting 8s for interval)
    if (!this.activeRooms.length) {
      [1200, 3000].forEach(delay => {
        const tid = setTimeout(() => {
          if (!this.activeRooms.length) {
            this.loadActiveRooms();
            this.refreshRecoverableRoom();
          }
        }, delay);
        this.activeRoomsRetryTimers.push(tid);
      });
    }
    this.activeRoomsTimer = setInterval(() => {
      if (typeof document === "undefined" || document.visibilityState === "visible") {
        this.loadActiveRooms();
      }
    }, 8000);
    this.onVisibilityRefresh = () => {
      if (typeof document === "undefined" || document.visibilityState === "visible") {
        this.loadActiveRooms();
        this.refreshRecoverableRoom();
      }
    };
    if (typeof document !== "undefined") {
      document.addEventListener("visibilitychange", this.onVisibilityRefresh);
    }
    if (typeof window !== "undefined") {
      window.addEventListener("online", this.onVisibilityRefresh);
      window.addEventListener("pageshow", this.onVisibilityRefresh);
      window.addEventListener("focus", this.onVisibilityRefresh);
    }
  },
  beforeDestroy() {
    clearTimeout(this.passcodeTimer);
    clearInterval(this.activeRoomsTimer);
    this.activeRoomsRetryTimers.forEach(t => clearTimeout(t));
    this.activeRoomsRetryTimers = [];
    if (this.onVisibilityRefresh) {
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", this.onVisibilityRefresh);
      }
      if (typeof window !== "undefined") {
        window.removeEventListener("online", this.onVisibilityRefresh);
        window.removeEventListener("pageshow", this.onVisibilityRefresh);
        window.removeEventListener("focus", this.onVisibilityRefresh);
      }
    }
  },
  methods: {
    async refreshRecoverableRoom() {
      try {
        this.recoverableRoom = await apiService.checkSavedRoomRecoverable();
      } catch (_e) { /* keep current */ }
    },
    async loadStatsPreview() {
      if (this.passcodeRequired && !this.passcode) {
        this.statsData = null;
        return;
      }
      try {
        this.statsData = await fetchServerStats({ limit: 50 });
      } catch (_e) {
        this.statsData = null;
      }
    },
    closeStatsModal() {
      this.showStatsModal = false;
      this.loadStatsPreview();
    },
    onNicknameInput() {
      apiService.setDisplayName(this.nickname);
    },
    async loadActiveRooms() {
      if (this.passcodeRequired && !this.passcode && !apiService.isAuthenticated) {
        this.activeRooms = [];
        return;
      }
      try {
        const res = await apiService.getActiveRooms();
        this.activeRooms = (res && Array.isArray(res.rooms)) ? res.rooms : [];
      } catch (_e) {
        this.activeRooms = [];
      }
    },
    editionName(ed) {
      const m = { tb: "暗流涌动", bmr: "黯月初升", snv: "梦殒春宵", bc: "残环碎轨", ud: "死无定数", cf: "瓦釜雷鸣" };
      return m[ed] || ed;
    },
    roomPhaseLabel(rm) {
      if (rm.phase === "lobby") return "等待组局";
      if (rm.phase === "first_night") return "首夜进行中";
      if (rm.phase === "night") return "夜晚进行中";
      return `第${rm.day_count || 1}天进行中`;
    },
    isMyActiveRoom(rm) {
      if (!rm || !rm.room_id) return false;
      if (rm.is_participant || rm.can_reclaim) return true;
      if (this.recoverableRoom && this.recoverableRoom.roomId === rm.room_id) return true;
      return !!apiService.getSavedRoomSession(rm.room_id);
    },
    async enterActiveRoom(rm) {
      if (!rm || !rm.room_id || this.loading) return;
      const saved = apiService.getSavedRoomSession(rm.room_id);
      if (saved && saved.token && saved.userId) {
        this.loading = true;
        this.error = "";
        try {
          await this.$store.dispatch("rejoinSavedRoom", saved);
          return;
        } catch (e) {
          const msg = (e && e.message) || "";
          // Only clear saved room session when server explicitly reports unauthorized/missing room;
          // keep the saved identity intact on transient mobile network glitches!
          if (/401|403|404|不存在/i.test(msg)) {
            apiService.clearRoomSession(rm.room_id);
          }
        } finally {
          this.loading = false;
        }
      }
      await this.joinRoom({ roomId: rm.room_id, inviteToken: rm.invite_token || "" });
    },
    onPasscodeInput() {
      apiService.setPasscode(this.passcode);
      clearTimeout(this.passcodeTimer);
      this.passcodeTimer = setTimeout(() => {
        this.loadStatsPreview();
        this.loadActiveRooms();
      }, 400);
    },
    async createRoom() {
      if (this.loading) return;
      apiService.setDisplayName(this.nickname);
      if (this.passcodeRequired) apiService.setPasscode(this.passcode);
      this.loading = true;
      this.error = "";
      try {
        await this.$store.dispatch("createRoom");
      } catch (e) {
        this.error = e.message || this.$t('errors.failedToCreateRoom');
        setTimeout(() => { this.error = ""; }, 3500);
      } finally {
        this.loading = false;
      }
    },
    async rejoinSavedRoom() {
      if (this.loading || !this.recoverableRoom) return;
      this.loading = true;
      this.error = "";
      try {
        await this.$store.dispatch("rejoinSavedRoom", this.recoverableRoom);
      } catch (e) {
        apiService.clearRoomSession(this.recoverableRoom.roomId);
        this.recoverableRoom = null;
        this.error = e.message || "原房间已关闭";
        setTimeout(() => { this.error = ""; }, 3500);
      } finally {
        this.loading = false;
      }
    },
    openQrScanner() {
      this.showJoinSheet = false;
      this.showQrScanner = true;
    },
    onQrScanned(parsed) {
      this.showQrScanner = false;
      this.joinRoom(parsed);
    },
    joinInvitedRoom() {
      this.joinRoom({
        roomId: this.pendingHashRoom,
        inviteToken: this.pendingInviteToken
      });
    },
    async joinRoom(roomCode) {
      this.showJoinSheet = false;
      apiService.setDisplayName(this.nickname);
      if (this.passcodeRequired) apiService.setPasscode(this.passcode);
      this.loading = true;
      this.error = "";
      try {
        await this.$store.dispatch("joinRoom", roomCode);
      } catch (e) {
        this.error = e.message || this.$t('errors.failedToJoinRoom');
        setTimeout(() => { this.error = ""; }, 3500);
      } finally {
        this.loading = false;
      }
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.home-screen {
  min-height: 100%;
  height: auto;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: flex-start;
  padding: 20px 16px calc(28px + env(safe-area-inset-bottom, 0px));
  text-align: center;

  &__hero {
    margin-bottom: 20px;
  }

  &__logo {
    width: 84px;
    height: 84px;
    border-radius: 20px;
    margin-bottom: 10px;
    box-shadow: 0 4px 20px rgba(0, 0, 0, 0.5);
  }

  &__title {
    font-size: 1.45rem;
    margin-bottom: 4px;
  }

  &__subtitle {
    font-size: 0.86rem;
    opacity: 0.6;
    font-family: Papyrus, serif;
    margin: 0;
  }

  &__actions {
    display: flex;
    flex-direction: column;
    gap: 10px;
    width: 100%;
    max-width: 280px;
  }

  &__nickname-input {
    width: 100%;
    background: rgba(20, 20, 30, 0.85);
    border: 2px solid rgba(255, 255, 255, 0.18);
    border-radius: 12px;
    padding: 10px 14px;
    color: #fff;
    font-size: 0.9rem;
    text-align: center;
    outline: none;
    transition: border-color 180ms;

    &:focus {
      border-color: $townsfolk;
    }

    &::placeholder {
      color: rgba(255, 255, 255, 0.35);
    }
  }

  &__btn {
    width: 100%;
    font-size: 0.95rem;
    padding: 4px 0;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;

    svg {
      font-size: 0.85rem;
      flex-shrink: 0;
    }
  }

  &__error {
    position: fixed;
    bottom: 80px;
    left: 50%;
    transform: translateX(-50%);
    background: rgba($demon, 0.9);
    padding: 10px 20px;
    border-radius: 8px;
    font-size: 0.85rem;
    white-space: nowrap;
  }

  &__active-rooms {
    width: 100%;
    max-width: 340px;
    margin-top: 18px;
    background: rgba(20, 20, 30, 0.85);
    border: 2px solid rgba(255, 255, 255, 0.14);
    border-radius: 12px;
    padding: 10px 12px;
    text-align: left;
  }

  &__active-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 0.74rem;
    opacity: 0.72;
    margin-bottom: 8px;
  }

  &__refresh-link {
    background: none;
    border: none;
    color: $fabled;
    font-size: 0.72rem;
    cursor: pointer;
    padding: 0;
  }

  &__room-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-height: 180px;
    overflow-y: auto;
  }

  &__room-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 8px;
    border-radius: 8px;
    background: rgba(255, 255, 255, 0.04);
    border: 1px solid rgba(255, 255, 255, 0.08);
  }

  &__room-info {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 5px;
    font-size: 0.78rem;
    min-width: 0;
  }

  &__room-tag {
    font-size: 0.66rem;
    padding: 1px 6px;
    border-radius: 999px;
    background: rgba($townsfolk, 0.25);
    color: #b9deff;
  }

  &__room-meta {
    font-size: 0.68rem;
    opacity: 0.65;
  }

  &__room-go {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 4px 10px;
    border-radius: 6px;
    border: 1px solid $townsfolk;
    background: rgba($townsfolk, 0.25);
    color: #fff;
    font-size: 0.72rem;
    cursor: pointer;
    white-space: nowrap;

    &.is-rejoin {
      border-color: $demon;
      background: rgba($demon, 0.28);
      color: #ffd0d0;
    }

    &.is-spectate {
      border-color: $fabled;
      background: rgba($fabled, 0.18);
      color: $fabled;
    }
  }
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 200ms;
}
.fade-enter,
.fade-leave-to {
  opacity: 0;
}
</style>
