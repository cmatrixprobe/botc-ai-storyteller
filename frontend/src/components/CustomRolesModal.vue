<!-- CustomRolesModal 真人说书人/房主开局手动配板子弹窗
  [IN]  store（当前剧本角色列表、玩家人数、customRoles）
  [OUT] LobbyScreen.vue（大厅 Card 3 入口）
  [POS] 允许说书人开局前自定义上场角色池，校验人数与阵营配比 -->
<template>
  <div class="cr-overlay" @click.self="$emit('close')" role="dialog" aria-label="自定义角色板子" aria-modal="true">
    <div class="cr-modal">
      <div class="cr-modal__header">
        <div>
          <h2 class="cr-modal__title">自定义上场板子 · {{ editionName }}</h2>
          <p class="cr-modal__sub">
            目标人数 {{ targetTotal }} 人（标准 {{ baseDist.t }}镇 / {{ baseDist.o }}外 / {{ baseDist.m }}爪 / {{ baseDist.d }}魔）
            <span v-if="outsiderHint" class="cr-hint"> · {{ outsiderHint }}</span>
          </p>
        </div>
        <button class="cr-modal__close" @click="$emit('close')" aria-label="关闭">
          <font-awesome-icon icon="times" />
        </button>
      </div>

      <div class="cr-summary">
        <span class="cr-chip" :class="{ ok: counts.townsfolk === expectedCounts.t }">镇民 {{ counts.townsfolk }}/{{ expectedCounts.t }}</span>
        <span class="cr-chip" :class="{ ok: counts.outsider === expectedCounts.o }">外来者 {{ counts.outsider }}/{{ expectedCounts.o }}</span>
        <span class="cr-chip" :class="{ ok: counts.minion === expectedCounts.m }">爪牙 {{ counts.minion }}/{{ expectedCounts.m }}</span>
        <span class="cr-chip" :class="{ ok: counts.demon === expectedCounts.d }">恶魔 {{ counts.demon }}/{{ expectedCounts.d }}</span>
        <span class="cr-total" :class="{ ok: selectedIds.length === targetTotal }">
          总计 {{ selectedIds.length }}/{{ targetTotal }}
        </span>
      </div>

      <!-- Cross-edition mix-and-match filter + BotC JSON import/export toolbar (Feature #6) -->
      <div class="cr-toolbar">
        <div class="cr-pool-tabs">
          <button
            v-for="tab in poolTabs"
            :key="tab.id"
            type="button"
            class="cr-pool-tab"
            :class="{ active: poolFilter === tab.id }"
            @click="poolFilter = tab.id"
          >{{ tab.label }}</button>
        </div>
        <div class="cr-json-ops">
          <button type="button" class="cr-btn" @click="showJsonBox = !showJsonBox">
            {{ showJsonBox ? '收起 JSON' : '导入 JSON 剧本' }}
          </button>
          <button type="button" class="cr-btn" :disabled="!selectedIds.length" @click="exportJson">
            {{ jsonCopied ? '已复制 JSON' : '导出 JSON' }}
          </button>
        </div>
      </div>

      <!-- Optional BotC Standard JSON Script Importer -->
      <div v-if="showJsonBox" class="cr-json-box">
        <div class="cr-json-box__head">
          <span>粘贴标准 BotC JSON（或选择 .json 文件），自动匹配已实现的 72 个角色：</span>
          <label class="cr-btn cr-file-btn">
            选择文件
            <input type="file" accept=".json,application/json" style="display:none" @change="onJsonFile" />
          </label>
        </div>
        <textarea
          v-model="jsonInput"
          class="cr-json-box__input"
          rows="3"
          placeholder='例如：["washerwoman","dreamer","empath","monk","slayer","poisoner","fanggu"] 或官方带 _meta 的剧本 JSON'
        ></textarea>
        <div class="cr-json-box__foot">
          <span v-if="jsonNotice" class="cr-json-notice">{{ jsonNotice }}</span>
          <button type="button" class="cr-btn is-accent" @click="applyJsonText">解析并应用</button>
        </div>
      </div>

      <!-- Active Jinxes warning banner (Feature #6) -->
      <div v-if="activeJinxes.length > 0" class="cr-jinx-banner">
        <div class="cr-jinx-banner__title">⚡ 检测到 {{ activeJinxes.length }} 条官方相克规则（Jinxes）</div>
        <div v-for="(jx, idx) in activeJinxes" :key="idx" class="cr-jinx-item">
          <strong>{{ roleDisplayName(jx.a) }} × {{ roleDisplayName(jx.b) }}</strong>：{{ jx.reason }}
        </div>
      </div>

      <div class="cr-modal__body">
        <div v-for="grp in roleGroups" :key="grp.team" class="cr-group">
          <div class="cr-group__title" :class="'type--' + grp.team">{{ grp.label }}</div>
          <div class="cr-grid">
            <button
              v-for="r in grp.roles"
              :key="r.id"
              class="cr-role"
              :class="['type--' + grp.team, { selected: isSelected(r.id) }]"
              @click="toggleRole(r.id)"
              :title="r.ability"
            >
              <img v-if="roleIcon(r.id)" :src="roleIcon(r.id)" :alt="r.name" class="cr-role__icon" />
              <span class="cr-role__name">{{ r.name }}</span>
            </button>
          </div>
        </div>
      </div>

      <div class="cr-modal__footer">
        <button class="cr-btn" @click="autoFill">随机补齐</button>
        <button class="cr-btn" @click="clearCustom">恢复 AI 自动配板</button>
        <button
          class="button townsfolk cr-confirm-btn"
          :class="{ disabled: !isValid }"
          :disabled="!isValid"
          @click="confirmBoard"
        >
          确认使用此板子 ({{ selectedIds.length }}/{{ targetTotal }})
        </button>
      </div>
    </div>
  </div>
</template>

<script>
import { mapState, mapGetters } from "vuex";
import { IMPLEMENTED_ROLE_IDS, findActiveJinxes, normalizeRoleId } from "../jinxes";

const DIST = {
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

export default {
  name: "CustomRolesModal",
  data() {
    return {
      selectedIds: [],
      poolFilter: "current", // 'current' | 'all' | 'tb' | 'bmr' | 'snv'
      showJsonBox: false,
      jsonInput: "",
      jsonNotice: "",
      jsonCopied: false,
      copyTimer: null
    };
  },
  computed: {
    ...mapState(["edition", "seatCount", "customRoles"]),
    ...mapGetters(["currentRoles", "allImplementedRoles", "rolesByKey"]),
    ...mapGetters("players", ["playerCount"]),
    poolTabs() {
      return [
        { id: "current", label: `当前(${this.editionName})` },
        { id: "all", label: "全部80角色混搭" },
        { id: "tb", label: "暗流" },
        { id: "bmr", label: "黯月" },
        { id: "snv", label: "梦殒" },
        { id: "exp", label: "实验(+8)" }
      ];
    },
    activeJinxes() {
      return findActiveJinxes(this.selectedIds);
    },
    editionId() {
      return (this.edition && this.edition.id) || "tb";
    },
    editionName() {
      const m = { tb: "暗流涌动", bmr: "黯月初升", snv: "梦殒春宵", bc: "残环碎轨", ud: "死无定数", cf: "瓦釜雷鸣" };
      return m[this.editionId] || this.editionId;
    },
    targetTotal() {
      const n = this.playerCount >= 5 ? this.playerCount : this.seatCount;
      return Math.max(5, Math.min(15, n || 7));
    },
    baseDist() {
      return DIST[this.targetTotal] || DIST[7];
    },
    outsiderDelta() {
      let delta = 0;
      if (this.selectedIds.includes("baron")) delta += 2;
      if (this.selectedIds.includes("fanggu")) delta += 1;
      if (this.selectedIds.includes("vigormortis")) delta -= 1;
      return delta;
    },
    outsiderHint() {
      const notes = [];
      if (this.selectedIds.includes("baron")) notes.push("男爵 +2外来者");
      if (this.selectedIds.includes("godfather")) notes.push("教父 ±1外来者");
      if (this.selectedIds.includes("fanggu")) notes.push("方古 +1外来者");
      if (this.selectedIds.includes("vigormortis")) notes.push("亡骨魔 -1外来者");
      return notes.join(" / ");
    },
    expectedCounts() {
      const o = Math.max(0, Math.min(4, this.baseDist.o + this.outsiderDelta));
      const t = Math.max(0, this.targetTotal - this.baseDist.d - this.baseDist.m - o);
      return { t, o, m: this.baseDist.m, d: this.baseDist.d };
    },
    roleGroups() {
      const basePool = Array.isArray(this.allImplementedRoles) ? this.allImplementedRoles : [];
      const expSet = new Set(["preacher", "farmer", "balloonist", "cannibal", "amnesiac", "marionette", "mezepheles", "widow"]);
      let all;
      if (this.poolFilter === "current") {
        all = this.currentRoles ? Array.from(this.currentRoles.values()) : [];
      } else if (this.poolFilter === "all") {
        all = basePool;
      } else if (this.poolFilter === "exp") {
        all = basePool.filter(r => r && expSet.has(r.id));
      } else {
        all = basePool.filter(r => r && r.edition === this.poolFilter);
      }
      const make = (team, label) => ({
        team,
        label,
        roles: all
          .filter(r => r && r.team === team)
          .map(r => {
            const k = "roles." + r.id;
            const ak = "roles." + r.id + "_ability";
            return {
              id: r.id,
              team,
              name: this.$te(k) ? this.$t(k) : r.name,
              ability: this.$te(ak) ? this.$t(ak) : (r.ability || "")
            };
          })
      });
      return [
        make("townsfolk", "镇民"),
        make("outsider", "外来者"),
        make("minion", "爪牙"),
        make("demon", "恶魔")
      ];
    },
    counts() {
      const c = { townsfolk: 0, outsider: 0, minion: 0, demon: 0 };
      const map = this.rolesByKey || new Map();
      this.selectedIds.forEach(id => {
        const r = map.get(id);
        if (r && c[r.team] !== undefined) c[r.team]++;
      });
      return c;
    },
    isValid() {
      if (this.selectedIds.length !== this.targetTotal) return false;
      if (this.counts.demon !== this.expectedCounts.d) return false;
      if (this.counts.minion !== this.expectedCounts.m) return false;
      // Godfather allows +-1 outsider tolerance
      if (this.selectedIds.includes("godfather")) {
        return Math.abs(this.counts.outsider - this.expectedCounts.o) <= 1;
      }
      return this.counts.outsider === this.expectedCounts.o && this.counts.townsfolk === this.expectedCounts.t;
    }
  },
  created() {
    if (Array.isArray(this.customRoles) && this.customRoles.length) {
      this.selectedIds = [...this.customRoles];
      const hasOtherEd = this.selectedIds.some(id => {
        const r = this.rolesByKey && this.rolesByKey.get(id);
        return r && r.edition && r.edition !== this.editionId;
      });
      if (hasOtherEd) {
        this.poolFilter = "all";
      }
    }
  },
  beforeDestroy() {
    clearTimeout(this.copyTimer);
  },
  methods: {
    roleDisplayName(id) {
      const key = "roles." + id;
      if (this.$te && this.$te(key)) return this.$t(key);
      const r = this.rolesByKey && this.rolesByKey.get(id);
      return (r && r.name) || id;
    },
    onJsonFile(ev) {
      const file = ev.target && ev.target.files && ev.target.files[0];
      if (!file) return;
      const reader = new FileReader();
      reader.onload = () => {
        this.jsonInput = String(reader.result || "");
        this.applyJsonText();
      };
      reader.readAsText(file);
    },
    applyJsonText() {
      this.jsonNotice = "";
      let parsed;
      try {
        parsed = JSON.parse(this.jsonInput.trim());
      } catch (_e) {
        this.jsonNotice = "JSON 格式有误，请检查括号与引号。";
        return;
      }
      if (!Array.isArray(parsed)) {
        this.jsonNotice = "标准 BotC 剧本 JSON 应为数组（如 [\"washerwoman\", ...]）。";
        return;
      }
      const matched = [];
      const skipped = [];
      parsed.forEach(item => {
        if (!item) return;
        const rawId = typeof item === "string" ? item : item.id;
        if (!rawId || rawId === "_meta") return;
        const norm = normalizeRoleId(rawId);
        if (IMPLEMENTED_ROLE_IDS.has(norm)) {
          if (!matched.includes(norm)) matched.push(norm);
        } else {
          skipped.push(rawId);
        }
      });
      if (matched.length === 0) {
        this.jsonNotice = "未匹配到已实现的 72 个官方角色，请检查角色 ID。";
        return;
      }
      this.selectedIds = matched;
      this.poolFilter = "all";
      this.jsonNotice = skipped.length
        ? `已导入 ${matched.length} 个角色；跳过 ${skipped.length} 个暂未实现角色（${skipped.slice(0, 4).join("、")}${skipped.length > 4 ? "…" : ""}）。`
        : `已成功导入 ${matched.length} 个角色！`;
    },
    async exportJson() {
      const payload = JSON.stringify(
        [{ id: "_meta", name: `自定义板子(${this.selectedIds.length}人)`, author: "BotC-NAS" }, ...this.selectedIds],
        null,
        2
      );
      try {
        await navigator.clipboard.writeText(payload);
      } catch (_e) {
        const el = document.createElement("textarea");
        el.value = payload;
        document.body.appendChild(el);
        el.select();
        document.execCommand("copy");
        document.body.removeChild(el);
      }
      this.jsonCopied = true;
      clearTimeout(this.copyTimer);
      this.copyTimer = setTimeout(() => { this.jsonCopied = false; }, 2000);
    },
    isSelected(id) {
      return this.selectedIds.includes(id);
    },
    toggleRole(id) {
      const idx = this.selectedIds.indexOf(id);
      if (idx >= 0) {
        this.selectedIds.splice(idx, 1);
      } else {
        this.selectedIds.push(id);
      }
    },
    roleIcon(id) {
      try {
        return require(`../assets/icons/${id}.png`);
      } catch (_e) {
        return "";
      }
    },
    autoFill() {
      const shuffle = arr => [...arr].sort(() => Math.random() - 0.5);
      const byTeam = team => this.roleGroups.find(g => g.team === team).roles.map(r => r.id);

      const pickInto = (team, need) => {
        const pool = shuffle(byTeam(team).filter(id => !this.selectedIds.includes(id)));
        let cur = this.counts[team];
        while (cur < need && pool.length) {
          this.selectedIds.push(pool.pop());
          cur++;
        }
      };

      // Pick demon & minions first so Baron/Fang Gu/Vigormortis adjust outsider targets cleanly
      pickInto("demon", this.baseDist.d);
      pickInto("minion", this.baseDist.m);
      const exp = this.expectedCounts;
      pickInto("outsider", exp.o);
      pickInto("townsfolk", exp.t);
    },
    clearCustom() {
      this.selectedIds = [];
      this.$store.commit("setCustomRoles", []);
      this.$emit("close");
    },
    confirmBoard() {
      if (!this.isValid) return;
      this.$store.commit("setCustomRoles", this.selectedIds);
      this.$emit("close");
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.cr-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.72);
  z-index: 215;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: calc(52px + env(safe-area-inset-top, 0px)) 14px calc(16px + env(safe-area-inset-bottom, 0px));
}

.cr-modal {
  width: 100%;
  max-width: 680px;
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
  &__sub { font-size: 0.74rem; opacity: 0.65; margin: 3px 0 0; text-align: left; }
  &__close { background: none; border: none; color: rgba(255, 255, 255, 0.7); font-size: 1.05rem; cursor: pointer; padding: 6px; }

  &__body {
    flex: 1;
    overflow-y: auto;
    padding: 12px 16px 18px;
  }

  &__footer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 16px;
    border-top: 1px solid rgba(255, 255, 255, 0.1);
    background: rgba(0, 0, 0, 0.25);
  }
}

.cr-hint { color: $fabled; }

.cr-summary {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 8px 16px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  font-size: 0.74rem;
}

.cr-chip,
.cr-total {
  padding: 2px 8px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.14);
  font-variant-numeric: tabular-nums;

  &.ok {
    border-color: #2ecc71;
    color: #95f2bc;
    background: rgba(46, 204, 113, 0.14);
  }
}

.cr-total { margin-left: auto; font-weight: 700; }

.cr-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px 16px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}

.cr-pool-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.cr-pool-tab {
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.18);
  background: rgba(255, 255, 255, 0.05);
  color: rgba(255, 255, 255, 0.8);
  font-size: 0.72rem;
  cursor: pointer;

  &.active {
    border-color: $townsfolk;
    background: rgba($townsfolk, 0.25);
    color: #fff;
    font-weight: 600;
  }
}

