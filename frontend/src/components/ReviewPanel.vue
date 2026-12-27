<!-- ReviewPanel 局后上帝视角复盘面板（参考 limpy01/townsquare 复盘视角与投票记录）
  包含：
    1. 魔典圆桌（支持阶段时间轴步进 + 说书人状态标记 st_reminders + 恶魔 3 伪装 + 一键复活视图）
    2. 分夜复盘（每夜行动、结算效果、真/假信息对照）
    3. 投票记录表（提名者、被提名者、票数/过半门槛、处决结果、投票人）
    4. AI 说书人控场笔记（开局/假信息/误判/弹刀的平衡理由 + 赛后文字复盘）
-->
<template>
  <div class="review-panel">
    <!-- Tab switcher -->
    <div class="review-panel__tabs">
      <button
        v-for="tab in tabs"
        :key="tab.id"
        class="review-panel__tab"
        :class="{ active: activeTab === tab.id }"
        @click="activeTab = tab.id"
      >
        {{ tab.label }}
        <span v-if="tab.badge > 0" class="review-panel__tab-badge">{{ tab.badge }}</span>
      </button>
    </div>

    <!-- TAB 1: Grimoire Circle (limpy01/townsquare review perspective + phase stepper) -->
    <div v-if="activeTab === 'grimoire'" class="review-panel__section">
      <!-- Phase timeline stepper + scrubber + autoplay -->
      <div class="review-panel__stepper" v-if="snapshots.length > 0">
        <button
          class="review-panel__step-arrow"
          :disabled="snapshotIdx <= 0"
          @click="stepSnapshot(-1)"
        >‹ 上一阶段</button>
        <div class="review-panel__step-pills">
          <button
            v-for="(snap, idx) in snapshots"
            :key="snap.id"
            class="review-panel__step-pill"
            :class="{ active: idx === snapshotIdx }"
            @click="selectSnapshot(idx)"
          >{{ snap.label }}</button>
        </div>
        <button
          class="review-panel__step-arrow"
          :disabled="snapshotIdx >= snapshots.length - 1"
          @click="stepSnapshot(1)"
        >下一阶段 ›</button>
      </div>

      <div class="review-panel__scrubber" v-if="snapshots.length > 1">
        <button
          type="button"
          class="review-panel__play-btn"
          @click="toggleAutoplay"
        >
          <font-awesome-icon :icon="isAutoplaying ? 'stop' : 'play'" />
          <span>{{ isAutoplaying ? '停止回放' : '自动回放' }}</span>
        </button>
        <input
          type="range"
          class="review-panel__range"
          :min="0"
          :max="snapshots.length - 1"
          :value="snapshotIdx"
          @input="selectSnapshot(parseInt($event.target.value, 10))"
        />
        <span class="review-panel__range-num">{{ snapshotIdx + 1 }}/{{ snapshots.length }}</span>
      </div>

      <!-- Current phase summary + realive toggle + Battle Report Poster Export -->
      <div class="review-panel__meta-bar" v-if="currentSnapshot">
        <span class="review-panel__summary">{{ currentSnapshot.summary }}</span>
        <div class="review-panel__meta-actions">
          <label class="review-panel__realive-toggle">
            <input type="checkbox" v-model="showAllAlive" />
            <span>隐藏死亡遮罩</span>
          </label>
          <button
            type="button"
            class="review-panel__poster-btn"
            :disabled="generatingPoster"
            @click="generateBattlePoster"
          >
            <font-awesome-icon icon="download" />
            <span>{{ generatingPoster ? '生成中...' : '保存战报长图' }}</span>
          </button>
        </div>
      </div>

      <!-- Generated Battle Report Poster Preview Modal (long-press to save on iOS/WeChat, click to download on Desktop) -->
      <div v-if="posterDataUrl" class="review-poster-overlay" @click.self="posterDataUrl = ''">
        <div class="review-poster-modal">
          <div class="review-poster-modal__head">
            <span>战报长图已生成（手机可长按图片保存）</span>
            <button type="button" class="review-poster-modal__close" @click="posterDataUrl = ''">
              <font-awesome-icon icon="times" />
            </button>
          </div>
          <div class="review-poster-modal__body">
            <img :src="posterDataUrl" alt="血染钟楼复盘战报" class="review-poster-modal__img" />
          </div>
          <div class="review-poster-modal__foot">
            <a
              :href="posterDataUrl"
              :download="`botc-report-${(report && report.room_id) || 'match'}.png`"
              class="button townsfolk review-poster-modal__dl"
            >
              <font-awesome-icon icon="download" /> 下载图片 PNG
            </a>
          </div>
        </div>
      </div>

      <!-- Circular Grimoire -->
      <div class="review-panel__circle-wrap" v-if="currentSnapshot">
        <div class="review-panel__circle" :style="{ width: circleSize + 'px', height: circleSize + 'px' }">
          <!-- Center info -->
          <div class="review-panel__center-badge">
            <div class="review-panel__center-label">{{ currentSnapshot.label }}</div>
            <div class="review-panel__center-counts">
              存活 {{ aliveInSnapshot }} / {{ currentSnapshot.players.length }}
            </div>
          </div>

          <!-- Seated player tokens -->
          <div
            v-for="(p, idx) in currentSnapshot.players"
            :key="p.user_id"
            class="review-seat"
            :class="[
              'role-type--' + (p.role_type || 'townsfolk'),
              {
                'is-dead': !p.alive && !showAllAlive,
                'is-selected': selectedUserId === p.user_id
              }
            ]"
            :style="seatPositionStyle(idx, currentSnapshot.players.length)"
            @click="selectedUserId = p.user_id"
          >
            <div class="review-seat__token-wrap">
              <div class="review-seat__token" :class="{ 'has-poison': p.is_poisoned, 'has-drunk': p.is_drunk }">
                <img
                  v-if="roleIcon(p.true_role)"
                  class="review-seat__icon"
                  :src="roleIcon(p.true_role)"
                  :alt="roleName(p.true_role)"
                />
                <span v-else class="review-seat__fallback">{{ roleName(p.true_role) }}</span>
                <img
                  v-if="!p.alive && !showAllAlive"
                  class="review-seat__shroud"
                  src="../assets/shroud.png"
                  alt="dead"
                />
                <span class="review-seat__seat-num">{{ p.seat_number }}</span>
              </div>
              <div class="review-seat__orbs" v-if="p.is_poisoned || p.is_drunk || p.is_protected">
                <span v-if="p.is_poisoned" class="review-seat__orb orb--poison" title="中毒">🧪</span>
                <span v-if="p.is_drunk" class="review-seat__orb orb--drunk" title="醉酒">🍺</span>
                <span v-if="p.is_protected" class="review-seat__orb orb--protect" title="受保护">🛡️</span>
              </div>
            </div>
            <div class="review-seat__name">{{ p.name }}</div>
            <div class="review-seat__role" :class="'team--' + p.team">
              {{ roleName(p.true_role) }}
            </div>
            <!-- Storyteller reminder tokens (inspired by limpy01/townsquare stReminders) -->
            <div class="review-seat__reminders" v-if="p.st_reminders && p.st_reminders.length">
              <span
                v-for="(rem, rIdx) in p.st_reminders"
                :key="rIdx"
                class="review-reminder"
                :class="'kind--' + rem.kind"
              >{{ rem.text }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Demon Bluffs bar (inspired by limpy01/townsquare .bluffs) -->
      <div class="review-panel__bluffs" v-if="bluffRoles.length > 0">
        <div class="review-panel__bluffs-title">恶魔的伪装身份（不在场善良角色）</div>
        <div class="review-panel__bluffs-list">
          <div v-for="rid in bluffRoles" :key="rid" class="review-bluff-card">
            <img v-if="roleIcon(rid)" :src="roleIcon(rid)" :alt="roleName(rid)" class="review-bluff-card__icon" />
            <span class="review-bluff-card__name">{{ roleName(rid) }}</span>
          </div>
        </div>
      </div>

      <!-- Selected player detail card -->
      <div class="review-panel__player-detail" v-if="selectedPlayer">
        <div class="review-panel__detail-header">
          <img
            v-if="roleIcon(selectedPlayer.true_role)"
            :src="roleIcon(selectedPlayer.true_role)"
            class="review-panel__detail-icon"
            :alt="roleName(selectedPlayer.true_role)"
          />
          <div>
            <div class="review-panel__detail-title">
              {{ selectedPlayer.seat_number }}号 {{ selectedPlayer.name }}
              <span class="review-badge" :class="'team--' + selectedPlayer.team">
                {{ selectedPlayer.team === 'evil' ? '邪恶' : '善良' }} · {{ roleName(selectedPlayer.true_role) }}
              </span>
            </div>
            <div class="review-panel__detail-sub">
              <span v-if="selectedPlayer.is_drunk">
                自以为是：<strong>{{ roleName(selectedPlayer.perceived_role) }}</strong> ·
              </span>
              <span v-if="selectedPlayer.spy_apparent_role">
                默认表观角色：<strong>{{ roleName(selectedPlayer.spy_apparent_role) }}</strong> ·
              </span>
              <span v-if="!selectedPlayer.alive">
                死亡：{{ selectedPlayer.death_phase || '对局中' }}（{{ deathCauseLabel(selectedPlayer.death_cause) }}）
              </span>
              <span v-else>当前阶段存活</span>
            </div>
          </div>
        </div>

        <div class="review-panel__detail-infos" v-if="selectedPlayerInfos.length > 0">
          <div class="review-panel__detail-sub-title">该玩家整局收到的夜晚信息</div>
          <div v-for="(info, i) in selectedPlayerInfos" :key="i" class="review-info-row">
            <span class="review-info-row__night">第{{ info.night }}夜</span>
            <span class="review-info-row__msg">{{ info.message }}</span>
            <span class="review-tag" :class="info.is_false ? 'tag--false' : 'tag--true'">
              {{ info.is_false ? (info.is_drunk ? '假信息(醉酒)' : '假信息(中毒)') : '真实信息' }}
            </span>
          </div>
        </div>
      </div>

      <!-- Full Role Roster Table (quick scannable overview) -->
      <div class="review-panel__roster" v-if="currentSnapshot">
        <div class="review-panel__sub-heading">全员身份一览（点击行联动圆桌）</div>
        <div class="review-table-wrap">
          <table class="review-table">
            <thead>
              <tr>
                <th>座位</th>
                <th>玩家</th>
                <th>真实角色</th>
                <th>阵营</th>
                <th>状态</th>
                <th>说书人标记</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="p in currentSnapshot.players"
                :key="p.user_id"
                :class="{ 'is-selected-row': selectedUserId === p.user_id }"
                @click="selectedUserId = p.user_id"
              >
                <td class="review-nowrap">{{ p.seat_number }}号</td>
                <td class="review-nowrap">{{ p.name }}</td>
                <td class="review-nowrap">
                  <strong>{{ roleName(p.true_role) }}</strong>
                  <span v-if="p.is_drunk" class="review-muted">（以为是{{ roleName(p.perceived_role) }}）</span>
                </td>
                <td class="review-nowrap">
                  <span class="review-badge" :class="'team--' + p.team">
                    {{ p.team === 'evil' ? '邪恶' : '善良' }}
                  </span>
                </td>
                <td class="review-nowrap">{{ p.alive ? '存活' : (p.death_phase ? p.death_phase + '死亡' : '死亡') }}</td>
                <td>
                  <span
                    v-for="(rem, rIdx) in p.st_reminders"
                    :key="rIdx"
                    class="review-reminder"
                    :class="'kind--' + rem.kind"
                  >{{ rem.text }}</span>
                  <span v-if="!p.st_reminders || p.st_reminders.length === 0" class="review-muted">—</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <!-- TAB 2: Night-by-Night Action & True/False Info Log -->
    <div v-else-if="activeTab === 'nights'" class="review-panel__section">
      <div v-if="nightLogs.length === 0" class="review-empty">暂无夜晚行动记录</div>
      <div v-for="nl in nightLogs" :key="nl.night" class="review-card">
        <div class="review-card__header">{{ nl.label }}</div>

        <div class="review-card__group" v-if="nl.actions && nl.actions.length">
          <div class="review-card__group-title">夜间行动</div>
          <div v-for="(act, idx) in nl.actions" :key="'a-' + idx" class="review-log-line">
            <span class="review-log-line__actor">
              {{ act.seat_number }}号 {{ act.player_name }}（{{ roleName(act.role_id) }}<template v-if="act.true_role === 'drunk'">·实为酒鬼</template>）
            </span>
            <span class="review-log-line__body">
              <template v-if="act.targets && act.targets.length">
                选择了 <strong>{{ act.targets.map(t => t.seat_number + '号(' + t.name + ')').join('、') }}</strong>
              </template>
              <template v-else>确认行动 / 获取信息</template>
            </span>
          </div>
        </div>

        <div class="review-card__group" v-if="nl.effects && nl.effects.length">
          <div class="review-card__group-title">结算效果</div>
          <div v-for="(ef, idx) in nl.effects" :key="'e-' + idx" class="review-log-line">
            <span class="review-tag" :class="'ef--' + ef.type">{{ effectTypeLabel(ef.type) }}</span>
            <span class="review-log-line__body">{{ ef.detail }}</span>
          </div>
        </div>

        <div class="review-card__group" v-if="nl.infos && nl.infos.length">
          <div class="review-card__group-title">信息分发（真假对照）</div>
          <div v-for="(info, idx) in nl.infos" :key="'i-' + idx" class="review-info-row">
            <span class="review-info-row__who">
              {{ info.seat_number }}号 {{ info.player_name }}（{{ roleName(info.role_id) }}）
            </span>
            <span class="review-info-row__msg">{{ info.message }}</span>
            <span class="review-tag" :class="info.is_false ? 'tag--false' : 'tag--true'">
              {{ info.is_false ? (info.is_drunk ? '假信息(醉酒)' : '假信息(中毒)') : '真实信息' }}
            </span>
          </div>
        </div>
      </div>
    </div>

    <!-- TAB 3: Vote History Table (inspired by limpy01/townsquare VoteHistoryModal) -->
    <div v-else-if="activeTab === 'votes'" class="review-panel__section">
      <div v-if="voteHistory.length === 0 && slayerShots.length === 0" class="review-empty">
        本局暂无提名投票记录
      </div>
      <div v-if="voteHistory.length > 0" class="review-table-wrap">
        <table class="review-table">
          <thead>
            <tr>
              <th>天数</th>
              <th>提名者</th>
              <th>被提名者</th>
              <th>得票 / 门槛</th>
              <th>结果</th>
              <th>投赞成票玩家</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(v, idx) in voteHistory" :key="idx">
              <td>第{{ v.day }}天</td>
              <td class="review-voter-nominator">{{ v.nominator.seat_number }}号 {{ v.nominator.name }}</td>
              <td class="review-voter-nominee">{{ v.nominee.seat_number }}号 {{ v.nominee.name }}</td>
              <td class="review-nums">{{ v.votes_for }} / {{ v.threshold }}</td>
              <td>
                <span class="review-tag" :class="voteResultClass(v)">
                  {{ voteResultLabel(v) }}
                </span>
              </td>
              <td>
                <span v-if="v.yes_voters && v.yes_voters.length">
                  {{ v.yes_voters.map(p => p.seat_number + '号 ' + p.name).join('，') }}
                </span>
                <span v-else class="review-muted">无</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="slayerShots.length > 0" class="review-card" style="margin-top: 16px;">
        <div class="review-card__header">白天猎手开枪记录</div>
        <div v-for="(shot, idx) in slayerShots" :key="idx" class="review-log-line">
          <span class="review-info-row__night">第{{ shot.day }}天</span>
          <span class="review-log-line__body">
            {{ shot.shooter.seat_number }}号({{ shot.shooter.name }}) 向
            {{ shot.target.seat_number }}号({{ shot.target.name }}) 开枪 →
            <strong>{{ slayerResultLabel(shot.result) }}</strong>
          </span>
        </div>
      </div>
    </div>

    <!-- TAB 4: AI Storyteller Notes & Recap -->
    <div v-else-if="activeTab === 'ai'" class="review-panel__section">
      <div class="review-card" v-if="displayRecap">
        <div class="review-card__header">AI 赛后剧情复盘</div>
        <p class="review-recap-text">{{ displayRecap }}</p>
      </div>

      <div class="review-card">
        <div class="review-card__header">AI 说书人动态平衡决策日志</div>
        <div v-if="aiDecisions.length === 0" class="review-empty">
          本局未触发 AI 主观平衡裁决（或尚未在 backend/.env 配置 OpenAI 兼容 API Key）。
        </div>
        <div v-for="(d, idx) in aiDecisions" :key="idx" class="review-ai-entry">
          <div class="review-ai-entry__head">
            <span class="review-info-row__night">{{ d.night === 0 ? '开局' : '第' + d.night + '夜' }}</span>
            <strong>{{ roleName(d.role) }}</strong>
            <span v-if="d.player_name" class="review-muted">（{{ d.player_name }}）</span>
            <span v-if="d.is_drunk" class="review-tag tag--false">醉酒</span>
            <span v-if="d.is_poisoned" class="review-tag tag--false">中毒</span>
          </div>
          <div class="review-ai-entry__body">
            <div v-if="d.true_result"><span class="review-muted">真实局面：</span>{{ d.true_result }}</div>
            <div><span class="review-muted">AI 裁决：</span>{{ d.given_result }}</div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
export default {
  name: "ReviewPanel",
  props: {
    report: { type: Object, required: true },
    recap: { type: String, default: "" }
  },
  data() {
    return {
      activeTab: "grimoire",
      snapshotIdx: 0,
      showAllAlive: false,
      selectedUserId: "",
      isAutoplaying: false,
      autoplayTimer: null,
      generatingPoster: false,
      posterDataUrl: "",
      viewportWidth: typeof window !== "undefined" ? window.innerWidth : 900
    };
  },
  computed: {
    snapshots() {
      return (this.report && this.report.snapshots) || [];
    },
    currentSnapshot() {
      return this.snapshots[this.snapshotIdx] || this.snapshots[this.snapshots.length - 1] || null;
    },
    aliveInSnapshot() {
      if (!this.currentSnapshot || !this.currentSnapshot.players) return 0;
      return this.currentSnapshot.players.filter(p => p.alive).length;
    },
    bluffRoles() {
      return (this.report && this.report.bluff_roles) || [];
    },
    nightLogs() {
      return (this.report && this.report.night_logs) || [];
    },
    voteHistory() {
      return (this.report && this.report.vote_history) || [];
    },
    slayerShots() {
      return (this.report && this.report.slayer_shots) || [];
    },
    aiDecisions() {
      return (this.report && this.report.ai_decisions) || [];
    },
    displayRecap() {
      return (this.report && this.report.recap) || this.recap || "";
    },
    tabs() {
      return [
        { id: "grimoire", label: "魔典圆桌", badge: 0 },
        { id: "nights", label: "分夜复盘", badge: this.nightLogs.length },
        { id: "votes", label: "投票记录", badge: this.voteHistory.length },
        { id: "ai", label: "AI 控场笔记", badge: this.aiDecisions.length }
      ];
    },
    circleSize() {
      return this.viewportWidth < 520 ? Math.min(340, this.viewportWidth - 36) : 440;
    },
    selectedPlayer() {
      if (!this.currentSnapshot || !this.selectedUserId) return null;
      return this.currentSnapshot.players.find(p => p.user_id === this.selectedUserId) || null;
    },
    selectedPlayerInfos() {
      if (!this.selectedUserId) return [];
      const list = [];
      for (const nl of this.nightLogs) {
        for (const info of nl.infos || []) {
          if (info.user_id === this.selectedUserId) {
            list.push({ ...info, night: nl.night });
          }
        }
      }
      return list;
    }
  },
  watch: {
    snapshots: {
      immediate: true,
      handler(list) {
        if (list && list.length > 0) {
          this.snapshotIdx = list.length - 1;
          if (!this.selectedUserId && list[list.length - 1].players.length > 0) {
            this.selectedUserId = list[list.length - 1].players[0].user_id;
          }
        }
      }
    }
  },
  mounted() {
    this._onResize = () => {
      this.viewportWidth = window.innerWidth;
    };
    window.addEventListener("resize", this._onResize);
  },
  beforeDestroy() {
    this.stopAutoplay();
    if (this._onResize) window.removeEventListener("resize", this._onResize);
  },
  methods: {
    seatPositionStyle(index, total) {
      if (!total) return {};
      const angleRad = ((index / total) * 2 * Math.PI) - Math.PI / 2;
      const radius = this.circleSize * 0.36;
      const cx = this.circleSize / 2;
      const cy = this.circleSize / 2;
      const x = cx + radius * Math.cos(angleRad);
      const y = cy + radius * Math.sin(angleRad);
      return {
        left: `${x}px`,
        top: `${y}px`
      };
    },
    roleIcon(roleId) {
      if (!roleId) return "";
      try {
        return require(`../assets/icons/${roleId}.png`);
      } catch (_e) {
        return "";
      }
    },
    roleName(roleId) {
      if (!roleId) return "未知";
      if (roleId === "storyteller_setup") return "开局平衡";
      const map = {
        washerwoman: "洗衣妇",
        librarian: "图书管理员",
        investigator: "调查员",
        chef: "厨师",
        empath: "共情者",
        fortuneteller: "占卜师",
        undertaker: "送葬者",
        monk: "僧侣",
        ravenkeeper: "守鸦人",
        virgin: "贞洁者",
        slayer: "猎手",
        soldier: "士兵",
        mayor: "镇长",
        butler: "管家",
        drunk: "酒鬼",
        recluse: "陌客",
        saint: "圣徒",
        poisoner: "投毒者",
        spy: "间谍",
        scarletwoman: "红唇女郎",
        baron: "男爵",
        imp: "小恶魔",
        grandmother: "祖母",
        sailor: "水手",
        chambermaid: "侍女",
        exorcist: "驱魔人",
        innkeeper: "旅店老板",
        gambler: "赌徒",
        gossip: "造谣者",
        courtier: "侍臣",
        professor: "教授",
        minstrel: "吟游诗人",
        tealady: "茶艺师",
        pacifist: "和平主义者",
        fool: "弄臣",
        goon: "莽夫",
        lunatic: "疯子",
        tinker: "修补匠",
        moonchild: "月之子",
        godfather: "教父",
        devilsadvocate: "魔鬼代言人",
        assassin: "刺客",
        mastermind: "主谋",
        zombuul: "僵怖",
        pukka: "普卡",
        shabaloth: "沙巴洛斯",
        po: "珀",
        clockmaker: "钟表匠",
        dreamer: "筑梦师",
        snakecharmer: "舞蛇人",
        mathematician: "数学家",
        flowergirl: "卖花女孩",
        towncrier: "城镇公告员",
        oracle: "神谕者",
        savant: "博学者",
        seamstress: "女裁缝",
        philosopher: "哲学家",
        artist: "艺术家",
        juggler: "杂耍艺人",
        sage: "贤者",
        mutant: "畸形秀演员",
        sweetheart: "心上人",
        barber: "理发师",
        klutz: "呆瓜",
        eviltwin: "镜像双子",
        witch: "女巫",
        cerenovus: "洗脑师",
        pithag: "麻脸巫婆",
        fanggu: "方古",
        vigormortis: "亡骨魔",
        nodashii: "诺-达鲺",
        vortox: "涡流",
        preacher: "传教士",
        farmer: "农夫",
        balloonist: "气球驾驶员",
        cannibal: "食人族",
        amnesiac: "失忆者",
        marionette: "提线木偶",
        mezepheles: "灵言师",
        widow: "寡妇"
      };
      if (map[roleId]) return map[roleId];
      const key = "roles." + roleId;
      return this.$te && this.$te(key) ? this.$t(key) : roleId;
    },
    deathCauseLabel(cause) {
      const m = {
        demon: "恶魔夜杀",
        demon_mayor_bounce: "镇长弹刀",
        starpass: "恶魔自刀传位",
        execution: "白天处决",
        slayer: "猎手击杀",
        virgin_ability: "贞洁者处决",
        assassin: "刺客必杀",
        gambler: "赌徒猜错死亡",
        gossip: "造谣者生效死亡",
        godfather: "教父复仇夜杀",
        grandmother: "祖母随孙子殉情",
        moonchild: "月之子指认死亡",
        tinker: "修补匠意外死亡",
        witch_curse: "女巫诅咒死亡",
        fanggu_jump: "方古转生",
        storyteller: "说书人裁决"
      };
      return m[cause] || cause || "死亡";
    },
    effectTypeLabel(type) {
      const m = {
        poison: "投毒",
        poison_rollback: "毒回滚",
        protect: "保护",
        death: "死亡",
        demon_changed: "传位"
      };
      return m[type] || type;
    },
    voteResultLabel(v) {
      if (v.executed) return "已处决";
      const m = {
        on_the_block: "上处决台",
        not_on_the_block: "票数不足",
        tied: "平票流拍",
        virgin_triggered: "贞洁者触发"
      };
      return m[v.result] || v.result || "已结算";
    },
    voteResultClass(v) {
      if (v.executed) return "tag--false";
      if (v.result === "on_the_block") return "tag--warn";
      if (v.result === "virgin_triggered") return "tag--purple";
      return "tag--neutral";
    },
    slayerResultLabel(res) {
      if (res === "killed" || res === "killed_night") return "命中恶魔！";
      return "无事发生";
    },
    stopAutoplay() {
      this.isAutoplaying = false;
      clearInterval(this.autoplayTimer);
      this.autoplayTimer = null;
    },
    selectSnapshot(idx) {
      this.stopAutoplay();
      this.snapshotIdx = Math.max(0, Math.min(this.snapshots.length - 1, idx));
    },
    stepSnapshot(delta) {
      this.selectSnapshot(this.snapshotIdx + delta);
    },
    toggleAutoplay() {
      if (this.isAutoplaying) {
        this.stopAutoplay();
        return;
      }
      if (this.snapshots.length <= 1) return;
      if (this.snapshotIdx >= this.snapshots.length - 1) {
        this.snapshotIdx = 0;
      }
      this.isAutoplaying = true;
      this.autoplayTimer = setInterval(() => {
        if (this.snapshotIdx >= this.snapshots.length - 1) {
          this.stopAutoplay();
          return;
        }
        this.snapshotIdx += 1;
      }, 1700);
    },
    generateBattlePoster() {
      if (this.generatingPoster || !this.report) return;
      this.generatingPoster = true;
      try {
        const finalSnap = this.snapshots[this.snapshots.length - 1] || this.currentSnapshot;
        const players = (finalSnap && Array.isArray(finalSnap.players)) ? finalSnap.players : [];
        const executedVotes = this.voteHistory.filter(v => v && v.executed);
        const editionMap = { tb: "暗流涌动", bmr: "黯月初升", snv: "梦殒春宵", bc: "残环碎轨", ud: "死无定数", cf: "瓦釜雷鸣" };
        const edName = editionMap[this.report.edition] || this.report.edition || "血染钟楼";
        const isGoodWin = this.report.winner === "good";

        const width = 760;
        const rowH = 44;
        const headerH = 165;
        const bluffsH = this.bluffRoles.length ? 68 : 0;
        const highlightsH = executedVotes.length ? (56 + Math.min(5, executedVotes.length) * 30) : 0;
        const footerH = 54;
        const height = headerH + 46 + players.length * rowH + bluffsH + highlightsH + footerH;

        const dpr = 2;
        const canvas = document.createElement("canvas");
        canvas.width = width * dpr;
        canvas.height = height * dpr;
        const ctx = canvas.getContext("2d");
        ctx.scale(dpr, dpr);

        // Gothic dark background
        const bg = ctx.createLinearGradient(0, 0, 0, height);
        bg.addColorStop(0, "#151524");
        bg.addColorStop(1, "#0d0d17");
        ctx.fillStyle = bg;
        ctx.fillRect(0, 0, width, height);

        // Outer gothic double border
        ctx.strokeStyle = isGoodWin ? "rgba(62, 134, 245, 0.7)" : "rgba(206, 1, 0, 0.75)";
        ctx.lineWidth = 3;
        ctx.strokeRect(14, 14, width - 28, height - 28);
        ctx.strokeStyle = "rgba(255, 255, 255, 0.12)";
        ctx.lineWidth = 1;
        ctx.strokeRect(20, 20, width - 40, height - 40);

        // Header banner
        ctx.fillStyle = isGoodWin ? "rgba(31, 101, 255, 0.18)" : "rgba(206, 1, 0, 0.18)";
        ctx.fillRect(28, 28, width - 56, 122);

        ctx.fillStyle = "rgba(255, 255, 255, 0.65)";
        ctx.font = "600 14px sans-serif";
        ctx.fillText(`血染钟楼 · ${edName} · 房间 #${this.report.room_id || ""}`, 46, 56);

        ctx.fillStyle = isGoodWin ? "#7ec4ff" : "#ff7e7e";
        ctx.font = "700 32px sans-serif";
        ctx.fillText(isGoodWin ? "善良阵营获胜" : "邪恶阵营获胜", 46, 100);

        ctx.fillStyle = "rgba(255, 255, 255, 0.85)";
        ctx.font = "400 15px sans-serif";
        const reasonText = String(this.report.win_reason || "对局已圆满结束").slice(0, 44);
        ctx.fillText(reasonText, 46, 132);

        // Roster header
        let y = headerH + 22;
        ctx.fillStyle = "rgba(255, 255, 255, 0.6)";
        ctx.font = "600 14px sans-serif";
        ctx.fillText("全员真实身份魔典", 36, y);
        y += 18;

        const teamColor = {
          townsfolk: "#7ec4ff",
          outsider: "#9ee2ff",
          minion: "#ff9c9c",
          demon: "#ff5c5c"
        };

        players.forEach((p, i) => {
          ctx.fillStyle = i % 2 === 0 ? "rgba(255, 255, 255, 0.04)" : "rgba(255, 255, 255, 0.015)";
          ctx.fillRect(32, y, width - 64, rowH - 4);

          ctx.fillStyle = "#ffffff";
          ctx.font = "700 15px sans-serif";
          ctx.fillText(`${p.seat_number}号`, 46, y + 25);

          ctx.fillStyle = "rgba(255, 255, 255, 0.9)";
          ctx.font = "500 15px sans-serif";
          ctx.fillText(String(p.name || "玩家").slice(0, 12), 102, y + 25);

          const trueRoleName = this.roleName(p.true_role);
          const roleDisplay = p.perceived_role && p.perceived_role !== p.true_role
            ? `${trueRoleName}（以为是${this.roleName(p.perceived_role)}）`
            : trueRoleName;
          ctx.fillStyle = teamColor[p.role_type] || (p.team === "evil" ? "#ff7e7e" : "#7ec4ff");
          ctx.font = "700 15px sans-serif";
          ctx.fillText(roleDisplay, 270, y + 25);

          ctx.fillStyle = p.alive ? "#95f2bc" : "rgba(255, 255, 255, 0.5)";
          ctx.font = "500 14px sans-serif";
          const statusStr = p.alive ? "存活" : `死亡 (${this.deathCauseLabel(p.death_cause)})`;
          ctx.fillText(statusStr.slice(0, 16), width - 210, y + 25);

          y += rowH;
        });

        // Bluffs
        if (this.bluffRoles.length) {
          y += 14;
          ctx.fillStyle = "rgba(255, 255, 255, 0.6)";
          ctx.font = "600 13px sans-serif";
          const bluffStr = this.bluffRoles.map(id => this.roleName(id)).join(" / ");
          ctx.fillText(`恶魔伪装身份：${bluffStr}`, 36, y + 18);
          y += 44;
        }

        // Execution highlights
        if (executedVotes.length) {
          y += 10;
          ctx.fillStyle = "rgba(255, 255, 255, 0.6)";
          ctx.font = "600 14px sans-serif";
          ctx.fillText("关键白天处决记录", 36, y + 14);
          y += 32;
          executedVotes.slice(0, 5).forEach(v => {
            ctx.fillStyle = "rgba(255, 255, 255, 0.85)";
            ctx.font = "400 14px sans-serif";
            const line = `第${v.day}天：${v.nominator.seat_number}号 提名 ${v.nominee.seat_number}号(${v.nominee.name}) · ${v.votes_for}/${v.threshold}票 处决`;
            ctx.fillText(line, 44, y + 12);
            y += 28;
          });
        }

        // Footer
        ctx.fillStyle = "rgba(255, 255, 255, 0.38)";
        ctx.font = "400 12px sans-serif";
        ctx.fillText(`血染钟楼 · AI 说书人自托管平台 · ${new Date().toLocaleDateString()}`, 36, height - 28);

        this.posterDataUrl = canvas.toDataURL("image/png");
      } catch (_e) {
        this.$store.commit("ui/showToast", { message: "战报图生成失败", type: "error" });
      } finally {
        this.generatingPoster = false;
      }
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.review-panel {
  width: 100%;
  max-width: 820px;
  margin: 0 auto;
  text-align: left;

  &__tabs {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
    justify-content: center;
    margin-bottom: 16px;
  }

  &__scrubber {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 0 0 12px;
    padding: 6px 12px;
    border-radius: 10px;
    background: rgba(255, 255, 255, 0.04);
    border: 1px solid rgba(255, 255, 255, 0.1);
  }

  &__play-btn,
  &__poster-btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 5px 10px;
    border-radius: 8px;
    border: 1px solid rgba($townsfolk, 0.55);
    background: rgba($townsfolk, 0.18);
    color: #cde3ff;
    font-size: 0.74rem;
    cursor: pointer;
    white-space: nowrap;

    &:disabled {
      opacity: 0.45;
      cursor: default;
    }
  }

  &__range {
    flex: 1;
    accent-color: $townsfolk;
    cursor: pointer;
  }

  &__range-num {
    font-size: 0.74rem;
    opacity: 0.7;
    font-variant-numeric: tabular-nums;
  }

  &__meta-actions {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }
}

.review-poster-overlay {
  position: fixed;
  inset: 0;
  z-index: 220;
  background: rgba(0, 0, 0, 0.78);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: calc(44px + env(safe-area-inset-top, 0px)) 12px calc(16px + env(safe-area-inset-bottom, 0px));
}

.review-poster-modal {
  width: 100%;
  max-width: 520px;
  max-height: 100%;
  background: rgba(20, 20, 30, 0.96);
  border: 2px solid rgba(255, 255, 255, 0.16);
  border-radius: 14px;
  display: flex;
  flex-direction: column;
  overflow: hidden;

  &__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 12px 16px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);
    font-size: 0.84rem;
  }

  &__close {
    background: none;
    border: none;
    color: #fff;
    opacity: 0.7;
    font-size: 1rem;
    cursor: pointer;
  }

  &__body {
    flex: 1;
    overflow-y: auto;
    padding: 12px;
    text-align: center;
  }

  &__img {
    width: 100%;
    height: auto;
    border-radius: 8px;
    display: block;
  }

  &__foot {
    padding: 10px 16px;
    border-top: 1px solid rgba(255, 255, 255, 0.1);
    display: flex;
    justify-content: center;
  }

  &__dl {
    text-decoration: none;
    font-size: 0.86rem;
    padding: 6px 18px;
  }
}

.review-panel {
  // continue existing styles below
  &__tabs-noop {
    display: none;
  }

  &__tab {
    background: rgba(255, 255, 255, 0.06);
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 6px;
    color: rgba(255, 255, 255, 0.8);
    padding: 6px 14px;
    font-size: 0.84rem;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    transition: all 180ms;

    &:hover {
      border-color: rgba(255, 255, 255, 0.4);
    }

    &.active {
      background: rgba($townsfolk, 0.25);
      border-color: $townsfolk;
      color: #fff;
      font-weight: 600;
    }
  }

  &__tab-badge {
    background: rgba(255, 255, 255, 0.16);
    border-radius: 10px;
    padding: 1px 6px;
    font-size: 0.72rem;
  }

  &__section {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  &__stepper {
    display: flex;
    align-items: center;
    gap: 8px;
    background: rgba(0, 0, 0, 0.35);
    border: 1px solid rgba(255, 255, 255, 0.12);
    border-radius: 12px;
    padding: 8px 10px;
  }

  &__step-arrow {
    background: rgba(255, 255, 255, 0.08);
    border: 1px solid rgba(255, 255, 255, 0.18);
    border-radius: 6px;
    color: #fff;
    padding: 5px 10px;
    font-size: 0.78rem;
    cursor: pointer;
    white-space: nowrap;

    &:disabled {
      opacity: 0.3;
      cursor: default;
    }
  }

  &__step-pills {
    flex: 1;
    display: flex;
    gap: 6px;
    overflow-x: auto;
    padding: 2px 0;
  }

  &__step-pill {
    background: transparent;
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 999px;
    color: rgba(255, 255, 255, 0.72);
    padding: 4px 10px;
    font-size: 0.76rem;
    cursor: pointer;
    white-space: nowrap;

    &.active {
      background: rgba($fabled, 0.18);
      border-color: $fabled;
      color: $fabled;
      font-weight: 600;
    }
  }

  &__meta-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 0.82rem;
    padding: 0 4px;
  }

  &__summary {
    opacity: 0.85;
  }

  &__realive-toggle {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    cursor: pointer;
    opacity: 0.8;
    font-size: 0.78rem;
  }

  &__circle-wrap {
    display: flex;
    justify-content: center;
    padding: 18px 0 26px;
    overflow: visible;
  }

  &__circle {
    position: relative;
    border-radius: 50%;
    background: radial-gradient(circle, rgba(31, 101, 255, 0.08) 0%, rgba(0, 0, 0, 0.42) 72%);
    border: 1px dashed rgba(255, 255, 255, 0.14);
  }

  &__center-badge {
    position: absolute;
    left: 50%;
    top: 50%;
    transform: translate(-50%, -50%);
    text-align: center;
    pointer-events: none;
  }

  &__center-label {
    font-size: 0.92rem;
    font-weight: 600;
    color: rgba(255, 255, 255, 0.88);
  }

  &__center-counts {
    font-size: 0.75rem;
    opacity: 0.6;
    margin-top: 2px;
  }

  &__bluffs {
    background: rgba(206, 1, 0, 0.09);
    border: 1px solid rgba($demon, 0.38);
    border-radius: 12px;
    padding: 12px 14px;
  }

  &__bluffs-title {
    font-size: 0.78rem;
    color: #ff9c9c;
    margin-bottom: 8px;
    font-weight: 600;
  }

  &__bluffs-list {
    display: flex;
    gap: 10px;
    flex-wrap: wrap;
  }
}

.review-seat__token-wrap {
  position: relative;
  display: inline-flex;
}

.review-seat__token.has-poison {
  box-shadow: 0 0 0 2px #a855f7, 0 0 10px rgba(168, 85, 247, 0.7);
}

.review-seat__token.has-drunk {
  box-shadow: 0 0 0 2px #f59e0b, 0 0 10px rgba(245, 158, 11, 0.65);
}

.review-seat__orbs {
  position: absolute;
  top: -5px;
  right: -7px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  z-index: 3;
  pointer-events: none;
}

.review-seat__orb {
  width: 18px;
  height: 18px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 0.6rem;
  border: 1.5px solid rgba(255, 255, 255, 0.7);
  box-shadow: 0 2px 5px rgba(0, 0, 0, 0.6);

  &.orb--poison { background: #6b21a8; }
  &.orb--drunk { background: #b45309; }
  &.orb--protect { background: #1d4ed8; }
}

.review-panel {
  &__bluffs-noop {
    display: none;
  }

  &__player-detail {
    background: rgba(255, 255, 255, 0.05);
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 12px;
    padding: 14px 16px;
  }

  &__detail-header {
    display: flex;
    align-items: center;
    gap: 12px;
  }

  &__detail-icon {
    width: 48px;
    height: 48px;
    border-radius: 50%;
    background: rgba(255, 255, 255, 0.9);
    padding: 3px;
    object-fit: contain;
    flex-shrink: 0;
  }

  &__detail-title {
    font-size: 0.95rem;
    font-weight: 600;
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  &__detail-sub {
    font-size: 0.8rem;
    opacity: 0.75;
    margin-top: 4px;
  }

  &__detail-infos {
    margin-top: 12px;
    padding-top: 10px;
    border-top: 1px solid rgba(255, 255, 255, 0.1);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  &__detail-sub-title,
  &__sub-heading {
    font-size: 0.78rem;
    opacity: 0.65;
    margin-bottom: 6px;
    letter-spacing: 0.04em;
  }
}

.review-seat {
  position: absolute;
  transform: translate(-50%, -50%);
  width: 82px;
  display: flex;
  flex-direction: column;
  align-items: center;
  cursor: pointer;
  transition: transform 150ms;

  &:hover {
    transform: translate(-50%, -50%) scale(1.06);
    z-index: 4;
  }

  &.is-selected {
    z-index: 5;
    .review-seat__token {
      box-shadow: 0 0 0 3px $fabled, 0 0 14px rgba($fabled, 0.6);
    }
  }

  &.is-dead {
    opacity: 0.62;
  }

  &__token {
    position: relative;
    width: 52px;
    height: 52px;
    border-radius: 50%;
    background: radial-gradient(circle, #faf6ec 0%, #dcd2bc 100%);
    border: 3px solid $townsfolk;
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: hidden;
  }

  &.role-type--outsider &__token { border-color: $outsider; }
  &.role-type--minion &__token { border-color: $minion; }
  &.role-type--demon &__token { border-color: $demon; }

  &__icon {
    width: 40px;
    height: 40px;
    max-width: 40px;
    max-height: 40px;
    display: block;
    object-fit: contain;
  }

  &__fallback {
    font-size: 0.68rem;
    color: #111;
    font-weight: 700;
    text-align: center;
  }

  &__shroud {
    position: absolute;
    top: -4px;
    left: 50%;
    transform: translateX(-50%);
    width: 24px;
    pointer-events: none;
  }

  &__seat-num {
    position: absolute;
    bottom: -1px;
    right: -1px;
    background: rgba(0, 0, 0, 0.85);
    color: #fff;
    font-size: 0.65rem;
    font-weight: 700;
    padding: 1px 5px;
    border-radius: 8px;
  }

  &__name {
    font-size: 0.72rem;
    color: rgba(255, 255, 255, 0.9);
    margin-top: 3px;
    max-width: 84px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__role {
    font-size: 0.7rem;
    font-weight: 600;
    &.team--good { color: #7db4ff; }
    &.team--evil { color: #ff7e7e; }
  }

  &__reminders {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 2px;
    margin-top: 2px;
    max-width: 96px;
  }
}

.review-reminder {
  display: inline-block;
  font-size: 0.62rem;
  padding: 1px 5px;
  border-radius: 999px;
  margin-right: 3px;
  line-height: 1.3;
  white-space: nowrap;
  background: rgba(255, 255, 255, 0.14);
  color: #eee;

  &.kind--poison { background: rgba(154, 52, 255, 0.35); color: #e2b8ff; border: 1px solid rgba(190, 120, 255, 0.5); }
  &.kind--drunk { background: rgba(255, 165, 0, 0.32); color: #ffd280; border: 1px solid rgba(255, 180, 50, 0.55); }
  &.kind--protect { background: rgba(46, 204, 113, 0.28); color: #95f2bc; border: 1px solid rgba(46, 204, 113, 0.5); }
  &.kind--red_herring { background: rgba(255, 233, 31, 0.22); color: $fabled; border: 1px solid rgba($fabled, 0.45); }
  &.kind--demon { background: rgba($demon, 0.38); color: #ffb3b3; border: 1px solid rgba($demon, 0.65); }
  &.kind--spy { background: rgba($minion, 0.3); color: #ffc399; }
  &.kind--master { background: rgba($outsider, 0.25); color: #a7eaff; }
  &.kind--dead { background: rgba(255, 255, 255, 0.12); color: rgba(255, 255, 255, 0.65); }
}

.review-bluff-card {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  background: rgba(0, 0, 0, 0.35);
  border: 1px solid rgba(255, 255, 255, 0.14);
  border-radius: 10px;
  padding: 6px 12px;

  &__icon {
    width: 28px;
    height: 28px;
    border-radius: 50%;
    background: #f5efe0;
    padding: 2px;
    object-fit: contain;
  }

  &__name {
    font-size: 0.85rem;
    font-weight: 600;
  }
}

.review-table-wrap {
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
  border-radius: 10px;
  border: 1px solid rgba(255, 255, 255, 0.12);
  background: rgba(0, 0, 0, 0.3);
}

.review-nowrap {
  white-space: nowrap;
}

.review-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.82rem;

  th, td {
    padding: 8px 10px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.08);
    text-align: left;
    vertical-align: middle;
  }

  th {
    background: rgba(255, 255, 255, 0.05);
    font-weight: 600;
    font-size: 0.76rem;
    opacity: 0.75;
    white-space: nowrap;
  }

  tbody tr {
    cursor: pointer;
    &:hover { background: rgba(255, 255, 255, 0.04); }
    &.is-selected-row { background: rgba($fabled, 0.09); }
  }
}

.review-voter-nominator { color: #7db4ff; font-weight: 600; }
.review-voter-nominee { color: #ff8585; font-weight: 600; }
.review-nums { font-variant-numeric: tabular-nums; white-space: nowrap; }

.review-card {
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid rgba(255, 255, 255, 0.12);
  border-radius: 12px;
  padding: 14px 16px;

  &__header {
    font-size: 0.92rem;
    font-weight: 700;
    margin-bottom: 10px;
    padding-bottom: 6px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);
  }

  &__group {
    margin-top: 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  &__group-title {
    font-size: 0.75rem;
    opacity: 0.6;
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
}

.review-log-line,
.review-info-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  font-size: 0.83rem;
  line-height: 1.5;

  &__actor,
  &__who {
    font-weight: 600;
    color: #dbe8ff;
  }

  &__night {
    font-size: 0.72rem;
    background: rgba(255, 255, 255, 0.12);
    border-radius: 6px;
    padding: 1px 6px;
    white-space: nowrap;
  }

  &__msg {
    flex: 1;
    min-width: 160px;
  }
}

.review-badge {
  display: inline-block;
  font-size: 0.72rem;
  padding: 2px 7px;
  border-radius: 999px;
  white-space: nowrap;
  font-weight: 600;

  &.team--good { background: rgba($townsfolk, 0.25); color: #8ec1ff; }
  &.team--evil { background: rgba($demon, 0.28); color: #ff9c9c; }
}

.review-tag {
  display: inline-block;
  font-size: 0.7rem;
  padding: 2px 7px;
  border-radius: 999px;
  white-space: nowrap;
  font-weight: 600;

  &.tag--true { background: rgba(46, 204, 113, 0.22); color: #8cf5b8; }
  &.tag--false { background: rgba($demon, 0.3); color: #ff9c9c; }
  &.tag--warn { background: rgba($minion, 0.28); color: #ffc194; }
  &.tag--purple { background: rgba($traveler, 0.28); color: #eab2ff; }
  &.tag--neutral { background: rgba(255, 255, 255, 0.12); color: rgba(255, 255, 255, 0.75); }
  &.ef--poison { background: rgba(154, 52, 255, 0.3); color: #e2b8ff; }
  &.ef--poison_rollback { background: rgba($outsider, 0.25); color: #a7eaff; }
  &.ef--protect { background: rgba(46, 204, 113, 0.25); color: #95f2bc; }
  &.ef--death { background: rgba($demon, 0.32); color: #ffa6a6; }
  &.ef--demon_changed { background: rgba($minion, 0.32); color: #ffd099; }
}

.review-ai-entry {
  padding: 10px 12px;
  border-radius: 8px;
  background: rgba(0, 0, 0, 0.28);
  border: 1px solid rgba(255, 255, 255, 0.08);
  margin-bottom: 8px;

  &__head {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    margin-bottom: 4px;
    font-size: 0.84rem;
  }

  &__body {
    font-size: 0.82rem;
    line-height: 1.55;
  }
}

.review-recap-text {
  font-size: 0.88rem;
  line-height: 1.65;
  margin: 0;
  white-space: pre-wrap;
}

.review-muted {
  opacity: 0.55;
  font-size: 0.78rem;
}

.review-empty {
  text-align: center;
  padding: 24px;
  opacity: 0.55;
  font-size: 0.85rem;
}
</style>
