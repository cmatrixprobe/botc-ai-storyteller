<!-- FeedbackModal 用户反馈与问题上报弹窗（自动附带对局/设备诊断上下文 + 反馈看板与 Markdown 导出）
  [IN]  services/ApiService（POST/GET/PATCH/DELETE /v1/feedback）
  [OUT] App.vue（全局覆盖层，可从首页和设置面板打开）
  [POS] 平台优化反馈入口 -->
<template>
  <div class="feedback-overlay" @click.self="$emit('close')">
    <div class="feedback-modal">
      <div class="feedback-modal__header">
        <h3>意见反馈与问题上报</h3>
        <button class="feedback-modal__close" @click="$emit('close')" aria-label="关闭">
          <font-awesome-icon icon="times" />
        </button>
      </div>

      <div class="feedback-modal__tabs">
        <button
          type="button"
          class="feedback-modal__tab"
          :class="{ active: activeTab === 'submit' }"
          @click="activeTab = 'submit'"
        >
          提交反馈
        </button>
        <button
          type="button"
          class="feedback-modal__tab"
          :class="{ active: activeTab === 'list' }"
          @click="switchToList"
        >
          反馈记录<span v-if="openCount > 0" class="feedback-modal__badge">{{ openCount }}</span>
        </button>
      </div>

      <!-- Tab 1: Submit Form -->
      <div v-if="activeTab === 'submit'" class="feedback-modal__body">
        <div class="feedback-modal__cats">
          <button
            v-for="cat in categories"
            :key="cat.id"
            type="button"
            class="feedback-modal__cat"
            :class="{ active: category === cat.id }"
            @click="category = cat.id"
          >
            {{ cat.label }}
          </button>
        </div>

        <div class="feedback-modal__field">
          <textarea
            v-model="message"
            class="feedback-modal__textarea"
            rows="4"
            maxlength="1000"
            placeholder="请描述你遇到的问题或优化建议（例如：第几晚卡住、手机界面哪里错位、想要什么新功能）..."
          ></textarea>
          <div class="feedback-modal__counter">{{ message.length }} / 1000</div>
        </div>

        <div class="feedback-modal__nick-row">
          <label class="feedback-modal__label">昵称（选填）</label>
          <input
            v-model="nickname"
            class="feedback-modal__input"
            type="text"
            maxlength="30"
            placeholder="方便回访定位"
          />
        </div>

        <label class="feedback-modal__diag-toggle">
          <input type="checkbox" v-model="attachContext" />
          <span>附带诊断上下文（便于精准复现 Bug）</span>
        </label>
        <div v-if="attachContext" class="feedback-modal__diag-preview">
          {{ diagnosticSummary }}
        </div>

        <div v-if="submitError" class="feedback-modal__err">{{ submitError }}</div>
        <div v-if="submitSuccess" class="feedback-modal__ok">
          已提交！感谢你的反馈，我们会尽快优化。
        </div>

        <div class="feedback-modal__actions">
          <button
            type="button"
            class="button townsfolk feedback-modal__submit"
            :class="{ disabled: submitting || !message.trim() }"
            :disabled="submitting || !message.trim()"
            @click="submit"
          >
            {{ submitting ? '正在提交...' : '提交反馈' }}
          </button>
        </div>
      </div>

      <!-- Tab 2: Feedback List & Markdown Export -->
      <div v-else class="feedback-modal__body">
        <div class="feedback-modal__toolbar">
          <div class="feedback-modal__filters">
            <button
              v-for="opt in statusFilters"
              :key="opt.id"
              type="button"
              class="feedback-modal__pill"
              :class="{ active: filterStatus === opt.id }"
              @click="changeFilter(opt.id)"
            >
              {{ opt.label }}
            </button>
          </div>
          <button
            type="button"
            class="feedback-modal__pill"
            :disabled="items.length === 0"
            @click="copyMarkdownSummary"
            title="复制全部待处理反馈为 Markdown，方便直接整理或发给 AI 排查"
          >
            <font-awesome-icon icon="copy" />
            <span>{{ copiedSummary ? '已复制' : '复制汇总' }}</span>
          </button>
        </div>

        <div v-if="loadingList" class="feedback-modal__empty">正在加载反馈记录...</div>
        <div v-else-if="listError" class="feedback-modal__err">{{ listError }}</div>
        <div v-else-if="items.length === 0" class="feedback-modal__empty">
          暂无反馈记录，欢迎点击「提交反馈」留下你的第一条建议。
        </div>

        <div v-else class="feedback-modal__list">
          <div
            v-for="it in items"
            :key="it.id"
            class="feedback-card"
            :class="{ 'is-resolved': it.status === 'resolved' }"
          >
            <div class="feedback-card__head">
              <div class="feedback-card__tags">
                <span class="feedback-card__cat" :class="'cat-' + it.category">
                  {{ categoryLabel(it.category) }}
                </span>
                <span class="feedback-card__status" :class="it.status">
                  {{ it.status === 'resolved' ? '已解决' : '待处理' }}
                </span>
                <span v-if="it.nickname" class="feedback-card__nick">{{ it.nickname }}</span>
              </div>
              <span class="feedback-card__time">{{ formatTime(it.created_at) }}</span>
            </div>

            <div class="feedback-card__msg">{{ it.message }}</div>

            <div v-if="it.context" class="feedback-card__ctx">
              <span v-if="it.context.room_id">房#{{ it.context.room_id }}</span>
              <span v-if="it.context.edition">{{ editionLabel(it.context.edition) }}</span>
              <span v-if="it.context.phase">{{ it.context.phase }}</span>
              <span v-if="it.context.seat_index > 0">{{ it.context.seat_index }}号位</span>
              <span v-if="it.context.is_dm">说书人</span>
              <span v-if="it.context.client">{{ it.context.client }}</span>
              <span v-if="it.context.viewport">{{ it.context.viewport }}</span>
            </div>

            <div class="feedback-card__ops">
              <button
                type="button"
                class="feedback-card__op-btn"
                @click="toggleStatus(it)"
              >
                {{ it.status === 'resolved' ? '重新打开' : '标记已解决' }}
              </button>
              <button
                type="button"
                class="feedback-card__op-btn is-danger"
                @click="removeItem(it)"
              >
                删除
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import { mapState } from "vuex";
import apiService from "../services/ApiService";
const { version } = require("../../package.json");