.cr-json-ops {
  display: flex;
  gap: 6px;
}

.cr-json-box {
  padding: 10px 16px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(0, 0, 0, 0.26);
  display: flex;
  flex-direction: column;
  gap: 6px;

  &__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 0.72rem;
    opacity: 0.8;
  }

  &__input {
    width: 100%;
    box-sizing: border-box;
    background: rgba(255, 255, 255, 0.06);
    border: 1px solid rgba(255, 255, 255, 0.18);
    border-radius: 8px;
    padding: 8px;
    color: #fff;
    font-family: monospace;
    font-size: 0.74rem;
    resize: vertical;
  }

  &__foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
}

.cr-json-notice {
  font-size: 0.72rem;
  color: #ffe399;
}

.cr-jinx-banner {
  padding: 8px 16px;
  background: rgba($fabled, 0.14);
  border-bottom: 1px solid rgba($fabled, 0.38);
  text-align: left;

  &__title {
    font-size: 0.76rem;
    font-weight: 700;
    color: $fabled;
    margin-bottom: 4px;
  }
}

.cr-jinx-item {
  font-size: 0.72rem;
  line-height: 1.45;
  color: rgba(255, 255, 255, 0.88);
  margin-top: 2px;
}

.cr-group {
  margin-bottom: 14px;
  &__title {
    font-size: 0.78rem;
    font-weight: 700;
    margin-bottom: 6px;
    text-align: left;
    &.type--townsfolk { color: #7ec4ff; }
    &.type--outsider { color: #a3d9ff; }
    &.type--minion { color: #ff9c9c; }
    &.type--demon { color: #ff6b6b; }
  }
}

.cr-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(112px, 1fr));
  gap: 6px;
}

.cr-role {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 8px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.12);
  background: rgba(255, 255, 255, 0.04);
  color: rgba(255, 255, 255, 0.85);
  font-size: 0.75rem;
  cursor: pointer;
  text-align: left;

  &.selected.type--townsfolk,
  &.selected.type--outsider {
    background: rgba($townsfolk, 0.28);
    border-color: $townsfolk;
    color: #fff;
    font-weight: 600;
  }

  &.selected.type--minion,
  &.selected.type--demon {
    background: rgba($demon, 0.3);
    border-color: $demon;
    color: #fff;
    font-weight: 600;
  }

  &__icon {
    width: 24px;
    height: 24px;
    border-radius: 50%;
    background: #f5efe0;
    padding: 2px;
    object-fit: contain;
    flex-shrink: 0;
  }

  &__name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.cr-btn {
  padding: 6px 12px;
  border-radius: 6px;
  border: 1px solid rgba(255, 255, 255, 0.2);
  background: rgba(255, 255, 255, 0.06);
  color: rgba(255, 255, 255, 0.88);
  font-size: 0.76rem;
  cursor: pointer;
  &:hover { border-color: $townsfolk; }
}

.cr-confirm-btn {
  font-size: 0.8rem;
  padding: 4px 12px;
}
</style>
