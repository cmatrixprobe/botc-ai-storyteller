<!-- InstallAppModal 手机桌面 App (PWA) 与 Android APK 安装引导弹窗
  [OUT] HomeScreen.vue
  [POS] 为 iPhone Safari、Android Chrome/Edge、微信浏览器提供一键安装桌面独立 App 与安卓 APK 下载入口 -->
<template>
  <div class="inst-overlay" @click.self="$emit('close')" role="dialog" aria-label="安装手机 App" aria-modal="true">
    <div class="inst-modal">
      <div class="inst-modal__header">
        <div>
          <h2 class="inst-modal__title">安装血染钟楼 App</h2>
          <p class="inst-modal__sub">全屏独立应用 · 切微信不丢房 · 随服务端自动热更新</p>
        </div>
        <button class="inst-modal__close" @click="$emit('close')" aria-label="关闭">
          <font-awesome-icon icon="times" />
        </button>
      </div>

      <div class="inst-modal__body">
        <!-- WeChat browser guidance -->
        <div v-if="isWechat" class="inst-card is-warn">
          <div class="inst-card__title">当前在微信内置浏览器中</div>
          <p class="inst-card__text">
            1. 点击右上角 <strong>「···」</strong><br />
            2. 选择 <strong>「在默认浏览器打开」</strong>（Safari / Chrome）<br />
            3. 在浏览器中即可一键添加到手机桌面（或下载安卓 APK）！
          </p>
        </div>

        <!-- Direct PWA install button (Android Chrome/Edge/Desktop) -->
        <div v-else-if="hasNativePrompt" class="inst-card is-primary">
          <div class="inst-card__title">推荐：一键安装桌面 App（PWA）</div>
          <p class="inst-card__text">
            无需下载安装包，桌面生成独立图标、全屏无地址栏，每次 NAS 更新自动变成最新版。
          </p>
          <button class="button townsfolk inst-action-btn" @click="triggerPwaInstall">
            <font-awesome-icon icon="mobile-alt" />
            立即添加到手机桌面
          </button>
        </div>

        <!-- iOS Safari guide -->
        <div v-else-if="isIOS" class="inst-card is-primary">
          <div class="inst-card__title">iPhone / iPad 安装步骤（Safari）</div>
          <p class="inst-card__text">
            1. 点击 Safari 底部工具栏的 <strong>「☰ / ···」菜单 →「共享」</strong>（老版 iOS 可直接点底部「共享」图标 ⎋）<br />
            2. 在共享菜单中下滑找到并点击 <strong>「添加到主屏幕」</strong> → 点右上角「添加」<br />
            3. 以后直接点桌面「血染钟楼」图标启动，全屏运行且永远自动更新！
          </p>
        </div>

        <!-- Generic browser PWA guide -->
        <div v-else class="inst-card">
          <div class="inst-card__title">桌面 App（PWA · 全平台支持）</div>
          <p class="inst-card__text">
            在 Chrome / Edge 菜单中点击 <strong>「安装应用」</strong> 或 <strong>「添加到主屏幕」</strong>，即可获得独立全屏图标且随 NAS 自动热更新。
          </p>
        </div>

        <!-- Android APK native shell download (hosted directly on your NAS!) -->
        <div class="inst-card" v-if="!isIOS">
          <div class="inst-card__title">
            Android 原生安装包（.apk）
            <span v-if="apkVersion" class="inst-ver">v{{ apkVersion }}</span>
          </div>
          <p class="inst-card__text">
            由你的 NAS 本地高速直连提供下载（不走 GitHub），支持屏幕常亮防熄屏、原生 WebRTC 语音放行、应用内自动检测更新；玩法与剧本随 NAS 自动热更新无需重装！
          </p>
          <a
            class="button inst-action-btn"
            :href="apkDownloadUrl"
            download="botc-ai-storyteller.apk"
          >
            <font-awesome-icon icon="download" />
            {{ apkVersion ? `从 NAS 高速下载 APK (v${apkVersion})` : '从 NAS 高速下载最新 Android APK' }}
          </a>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
const LOCAL_APK_URL = "/download/botc-ai-storyteller.apk";

export default {
  name: "InstallAppModal",
  data() {
    const ua = typeof navigator !== "undefined" ? (navigator.userAgent || "") : "";
    return {
      isWechat: /MicroMessenger/i.test(ua),
      isIOS: /iPad|iPhone|iPod/i.test(ua) && !window.MSStream,
      hasNativePrompt: !!window.__botcInstallPrompt,
      apkDownloadUrl: LOCAL_APK_URL,
      apkVersion: ""
    };
  },
  mounted() {
    this._onReady = () => { this.hasNativePrompt = !!window.__botcInstallPrompt; };
    window.addEventListener("botc-install-ready", this._onReady);
    this.loadApkVersion();
  },
  beforeDestroy() {
    if (this._onReady) window.removeEventListener("botc-install-ready", this._onReady);
  },
  methods: {
    async loadApkVersion() {
      try {
        const res = await fetch("/download/version.json", { cache: "no-store" });
        if (!res.ok) return;
        const info = await res.json();
        if (info && info.version) this.apkVersion = String(info.version);
        if (info && info.apk_url) this.apkDownloadUrl = String(info.apk_url);
      } catch (_e) { /* optional */ }
    },
    async triggerPwaInstall() {
      const prompt = window.__botcInstallPrompt;
      if (!prompt) return;
      try {
        prompt.prompt();
        const choice = await prompt.userChoice;
        if (choice && choice.outcome === "accepted") {
          window.__botcInstallPrompt = null;
          this.hasNativePrompt = false;
          this.$emit("close");
        }
      } catch (_e) { /* ignore */ }
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.inst-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.72);
  z-index: 220;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: calc(52px + env(safe-area-inset-top, 0px)) 14px calc(16px + env(safe-area-inset-bottom, 0px));
}

.inst-modal {
  width: 100%;
  max-width: 440px;
  max-height: 100%;
  background: rgba(20, 20, 30, 0.96);
  border: 2px solid rgba(255, 255, 255, 0.16);
  border-radius: 12px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: 0 8px 32px rgba(0, 0, 0, 0.7);

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 18px 10px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);
  }

  &__title { font-size: 1rem; font-family: PiratesBay, sans-serif; margin: 0; text-align: left; }
  &__sub { font-size: 0.72rem; font-family: Papyrus, serif; opacity: 0.6; margin: 3px 0 0; text-align: left; }
  &__close { background: none; border: none; color: rgba(255, 255, 255, 0.7); font-size: 1.05rem; cursor: pointer; padding: 6px; }

  &__body {
    padding: 14px 16px 18px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
}

.inst-card {
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.12);
  border-radius: 10px;
  padding: 12px 14px;
  text-align: left;

  &.is-primary { border-color: rgba($townsfolk, 0.55); background: rgba($townsfolk, 0.1); }
  &.is-warn { border-color: rgba($fabled, 0.55); background: rgba($fabled, 0.1); }

  &__title { font-size: 0.86rem; font-weight: 700; margin-bottom: 6px; display: flex; align-items: center; gap: 6px; }
  &__text { margin: 0; font-size: 0.78rem; line-height: 1.6; opacity: 0.85; }
}

.inst-ver {
  font-size: 0.68rem;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba($fabled, 0.22);
  color: $fabled;
}

.inst-action-btn {
  margin-top: 10px;
  width: 100%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 0.85rem;
  text-decoration: none;
  box-sizing: border-box;
}
</style>
