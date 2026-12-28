<!-- App.vue 根组件，屏幕路由控制与全局覆盖层容器
  [IN]  components/*（12 个子组件）
  [IN]  services/SoundService（音效预加载）
  [OUT] main.js（根组件挂载）
  [POS] 前端 UI 总控，根据 ui.screen 状态切换画面 -->
<template>
  <div
    id="app"
    :class="{
      night: isNight,
      'no-animations': !settings.animationsEnabled,
      'keyboard-open': keyboardOpen
    }"
    :style="appDynamicStyle"
  >
    <!-- Night backdrop -->
    <div class="backdrop" :class="{ visible: isNight }"></div>

    <!-- Top bar -->
    <TopBar
      @toggle-settings="toggleSettings"
      @toggle-reference="showReference = !showReference"
    />

    <!-- Collapsible WebRTC Voice & Small Dark Rooms Bar -->
    <VoiceBar />

    <!-- Screen router -->
    <main class="app-content">
      <transition name="screen-fade" mode="out-in">
        <HomeScreen
          v-if="screen === 'home'"
          key="home"
        />
        <LobbyScreen
          v-else-if="screen === 'lobby'"
          key="lobby"
        />
        <GameScreen
          v-else-if="screen === 'game'"
          key="game"
        />
        <GameEndScreen
          v-else-if="screen === 'end'"
          key="end"
        />
      </transition>
    </main>

    <!-- Bottom navigation (game only) -->
    <BottomNav />

    <!-- Game overlays (mounted outside .app-content so fixed z-index always sits above BottomNav on iOS Safari) -->
    <PlayerActionSheet />
    <NightOverlay />
    <VoteOverlay />
    <PhaseTransition />

    <!-- Global overlays -->
    <ConfirmDialog />
    <div v-if="showMadnessChallenge" class="madness-challenge-overlay" role="dialog" aria-modal="true">
      <div class="madness-challenge-card">
        <div class="madness-challenge-card__title">⚡ 疯狂二次确认</div>
        <p class="madness-challenge-card__body">
          有人提示你刚刚可能打破了洗脑师的疯狂要求（今日须宣称自己是<strong>【{{ madnessRoleCN }}】</strong>）。请按实际发言诚实确认（不暴露对方身份，局后复盘可见）：
        </p>
        <div class="madness-challenge-card__actions">
          <button
            type="button"
            class="madness-btn madness-btn--admit"
            :class="{ 'is-armed': madnessAdmitArmed }"
            @click="admitMadnessBreak"
          >
            {{ madnessAdmitArmed ? '再次点击确认：承认破疯并接受处决' : '承认打破疯狂（接受处决）' }}
          </button>
          <button type="button" class="madness-btn madness-btn--keep" @click="dismissMadnessChallenge">
            未打破疯狂（继续游戏）
          </button>
        </div>
      </div>
    </div>
    <SettingsPanel v-if="showSettings" @close="showSettings = false" />
    <ReferenceModal v-if="showReference" @close="showReference = false" />
    <FeedbackModal v-if="feedbackOpen" @close="closeFeedback" />

    <!-- Global toast notification -->
    <transition name="screen-fade">
      <div
        v-if="toast && toast.message"
        class="app-toast"
        :class="'is-' + (toast.type || 'info')"
        @click="clearToast"
      >
        {{ toast.message }}
      </div>
    </transition>

    <!-- Version -->
    <span id="version" v-if="screen === 'home'">v{{ version }}</span>
  </div>
</template>

<script>
import { mapState, mapGetters } from "vuex";
const { version } = require("../package.json");
import TopBar from "./components/TopBar";
import VoiceBar from "./components/VoiceBar";
import BottomNav from "./components/BottomNav";
import HomeScreen from "./components/HomeScreen";
import LobbyScreen from "./components/LobbyScreen";
import ConfirmDialog from "./components/ConfirmDialog";
import PlayerActionSheet from "./components/PlayerActionSheet";
import NightOverlay from "./components/NightOverlay";
import VoteOverlay from "./components/VoteOverlay";
import PhaseTransition from "./components/PhaseTransition";
import soundService from "./services/SoundService";
import apiService, { parseRoomHash } from "./services/ApiService";

import GameScreen from "./components/GameScreen";
import GameEndScreen from "./components/GameEndScreen";
import SettingsPanel from "./components/SettingsPanel";
import ReferenceModal from "./components/ReferenceModal";
import FeedbackModal from "./components/FeedbackModal";

export default {
  components: {
    TopBar,
    VoiceBar,
    BottomNav,
    HomeScreen,
    LobbyScreen,
    GameScreen,
    GameEndScreen,
    ConfirmDialog,
    PlayerActionSheet,
    NightOverlay,
    VoteOverlay,
    PhaseTransition,
    SettingsPanel,
    ReferenceModal,
    FeedbackModal
  },
  data() {
    return {
      version,
      showSettings: false,
      showReference: false,
      keyboardOpen: false,
      viewportHeightPx: 0,
      toastTimer: null,
      madnessAdmitArmed: false,
      madnessAdmitTimer: null
    };
  },
  computed: {
    ...mapState("ui", {
      screen: "screen",
      settings: "settings",
      isMobile: "isMobile",
      toast: "toast",
      feedbackOpen: state => !!(state.modals && state.modals.feedback)
    }),
    ...mapGetters("game", ["isNight"]),
    ...mapState("players", ["myRole", "players"]),
    ...mapState("game", ["phase"]),
    isMeAlive() {
      const myId = apiService.userId;
      const me = (this.players || []).find(p => p.isMe || (myId && p.id === myId));
      return !me || me.isAlive;
    },
    showMadnessChallenge() {
      const isDay = ["day", "nomination", "voting"].includes(this.phase);
      return this.screen === "game" && isDay && this.isMeAlive && !!(this.myRole && this.myRole.cerenovusChallengePending);
    },
    madnessRoleCN() {
      const rid = (this.myRole && this.myRole.cerenovusMadRole) || "";
      if (!rid) return "";
      const key = "roles." + rid;
      return this.$te(key) ? this.$t(key) : rid;
    },
    appDynamicStyle() {
      if (this.keyboardOpen && this.viewportHeightPx > 0) {
        return { height: `${this.viewportHeightPx}px`, bottom: "auto" };
      }
      return {};
    }
  },
  watch: {
    toast(val) {
      clearTimeout(this.toastTimer);
      if (val && val.message) {
        this.toastTimer = setTimeout(() => {
          this.$store.commit("ui/clearToast");
        }, 3200);
      }
    },
    showMadnessChallenge(val) {
      if (!val) {
        this.madnessAdmitArmed = false;
        clearTimeout(this.madnessAdmitTimer);
      }
    }
  },
  methods: {
    toggleSettings() {
      this.showSettings = !this.showSettings;
    },
    closeFeedback() {
      this.$store.commit("ui/closeModal", "feedback");
    },
    clearToast() {
      clearTimeout(this.toastTimer);
      this.$store.commit("ui/clearToast");
    },
    admitMadnessBreak() {
      if (!this.showMadnessChallenge) return;
      if (!this.madnessAdmitArmed) {
        this.madnessAdmitArmed = true;
        clearTimeout(this.madnessAdmitTimer);
        this.madnessAdmitTimer = setTimeout(() => {
          this.madnessAdmitArmed = false;
        }, 5000);
        return;
      }
      this.madnessAdmitArmed = false;
      clearTimeout(this.madnessAdmitTimer);
      this.$store.dispatch("sendBreakMadness");
    },
    dismissMadnessChallenge() {
      this.madnessAdmitArmed = false;
      clearTimeout(this.madnessAdmitTimer);
      this.$store.dispatch("sendDismissMadnessChallenge");
    },
    detectMobile() {
      this.$store.commit("ui/setIsMobile", window.innerWidth <= 768);
    },
    isTextInput(el) {
      if (!el || !el.tagName) return false;
      const tag = el.tagName.toUpperCase();
      if (tag === "TEXTAREA") return true;
      if (tag !== "INPUT") return false;
      const t = String(el.type || "text").toLowerCase();
      return !["checkbox", "radio", "button", "submit", "file", "range"].includes(t);
    },
    onFocusIn(ev) {
      if (!this.isMobile || !this.isTextInput(ev.target)) return;
      this.keyboardOpen = true;
      this.syncVisualViewport();
      const target = ev.target;
      setTimeout(() => {
        if (target && typeof target.scrollIntoView === "function") {
          try {
            target.scrollIntoView({ block: "nearest", behavior: "smooth" });
          } catch (_e) { /* ignore */ }
        }
      }, 280);
    },
    onFocusOut() {
      setTimeout(() => {
        if (!this.isTextInput(document.activeElement)) {
          this.keyboardOpen = false;
          this.viewportHeightPx = 0;
          try { window.scrollTo(0, 0); } catch (_e) { /* ignore */ }
        }
      }, 120);
    },
    syncVisualViewport() {
      if (!window.visualViewport) return;
      const vv = window.visualViewport;
      const shrunk = vv.height > 0 && vv.height < window.innerHeight - 100;
      if (this.isMobile && shrunk) {
        this.viewportHeightPx = Math.round(vv.height);
        this.keyboardOpen = true;
      } else {
        this.viewportHeightPx = 0;
        if (!this.isTextInput(document.activeElement)) {
          this.keyboardOpen = false;
        }
      }
    },
    handleHash() {
      const parsed = parseRoomHash(window.location.hash);
      if (parsed.roomId) {
        this.$store.dispatch("joinRoom", parsed).catch(() => {});
      }
    }
  },
  created() {
    // Check if public access passcode is required before auto-authenticating
    const initialInvite = parseRoomHash(window.location.hash);
    apiService.getAccessStatus().then(status => {
      if (initialInvite.roomId) {
        // Attempt in-game seat recovery or room-scoped QR invite login BEFORE prompting for passcode
        return this.$store.dispatch("joinRoom", initialInvite).catch(e => {
          const msg = (e && e.message) || "";
          if (msg && !/访问口令/i.test(msg)) {
            this.$store.commit("ui/showToast", {
              message: msg.replace(/^API error \d+:\s*/i, ""),
              type: "error"
            });
          }
        });
      }
      if (status && status.passcode_required && !apiService.passcode && !apiService.isAuthenticated) {
        return;
      }
      return this.$store.dispatch("ensureAuth");
    }).catch(() => {});
    this.detectMobile();
    window.addEventListener("resize", this.detectMobile);
  },
  mounted() {
    soundService.preload();
    soundService.setMuted(!this.settings.soundEnabled);
    soundService.setTtsEnabled(this.settings.ttsEnabled !== false);
    if (this.settings.ttsRate) soundService.setTtsRate(this.settings.ttsRate);
    document.addEventListener("focusin", this.onFocusIn);
    document.addEventListener("focusout", this.onFocusOut);
    if (window.visualViewport) {
      window.visualViewport.addEventListener("resize", this.syncVisualViewport);
    }
  },
  beforeDestroy() {
    clearTimeout(this.toastTimer);
    clearTimeout(this.madnessAdmitTimer);
    window.removeEventListener("resize", this.detectMobile);
    document.removeEventListener("focusin", this.onFocusIn);
    document.removeEventListener("focusout", this.onFocusOut);
    if (window.visualViewport) {
      window.visualViewport.removeEventListener("resize", this.syncVisualViewport);
    }
  }
};
</script>

