<!-- StatsModal 历史战绩与胜率榜弹窗（服务端持久化存储）
  [IN]  services/StatsService（GET /v1/stats/history）
  [OUT] HomeScreen.vue / GameEndScreen.vue
  [POS] 展示全服胜率榜、按昵称筛选的好坏阵营胜率、三剧本战绩及历史对局全员明细 -->
<template>
  <div class="stats-overlay" @click.self="$emit('close')" role="dialog" aria-label="历史战绩" aria-modal="true">
    <div class="stats-modal">
      <div class="stats-modal__header">
        <div>
          <h2 class="stats-modal__title">
            <template v-if="activeReview">历史复盘 · 房间 #{{ activeReview.room_id }}</template>
            <template v-else>历史战绩</template>
          </h2>
          <p class="stats-modal__sub">
            <template v-if="activeReview">完整上帝视角魔典回放 · 分夜行动 / 投票记录 / AI 决策</template>
            <template v-else>服务端持久化存储 · 支持全服胜率榜与一键回看魔典复盘</template>
          </p>
        </div>
        <div class="stats-modal__header-actions">
          <button v-if="activeReview" class="stats-pill" @click="closeReview">
            <font-awesome-icon icon="arrow-left" /> 返回战绩
          </button>
          <button v-else class="stats-modal__icon-btn" @click="loadStats(false)" :disabled="loading" aria-label="刷新">
            <font-awesome-icon icon="redo" :spin="loading" />
          </button>
          <button class="stats-modal__icon-btn" @click="$emit('close')" aria-label="关闭">
            <font-awesome-icon icon="times" />
          </button>
        </div>
      </div>

      <!-- Nickname Filter Bar -->
      <div class="stats-modal__filter" v-if="!activeReview && leaderboard.length > 0">
        <span class="stats-modal__filter-label">昵称筛选：</span>
        <div class="stats-modal__pills">
          <button
            class="stats-pill"
            :class="{ active: selectedNick === '__all__' }"
            @click="selectedNick = '__all__'"
          >全部 ({{ totalMatches }}局)</button>
          <button
            v-for="p in leaderboard"
            :key="p.nickname"
            class="stats-pill"
            :class="{ active: selectedNick === p.nickname }"
            @click="selectedNick = p.nickname"
          >{{ p.nickname }} ({{ p.played + p.dm_games }})</button>
        </div>
      </div>

      <div class="stats-modal__body" ref="modalBody">
        <div v-if="loadingReview" class="stats-empty">
          <font-awesome-icon icon="spinner" spin /> 正在加载完整上帝视角魔典复盘...
        </div>

        <ReviewPanel v-else-if="activeReview" :report="activeReview" />

        <div v-else-if="loading && !statsData" class="stats-empty">
          <font-awesome-icon icon="spinner" spin /> 正在加载服务端战绩...
        </div>

        <div v-else-if="error" class="stats-empty stats-empty--err">
          <p>{{ error }}</p>
          <button class="button stats-retry-btn" @click="loadStats(true)">重试</button>
        </div>

        <div v-else-if="totalMatches === 0" class="stats-empty">
          当前暂无已完赛的对局记录。每局游戏结束后服务端会自动保存全员战绩！
        </div>

        <!-- ==================== Server-Wide All View ==================== -->
        <template v-else-if="selectedNick === '__all__'">
          <!-- Server KPI Grid -->
          <div class="stats-kpi-grid">
            <div class="stats-kpi">
              <div class="stats-kpi__label">总对局数</div>
              <div class="stats-kpi__val">{{ serverSummary.total_matches }}</div>
              <div class="stats-kpi__sub">已完成对局</div>
            </div>
            <div class="stats-kpi is-good">
              <div class="stats-kpi__label">善良胜率</div>
              <div class="stats-kpi__val">{{ serverSummary.good_rate }}%</div>
              <div class="stats-kpi__sub">{{ serverSummary.good_wins }} 胜</div>
            </div>
            <div class="stats-kpi is-evil">
              <div class="stats-kpi__label">邪恶胜率</div>
              <div class="stats-kpi__val">{{ serverSummary.evil_rate }}%</div>
              <div class="stats-kpi__sub">{{ serverSummary.evil_wins }} 胜</div>
            </div>
            <div class="stats-kpi">
              <div class="stats-kpi__label">参战玩家</div>
              <div class="stats-kpi__val">{{ leaderboard.length }}</div>
              <div class="stats-kpi__sub">不含机器人</div>
            </div>
          </div>

          <!-- Per-Edition Summary Strip -->
          <div class="stats-editions">
            <div v-for="ed in serverEditionRows" :key="ed.id" class="stats-ed-chip">
              <span class="stats-ed-chip__name">{{ ed.name }}</span>
              <span class="stats-ed-chip__val">
                {{ ed.matches }}局
                <template v-if="ed.matches > 0">· 善{{ ed.good_wins }} / 恶{{ ed.evil_wins }}</template>
              </span>
            </div>
          </div>

          <!-- Player Leaderboard -->
          <div v-if="leaderboard.length > 0" class="stats-section">
            <div class="stats-section-head">
              <div class="stats-list-title">玩家胜率榜（点击昵称查看个人明细）</div>
              <button
                class="stats-pill stats-pill--sm"
                :class="{ active: showAliasPanel }"
                @click="showAliasPanel = !showAliasPanel"
              >
                <font-awesome-icon icon="link" />
                合并别名<template v-if="aliases.length > 0"> ({{ aliases.length }})</template>
              </button>
            </div>

            <!-- Collapsible Manual Player Alias Merge Panel -->
            <div v-if="showAliasPanel" class="stats-alias-panel">
              <div class="stats-alias-panel__hint">
                把不同浏览器或改名前后的昵称合并为同一位玩家（立即生效，可随时撤销）：
              </div>
              <div class="stats-alias-panel__form">
                <select v-model="aliasSource" class="stats-alias-input" aria-label="旧昵称">
                  <option value="">选择旧昵称…</option>
                  <option v-for="p in leaderboard" :key="'src-' + p.nickname" :value="p.nickname">
                    {{ p.nickname }} ({{ p.played + p.dm_games }}局)
                  </option>
                  <option value="__custom__">手动输入其他昵称…</option>
                </select>
                <input
                  v-if="aliasSource === '__custom__'"
                  v-model.trim="aliasCustomSource"
                  type="text"
                  maxlength="32"
                  class="stats-alias-input"
                  placeholder="输入旧昵称（如 玩家6）"
                />
                <span class="stats-alias-arrow">→</span>
                <select v-model="aliasTarget" class="stats-alias-input" aria-label="合并到主昵称">
                  <option value="">合并到主昵称…</option>
                  <option
                    v-for="p in targetCandidates"
                    :key="'tgt-' + p.nickname"
                    :value="p.nickname"
                  >{{ p.nickname }}</option>
                </select>
                <button
                  class="stats-alias-btn"
                  :disabled="aliasSaving || !effectiveAliasSource || !aliasTarget"
                  @click="submitAlias"
                >{{ aliasSaving ? '合并中…' : '确认合并' }}</button>
              </div>
              <div v-if="aliasError" class="stats-alias-err">{{ aliasError }}</div>
              <div v-if="aliases.length > 0" class="stats-alias-chips">
                <span v-for="a in aliases" :key="a.alias" class="stats-alias-chip">
                  <span>{{ a.alias }} → <strong>{{ a.target }}</strong></span>
                  <button
                    class="stats-alias-chip__del"
                    :disabled="aliasSaving"
                    @click="removeAlias(a.alias)"
                    aria-label="撤销合并"
                    title="撤销此合并规则"
                  >×</button>
                </span>
              </div>
            </div>

            <div class="stats-board">
              <button
                v-for="(p, idx) in leaderboard"
                :key="p.nickname"
                class="stats-board__row"
                @click="selectedNick = p.nickname"
              >
                <span class="stats-board__rank" :class="{ 'is-top': idx < 3 }">#{{ idx + 1 }}</span>
                <div class="stats-board__info">
                  <div class="stats-board__name">
                    <strong>{{ p.nickname }}</strong>
                    <span v-if="p.top_role" class="stats-muted">常玩 {{ roleName(p.top_role) }}</span>
                    <span v-if="p.dm_games" class="stats-tag tag--dm">主持{{ p.dm_games }}局</span>
                  </div>
                  <div class="stats-board__sub">
                    <span>{{ p.wins }}胜 {{ p.losses }}负（{{ p.played }}局）</span>
                    <span v-if="p.good_played">· 善{{ p.good_rate }}%</span>
                    <span v-if="p.evil_played">· 恶{{ p.evil_rate }}%</span>
                  </div>
                </div>
                <div class="stats-board__rate">
                  {{ p.played > 0 ? `${p.win_rate}%` : '—' }}
                </div>
              </button>
            </div>
          </div>

          <!-- Recent All-Server Matches -->
          <div class="stats-section">
            <div class="stats-list-title">近期对局明细（共 {{ allMatches.length }} 局）</div>
            <div class="stats-list">
              <div
                v-for="m in allMatches"
                :key="m.id"
                class="stats-match-card"
                @click="toggleExpand(m.id)"
              >
                <div class="stats-match-card__head">
                  <div class="stats-row__top">
                    <span class="stats-tag" :class="m.winner === 'good' ? 'tag--good' : 'tag--evil'">
                      {{ m.winner === 'good' ? '善良胜' : '邪恶胜' }}
                    </span>
                    <span class="stats-tag tag--ed">{{ editionName(m.edition) }}</span>
                    <span class="stats-match-card__meta">
                      {{ m.player_count }}人局 · {{ m.day_count }}天
                      <template v-if="m.has_human_dm"> · 真人说书人</template>
                    </span>
                  </div>
                  <div class="stats-match-card__right">
                    <span class="stats-match-card__time">{{ formatTime(m.finished_at) }}</span>
                    <button
                      class="stats-review-btn"
                      @click.stop="openMatchReview(m.room_id)"
                      title="打开该局完整上帝视角魔典复盘"
                    >看复盘</button>
                  </div>
                </div>
                <div v-if="m.win_reason" class="stats-match-card__reason">{{ m.win_reason }}</div>
                <div class="stats-roster" :class="{ 'is-expanded': expandedMatchId === m.id }">
                  <span
                    v-for="(pl, pi) in m.players"
                    :key="pl.user_id || pi"
                    class="stats-roster__chip"
                    :class="rosterChipClass(pl)"
                  >
                    <template v-if="pl.is_dm">📖 {{ pl.nickname }}·说书人</template>
                    <template v-else>
                      {{ pl.seat_number }}号 {{ pl.nickname }}·{{ roleName(pl.true_role) }}<template v-if="!pl.alive">†</template>
                    </template>
                  </span>
                </div>
              </div>
            </div>
          </div>
        </template>

        <!-- ==================== Single Nickname View ==================== -->
        <template v-else-if="selectedPlayer">
          <!-- KPI Grid -->
          <div class="stats-kpi-grid">
            <div class="stats-kpi">
              <div class="stats-kpi__label">总胜率</div>
              <div class="stats-kpi__val">{{ selectedPlayer.win_rate }}%</div>
              <div class="stats-kpi__sub">
                {{ selectedPlayer.wins }}胜 {{ selectedPlayer.losses }}负（{{ selectedPlayer.played }}局）
              </div>
            </div>
            <div class="stats-kpi is-good">
              <div class="stats-kpi__label">善良阵营</div>
              <div class="stats-kpi__val">{{ selectedPlayer.good_rate }}%</div>
              <div class="stats-kpi__sub">{{ selectedPlayer.good_wins }}胜 / {{ selectedPlayer.good_played }}局</div>
            </div>
            <div class="stats-kpi is-evil">
              <div class="stats-kpi__label">邪恶阵营</div>
              <div class="stats-kpi__val">{{ selectedPlayer.evil_rate }}%</div>
              <div class="stats-kpi__sub">{{ selectedPlayer.evil_wins }}胜 / {{ selectedPlayer.evil_played }}局</div>
            </div>
            <div class="stats-kpi">
              <div class="stats-kpi__label">最常扮演 / 主持</div>
              <div class="stats-kpi__val stats-kpi__val--sm">
                {{ selectedPlayer.top_role ? roleName(selectedPlayer.top_role) : '—' }}
              </div>
              <div class="stats-kpi__sub">
                <template v-if="selectedPlayer.top_role_count">{{ selectedPlayer.top_role_count }}次</template>
                <template v-if="selectedPlayer.dm_games"> · 说书人 {{ selectedPlayer.dm_games }}局</template>
              </div>
            </div>
          </div>

          <!-- Per-Edition Summary Strip -->
          <div class="stats-editions">
            <div v-for="ed in playerEditionRows" :key="ed.id" class="stats-ed-chip">
              <span class="stats-ed-chip__name">{{ ed.name }}</span>
              <span class="stats-ed-chip__val">
                {{ ed.played }}局
                <template v-if="ed.played > 0">· {{ Math.round((ed.wins / ed.played) * 100) }}%胜</template>
              </span>
            </div>
          </div>

          <!-- Player Match History List -->
          <div class="stats-list-title">「{{ selectedNick }}」近期对局（共 {{ playerMatches.length }} 局 · 点击展开全员名单）</div>
          <div class="stats-list">
            <div
              v-for="item in playerMatches"
              :key="item.match.id"
              class="stats-row-wrap"
              @click="toggleExpand(item.match.id)"
            >
              <div class="stats-row">
                <div class="stats-row__icon-wrap">
                  <img
                    v-if="!item.me.is_dm && roleIcon(item.me.true_role)"
                    :src="roleIcon(item.me.true_role)"
                    :alt="roleName(item.me.true_role)"
                    class="stats-row__icon"
                  />
                  <span v-else class="stats-row__dm-icon">📖</span>
                </div>
                <div class="stats-row__main">
                  <div class="stats-row__top">
                    <strong>{{ item.me.is_dm ? '真人说书人' : roleName(item.me.true_role) }}</strong>
                    <span
                      v-if="!item.me.is_dm && item.me.perceived_role && item.me.perceived_role !== item.me.true_role"
                      class="stats-muted"
                    >
                      （以为是{{ roleName(item.me.perceived_role) }}）
                    </span>
                    <span class="stats-tag" :class="resultBadgeClass(item.me)">{{ resultBadgeText(item.me) }}</span>
                    <span class="stats-tag tag--ed">{{ editionName(item.match.edition) }}</span>
                  </div>
                  <div class="stats-row__meta">
                    <span>{{ item.match.player_count }}人局</span>
                    <span v-if="!item.me.is_dm">· {{ item.me.alive ? '存活' : '阵亡' }}</span>
                    <span v-if="item.match.win_reason">· {{ item.match.win_reason }}</span>
                    <span>· {{ formatTime(item.match.finished_at) }}</span>
                  </div>
                </div>
                <button
                  class="stats-review-btn"
                  @click.stop="openMatchReview(item.match.room_id)"
                  title="打开该局完整上帝视角魔典复盘"
                >看复盘</button>
              </div>
              <div v-if="expandedMatchId === item.match.id" class="stats-roster stats-roster--drawer">
                <span
                  v-for="(pl, pi) in item.match.players"
                  :key="pl.user_id || pi"
                  class="stats-roster__chip"
                  :class="rosterChipClass(pl)"
                >
                  <template v-if="pl.is_dm">📖 {{ pl.nickname }}·说书人</template>
                  <template v-else>
                    {{ pl.seat_number }}号 {{ pl.nickname }}·{{ roleName(pl.true_role) }}<template v-if="!pl.alive">†</template>
                  </template>
                </span>
              </div>
            </div>
          </div>
        </template>

        <!-- Fallback if selectedNick has no matching record yet -->
        <div v-else class="stats-empty">
          <p>暂无「{{ selectedNick }}」的已完赛记录。</p>
          <button class="button stats-retry-btn" @click="selectedNick = '__all__'">查看全服战绩</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import { fetchServerStats } from "../services/StatsService";