const CATEGORIES = [
  { id: "bug", label: "Bug / 卡死" },
  { id: "balance", label: "AI 与规则" },
  { id: "ui", label: "手机适配 / UI" },
  { id: "feature", label: "功能建议" }
];

export default {
  name: "FeedbackModal",
  data() {
    return {
      activeTab: "submit",
      category: "bug",
      categories: CATEGORIES,
      message: "",
      nickname: apiService.displayName || "",
      attachContext: true,
      submitting: false,
      submitError: "",
      submitSuccess: false,
      filterStatus: "open",
      statusFilters: [
        { id: "open", label: "待处理" },
        { id: "all", label: "全部" },
        { id: "resolved", label: "已解决" }
      ],
      items: [],
      openCount: 0,
      loadingList: false,
      listError: "",
      copiedSummary: false,
      copyTimer: null
    };
  },
  computed: {
    ...mapState(["roomId", "edition", "seatIndex", "isDM", "isRoomOwner"]),
    ...mapState("game", ["phase"]),
    ...mapState("ui", ["screen"]),
    ...mapState("players", ["myRole"]),
    diagnosticContext() {
      const ua = (typeof navigator !== "undefined" && navigator.userAgent) || "";
      const standalone =
        (typeof window !== "undefined" && window.matchMedia && window.matchMedia("(display-mode: standalone)").matches) ||
        (typeof window !== "undefined" && window.navigator && window.navigator.standalone === true);
      let client = "Web";
      if (/BotcAndroidApp/i.test(ua) || (typeof window !== "undefined" && window.BotcAndroid)) {
        const av = (window.BotcAndroid && window.BotcAndroid.getVersion && window.BotcAndroid.getVersion()) || "";
        client = av ? `Android App v${av}` : "Android App";
      } else if (/MicroMessenger/i.test(ua)) {
        client = "微信内置浏览器";
      } else if (/iPhone|iPad|iPod/i.test(ua)) {
        client = standalone ? "iOS PWA" : "iOS Safari";
      } else if (/Android/i.test(ua)) {
        client = standalone ? "Android PWA" : "Android 浏览器";
      } else {
        client = "桌面浏览器";
      }
      const w = typeof window !== "undefined" ? window.innerWidth : 0;
      const h = typeof window !== "undefined" ? window.innerHeight : 0;
      const dpr = typeof window !== "undefined" ? (window.devicePixelRatio || 1) : 1;
      const wsDiag = (this.$store && this.$store.$ws && typeof this.$store.$ws.getDiagnostics === "function")
        ? this.$store.$ws.getDiagnostics()
        : {};
      return {
        room_id: this.roomId || "",
        phase: this.roomId ? (this.phase || "") : "",
        edition: this.roomId && this.edition ? (this.edition.id || "") : "",
        screen: this.screen || "",
        seat_index: this.roomId && this.seatIndex > 0 ? this.seatIndex : 0,
        is_dm: !!(this.roomId && this.isDM),
        is_owner: !!(this.roomId && this.isRoomOwner),
        role_id: this.roomId && this.myRole ? (this.myRole.roleId || "") : "",
        client,
        viewport: w && h ? `${w}x${h} (dpr=${Math.round(dpr * 10) / 10})` : "",
        user_agent: ua.slice(0, 260),
        app_version: version,
        ...wsDiag
      };
    },
    diagnosticSummary() {
      const c = this.diagnosticContext;
      const parts = [];
      if (c.room_id) parts.push(`房间 #${c.room_id}`);
      if (c.edition) parts.push(this.editionLabel(c.edition));
      if (c.phase) parts.push(c.phase);
      if (c.is_dm) parts.push("说书人");
      else if (c.seat_index > 0) parts.push(`${c.seat_index}号位`);
      parts.push(c.client);
      if (c.viewport) parts.push(c.viewport);
      return parts.join(" · ");
    }
  },
  mounted() {
    this.loadCountSilent();
  },
  beforeDestroy() {
    clearTimeout(this.copyTimer);
  },
  methods: {
    categoryLabel(id) {
      const hit = CATEGORIES.find(c => c.id === id);
      return hit ? hit.label : "Bug";
    },
    editionLabel(ed) {
      const map = { tb: "暗流涌动", bmr: "黯月初升", snv: "梦殒春宵", bc: "残环碎轨", ud: "死无定数", cf: "瓦釜雷鸣" };
      return map[ed] || ed;
    },
    formatTime(iso) {
      if (!iso) return "";
      const d = new Date(iso);
      if (Number.isNaN(d.getTime())) return iso;
      const pad = n => String(n).padStart(2, "0");
      return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
    },
    async loadCountSilent() {
      try {
        const res = await apiService.listFeedback({ status: "open", limit: 100 });
        this.openCount = (res && typeof res.open_count === "number") ? res.open_count : 0;
      } catch (_e) { /* ignore if passcode not yet entered */ }
    },
    async switchToList() {
      this.activeTab = "list";
      await this.loadList();
    },
    async changeFilter(st) {
      this.filterStatus = st;
      await this.loadList();
    },
    async loadList() {
      this.loadingList = true;
      this.listError = "";
      try {
        const res = await apiService.listFeedback({ status: this.filterStatus, limit: 100 });
        this.items = (res && Array.isArray(res.items)) ? res.items : [];
        if (this.filterStatus === "open") {
          this.openCount = this.items.length;
        } else if (res && typeof res.open_count === "number") {
          this.openCount = res.open_count;
        }
      } catch (e) {
        this.listError = (e && e.message) || "加载反馈失败";
      } finally {
        this.loadingList = false;
      }
    },
    async submit() {
      const msg = this.message.trim();
      if (!msg || this.submitting) return;
      this.submitting = true;
      this.submitError = "";
      this.submitSuccess = false;
      try {
        const payload = {
          category: this.category,
          message: msg,
          nickname: (this.nickname || "").trim()
        };
        if (this.attachContext) {
          payload.context = this.diagnosticContext;
        }
        await apiService.submitFeedback(payload);
        this.message = "";
        this.submitSuccess = true;
        this.openCount += 1;
        this.$store.commit("ui/showToast", { message: "反馈已提交，感谢支持！", type: "info" });
      } catch (e) {
        this.submitError = (e && e.message) || "提交失败，请检查访问口令或网络";
      } finally {
        this.submitting = false;
      }
    },
    async toggleStatus(item) {
      const next = item.status === "resolved" ? "open" : "resolved";
      try {
        const updated = await apiService.updateFeedbackStatus(item.id, next);
        item.status = updated.status;
        if (this.filterStatus !== "all" && item.status !== this.filterStatus) {
          this.items = this.items.filter(x => x.id !== item.id);
        }
        this.loadCountSilent();
      } catch (e) {
        this.$store.commit("ui/showToast", { message: (e && e.message) || "更新失败", type: "error" });
      }
    },
    async removeItem(item) {
      try {
        await apiService.deleteFeedback(item.id);
        this.items = this.items.filter(x => x.id !== item.id);
        this.loadCountSilent();
      } catch (e) {
        this.$store.commit("ui/showToast", { message: (e && e.message) || "删除失败", type: "error" });
      }
    },
    async copyMarkdownSummary() {
      if (!this.items.length) return;
      const lines = this.items.map((it, idx) => {
        const ctx = it.context || {};
        const meta = [
          this.categoryLabel(it.category),
          it.status === "resolved" ? "已解决" : "待处理",
          it.nickname ? `反馈人:${it.nickname}` : "",
          ctx.room_id ? `房#${ctx.room_id}` : "",
          ctx.edition ? this.editionLabel(ctx.edition) : "",
          ctx.phase || "",
          ctx.client || "",
          ctx.viewport || ""
        ].filter(Boolean).join(" | ");
        return `${idx + 1}. [${meta}] ${it.message}`;
      });
      const text = `### 血染钟楼用户反馈汇总 (${this.items.length} 条)\n${lines.join("\n")}`;
      try {
        await navigator.clipboard.writeText(text);
      } catch (_e) {
        const el = document.createElement("textarea");
        el.value = text;
        document.body.appendChild(el);
        el.select();
        document.execCommand("copy");
        document.body.removeChild(el);
      }
      this.copiedSummary = true;
      clearTimeout(this.copyTimer);
      this.copyTimer = setTimeout(() => { this.copiedSummary = false; }, 2000);
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.feedback-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.72);
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding: calc(48px + env(safe-area-inset-top, 0px)) 12px calc(20px + env(safe-area-inset-bottom, 0px));
  z-index: 165;
  overflow-y: auto;
}

.feedback-modal {
  background: rgba(20, 20, 30, 0.96);
  border: 2px solid rgba(255, 255, 255, 0.16);
  border-radius: 14px;
  width: 100%;
  max-width: 440px;
  overflow: hidden;
  box-shadow: 0 12px 36px rgba(0, 0, 0, 0.65);

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 18px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);

    h3 {
      margin: 0;
      font-size: 1rem;
      text-align: left;
    }
  }

  &__close {
    background: none;
    border: none;
    color: #fff;
    opacity: 0.7;
    font-size: 1.1rem;
    padding: 4px;
    cursor: pointer;

    &:hover {
      opacity: 1;
    }
  }

  &__tabs {
    display: flex;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);
  }

  &__tab {
    flex: 1;
    padding: 10px 8px;
    background: transparent;
    border: none;
    border-bottom: 2px solid transparent;
    color: rgba(255, 255, 255, 0.65);
    font-size: 0.85rem;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;

    &.active {
      color: #fff;
      font-weight: 600;
      border-bottom-color: $townsfolk;
      background: rgba($townsfolk, 0.1);
    }
  }

  &__badge {
    background: rgba($demon, 0.85);
    color: #fff;
    border-radius: 999px;
    padding: 1px 6px;
    font-size: 0.68rem;
    font-weight: 700;
  }

  &__body {
    padding: 14px 16px 18px;
    max-height: 70dvh;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  &__cats {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  &__cat {
    flex: 1 1 calc(50% - 6px);
    padding: 7px 8px;
    border-radius: 8px;
    border: 1px solid rgba(255, 255, 255, 0.16);
    background: rgba(255, 255, 255, 0.05);
    color: rgba(255, 255, 255, 0.82);
    font-size: 0.78rem;
    cursor: pointer;

    &.active {
      border-color: $townsfolk;
      background: rgba($townsfolk, 0.24);
      color: #fff;
      font-weight: 600;
    }
  }

  &__field {
    position: relative;
  }

  &__textarea {
    width: 100%;
    box-sizing: border-box;
    background: rgba(255, 255, 255, 0.06);
    border: 1px solid rgba(255, 255, 255, 0.2);
    border-radius: 8px;
    padding: 10px;
    color: #fff;
    font-size: 0.86rem;
    line-height: 1.5;
    resize: vertical;
    outline: none;

    &:focus {
      border-color: $townsfolk;
    }
  }

  &__counter {
    text-align: right;
    font-size: 0.7rem;
    opacity: 0.5;
    margin-top: 3px;
  }

  &__nick-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  &__label {
    font-size: 0.78rem;
    opacity: 0.75;
    white-space: nowrap;
  }

  &__input {
    flex: 1;
    min-width: 0;
    background: rgba(255, 255, 255, 0.06);
    border: 1px solid rgba(255, 255, 255, 0.18);
    border-radius: 8px;
    padding: 6px 10px;
    color: #fff;
    font-size: 0.82rem;
    outline: none;

    &:focus {
      border-color: $townsfolk;
    }
  }

  &__diag-toggle {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 0.78rem;
    opacity: 0.85;
    cursor: pointer;

    input {
      width: 16px;
      height: 16px;
    }
  }

  &__diag-preview {
    font-size: 0.72rem;
    color: #a8c7ff;
    background: rgba($townsfolk, 0.12);
    border: 1px solid rgba($townsfolk, 0.28);
    border-radius: 8px;
    padding: 6px 10px;
    text-align: left;
    word-break: break-all;
  }

  &__err {
    font-size: 0.78rem;
    color: #ff9e9e;
    background: rgba($demon, 0.18);
    border: 1px solid rgba($demon, 0.45);
    border-radius: 8px;
    padding: 7px 10px;
    text-align: left;
  }

  &__ok {
    font-size: 0.78rem;
    color: #9ef5b9;
    background: rgba(34, 197, 94, 0.16);
    border: 1px solid rgba(34, 197, 94, 0.45);
    border-radius: 8px;
    padding: 7px 10px;
    text-align: left;
  }

  &__actions {
    display: flex;
    justify-content: center;
    margin-top: 4px;
  }

  &__submit {
    width: 100%;
    padding: 10px 16px;
    font-size: 0.9rem;
  }

  &__toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    flex-wrap: wrap;
  }

  &__filters {
    display: flex;
    gap: 5px;
  }

  &__pill {
    padding: 4px 9px;
    border-radius: 999px;
    border: 1px solid rgba(255, 255, 255, 0.2);
    background: rgba(255, 255, 255, 0.06);
    color: rgba(255, 255, 255, 0.85);
    font-size: 0.72rem;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    gap: 4px;

    &.active {
      border-color: $townsfolk;
      background: rgba($townsfolk, 0.28);
      color: #fff;
    }

    &:disabled {
      opacity: 0.4;
      cursor: default;
    }
  }

  &__empty {
    text-align: center;
    font-size: 0.8rem;
    opacity: 0.6;
    padding: 24px 8px;
  }

  &__list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
}