<style lang="scss">
@import "vars";

@font-face {
  font-family: "Papyrus";
  src: url("assets/fonts/papyrus.eot");
  src: url("assets/fonts/papyrus.eot?#iefix") format("embedded-opentype"),
    url("assets/fonts/papyrus.woff2") format("woff2"),
    url("assets/fonts/papyrus.woff") format("woff"),
    url("assets/fonts/papyrus.ttf") format("truetype"),
    url("assets/fonts/papyrus.svg#PapyrusW01") format("svg");
}

@font-face {
  font-family: PiratesBay;
  src: url("assets/fonts/piratesbay.ttf");
  font-display: swap;
}

html,
body {
  font-size: 1.2em;
  line-height: 1.4;
  background-color: #14141e;
  background-image: url("assets/background.jpg");
  background-position: center center;
  background-size: cover;
  color: white;
  width: 100%;
  height: 100%;
  height: 100dvh;
  font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Roboto Condensed", sans-serif;
  -webkit-font-smoothing: antialiased;
  -moz-osx-font-smoothing: grayscale;
  padding: 0;
  margin: 0;
  overflow: hidden;
}

/* iOS Home Screen standalone PWA cold-start fix:
   100% / 100dvh omits the ~59px Dynamic Island/status-bar inset and leaves a dead bottom strip;
   100vh in standalone mode lets WebKit expand the full layout viewport edge-to-edge. */