import apiService from "../services/ApiService";
import ReviewPanel from "./ReviewPanel";

export default {
  name: "StatsModal",
  components: { ReviewPanel },
  props: {
    defaultNickname: { type: String, default: "" }
  },
  data() {
    return {
      loading: false,
      error: "",
      statsData: null,
      selectedNick: "__all__",
      expandedMatchId: "",
      activeReview: null,
      loadingReview: false,
      showAliasPanel: false,
      aliasSource: "",
      aliasCustomSource: "",
      aliasTarget: "",
      aliasSaving: false,
      aliasError: ""
    };
  },
  computed: {
    aliases() {
      return (this.statsData && Array.isArray(this.statsData.aliases))
        ? this.statsData.aliases
        : [];
    },
    effectiveAliasSource() {
      return this.aliasSource === "__custom__"
        ? String(this.aliasCustomSource || "").trim()
        : String(this.aliasSource || "").trim();
    },
    targetCandidates() {
      const src = this.effectiveAliasSource.toLowerCase();
      return this.leaderboard.filter(p => p && String(p.nickname || "").trim().toLowerCase() !== src);
    },
    totalMatches() {
      return this.statsData ? (this.statsData.total_matches || 0) : 0;
    },
    leaderboard() {
      return (this.statsData && Array.isArray(this.statsData.leaderboard))
        ? this.statsData.leaderboard
        : [];
    },
    allMatches() {
      return (this.statsData && Array.isArray(this.statsData.matches))
        ? this.statsData.matches
        : [];
    },
    serverSummary() {
      return (this.statsData && this.statsData.server_summary) || {
        total_matches: 0,
        good_wins: 0,
        evil_wins: 0,
        good_rate: 0,
        evil_rate: 0,
        by_edition: { tb: {}, bmr: {}, snv: {} }
      };
    },
    selectedPlayer() {
      if (this.selectedNick === "__all__") return null;
      const target = String(this.selectedNick || "").trim().toLowerCase();
      return this.leaderboard.find(p => p && String(p.nickname || "").trim().toLowerCase() === target) || null;
    },
    serverEditionRows() {
      const b = this.serverSummary.by_edition || {};
      const base = [
        { id: "tb", name: "暗流涌动", matches: 0, good_wins: 0, evil_wins: 0, ...(b.tb || {}) },
        { id: "bmr", name: "黯月初升", matches: 0, good_wins: 0, evil_wins: 0, ...(b.bmr || {}) },
        { id: "snv", name: "梦殒春宵", matches: 0, good_wins: 0, evil_wins: 0, ...(b.snv || {}) }
      ];
      [
        { id: "bc", name: "残环碎轨" },
        { id: "ud", name: "死无定数" },
        { id: "cf", name: "瓦釜雷鸣" }
      ].forEach(extra => {
        if (b[extra.id] && b[extra.id].matches > 0) {
          base.push({ ...extra, matches: 0, good_wins: 0, evil_wins: 0, ...b[extra.id] });
        }
      });
      return base;
    },
    playerEditionRows() {
      const b = (this.selectedPlayer && this.selectedPlayer.by_edition) || {};
      const base = [
        { id: "tb", name: "暗流涌动", played: 0, wins: 0, ...(b.tb || {}) },
        { id: "bmr", name: "黯月初升", played: 0, wins: 0, ...(b.bmr || {}) },
        { id: "snv", name: "梦殒春宵", played: 0, wins: 0, ...(b.snv || {}) }
      ];
      [
        { id: "bc", name: "残环碎轨" },
        { id: "ud", name: "死无定数" },
        { id: "cf", name: "瓦釜雷鸣" }
      ].forEach(extra => {
        if (b[extra.id] && b[extra.id].played > 0) {
          base.push({ ...extra, played: 0, wins: 0, ...b[extra.id] });
        }
      });
      return base;
    },
    playerMatches() {
      if (this.selectedNick === "__all__") return [];
      const rows = [];
      this.allMatches.forEach(match => {
        const players = Array.isArray(match.players) ? match.players : [];
        const me = players.find(p => p && !p.is_bot && p.nickname === this.selectedNick);
        if (me) {
          rows.push({ match, me });
        }
      });
      return rows;
    }
  },
  watch: {
    selectedNick() {
      this.scrollBodyTop();
    },
    activeReview() {
      this.scrollBodyTop();
    }
  },
  created() {
    this.loadStats(true);
  },
  methods: {
    scrollBodyTop() {
      this.$nextTick(() => {
        if (this.$refs.modalBody) {
          this.$refs.modalBody.scrollTop = 0;
        }
      });
    },
    async loadStats(applyDefaultNick = false) {
      this.loading = true;
      this.error = "";
      try {
        const data = await fetchServerStats({ limit: 200 });
        this.statsData = data;
        if (applyDefaultNick) {
          const nick = String(this.defaultNickname || "").trim();
          const nicks = Array.isArray(data.nicknames) ? data.nicknames : [];
          const hit = nick ? nicks.find(n => String(n || "").toLowerCase() === nick.toLowerCase()) : "";
          this.selectedNick = hit || "__all__";
        } else if (this.selectedNick !== "__all__") {
          const nicks = Array.isArray(data.nicknames) ? data.nicknames : [];
          const hit = nicks.find(n => String(n || "").toLowerCase() === String(this.selectedNick || "").toLowerCase());
          this.selectedNick = hit || "__all__";
        }
      } catch (e) {
        this.error = e.message || "无法连接服务端获取历史战绩";
      } finally {
        this.loading = false;
      }
    },
    toggleExpand(matchId) {
      this.expandedMatchId = this.expandedMatchId === matchId ? "" : matchId;
    },
    async submitAlias() {
      const src = this.effectiveAliasSource;
      const tgt = String(this.aliasTarget || "").trim();
      if (!src || !tgt) return;
      this.aliasSaving = true;
      this.aliasError = "";
      try {
        await apiService.addStatsAlias(src, tgt);
        this.aliasSource = "";
        this.aliasCustomSource = "";
        this.aliasTarget = "";
        await this.loadStats(false);
      } catch (e) {
        this.aliasError = (e && e.message) || "合并失败";
      } finally {
        this.aliasSaving = false;
      }
    },
    async removeAlias(aliasName) {
      if (!aliasName) return;
      this.aliasSaving = true;
      this.aliasError = "";
      try {
        await apiService.deleteStatsAlias(aliasName);
        await this.loadStats(false);
      } catch (e) {
        this.aliasError = (e && e.message) || "撤销失败";
      } finally {
        this.aliasSaving = false;
      }
    },
    async openMatchReview(roomId) {
      if (!roomId || this.loadingReview) return;
      this.loadingReview = true;
      this.error = "";
      try {
        this.activeReview = await apiService.getStatsReview(roomId);
      } catch (e) {
        this.error = e.message || "该局完整复盘记录暂不可用";
      } finally {
        this.loadingReview = false;
      }
    },
    closeReview() {
      this.activeReview = null;
      this.error = "";
    },
    roleName(id) {
      if (!id) return "未知";
      if (id === "storyteller") return "说书人";
      const key = "roles." + id;
      return this.$te && this.$te(key) ? this.$t(key) : id;
    },
    roleIcon(id) {
      if (!id || id === "storyteller") return "";
      try {
        return require(`../assets/icons/${id}.png`);
      } catch (_e) {
        return "";
      }
    },
    editionName(ed) {
      const m = { tb: "暗流涌动", bmr: "黯月初升", snv: "梦殒春宵", bc: "残环碎轨", ud: "死无定数", cf: "瓦釜雷鸣" };
      return m[ed] || ed;
    },
    resultBadgeText(me) {
      if (me.is_dm) return "主持";
      return me.won ? "胜利" : "失败";
    },
    resultBadgeClass(me) {
      if (me.is_dm) return "tag--dm";
      return me.won ? "tag--win" : "tag--loss";
    },
    rosterChipClass(pl) {
      if (pl.is_dm) return "is-dm";
      if (pl.team === "evil") return "is-evil";
      return "is-good";
    },
    formatTime(ts) {
      if (!ts) return "";
      const d = new Date(ts);
      const pad = n => String(n).padStart(2, "0");
      return `${d.getMonth() + 1}/${d.getDate()} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.stats-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.72);
  z-index: 210;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: calc(52px + env(safe-area-inset-top, 0px)) 14px calc(16px + env(safe-area-inset-bottom, 0px));
}

.stats-modal {
  width: 100%;
  max-width: 700px;
  max-height: 100%;
  background: rgba(20, 20, 30, 0.95);
  border: 2px solid rgba(255, 255, 255, 0.15);
  border-radius: 12px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: 0 8px 32px rgba(0, 0, 0, 0.65);

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 18px 10px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);
  }

  &__header-actions {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  &__title { font-size: 1.05rem; font-family: PiratesBay, sans-serif; letter-spacing: 1px; margin: 0; text-align: left; }
  &__sub { font-size: 0.72rem; font-family: Papyrus, serif; opacity: 0.55; margin: 2px 0 0; }

  &__icon-btn {
    background: none;
    border: none;
    color: rgba(255, 255, 255, 0.7);
    font-size: 1rem;
    cursor: pointer;
    padding: 6px;
    &:hover { color: #fff; }
    &:disabled { opacity: 0.4; cursor: default; }
  }

  &__filter {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 16px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.08);
    overflow-x: auto;
    flex-shrink: 0;
  }

  &__filter-label { font-size: 0.74rem; opacity: 0.6; white-space: nowrap; }
  &__pills { display: flex; gap: 6px; }

  &__body {
    flex: 1;
    overflow-y: auto;
    padding: 14px 16px 22px;
    -webkit-overflow-scrolling: touch;
  }
}

.stats-pill {
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.15);
  border-radius: 6px;
  color: rgba(255, 255, 255, 0.8);
  padding: 4px 10px;
  font-size: 0.75rem;
  cursor: pointer;
  white-space: nowrap;

  &.active {
    background: rgba($townsfolk, 0.25);
    border-color: $townsfolk;
    color: #fff;
    font-weight: 600;
  }
}

.stats-kpi-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin-bottom: 12px;

  @media (min-width: 560px) {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}

.stats-kpi {
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 10px;
  padding: 10px 12px;
  text-align: center;

  &.is-good { border-color: rgba($townsfolk, 0.35); }
  &.is-evil { border-color: rgba($demon, 0.35); }

  &__label { font-size: 0.7rem; opacity: 0.6; }
  &__val {
    font-size: 1.35rem;
    font-weight: 700;
    margin: 4px 0 2px;
    font-variant-numeric: tabular-nums;
    &--sm { font-size: 1rem; }
  }
  &__sub { font-size: 0.68rem; opacity: 0.6; font-variant-numeric: tabular-nums; }
}

.stats-editions {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  margin-bottom: 14px;
}

.stats-ed-chip {
  background: rgba(0, 0, 0, 0.3);
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 8px;
  padding: 7px 8px;
  text-align: center;
  display: flex;
  flex-direction: column;
  gap: 2px;

  &__name { font-size: 0.74rem; font-weight: 600; }
  &__val { font-size: 0.68rem; opacity: 0.65; font-variant-numeric: tabular-nums; }
}

.stats-section {
  margin-bottom: 16px;
}

.stats-list-title {
  font-size: 0.76rem;
  opacity: 0.6;
  margin-bottom: 8px;
  text-align: left;
}

.stats-section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;

  .stats-list-title {
    margin-bottom: 0;
  }
}

.stats-pill--sm {
  font-size: 0.72rem;
  padding: 3px 9px;
}

.stats-alias-panel {
  background: rgba(0, 0, 0, 0.34);
  border: 1px solid rgba($townsfolk, 0.3);
  border-radius: 10px;
  padding: 10px 12px;
  margin-bottom: 10px;
  text-align: left;

  &__hint {
    font-size: 0.73rem;
    opacity: 0.72;
    margin-bottom: 8px;
  }

  &__form {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
}

.stats-alias-input {
  flex: 1 1 120px;
  min-width: 110px;
  padding: 6px 8px;
  border-radius: 7px;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.16);
  color: #fff;
  font-size: 0.78rem;
  outline: none;

  option {
    background: #1b1824;
    color: #fff;
  }

  &:focus {
    border-color: rgba($townsfolk, 0.75);
  }
}

.stats-alias-arrow {
  font-size: 0.85rem;
  opacity: 0.65;
}

.stats-alias-btn {
  padding: 6px 12px;
  border-radius: 7px;
  border: 1px solid rgba($townsfolk, 0.65);
  background: rgba($townsfolk, 0.25);
  color: #fff;
  font-size: 0.78rem;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.stats-alias-err {
  margin-top: 6px;
  font-size: 0.73rem;
  color: #ff8a80;
}

.stats-alias-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 9px;
}

.stats-alias-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.16);
  font-size: 0.73rem;

  &__del {
    border: none;
    background: transparent;
    color: rgba(255, 255, 255, 0.7);
    cursor: pointer;
    font-size: 0.9rem;
    line-height: 1;
    padding: 0 2px;

    &:hover {
      color: #ff8a80;
    }
  }
}

.stats-board {
  display: flex;
  flex-direction: column;
  gap: 6px;

  &__row {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 9px 12px;
    border-radius: 10px;
    background: rgba(255, 255, 255, 0.04);
    border: 1px solid rgba(255, 255, 255, 0.09);
    color: #fff;
    cursor: pointer;
    text-align: left;
    transition: border-color 150ms, background 150ms;

    &:hover {
      background: rgba($townsfolk, 0.12);
      border-color: rgba($townsfolk, 0.45);
    }
  }

  &__rank {
    width: 28px;
    font-size: 0.8rem;
    font-weight: 700;
    opacity: 0.55;
    font-variant-numeric: tabular-nums;
    &.is-top { color: $fabled; opacity: 1; }
  }

  &__info { flex: 1; min-width: 0; }

  &__name {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    font-size: 0.85rem;
  }

  &__sub {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    font-size: 0.72rem;
    opacity: 0.6;
    margin-top: 2px;
    font-variant-numeric: tabular-nums;
  }

  &__rate {
    font-size: 1rem;
    font-weight: 700;
    color: $fabled;
    font-variant-numeric: tabular-nums;
  }
}

.stats-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.stats-match-card {
  padding: 10px 12px;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.09);
  cursor: pointer;
  text-align: left;

  &__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
  }

  &__meta { font-size: 0.74rem; opacity: 0.72; }
  &__right { display: flex; align-items: center; gap: 6px; }
  &__time { font-size: 0.7rem; opacity: 0.5; font-variant-numeric: tabular-nums; }
  &__reason { font-size: 0.74rem; opacity: 0.7; margin-top: 4px; }
}

.stats-review-btn {
  padding: 3px 8px;
  border-radius: 6px;
  border: 1px solid rgba($fabled, 0.55);
  background: rgba($fabled, 0.14);
  color: $fabled;
  font-size: 0.68rem;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  &:hover { background: rgba($fabled, 0.28); }
}

.stats-roster {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin-top: 8px;

  &--drawer {
    padding: 0 11px 10px;
    margin-top: 2px;
  }

  &__chip {
    font-size: 0.68rem;
    padding: 2px 7px;
    border-radius: 5px;
    border: 1px solid rgba(255, 255, 255, 0.12);
    background: rgba(0, 0, 0, 0.28);

    &.is-good { border-color: rgba($townsfolk, 0.4); color: #b9deff; }
    &.is-evil { border-color: rgba($demon, 0.45); color: #ffb3b3; }
    &.is-dm { border-color: rgba($fabled, 0.45); color: $fabled; }
  }
}

.stats-row-wrap {
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.08);
  cursor: pointer;
  text-align: left;

  &:hover {
    border-color: rgba(255, 255, 255, 0.18);
  }
}

.stats-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 11px;

  &__icon-wrap {
    position: relative;
    width: 36px;
    height: 36px;
    border-radius: 50%;
    background: #f5efe0;
    border: 2px solid rgba(255, 255, 255, 0.25);
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: hidden;
    flex-shrink: 0;
  }

  &__icon {
    width: 28px;
    height: 28px;
    max-width: 28px;
    max-height: 28px;
    display: block;
    object-fit: contain;
  }
  &__dm-icon { font-size: 1.05rem; line-height: 1; }

  &__main { flex: 1; min-width: 0; }
  &__top {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    font-size: 0.84rem;
  }
  &__meta {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    font-size: 0.72rem;
    opacity: 0.6;
    margin-top: 3px;
  }
}

.stats-tag {
  font-size: 0.66rem;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 999px;

  &.tag--win { background: rgba(46, 204, 113, 0.25); color: #95f2bc; }
  &.tag--loss { background: rgba($demon, 0.3); color: #ff9c9c; }
  &.tag--good { background: rgba($townsfolk, 0.28); color: #b9deff; }
  &.tag--evil { background: rgba($demon, 0.32); color: #ffb3b3; }
  &.tag--dm { background: rgba($fabled, 0.22); color: $fabled; }
  &.tag--ed { background: rgba(255, 255, 255, 0.12); color: rgba(255, 255, 255, 0.8); font-weight: 500; }
}

.stats-muted { font-size: 0.74rem; opacity: 0.6; }

.stats-empty {
  text-align: center;
  padding: 36px 16px;
  font-size: 0.86rem;
  opacity: 0.68;

  &--err {
    color: #ff9c9c;
    opacity: 1;
  }
}

.stats-retry-btn {
  margin-top: 12px;
  font-size: 0.8rem;
}
</style>
