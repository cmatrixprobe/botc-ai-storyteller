<!-- ReferenceModal 剧本角色速查表与夜晚行动顺序（对齐 limpy01/townsquare 的 ReferenceModal / NightOrderModal）
  [OUT] App.vue（通过 TopBar 的「角色表」按钮随时打开）
  [POS] 全局只读速查弹窗，支持桌面与移动端随时查阅 22 个角色技能、人数配比和夜序 -->
<template>
  <div class="ref-overlay" @click.self="$emit('close')" role="dialog" aria-label="剧本速查表" aria-modal="true">
    <div class="ref-modal">
      <div class="ref-modal__header">
        <div>
          <h2 class="ref-modal__title">暗流涌动 · 剧本速查</h2>
          <p class="ref-modal__subtitle">Trouble Brewing（22 个基础角色）</p>
        </div>
        <button class="ref-modal__close" @click="$emit('close')" aria-label="关闭">
          <font-awesome-icon icon="times" />
        </button>
      </div>

      <!-- Mode tabs -->
      <div class="ref-modal__tabs">
        <button
          class="ref-modal__tab"
          :class="{ active: activeTab === 'roles' }"
          @click="activeTab = 'roles'"
        >角色一览 (22)</button>
        <button
          class="ref-modal__tab"
          :class="{ active: activeTab === 'night' }"
          @click="activeTab = 'night'"
        >夜晚顺序</button>
        <button
          class="ref-modal__tab"
          :class="{ active: activeTab === 'dist' }"
          @click="activeTab = 'dist'"
        >人数配比</button>
      </div>

      <div class="ref-modal__body">
        <!-- TAB 1: All 22 roles grouped by team -->
        <template v-if="activeTab === 'roles'">
          <div v-for="group in roleGroups" :key="group.type" class="ref-group">
            <div class="ref-group__title" :class="'type--' + group.type">
              {{ group.label }}（{{ group.roles.length }}）
            </div>
            <div class="ref-role-list">
              <div v-for="r in group.roles" :key="r.id" class="ref-role-item" :class="'type--' + group.type">
                <img v-if="roleIcon(r.id)" :src="roleIcon(r.id)" :alt="r.name" class="ref-role-item__icon" />
                <div class="ref-role-item__info">
                  <div class="ref-role-item__head">
                    <span class="ref-role-item__name">{{ r.name }}</span>
                    <span v-if="r.tag" class="ref-role-item__tag">{{ r.tag }}</span>
                  </div>
                  <p class="ref-role-item__ability">{{ r.ability }}</p>
                </div>
              </div>
            </div>
          </div>
        </template>

        <!-- TAB 2: Official First Night & Other Night Wake Orders -->
        <template v-else-if="activeTab === 'night'">
          <div class="ref-night-grid">
            <div class="ref-night-col">
              <div class="ref-group__title type--townsfolk">首夜唤醒顺序</div>
              <div v-for="(item, idx) in firstNightOrder" :key="'fn-' + item.id" class="ref-night-row">
                <span class="ref-night-row__num">{{ idx + 1 }}</span>
                <img v-if="roleIcon(item.id)" :src="roleIcon(item.id)" :alt="item.name" class="ref-night-row__icon" />
                <div class="ref-night-row__text">
                  <strong>{{ item.name }}</strong>
                  <span>{{ item.note }}</span>
                </div>
              </div>
            </div>

            <div class="ref-night-col">
              <div class="ref-group__title type--demon">其他夜晚唤醒顺序</div>
              <div v-for="(item, idx) in otherNightOrder" :key="'on-' + item.id" class="ref-night-row">
                <span class="ref-night-row__num">{{ idx + 1 }}</span>
                <img v-if="roleIcon(item.id)" :src="roleIcon(item.id)" :alt="item.name" class="ref-night-row__icon" />
                <div class="ref-night-row__text">
                  <strong>{{ item.name }}</strong>
                  <span>{{ item.note }}</span>
                </div>
              </div>
            </div>
          </div>
        </template>

        <!-- TAB 3: Player count distribution table -->
        <template v-else-if="activeTab === 'dist'">
          <p class="ref-dist-tip">
            注：若场上有 <strong>男爵（Baron）</strong>，外来者 +2、镇民 -2（上限 4 名外来者）。5~6 人局邪恶阵营不互认（本局域网版为简化节奏已统一开启互认）。
          </p>
          <div class="ref-table-wrap">
            <table class="ref-table">
              <thead>
                <tr>
                  <th>总人数</th>
                  <th class="c-town">镇民</th>
                  <th class="c-out">外来者</th>
                  <th class="c-min">爪牙</th>
                  <th class="c-dem">恶魔</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="row in distributions"
                  :key="row.n"
                  :class="{ 'is-current': row.n === currentPlayerCount }"
                >
                  <td><strong>{{ row.n }}人</strong></td>
                  <td class="c-town">{{ row.t }}</td>
                  <td class="c-out">{{ row.o }}</td>
                  <td class="c-min">{{ row.m }}</td>
                  <td class="c-dem">{{ row.d }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<script>
import { mapGetters } from "vuex";

export default {
  name: "ReferenceModal",
  data() {
    return {
      activeTab: "roles",
      roleGroups: [
        {
          type: "townsfolk",
          label: "镇民 Townsfolk",
          roles: [
            { id: "washerwoman", name: "洗衣妇", tag: "首夜", ability: "首夜得知两名玩家中有一名是特定的镇民。" },
            { id: "librarian", name: "图书管理员", tag: "首夜", ability: "首夜得知两名玩家中有一名是特定的外来者，或得知场上没有外来者。" },
            { id: "investigator", name: "调查员", tag: "首夜", ability: "首夜得知两名玩家中有一名是特定的爪牙。" },
            { id: "chef", name: "厨师", tag: "首夜", ability: "首夜得知场上有多少对邪恶玩家彼此相邻。" },
            { id: "empath", name: "共情者", tag: "每夜", ability: "每夜得知两侧存活邻居中共有多少名邪恶玩家。" },
            { id: "fortuneteller", name: "占卜师", tag: "每夜", ability: "每夜选 2 名玩家得知其中是否有恶魔；有一名固定善良玩家会被你探为恶魔（天敌）。" },
            { id: "undertaker", name: "送葬者", tag: "他夜", ability: "每个夜晚*，得知今天被处决的玩家的角色。" },
            { id: "monk", name: "僧侣", tag: "他夜", ability: "每个夜晚*，选 1 名其他玩家：他今晚免受恶魔伤害。" },
            { id: "ravenkeeper", name: "守鸦人", tag: "死亡触发", ability: "若你在夜晚死亡，你会被唤醒并选 1 名玩家得知其角色。" },
            { id: "virgin", name: "贞洁者", tag: "被动", ability: "首次被提名时，若提名者是镇民，提名者立刻被处决（能力仅生效一次）。" },
            { id: "slayer", name: "猎手", tag: "白天一次", ability: "每局一次，白天公开选 1 名玩家开枪：若其是恶魔则立即死亡。" },
            { id: "soldier", name: "士兵", tag: "被动", ability: "你免受恶魔的伤害（中毒时失效）。" },
            { id: "mayor", name: "镇长", tag: "被动", ability: "若仅剩 3 人存活且白天无处决，好人获胜；若你夜晚被杀，可能由另一名玩家代死。" }
          ]
        },
        {
          type: "outsider",
          label: "外来者 Outsider",
          roles: [
            { id: "butler", name: "管家", tag: "每夜", ability: "每夜选 1 名其他玩家作主人：明天只有主人投赞成票时你才能投赞成票。" },
            { id: "drunk", name: "酒鬼", tag: "开局", ability: "你不知道自己是酒鬼，以为自己是某个不在场镇民，但能力失效且可能收到假信息。" },
            { id: "recluse", name: "陌客", tag: "被动", ability: "你可能被探测为邪恶阵营、爪牙或恶魔，即使已经死亡。" },
            { id: "saint", name: "圣徒", tag: "被动", ability: "如果你在白天被处决致死，善良阵营直接失败。" }
          ]
        },
        {
          type: "minion",
          label: "爪牙 Minion",
          roles: [
            { id: "poisoner", name: "投毒者", tag: "每夜", ability: "每夜选 1 名玩家下毒：他在今晚和明天白天能力失效（可能收到假信息）。" },
            { id: "spy", name: "间谍", tag: "每夜", ability: "每夜查看完整魔典；你可能被好人能力探测为善良阵营、镇民或外来者。" },
            { id: "scarletwoman", name: "红唇女郎", tag: "被动", ability: "若存活玩家 ≥ 5 人且恶魔死亡，你成为新的小恶魔。" },
            { id: "baron", name: "男爵", tag: "开局", ability: "场上额外增加 2 名外来者（同时减少 2 名镇民）。" }
          ]
        },
        {
          type: "demon",
          label: "恶魔 Demon",
          roles: [
            { id: "imp", name: "小恶魔", tag: "他夜", ability: "每个夜晚*，选 1 名玩家杀死；若你自杀，一名存活爪牙将成为新的小恶魔。" }
          ]
        }
      ],
      firstNightOrder: [
        { id: "imp", name: "邪恶阵营互认", note: "恶魔与爪牙相认，恶魔获得 3 个不在场善良伪装" },
        { id: "poisoner", name: "投毒者", note: "先手选择 1 名玩家下毒（影响后续信息位）" },
        { id: "washerwoman", name: "洗衣妇", note: "得知 2 人中 1 位特定镇民" },
        { id: "librarian", name: "图书管理员", note: "得知 2 人中 1 位特定外来者（或无外来者）" },
        { id: "investigator", name: "调查员", note: "得知 2 人中 1 位特定爪牙" },
        { id: "chef", name: "厨师", note: "得知相邻邪恶对数" },
        { id: "empath", name: "共情者", note: "得知存活邻居中的邪恶人数" },
        { id: "fortuneteller", name: "占卜师", note: "选 2 人查验是否有恶魔（含天敌）" },
        { id: "butler", name: "管家", note: "选择明天投票的主人" },
        { id: "spy", name: "间谍", note: "查看完整魔典快照" }
      ],
      otherNightOrder: [
        { id: "poisoner", name: "投毒者", note: "重新选择今晚中毒目标（上一夜中毒已清除）" },
        { id: "monk", name: "僧侣", note: "选择 1 名其他玩家今晚免受恶魔伤害" },
        { id: "scarletwoman", name: "红唇女郎", note: "若恶魔死亡且存活 ≥ 5 人则接任恶魔" },
        { id: "imp", name: "小恶魔", note: "选择 1 名玩家击杀（自刀则传位给爪牙）" },
        { id: "ravenkeeper", name: "守鸦人", note: "若今晚死亡，选 1 名玩家查验其真实角色" },
        { id: "empath", name: "共情者", note: "得知当前两侧存活邻居中的邪恶人数" },
        { id: "fortuneteller", name: "占卜师", note: "选 2 人查验是否有恶魔" },
        { id: "butler", name: "管家", note: "重新选择明天投票的主人" },
        { id: "undertaker", name: "送葬者", note: "得知今天白天被处决玩家的角色" },
        { id: "spy", name: "间谍", note: "查看最新魔典快照" }
      ],
      distributions: [
        { n: 5, t: 3, o: 0, m: 1, d: 1 },
        { n: 6, t: 3, o: 1, m: 1, d: 1 },
        { n: 7, t: 5, o: 0, m: 1, d: 1 },
        { n: 8, t: 5, o: 1, m: 1, d: 1 },
        { n: 9, t: 5, o: 2, m: 1, d: 1 },
        { n: 10, t: 7, o: 0, m: 2, d: 1 },
        { n: 11, t: 7, o: 1, m: 2, d: 1 },
        { n: 12, t: 7, o: 2, m: 2, d: 1 },
        { n: 13, t: 9, o: 0, m: 3, d: 1 },
        { n: 14, t: 9, o: 1, m: 3, d: 1 },
        { n: 15, t: 9, o: 2, m: 3, d: 1 }
      ]
    };
  },
  computed: {
    ...mapGetters("players", ["playerCount"]),
    currentPlayerCount() {
      return this.playerCount || this.$store.state.seatCount || 7;
    }
  },
  methods: {
    roleIcon(roleId) {
      try {
        return require(`../assets/icons/${roleId}.png`);
      } catch (_e) {
        return "";
      }
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.ref-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.72);
  z-index: 200;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.ref-modal {
  width: 100%;
  max-width: 760px;
  max-height: 86dvh;
  background: #141622;
  border: 1px solid rgba(255, 255, 255, 0.18);
  border-radius: 16px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: 0 12px 40px rgba(0, 0, 0, 0.65);

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 18px 10px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);
  }

  &__title {
    font-size: 1.05rem;
    text-align: left;
    margin: 0;
  }

  &__subtitle {
    font-size: 0.74rem;
    opacity: 0.55;
    margin: 2px 0 0;
  }

  &__close {
    background: none;
    border: none;
    color: rgba(255, 255, 255, 0.7);
    font-size: 1.1rem;
    cursor: pointer;
    padding: 6px;

    &:hover { color: #fff; }
  }

  &__tabs {
    display: flex;
    gap: 8px;
    padding: 10px 16px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.08);
    flex-shrink: 0;
  }

  &__tab {
    background: rgba(255, 255, 255, 0.06);
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 999px;
    color: rgba(255, 255, 255, 0.75);
    padding: 5px 14px;
    font-size: 0.8rem;
    cursor: pointer;

    &.active {
      background: rgba($townsfolk, 0.25);
      border-color: $townsfolk;
      color: #fff;
      font-weight: 600;
    }
  }

  &__body {
    flex: 1;
    overflow-y: auto;
    padding: 14px 16px 24px;
    -webkit-overflow-scrolling: touch;
  }
}

.ref-group {
  margin-bottom: 18px;

  &__title {
    font-size: 0.82rem;
    font-weight: 700;
    letter-spacing: 0.04em;
    margin-bottom: 8px;
    padding-left: 8px;
    border-left: 3px solid $townsfolk;

    &.type--townsfolk { border-color: $townsfolk; color: #8ec1ff; }
    &.type--outsider { border-color: $outsider; color: #8ee8ff; }
    &.type--minion { border-color: $minion; color: #ffb37a; }
    &.type--demon { border-color: $demon; color: #ff8a8a; }
  }
}

.ref-role-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 8px;
}

.ref-role-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.08);

  &__icon {
    width: 38px;
    height: 38px;
    border-radius: 50%;
    background: #f5efe0;
    padding: 2px;
    object-fit: contain;
    flex-shrink: 0;
  }

  &__info {
    flex: 1;
    min-width: 0;
  }

  &__head {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-bottom: 3px;
  }

  &__name {
    font-size: 0.86rem;
    font-weight: 700;
  }

  &__tag {
    font-size: 0.65rem;
    padding: 1px 6px;
    border-radius: 999px;
    background: rgba(255, 255, 255, 0.12);
    opacity: 0.8;
  }

  &__ability {
    margin: 0;
    font-size: 0.76rem;
    line-height: 1.45;
    opacity: 0.82;
  }
}

.ref-night-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 16px;
}

.ref-night-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 10px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.04);
  margin-bottom: 6px;

  &__num {
    width: 22px;
    height: 22px;
    border-radius: 50%;
    background: rgba(255, 255, 255, 0.12);
    font-size: 0.72rem;
    font-weight: 700;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  &__icon {
    width: 30px;
    height: 30px;
    border-radius: 50%;
    background: #f5efe0;
    padding: 2px;
    object-fit: contain;
    flex-shrink: 0;
  }

  &__text {
    display: flex;
    flex-direction: column;
    font-size: 0.76rem;
    line-height: 1.35;

    strong { font-size: 0.82rem; }
    span { opacity: 0.75; }
  }
}

.ref-dist-tip {
  font-size: 0.78rem;
  opacity: 0.8;
  line-height: 1.5;
  margin: 0 0 12px;
}

.ref-table-wrap {
  overflow-x: auto;
  border-radius: 10px;
  border: 1px solid rgba(255, 255, 255, 0.12);
}

.ref-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.82rem;
  font-variant-numeric: tabular-nums;

  th, td {
    padding: 7px 10px;
    text-align: center;
    border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  }

  th { background: rgba(255, 255, 255, 0.06); font-size: 0.75rem; }
  tr.is-current { background: rgba($fabled, 0.14); }
  .c-town { color: #8ec1ff; }
  .c-out { color: #8ee8ff; }
  .c-min { color: #ffb37a; }
  .c-dem { color: #ff8a8a; }
}
</style>