@media (display-mode: standalone), (display-mode: fullscreen) {
  html,
  body {
    height: 100vh;
    min-height: 100vh;
  }
}

@import "media";

/* 移动端防缩放：双击底部导航/输入框都不应触发页面缩放 */
html {
  -webkit-text-size-adjust: 100%;
  text-size-adjust: 100%;
}

* {
  /* manipulation 允许滚动和双指缩放，但禁用双击放大 */
  touch-action: manipulation;
}

@media (max-width: 768px) {
  input,
  textarea,
  select,
  button {
    /* iOS Safari 在输入控件字号 < 16px 时会自动放大页面 */
    font-size: 16px;
  }
}

* {
  box-sizing: border-box;
  position: relative;
}

a {
  color: $townsfolk;
  &:hover {
    color: $demon;
  }
}

h1, h2, h3, h4, h5 {
  margin: 0;
  text-align: center;
  font-family: PiratesBay, sans-serif;
  letter-spacing: 1px;
  font-weight: normal;
}

ul {
  list-style-type: none;
  margin: 0;
  padding: 0;
}

#app {
  width: 100%;
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;

  &.no-animations *,
  &.no-animations *:after,
  &.no-animations *:before {
    transition: none !important;
    animation: none !important;
  }
}

.app-content {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 0;
}

