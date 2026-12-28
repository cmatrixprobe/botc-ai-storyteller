// 应用入口，初始化 Vue 实例、FontAwesome 图标、Vuex Store 与 I18n
//
// [IN]  store（Vuex 状态管理）
// [IN]  i18n（国际化配置）
// [IN]  App.vue（根组件）
// [OUT] 无（顶层入口）
// [POS] 前端应用启动点，组装所有全局依赖

import Vue from "vue";
import App from "./App";
import store from "./store";
import i18n from "./i18n";
import { library } from "@fortawesome/fontawesome-svg-core";
import { fas } from "@fortawesome/free-solid-svg-icons";
import { FontAwesomeIcon } from "@fortawesome/vue-fontawesome";

const faIcons = [
  "ArrowLeft",
  "BookOpen",
  "Camera",
  "Clipboard",
  "Clock",
  "Bolt",
  "Cog",
  "CommentDots",
  "Copy",
  "Crown",
  "Dice",
  "DoorOpen",
  "Download",
  "ExclamationTriangle",
  "Eye",
  "EyeSlash",
  "Globe",
  "Headphones",
  "Link",
  "Microphone",
  "MicrophoneSlash",
  "MinusCircle",
  "MobileAlt",
  "Moon",
  "Play",
  "PlusCircle",
  "Qrcode",
  "Question",
  "Redo",
  "Skull",
  "SlidersH",
  "Spinner",
  "Stop",
  "TheaterMasks",
  "Times",
  "TimesCircle",
  "User",
  "UserEdit",
  "Users",
  "VolumeUp",
  "VolumeMute",
  "VoteYea"
];
library.add(...faIcons.map(i => fas["fa" + i]));
Vue.component("font-awesome-icon", FontAwesomeIcon);
Vue.config.productionTip = false;

new Vue({
  render: h => h(App),
  store,
  i18n
}).$mount("#app");
window.__botcMounted = true;
// Strip temporary cache-buster query param added by boot auto-recovery so address bar stays clean
if (typeof window !== "undefined" && window.location && window.location.search && window.location.search.indexOf("_r=") >= 0) {
  try {
    const cleanUrl = new URL(window.location.href);
    cleanUrl.searchParams.delete("_r");
    window.history.replaceState(null, "", cleanUrl.toString());
  } catch (_e) { /* ignore */ }
}

// Capture PWA install prompt globally so HomeScreen / InstallAppModal can trigger it on demand
window.__botcInstallPrompt = null;
window.addEventListener("beforeinstallprompt", (e) => {
  e.preventDefault();
  window.__botcInstallPrompt = e;
  window.dispatchEvent(new CustomEvent("botc-install-ready"));
});

// iOS standalone PWA ("添加到主屏幕") does NOT require a Service Worker, and iOS WKWebView SW cold starts
// frequently white-screen after NAS redeploys. Actively purge legacy SW/caches on iOS; keep zero-intercept
// sw.js registered only on non-iOS HTTPS for Android/Desktop PWA installability.
if ("serviceWorker" in navigator) {
  const isIOS = /iPhone|iPad|iPod/i.test((navigator && navigator.userAgent) || "");
  if (isIOS) {
    window.addEventListener("load", () => {
      navigator.serviceWorker.getRegistrations().then((regs) => {
        regs.forEach((r) => r.unregister().catch(() => {}));
      }).catch(() => {});
      if (window.caches && caches.keys) {
        caches.keys().then((keys) => {
          keys.forEach((k) => caches.delete(k).catch(() => {}));
        }).catch(() => {});
      }
    });
  } else if (
    window.location.protocol === "https:" ||
    window.location.hostname === "localhost" ||
    window.location.hostname === "127.0.0.1"
  ) {
    window.addEventListener("load", () => {
      navigator.serviceWorker.register("/sw.js").catch(() => { /* ignore */ });
    });
  }
}