.feedback-card {
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.12);
  border-radius: 10px;
  padding: 10px 12px;
  text-align: left;
  display: flex;
  flex-direction: column;
  gap: 6px;

  &.is-resolved {
    opacity: 0.65;
  }

  &__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    flex-wrap: wrap;
  }

  &__tags {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-wrap: wrap;
  }

  &__cat {
    font-size: 0.68rem;
    padding: 1px 6px;
    border-radius: 6px;
    font-weight: 600;
    background: rgba($townsfolk, 0.25);
    color: #b7d7ff;

    &.cat-bug {
      background: rgba($demon, 0.25);
      color: #ffb0b0;
    }

    &.cat-balance {
      background: rgba($fabled, 0.22);
      color: #ffe399;
    }
  }

  &__status {
    font-size: 0.66rem;
    padding: 1px 6px;
    border-radius: 6px;
    background: rgba(255, 255, 255, 0.1);

    &.resolved {
      background: rgba(34, 197, 94, 0.22);
      color: #9ef5b9;
    }
  }

  &__nick {
    font-size: 0.72rem;
    opacity: 0.8;
  }

  &__time {
    font-size: 0.68rem;
    opacity: 0.5;
  }

  &__msg {
    font-size: 0.82rem;
    line-height: 1.48;
    white-space: pre-wrap;
    word-break: break-word;
  }

  &__ctx {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;

    span {
      font-size: 0.66rem;
      padding: 1px 6px;
      border-radius: 4px;
      background: rgba(255, 255, 255, 0.08);
      opacity: 0.78;
    }
  }

  &__ops {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    margin-top: 2px;
  }

  &__op-btn {
    background: rgba(255, 255, 255, 0.08);
    border: 1px solid rgba(255, 255, 255, 0.18);
    border-radius: 6px;
    color: #fff;
    font-size: 0.7rem;
    padding: 3px 8px;
    cursor: pointer;

    &.is-danger {
      border-color: rgba($demon, 0.5);
      color: #ffa6a6;
    }
  }
}
</style>