#app.keyboard-open {
  .bottom-nav {
    display: none !important;
  }
}

#version {
  position: fixed;
  right: 10px;
  bottom: 10px;
  font-size: 60%;
  opacity: 0.5;
  z-index: 1;
}

// Night backdrop
#app > .backdrop {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  pointer-events: none;
  background: linear-gradient(
    180deg,
    rgba(0, 0, 0, 1) 0%,
    rgba(1, 22, 46, 1) 50%,
    rgba(0, 39, 70, 1) 100%
  );
  opacity: 0;
  transition: opacity 1s ease-in-out;
  z-index: 0;

  &.visible {
    opacity: 0.5;
  }

  &:after {
    content: " ";
    display: block;
    width: 100%;
    padding-right: 2000px;
    height: 100%;
    background: url("assets/clouds.png") repeat;
    background-size: 2000px auto;
    animation: move-clouds 120s linear infinite;
    opacity: 0.3;
  }
}

@keyframes move-clouds {
  from { transform: translate3d(-2000px, 0, 0); }
  to { transform: translate3d(0, 0, 0); }
}

// Screen transitions
.screen-fade-enter-active,
.screen-fade-leave-active {
  transition: opacity 300ms, transform 300ms;
}
.screen-fade-enter {
  opacity: 0;
  transform: translateY(10px);
}
.screen-fade-leave-to {
  opacity: 0;
  transform: translateY(-10px);
}

.madness-challenge-overlay {
  position: fixed;
  inset: 0;
  z-index: 210;
  background: rgba(0, 0, 0, 0.72);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
}

