<!-- ReferenceModal 剧本角色速查表与夜晚行动顺序（对齐 limpy01/townsquare 的 ReferenceModal / NightOrderModal）
  [OUT] App.vue（通过 TopBar 的「角色表」按钮随时打开）
  [POS] 全局只读速查弹窗，支持桌面与移动端随时查阅 22 个角色技能、人数配比和夜序 -->
<template>
  <div class="ref-overlay" @click.self="$emit('close')" role="dialog" aria-label="剧本速查表" aria-modal="true">
    <div class="ref-modal">
      <div class="ref-modal__header">
        <div>
          <h2 class="ref-modal__title">{{ editionHeaderTitle }}</h2>
          <p class="ref-modal__subtitle">{{ editionHeaderSubtitle }}</p>
        </div>
        <button class="ref-modal__close" @click="$emit('close')" aria-label="关闭">
          <font-awesome-icon icon="times" />
        </button>
      </div>

      <!-- Edition + Mode tabs -->
      <div class="ref-modal__tabs">
        <button
          class="ref-modal__tab"
          :class="{ active: activeEditionId === 'tb' }"
          @click="selectedEditionId = 'tb'"
        >暗流涌动</button>
        <button
          class="ref-modal__tab"
          :class="{ active: activeEditionId === 'bmr' }"
          @click="selectedEditionId = 'bmr'"
        >黯月初升</button>
        <button
          class="ref-modal__tab"
          :class="{ active: activeEditionId === 'snv' }"
          @click="selectedEditionId = 'snv'"
        >梦殒春宵</button>
        <button
          class="ref-modal__tab"
          :class="{ active: activeEditionId === 'bc' }"
          @click="selectedEditionId = 'bc'"
        >残环碎轨</button>
        <button
          class="ref-modal__tab"
          :class="{ active: activeEditionId === 'ud' }"
          @click="selectedEditionId = 'ud'"
        >死无定数</button>
        <button
          class="ref-modal__tab"
          :class="{ active: activeEditionId === 'cf' }"
          @click="selectedEditionId = 'cf'"
        >瓦釜雷鸣</button>
        <span class="ref-modal__tab-sep"></span>
        <button
          class="ref-modal__tab"
          :class="{ active: activeTab === 'roles' }"
          @click="activeTab = 'roles'"
        >角色一览 ({{ totalRoleCount }})</button>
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
        <button
          class="ref-modal__tab"
          :class="{ active: activeTab === 'jinxes' }"
          @click="activeTab = 'jinxes'"
        >相克规则 ({{ jinxRules.length }})</button>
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

        <!-- TAB 4: Official Jinxes reference (Feature #6) -->
        <template v-else-if="activeTab === 'jinxes'">
          <p class="ref-dist-tip">
            当跨剧本混搭或官方板子中同时出现以下角色组合时，按官方相克规则（Jinxes）执行：
          </p>
          <div class="ref-jinx-list">
            <div v-for="(jx, idx) in jinxRules" :key="idx" class="ref-jinx-card">
              <div class="ref-jinx-card__head">
                <img v-if="roleIcon(jx.a)" :src="roleIcon(jx.a)" :alt="jx.a" class="ref-jinx-card__icon" />
                <strong>{{ roleName(jx.a) }}</strong>
                <span class="ref-jinx-card__x">×</span>
                <img v-if="roleIcon(jx.b)" :src="roleIcon(jx.b)" :alt="jx.b" class="ref-jinx-card__icon" />
                <strong>{{ roleName(jx.b) }}</strong>
              </div>
              <p class="ref-jinx-card__body">{{ jx.reason }}</p>
            </div>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<script>
import { mapGetters } from "vuex";
import { JINX_RULES } from "../jinxes";

export default {
  name: "ReferenceModal",
  data() {
    return {
      activeTab: "roles",
      selectedEditionId: "",
      jinxRules: JINX_RULES,
      tbRoleGroups: [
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
      tbFirstNightOrder: [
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
      tbOtherNightOrder: [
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
      bmrRoleGroups: [
        {
          type: "townsfolk",
          label: "镇民 Townsfolk",
          roles: [
            { id: "grandmother", name: "祖母", tag: "首夜", ability: "首夜得知一名善良玩家（孙子）及其角色；若恶魔杀死孙子，你也会死亡。" },
            { id: "sailor", name: "水手", tag: "每夜", ability: "每夜选 1 名存活玩家共饮：你或他之一醉酒直到黄昏。清醒时你不会死亡。" },
            { id: "chambermaid", name: "侍女", tag: "每夜", ability: "每夜选 2 名其他存活玩家：得知他们中有几人今晚因自身能力被唤醒。" },
            { id: "exorcist", name: "驱魔人", tag: "他夜", ability: "每个夜晚*，选 1 人（与昨晚不同）：若选中恶魔，他得知你是驱魔人且今晚不行动。" },
            { id: "innkeeper", name: "旅店老板", tag: "他夜", ability: "每个夜晚*，选 2 名玩家：他们今晚免死，但其中一人醉酒直到黄昏。" },
            { id: "gambler", name: "赌徒", tag: "他夜", ability: "每个夜晚*，选 1 名玩家并猜测其角色：猜错则你死亡。" },
            { id: "gossip", name: "造谣者", tag: "白天", ability: "每个白天可公开发表一条声明：若为真，当晚有一名玩家死亡。" },
            { id: "courtier", name: "侍臣", tag: "每局一次", ability: "每局一次，夜晚选 1 个角色：若在场则使其醉酒三天三夜。" },
            { id: "professor", name: "教授", tag: "每局一次", ability: "每局一次，夜晚*选 1 名死亡玩家：若是镇民则将其复活。" },
            { id: "minstrel", name: "吟游诗人", tag: "被动", ability: "当一名爪牙死于处决时，除你之外的所有玩家醉酒直到明天黄昏。" },
            { id: "tealady", name: "茶艺师", tag: "被动", ability: "若你两侧的存活邻居均为善良，他们两人不会死亡。" },
            { id: "pacifist", name: "和平主义者", tag: "被动", ability: "被处决的善良玩家可能不会死亡。" },
            { id: "fool", name: "弄臣", tag: "被动", ability: "你首次将要死亡时，你不会死亡。" }
          ]
        },
        {
          type: "outsider",
          label: "外来者 Outsider",
          roles: [
            { id: "goon", name: "莽夫", tag: "被动", ability: "每夜首个对你发动能力的玩家醉酒直到黄昏，且你转变为他的阵营。" },
            { id: "lunatic", name: "疯子", tag: "开局", ability: "你以为自己是恶魔但其实不是；真恶魔知道你是疯子以及你每夜选的目标。" },
            { id: "tinker", name: "修补匠", tag: "被动", ability: "你随时可能意外死亡。" },
            { id: "moonchild", name: "月之子", tag: "死亡触发", ability: "当你死亡时公开选 1 名存活玩家：若对方善良，当晚他死亡。" }
          ]
        },
        {
          type: "minion",
          label: "爪牙 Minion",
          roles: [
            { id: "godfather", name: "教父", tag: "首夜/触发", ability: "首夜得知在场外来者；若白天有外来者死亡，今晚选 1 人杀死。[-1或+1外来者]" },
            { id: "devilsadvocate", name: "魔鬼代言人", tag: "每夜", ability: "每夜选 1 名存活玩家（与昨晚不同）：明天若他被处决不会死亡。" },
            { id: "assassin", name: "刺客", tag: "每局一次", ability: "每局一次，夜晚*选 1 名玩家必杀（无视水手/茶艺师/旅店/弄臣等一切保护）。" },
            { id: "mastermind", name: "主谋", tag: "被动", ability: "若恶魔死于处决本应结束游戏，额外进行 1 天；当天被处决者的阵营落败。" }
          ]
        },
        {
          type: "demon",
          label: "恶魔 Demon",
          roles: [
            { id: "zombuul", name: "僵怖", tag: "他夜", ability: "每个夜晚*，若今天白天无人死亡则选 1 人杀死。首次死亡时假死（仍存活但显示已死）。" },
            { id: "pukka", name: "普卡", tag: "每夜", ability: "每夜选 1 人下毒；昨晚被你下毒的玩家今晚死亡并恢复健康。" },
            { id: "shabaloth", name: "沙巴洛斯", tag: "他夜", ability: "每个夜晚*，选 2 人杀死；昨晚被你杀死的玩家之一可能被你反刍复活。" },
            { id: "po", name: "珀", tag: "他夜", ability: "每个夜晚*，选 1 人杀死；若昨晚选择跳过蓄力，今晚必须选 3 人杀死。" }
          ]
        }
      ],
      bmrFirstNightOrder: [
        { id: "pukka", name: "邪恶阵营互认", note: "恶魔与爪牙相认（疯子也会收到伪互认），恶魔得知疯子是谁" },
        { id: "sailor", name: "水手", note: "选 1 名存活玩家共饮（你或他之一醉酒）" },
        { id: "courtier", name: "侍臣", note: "（可选，每局一次）选 1 个角色使其醉酒三天三夜" },
        { id: "godfather", name: "教父", note: "得知哪些外来者在场" },
        { id: "devilsadvocate", name: "魔鬼代言人", note: "选 1 名存活玩家明天免受处决死亡" },
        { id: "pukka", name: "普卡", note: "（若在场）首夜即选 1 人下毒" },
        { id: "grandmother", name: "祖母", note: "得知孙子及其真实角色" },
        { id: "chambermaid", name: "侍女", note: "选 2 名其他存活玩家，得知今晚有几人醒来" }
      ],
      bmrOtherNightOrder: [
        { id: "sailor", name: "水手", note: "选 1 名存活玩家共饮" },
        { id: "courtier", name: "侍臣", note: "（若未用）可选 1 个角色醉酒三回合" },
        { id: "innkeeper", name: "旅店老板", note: "选 2 人免死，其中 1 人醉酒" },
        { id: "gambler", name: "赌徒", note: "选 1 人猜角色，猜错自毙" },
        { id: "devilsadvocate", name: "魔鬼代言人", note: "选 1 人明天免死于处决（与昨晚不同）" },
        { id: "exorcist", name: "驱魔人", note: "选 1 人（与昨晚不同），命中恶魔则阻止其当晚行动" },
        { id: "zombuul", name: "恶魔行动（僵怖/普卡/沙巴洛斯/珀）", note: "按在场恶魔规则执行击杀/下毒/蓄力/反刍" },
        { id: "assassin", name: "刺客", note: "（若未用）可选 1 人无视保护必杀" },
        { id: "godfather", name: "教父", note: "若今天有外来者被处决，选 1 人杀死" },
        { id: "gossip", name: "造谣者 / 月之子 / 修补匠", note: "结算今日真造谣、月之子死后指认与修补匠" },
        { id: "professor", name: "教授", note: "（若未用）选 1 名死亡玩家，若是镇民则复活" },
        { id: "chambermaid", name: "侍女", note: "选 2 名存活玩家，得知今晚有几人被唤醒" }
      ],
      snvRoleGroups: [
        {
          type: "townsfolk",
          label: "镇民 Townsfolk",
          roles: [
            { id: "clockmaker", name: "钟表匠", tag: "首夜", ability: "首夜得知恶魔与最近爪牙之间的座位距离。" },
            { id: "dreamer", name: "筑梦师", tag: "每夜", ability: "每夜选 1 名其他玩家：得知 1 个善良角色和 1 个邪恶角色，其中一个是真。" },
            { id: "snakecharmer", name: "舞蛇人", tag: "每夜", ability: "每夜选 1 名存活玩家：若选中恶魔则互换角色与阵营，原恶魔中毒。" },
            { id: "mathematician", name: "数学家", tag: "每夜", ability: "每夜得知自黎明以来有多少名玩家的能力因其他能力而未正常生效。" },
            { id: "flowergirl", name: "卖花女孩", tag: "他夜", ability: "每个夜晚*，得知今天白天恶魔是否投过赞成票。" },
            { id: "towncrier", name: "城镇公告员", tag: "他夜", ability: "每个夜晚*，得知今天白天是否有爪牙发起过提名。" },
            { id: "oracle", name: "神谕者", tag: "他夜", ability: "每个夜晚*，得知当前有多少名死亡玩家是邪恶阵营。" },
            { id: "savant", name: "博学者", tag: "白天", ability: "每个白天可拜访说书人获得 2 条私密信息：1 条正确、1 条错误。" },
            { id: "seamstress", name: "女裁缝", tag: "每局一次", ability: "每局一次，夜晚选 2 名其他玩家：得知他们是否属于同一阵营。" },
            { id: "philosopher", name: "哲学家", tag: "每局一次", ability: "每局一次，夜晚选 1 个善良角色获得其能力；若该角色在场则原玩家醉酒。" },
            { id: "artist", name: "艺术家", tag: "白天一次", ability: "每局一次，白天私下向说书人提出任意是非问题并获得回答。" },
            { id: "juggler", name: "杂耍艺人", tag: "首日", ability: "首个白天公开猜测最多 5 名玩家的角色，当晚得知猜对了几个。" },
            { id: "sage", name: "贤者", tag: "死亡触发", ability: "如果恶魔在夜晚杀死了你，你得知 2 名玩家中有 1 人是恶魔。" }
          ]
        },
        {
          type: "outsider",
          label: "外来者 Outsider",
          roles: [
            { id: "mutant", name: "畸形秀演员", tag: "疯狂", ability: "如果你“疯狂”地证明自己是外来者，你可能会被处决。" },
            { id: "sweetheart", name: "心上人", tag: "死亡触发", ability: "当你死亡时，一名存活善良玩家从此永久醉酒。" },
            { id: "barber", name: "理发师", tag: "死亡触发", ability: "如果你死亡，恶魔当晚可选择 2 名玩家交换角色。" },
            { id: "klutz", name: "呆瓜", tag: "死亡触发", ability: "当你死亡时公开选 1 名存活玩家：若对方邪恶，善良立即失败。" }
          ]
        },
        {
          type: "minion",
          label: "爪牙 Minion",
          roles: [
            { id: "eviltwin", name: "镜像双子", tag: "首夜/被动", ability: "与一名善良双子互认；善良双子被处决则邪恶胜；两人同活时善良无法获胜。" },
            { id: "witch", name: "女巫", tag: "每夜", ability: "每夜诅咒 1 名玩家：明天他若发起提名立刻死亡（剩 3 人时失效）。" },
            { id: "cerenovus", name: "洗脑师", tag: "每夜", ability: "每夜选 1 名玩家和 1 个善良角色：明天他必须“疯狂”宣称该角色，否则可能被处决。" },
            { id: "pithag", name: "麻脸巫婆", tag: "他夜", ability: "每个夜晚*，选 1 名玩家和 1 个不在场角色使其变身；若造出新恶魔则当晚死亡任意。" }
          ]
        },
        {
          type: "demon",
          label: "恶魔 Demon",
          roles: [
            { id: "fanggu", name: "方古", tag: "他夜", ability: "每夜*杀 1 人；首次杀死外来者时对方变邪恶方古且你代替其死亡。[+1外来者]" },
            { id: "vigormortis", name: "亡骨魔", tag: "他夜", ability: "每夜*杀 1 人；被你杀死的爪牙死后保留能力并使 1 名邻近镇民中毒。[-1外来者]" },
            { id: "nodashii", name: "诺-达鲺", tag: "他夜", ability: "每夜*杀 1 人；你两侧最近的各 1 名镇民邻居始终中毒。" },
            { id: "vortox", name: "涡流", tag: "他夜", ability: "每夜*杀 1 人；所有镇民能力必获假信息；若白天无人被处决则邪恶立即获胜。" }
          ]
        }
      ],
      snvFirstNightOrder: [
        { id: "philosopher", name: "哲学家", note: "（可选，每局一次）选 1 个善良角色获得其能力" },
        { id: "vortox", name: "邪恶阵营互认", note: "恶魔与爪牙相认，恶魔获得 3 个不在场伪装身份" },
        { id: "snakecharmer", name: "舞蛇人", note: "选 1 名存活玩家，若选中恶魔则互换角色与阵营" },
        { id: "eviltwin", name: "镜像双子", note: "镜像双子与善良双子互相得知对方身份" },
        { id: "witch", name: "女巫", note: "选择 1 名玩家诅咒其明天的提名" },
        { id: "cerenovus", name: "洗脑师", note: "选择 1 名玩家和 1 个善良角色令其明天疯狂" },
        { id: "clockmaker", name: "钟表匠", note: "得知恶魔与最近爪牙的距离" },
        { id: "dreamer", name: "筑梦师", note: "选 1 人得知一善一恶两个角色（其一为真）" },
        { id: "seamstress", name: "女裁缝", note: "（可选，每局一次）选 2 人得知是否同阵营" },
        { id: "mathematician", name: "数学家", note: "得知自黎明以来有多少能力异常" }
      ],
      snvOtherNightOrder: [
        { id: "philosopher", name: "哲学家", note: "（若未用）可选 1 个善良角色获得其能力" },
        { id: "snakecharmer", name: "舞蛇人", note: "选 1 名存活玩家尝试换角" },
        { id: "witch", name: "女巫", note: "重新选择明天被诅咒的玩家" },
        { id: "cerenovus", name: "洗脑师", note: "重新指定明天的疯狂目标与角色" },
        { id: "pithag", name: "麻脸巫婆", note: "选 1 名玩家变成 1 个不在场角色" },
        { id: "fanggu", name: "恶魔行动（方古/亡骨魔/诺-达鲺/涡流）", note: "按在场恶魔规则执行击杀或方古转生" },
        { id: "sage", name: "贤者", note: "若今晚被恶魔杀死，得知 2 人中谁是恶魔" },
        { id: "dreamer", name: "筑梦师", note: "选 1 人得知一善一恶两个角色" },
        { id: "flowergirl", name: "卖花女孩", note: "得知今天白天恶魔是否投过赞成票" },
        { id: "towncrier", name: "城镇公告员", note: "得知今天白天是否有爪牙提名" },
        { id: "oracle", name: "神谕者", note: "得知死亡玩家中有几名邪恶玩家" },
        { id: "seamstress", name: "女裁缝", note: "（若未用）可选 2 人查验是否同阵营" },
        { id: "juggler", name: "杂耍艺人", note: "（第 2 夜）得知首日公开猜测中猜对了几个" },
        { id: "mathematician", name: "数学家", note: "得知自黎明以来有多少能力异常" }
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
    activeEditionId() {
      if (this.selectedEditionId) return this.selectedEditionId;
      const roomEd = this.$store.state.edition && this.$store.state.edition.id;
      if (["bmr", "snv", "bc", "ud", "cf"].includes(roomEd)) return roomEd;
      return "tb";
    },
    editionHeaderTitle() {
      const m = {
        tb: "暗流涌动 · 剧本速查",
        bmr: "黯月初升 · 剧本速查",
        snv: "梦殒春宵 · 剧本速查",
        bc: "残环碎轨（夯） · 剧本速查",
        ud: "死无定数（顶级） · 剧本速查",
        cf: "瓦釜雷鸣（顶级） · 剧本速查"
      };
      return m[this.activeEditionId] || "血染钟楼 · 剧本速查";
    },
    editionHeaderSubtitle() {
      const m = {
        tb: "Trouble Brewing（22 个基础角色）",
        bmr: "Bad Moon Rising（25 个基础角色）",
        snv: "Sects & Violets（25 个基础角色）",
        bc: "Broken Circles（25 角色 · 传教士 / 农夫 / 灵言师）",
        ud: "Uncertain Death（23 角色 · 提线木偶 / 诺-达鲺 / 普卡）",
        cf: "Catfishing（25 角色 · 寡妇 / 气球驾驶员 / 食人族 / 失忆者）"
      };
      return m[this.activeEditionId] || "";
    },
    roleGroups() {
      if (this.activeEditionId === "tb") return this.tbRoleGroups;
      if (this.activeEditionId === "bmr") return this.bmrRoleGroups;
      if (this.activeEditionId === "snv") return this.snvRoleGroups;
      return this.buildDynamicRoleGroups(this.activeEditionId);
    },
    firstNightOrder() {
      if (this.activeEditionId === "tb") return this.tbFirstNightOrder;
      if (this.activeEditionId === "bmr") return this.bmrFirstNightOrder;
      if (this.activeEditionId === "snv") return this.snvFirstNightOrder;
      return this.buildDynamicNightOrder(this.activeEditionId, true);
    },
    otherNightOrder() {
      if (this.activeEditionId === "tb") return this.tbOtherNightOrder;
      if (this.activeEditionId === "bmr") return this.bmrOtherNightOrder;
      if (this.activeEditionId === "snv") return this.snvOtherNightOrder;
      return this.buildDynamicNightOrder(this.activeEditionId, false);
    },
    totalRoleCount() {
      return this.roleGroups.reduce((sum, g) => sum + g.roles.length, 0);
    },
    currentPlayerCount() {
      return this.playerCount || this.$store.state.seatCount || 7;
    }
  },
  methods: {
    buildDynamicRoleGroups(edId) {
      const ed = this.$store.getters.editionsByKey && this.$store.getters.editionsByKey.get(edId);
      const rolesMap = this.$store.getters.rolesByKey;
      if (!ed || !Array.isArray(ed.roles) || !rolesMap) return [];
      const all = ed.roles.map(id => rolesMap.get(id)).filter(Boolean);
      const make = (type, label) => ({
        type,
        label,
        roles: all.filter(r => r.team === type).map(r => {
          const abKey = "roles." + r.id + "_ability";
          return {
            id: r.id,
            name: this.roleName(r.id),
            tag: r.firstNight && r.otherNight ? "每夜" : (r.firstNight ? "首夜" : (r.otherNight ? "他夜" : "被动/白天")),
            ability: (this.$te && this.$te(abKey)) ? this.$t(abKey) : (r.ability || "")
          };
        })
      });
      return [
        make("townsfolk", "镇民 Townsfolk"),
        make("outsider", "外来者 Outsider"),
        make("minion", "爪牙 Minion"),
        make("demon", "恶魔 Demon")
      ];
    },
    buildDynamicNightOrder(edId, isFirst) {
      const ed = this.$store.getters.editionsByKey && this.$store.getters.editionsByKey.get(edId);
      const rolesMap = this.$store.getters.rolesByKey;
      if (!ed || !Array.isArray(ed.roles) || !rolesMap) return [];
      const field = isFirst ? "firstNight" : "otherNight";
      const list = ed.roles
        .map(id => rolesMap.get(id))
        .filter(r => r && r[field] > 0)
        .sort((a, b) => a[field] - b[field])
        .map(r => {
          const abKey = "roles." + r.id + "_ability";
          return {
            id: r.id,
            name: this.roleName(r.id),
            note: (this.$te && this.$te(abKey)) ? this.$t(abKey) : (r.ability || "")
          };
        });
      if (isFirst) {
        list.unshift({ id: "imp", name: "邪恶阵营互认", note: "恶魔与爪牙相认（提线木偶除外，恶魔会单独得知提线木偶），恶魔获得 3 个伪装身份" });
      }
      return list;
    },
    roleName(roleId) {
      const key = "roles." + roleId;
      if (this.$te && this.$te(key)) return this.$t(key);
      const r = this.$store.getters.rolesByKey && this.$store.getters.rolesByKey.get(roleId);
      return (r && r.name) || roleId;
    },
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
  padding: calc(52px + env(safe-area-inset-top, 0px)) 14px calc(16px + env(safe-area-inset-bottom, 0px));
}

.ref-jinx-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ref-jinx-card {
  background: rgba($fabled, 0.08);
  border: 1px solid rgba($fabled, 0.35);
  border-radius: 10px;
  padding: 10px 12px;
  text-align: left;

  &__head {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-bottom: 5px;
    font-size: 0.84rem;
    color: #ffe399;
  }

  &__icon {
    width: 24px;
    height: 24px;
    object-fit: contain;
  }

  &__x {
    opacity: 0.6;
  }

  &__body {
    margin: 0;
    font-size: 0.78rem;
    line-height: 1.5;
    color: rgba(255, 255, 255, 0.88);
  }
}

.ref-modal {
  width: 100%;
  max-width: 760px;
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

  &__title {
    font-size: 1.05rem;
    font-family: PiratesBay, sans-serif;
    letter-spacing: 1px;
    text-align: left;
    margin: 0;
  }

  &__subtitle {
    font-size: 0.74rem;
    font-family: Papyrus, serif;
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
    gap: 6px;
    flex-wrap: wrap;
    align-items: center;
    padding: 10px 16px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.08);
    flex-shrink: 0;
  }

  &__tab-sep {
    width: 1px;
    height: 16px;
    background: rgba(255, 255, 255, 0.16);
  }

  &__tab {
    background: rgba(255, 255, 255, 0.06);
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 6px;
    color: rgba(255, 255, 255, 0.75);
    padding: 5px 12px;
    font-size: 0.78rem;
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
    font-family: Papyrus, serif;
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
