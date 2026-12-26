<!-- QrScannerModal App 内置摄像头与相册扫码进房弹窗（兼容 iOS PWA / Android PWA / Android APK）
  [IN]  jsqr（纯前端离网解码，不依赖 BarcodeDetector，iOS Safari / PWA 100% 可用）
  [OUT] HomeScreen.vue
  [POS] 让已安装桌面 App 或安卓 APK 的玩家直接在 App 内扫码免口令进房，无需切回微信扫一扫 -->
<template>
  <div class="qr-overlay" @click.self="close" role="dialog" aria-label="扫码进房" aria-modal="true">
    <div class="qr-modal">
      <div class="qr-modal__header">
        <div>
          <h2 class="qr-modal__title">扫码加入房间</h2>
          <p class="qr-modal__sub">对准房主大厅或设置页的二维码，免口令直接入座</p>
        </div>
        <button class="qr-modal__close" @click="close" aria-label="关闭">
          <font-awesome-icon icon="times" />
        </button>
      </div>

      <div class="qr-modal__body">
        <div class="qr-viewport">
          <video ref="video" class="qr-video" playsinline muted autoplay></video>
          <div class="qr-frame" v-if="cameraReady">
            <span class="qr-corner tl"></span>
            <span class="qr-corner tr"></span>
            <span class="qr-corner bl"></span>
            <span class="qr-corner br"></span>
            <span class="qr-laser"></span>
          </div>
          <div class="qr-status" v-if="!cameraReady">
            <font-awesome-icon v-if="!error" icon="spinner" spin />
            <span>{{ error || '正在启动后置摄像头...' }}</span>
          </div>
        </div>

        <p class="qr-error" v-if="error && cameraReady">{{ error }}</p>

        <div class="qr-actions">
          <label class="qr-pick-btn">
            <font-awesome-icon icon="camera" />
            <span>从相册选二维码图片</span>
            <input type="file" accept="image/*" @change="onPickImage" hidden />
          </label>
          <button v-if="error" class="qr-retry-btn" @click="startCamera">重试相机</button>
        </div>
      </div>

      <canvas ref="canvas" class="qr-hidden-canvas"></canvas>
    </div>
  </div>
</template>

<script>
import jsQR from "jsqr";
import { parseRoomHash } from "../services/ApiService";