.madness-challenge-card {
  width: 100%;
  max-width: 340px;
  background: #1a1528;
  border: 2px solid rgba(180, 110, 255, 0.65);
  border-radius: 14px;
  padding: 18px 16px;
  box-shadow: 0 12px 36px rgba(0, 0, 0, 0.65);
  text-align: center;

  &__title {
    font-size: 1rem;
    font-weight: 700;
    color: #e4b8ff;
    margin-bottom: 10px;
  }

  &__body {
    font-size: 0.84rem;
    line-height: 1.55;
    color: rgba(255, 255, 255, 0.88);
    margin: 0 0 14px;
    text-align: left;
  }

  &__actions {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
}

.madness-btn {
  width: 100%;
  padding: 10px 12px;
  border-radius: 9px;
  font-size: 0.85rem;
  font-weight: 600;
  cursor: pointer;

  &--admit {
    background: rgba(206, 1, 0, 0.28);
    border: 1px solid rgba(255, 92, 92, 0.7);
    color: #ffd0d0;

    &.is-armed {
      background: rgba(206, 1, 0, 0.58);
      border-color: #ff6b6b;
      color: #fff;
    }
  }

  &--keep {
    background: rgba(255, 255, 255, 0.08);
    border: 1px solid rgba(255, 255, 255, 0.24);
    color: #fff;
  }
}

.app-toast {
  position: fixed;
  top: calc(56px + env(safe-area-inset-top, 0px));
  left: 50%;
  transform: translateX(-50%);
  z-index: 220;
  max-width: 88vw;
  padding: 9px 16px;
  border-radius: 999px;
  background: rgba(20, 20, 30, 0.94);
  border: 1px solid rgba($townsfolk, 0.6);
  color: #fff;
  font-size: 0.82rem;
  box-shadow: 0 6px 20px rgba(0, 0, 0, 0.55);
  cursor: pointer;

  &.is-error {
    border-color: rgba($demon, 0.75);
    color: #ffb8b8;
  }
}

// Buttons (global)
.button-group {
  display: flex;
  align-items: center;
  justify-content: center;
  .button {
    margin: 5px 0;
    border-radius: 0;
    &:first-child {
      border-top-left-radius: 15px;
      border-bottom-left-radius: 15px;
    }
    &:last-child {
      border-top-right-radius: 15px;
      border-bottom-right-radius: 15px;
    }
  }
}
.button {
  padding: 0;
  border: solid 0.125em transparent;
  border-radius: 15px;
  box-shadow: inset 0 1px 1px #9c9c9c, 0 0 10px #000;
  background: radial-gradient(
        at 0 -15%,
        rgba(#fff, 0.07) 70%,
        rgba(#fff, 0) 71%
      )
      0 0/ 80% 90% no-repeat padding-box,
    linear-gradient(#4e4e4e, #040404) padding-box,
    linear-gradient(#292929, #010101) border-box;
  color: white;
  font-weight: bold;
  text-shadow: 1px 1px rgba(0, 0, 0, 0.5);
  line-height: 170%;
  margin: 5px auto;
  cursor: pointer;
  transition: all 200ms;
  white-space: nowrap;
  &:hover {
    color: red;
  }
  &:active {
    transform: scale(0.95);
  }
  &.disabled {
    color: gray;
    cursor: default;
    opacity: 0.75;
    &:active {
      transform: none;
    }
  }
  &:before,
  &:after {
    content: " ";
    display: inline-block;
    width: 10px;
    height: 10px;
  }
  &.townsfolk {
    background: radial-gradient(
          at 0 -15%,
          rgba(255, 255, 255, 0.07) 70%,
          rgba(255, 255, 255, 0) 71%
        )
        0 0/80% 90% no-repeat padding-box,
      linear-gradient(#0031ad, rgba(5, 0, 0, 0.22)) padding-box,
      linear-gradient(#292929, #001142) border-box;
    box-shadow: inset 0 1px 1px #002c9c, 0 0 10px #000;
    &:hover:not(.disabled) {
      color: #008cf7;
    }
  }
  &.demon {
    background: radial-gradient(
          at 0 -15%,
          rgba(255, 255, 255, 0.07) 70%,
          rgba(255, 255, 255, 0) 71%
        )
        0 0/80% 90% no-repeat padding-box,
      linear-gradient(#ad0000, rgba(5, 0, 0, 0.22)) padding-box,
      linear-gradient(#292929, #420000) border-box;
    box-shadow: inset 0 1px 1px #9c0000, 0 0 10px #000;
  }
}

// Skeleton loading
.skeleton {
  background: linear-gradient(
    90deg,
    rgba(255, 255, 255, 0.05) 25%,
    rgba(255, 255, 255, 0.1) 50%,
    rgba(255, 255, 255, 0.05) 75%
  );
  background-size: 200% 100%;
  animation: skeleton-shimmer 1.5s infinite;
  border-radius: 4px;
}

@keyframes skeleton-shimmer {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}
</style>
