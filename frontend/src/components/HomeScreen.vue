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
          placeholder="输入你的昵称（可选，如：小明）"
          maxlength="20"
          autocomplete="off"
        />
      </div>

      <div class="home-screen__nickname-box" v-if="passcodeRequired">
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
        v-if="pendingHashRoom"
        class="button townsfolk home-screen__btn"
        @click="joinRoom(pendingHashRoom)"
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
    </div>

    <!-- Join Room Bottom Sheet -->
    <JoinRoomSheet
      v-if="showJoinSheet"
      @close="showJoinSheet = false"
      @join="joinRoom"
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
import apiService from "../services/ApiService";

export default {
  name: "HomeScreen",
  components: { JoinRoomSheet },
  data() {
    return {
      nickname: apiService.displayName || "",
      passcode: apiService.passcode || "",
      passcodeRequired: false,
      pendingHashRoom: "",
      showJoinSheet: false,
      loading: false,
      error: ""
    };
  },
  async mounted() {
    const hash = window.location.hash ? window.location.hash.substr(1).trim() : "";
    if (hash) this.pendingHashRoom = hash;
    const status = await apiService.getAccessStatus();
    this.passcodeRequired = !!(status && status.passcode_required);
  },
  methods: {
    onNicknameInput() {
      apiService.setDisplayName(this.nickname);
    },
    onPasscodeInput() {
      apiService.setPasscode(this.passcode);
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
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 20px;
  text-align: center;

  &__hero {
    margin-bottom: 48px;
  }

  &__logo {
    width: 120px;
    height: 120px;
    border-radius: 24px;
    margin-bottom: 20px;
    box-shadow: 0 4px 20px rgba(0, 0, 0, 0.5);
  }

  &__title {
    font-size: 1.6rem;
    margin-bottom: 8px;
  }

  &__subtitle {
    font-size: 0.9rem;
    opacity: 0.6;
    font-family: Papyrus, serif;
  }

  &__actions {
    display: flex;
    flex-direction: column;
    gap: 12px;
    width: 100%;
    max-width: 280px;
  }

  &__nickname-input {
    width: 100%;
    background: rgba(0, 0, 0, 0.45);
    border: 1px solid rgba(255, 255, 255, 0.24);
    border-radius: 10px;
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
      color: rgba(255, 255, 255, 0.4);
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

    svg {
      font-size: 0.85rem;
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