export default {
  name: "QrScannerModal",
  data() {
    return {
      cameraReady: false,
      error: "",
      stream: null,
      scanTimer: null,
      closed: false
    };
  },
  mounted() {
    this.startCamera();
  },
  beforeDestroy() {
    this.closed = true;
    this.stopCamera();
  },
  methods: {
    close() {
      this.closed = true;
      this.stopCamera();
      this.$emit("close");
    },
    async startCamera() {
      this.stopCamera();
      this.error = "";
      this.cameraReady = false;

      if (typeof navigator === "undefined" || !navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
        this.error = "当前环境不支持直接调用摄像头（需 HTTPS），请点击下方从相册选图";
        return;
      }

      try {
        const stream = await navigator.mediaDevices.getUserMedia({
          video: {
            facingMode: { ideal: "environment" },
            width: { ideal: 720 },
            height: { ideal: 720 }
          },
          audio: false
        });
        if (this.closed) {
          stream.getTracks().forEach(t => { try { t.stop(); } catch (_e) { /* ignore */ } });
          return;
        }
        this.stream = stream;
        const video = this.$refs.video;
        if (video) {
          video.srcObject = stream;
          await video.play().catch(() => {});
          this.cameraReady = true;
          this.scanTimer = setInterval(() => this.scanFrame(), 200);
        }
      } catch (e) {
        this.error = e && e.name === "NotAllowedError"
          ? "相机权限被拒绝，请在系统/浏览器中允许相机权限，或下方从相册选图"
          : "无法启动摄像头，请尝试从相册选择二维码图片";
      }
    },
    stopCamera() {
      clearInterval(this.scanTimer);
      this.scanTimer = null;
      if (this.stream) {
        this.stream.getTracks().forEach(t => { try { t.stop(); } catch (_e) { /* ignore */ } });
        this.stream = null;
      }
      const video = this.$refs.video;
      if (video) {
        try { video.srcObject = null; } catch (_e) { /* ignore */ }
      }
      this.cameraReady = false;
    },
    scanFrame() {
      const video = this.$refs.video;
      const canvas = this.$refs.canvas;
      if (!video || !canvas || video.readyState < 2 || !video.videoWidth || !video.videoHeight) {
        return;
      }
      const maxDim = 480;
      const scale = Math.min(1, maxDim / Math.max(video.videoWidth, video.videoHeight));
      const w = Math.max(1, Math.round(video.videoWidth * scale));
      const h = Math.max(1, Math.round(video.videoHeight * scale));
      canvas.width = w;
      canvas.height = h;
      const ctx = canvas.getContext("2d", { willReadFrequently: true });
      ctx.drawImage(video, 0, 0, w, h);
      const imageData = ctx.getImageData(0, 0, w, h);
      const decoded = jsQR(imageData.data, w, h, { inversionAttempts: "dontInvert" });
      if (decoded && decoded.data) {
        this.handleDecodedText(decoded.data);
      }
    },
    onPickImage(ev) {
      const file = ev && ev.target && ev.target.files && ev.target.files[0];
      if (!file) return;
      this.error = "";
      const reader = new FileReader();
      reader.onload = () => {
        const img = new Image();
        img.onload = () => {
          const canvas = this.$refs.canvas;
          if (!canvas) return;
          const maxDim = 1024;
          const scale = Math.min(1, maxDim / Math.max(img.width, img.height));
          const w = Math.max(1, Math.round(img.width * scale));
          const h = Math.max(1, Math.round(img.height * scale));
          canvas.width = w;
          canvas.height = h;
          const ctx = canvas.getContext("2d", { willReadFrequently: true });
          ctx.drawImage(img, 0, 0, w, h);
          const imageData = ctx.getImageData(0, 0, w, h);
          const decoded = jsQR(imageData.data, w, h, { inversionAttempts: "attemptBoth" });
          if (decoded && decoded.data) {
            this.handleDecodedText(decoded.data);
          } else {
            this.error = "未能识别图片中的二维码，请换一张清晰截图重试";
          }
        };
        img.onerror = () => {
          this.error = "图片加载失败";
        };
        img.src = reader.result;
      };
      reader.readAsDataURL(file);
      ev.target.value = "";
    },
    handleDecodedText(rawText) {
      const parsed = parseRoomHash(rawText);
      if (!parsed.roomId) {
        this.error = "该二维码不是有效的血染钟楼房间码";
        return;
      }
      this.stopCamera();
      this.$emit("scanned", parsed);
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.qr-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.78);
  z-index: 230;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: calc(52px + env(safe-area-inset-top, 0px)) 14px calc(16px + env(safe-area-inset-bottom, 0px));
}

.qr-modal {
  width: 100%;
  max-width: 400px;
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
    padding: 14px 16px 10px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);
  }

  &__title { font-size: 1rem; font-family: PiratesBay, sans-serif; margin: 0; text-align: left; }
  &__sub { font-size: 0.72rem; opacity: 0.62; margin: 3px 0 0; text-align: left; }
  &__close { background: none; border: none; color: rgba(255, 255, 255, 0.75); font-size: 1.05rem; cursor: pointer; padding: 6px; }

  &__body {
    padding: 14px 16px 18px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    overflow-y: auto;
  }
}

.qr-viewport {
  position: relative;
  width: 100%;
  aspect-ratio: 1 / 1;
  border-radius: 10px;
  overflow: hidden;
  background: #0b0b12;
  border: 1px solid rgba(255, 255, 255, 0.14);
}

.qr-video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.qr-frame {
  position: absolute;
  inset: 16%;
  pointer-events: none;
}

.qr-corner {
  position: absolute;
  width: 22px;
  height: 22px;
  border-color: $fabled;
  border-style: solid;

  &.tl { top: 0; left: 0; border-width: 3px 0 0 3px; }
  &.tr { top: 0; right: 0; border-width: 3px 3px 0 0; }
  &.bl { bottom: 0; left: 0; border-width: 0 0 3px 3px; }
  &.br { bottom: 0; right: 0; border-width: 0 3px 3px 0; }
}

.qr-laser {
  position: absolute;
  left: 4px;
  right: 4px;
  height: 2px;
  background: linear-gradient(90deg, transparent, $fabled, transparent);
  box-shadow: 0 0 8px $fabled;
  animation: qr-scan 2s ease-in-out infinite;
}

@keyframes qr-scan {
  0%, 100% { top: 8%; }
  50% { top: 90%; }
}

.qr-status {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 20px;
  text-align: center;
  font-size: 0.8rem;
  color: rgba(255, 255, 255, 0.78);
  background: rgba(11, 11, 18, 0.86);
}

.qr-error {
  margin: 0;
  font-size: 0.75rem;
  color: #ff9c9c;
  text-align: center;
}

.qr-actions {
  display: flex;
  gap: 8px;
  justify-content: center;
}

.qr-pick-btn,
.qr-retry-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 8px 14px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.22);
  background: rgba(255, 255, 255, 0.08);
  color: #fff;
  font-size: 0.8rem;
  cursor: pointer;

  &:hover {
    border-color: $townsfolk;
    background: rgba($townsfolk, 0.2);
  }
}

.qr-hidden-canvas {
  display: none;
}
</style>
