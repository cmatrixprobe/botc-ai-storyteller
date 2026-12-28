<!-- StorytellerView 真人说书人实时上帝视角魔典与全手动裁决工作台
  [OUT] GameScreen.vue（isDM === true 时自动展示）
  [POS] 对齐 limpy01/townsquare 说书人魔典，提供：
        1. 夜晚主观裁决面板（镇长弹刀、醉酒/中毒假信息、陌客/间谍误判手动改写并一键天亮）
        2. 实时上帝视角魔典圆桌（真实角色、阵营、死亡遮罩、全部状态标记、恶魔 3 伪装）
        3. 点击任意座位手动修改生死/中毒/保护/天敌/幽灵票/角色/自定义标记 + 私发自定义信息弹窗
        4. 全局流程控制（推进黑夜、跳过卡住行动、全员公屏播报）
-->
<template>
  <div class="dm-view">
    <!-- Top Storyteller Control Bar -->
    <div class="dm-view__toolbar">
      <div class="dm-view__toolbar-left">
        <span class="dm-view__badge">说书人魔典</span>
        <span class="dm-view__phase-meta">
          {{ phaseLabel }} · 存活 {{ aliveCount }} / {{ seatedPlayers.length }}
        </span>
      </div>
      <div class="dm-view__toolbar-actions">
        <button
          v-if="isDay"
          class="dm-btn dm-btn--primary"
          @click="advanceToNight"
        >进入夜晚</button>
        <button
          v-if="isNight && !pendingRuling"
          class="dm-btn dm-btn--warn"
          @click="forceSkipNight"
        >跳过当前夜行动</button>
        <button
          class="dm-btn"
          @click="showAnnounceBox = !showAnnounceBox"
        >公屏播报</button>
        <button
          class="dm-btn"
          @click="refreshState"
          title="刷新魔典状态"
        >刷新</button>
      </div>
    </div>

    <!-- Optional Public Announcement Box -->
    <div v-if="showAnnounceBox" class="dm-announce-box">
      <input
        v-model="announceText"
        class="dm-input"
        placeholder="输入要向全员公屏发送的说书人播报..."
        @keydown.enter="sendAnnouncement"
      />
      <button class="dm-btn dm-btn--primary" @click="sendAnnouncement">发送</button>
    </div>

    <!-- PENDING NIGHT RULING PANEL (Human Storyteller Manual Judgment!) -->
    <div v-if="pendingRuling" class="dm-ruling-card">
      <div class="dm-ruling-card__header">
        <div>
          <h3 class="dm-ruling-card__title">
            🌙 第 {{ pendingRuling.night_number }} 夜结算裁决（等待说书人确认天亮）
          </h3>
          <p class="dm-ruling-card__sub">
            所有玩家已完成夜晚点选。请核对以下行动，按需修改镇长弹刀与假信息后点击「确认结算并宣布天亮」。
          </p>
        </div>
      </div>

      <!-- Night Action Intents Summary -->
      <div class="dm-ruling-section" v-if="pendingRuling.actions && pendingRuling.actions.length">
        <div class="dm-ruling-section__label">今晚收到的玩家行动</div>
        <div class="dm-ruling-actions">
          <div v-for="(act, idx) in pendingRuling.actions" :key="'act-' + idx" class="dm-ruling-action-chip">
            <strong>{{ act.seat_number }}号 {{ act.player_name }}</strong>
            <span class="dm-muted">（{{ roleName(act.role_id) }}<template v-if="act.true_role === 'drunk'">·实为酒鬼</template>）</span>
            <span v-if="act.target_labels && act.target_labels.length">
              → <strong>{{ act.target_labels.join('、') }}</strong>
            </span>
            <span v-else class="dm-muted"> → 信息/被动</span>
          </div>
        </div>
      </div>

      <!-- Mayor Bounce Manual Ruling -->
      <div class="dm-ruling-section dm-ruling-section--alert" v-if="pendingRuling.mayor_attacked">
        <div class="dm-ruling-section__label">⚖️ 镇长被恶魔攻击 · 弹刀裁决</div>
        <select v-model="mayorBounceTarget" class="dm-select">
          <option value="mayor">不弹刀（镇长本人死亡）</option>
          <option
            v-for="cand in pendingRuling.mayor_bounce_candidates"
            :key="cand.user_id"
            :value="cand.user_id"
          >弹刀给：{{ cand.seat_number }}号 {{ cand.name }}（{{ roleName(cand.true_role) }}）</option>
        </select>
      </div>

      <!-- Info Role Manual Message Customization (Drunk / Poisoned / Recluse / Spy) -->
      <div class="dm-ruling-section" v-if="pendingRuling.info_drafts && pendingRuling.info_drafts.length">
        <div class="dm-ruling-section__label">📜 夜晚信息裁决（可直接修改发给玩家的最终文本）</div>
        <div
          v-for="draft in pendingRuling.info_drafts"
          :key="draft.user_id"
          class="dm-info-editor"
          :class="{ 'is-malfunctioning': draft.is_drunk || draft.is_poisoned }"
        >
          <div class="dm-info-editor__top">
            <div>
              <strong>{{ draft.seat_number }}号 {{ draft.player_name }}</strong>
              <span class="dm-muted"> · {{ roleName(draft.role_id) }}</span>
              <span
                v-for="(w, wi) in (draft.warnings || [])"
                :key="wi"
                class="dm-warn-pill"
              >{{ w }}</span>
            </div>
            <label v-if="draft.info_type !== 'grimoire'" class="dm-checkbox-label">
              <input type="checkbox" v-model="infoDraftEdits[draft.user_id].isFalse" />
              <span>标为假信息</span>
            </label>
          </div>
          <template v-if="draft.info_type === 'grimoire'">
            <div class="dm-muted" style="font-size: 0.78rem;">
              间谍将自动收到结算后的最新完整魔典快照（若中毒则收到模糊魔典）。
            </div>
          </template>
          <textarea
            v-else
            v-model="infoDraftEdits[draft.user_id].message"
            class="dm-textarea"
            rows="2"
          ></textarea>
        </div>
      </div>

      <div class="dm-ruling-card__footer">
        <button
          class="button townsfolk dm-confirm-btn"
          :class="{ disabled: submittingRuling }"
          :disabled="submittingRuling"
          @click="confirmNightRuling"
        >
          {{ submittingRuling ? '结算中...' : '确认裁决并宣布天亮' }}
        </button>
      </div>
    </div>

    <!-- Live Night Progress Notice (waiting for players to finish tapping) -->
    <div v-else-if="isNight" class="dm-waiting-banner">
      <span>🌙 夜晚进行中：等待玩家在各自手机上依次完成夜晚行动（进度 {{ completedNightActions }}/{{ totalNightActions }}）...</span>
      <span v-if="currentBlockingPlayer" class="dm-waiting-banner__who">
        当前轮到：<strong>{{ currentBlockingPlayer }}</strong>
      </span>
    </div>

    <!-- LIVE GOD-VIEW GRIMOIRE CIRCLE -->
    <div class="dm-grimoire">
      <div class="dm-grimoire__circle-wrap">
        <div class="dm-grimoire__circle" :style="{ width: circleSize + 'px', height: circleSize + 'px' }">
          <div class="dm-grimoire__center">
            <div class="dm-grimoire__center-title">魔典</div>
            <div class="dm-grimoire__center-sub">点击座位手动改状态</div>
          </div>

          <div
            v-for="(p, idx) in seatedPlayers"
            :key="p.user_id"
            class="dm-seat"
            :class="[
              'type--' + roleType(p.true_role),
              {
                'is-dead': !p.alive,
                'is-selected': selectedUserId === p.user_id,
                'has-poison': isSeatPoisoned(p),
                'has-drunk': isSeatDrunk(p)
              }
            ]"
            :style="seatPosStyle(idx, seatedPlayers.length)"
            @click="selectSeat(p.user_id)"
          >
            <div class="dm-seat__token-wrap">
              <div class="dm-seat__token">
                <img v-if="roleIcon(p.true_role)" :src="roleIcon(p.true_role)" :alt="roleName(p.true_role)" class="dm-seat__icon" />
                <span v-else class="dm-seat__fallback">{{ roleName(p.true_role) }}</span>
                <img v-if="!p.alive" src="../assets/shroud.png" alt="dead" class="dm-seat__shroud" />
                <span class="dm-seat__num">{{ p.seat_number }}</span>
              </div>
              <!-- Visual status icon medallions on token rim (Poison / Drunk / Protected / Cursed / Marionette) -->
              <div class="dm-seat__orb-badges" v-if="seatOrbBadges(p).length">
                <span
                  v-for="(ob, oi) in seatOrbBadges(p)"
                  :key="oi"
                  class="dm-seat__orb"
                  :class="'orb--' + ob.kind"
                  :title="ob.title"
                >{{ ob.icon }}</span>
              </div>
            </div>
            <div class="dm-seat__name">{{ p.name || (p.seat_number + '号') }}</div>
            <div class="dm-seat__role" :class="'team--' + p.team">
              {{ roleName(p.true_role) }}
            </div>
            <div class="dm-seat__tags">
              <span v-if="p.true_role === 'drunk'" class="dm-tag is-drunk">🍺醉→{{ roleName(p.role) }}</span>
              <span v-else-if="isSeatDrunk(p)" class="dm-tag is-drunk">🍺醉酒</span>
              <span v-if="isSeatPoisoned(p)" class="dm-tag is-poison">🧪中毒</span>
              <span v-if="isSeatProtected(p)" class="dm-tag is-protect">🛡️保护</span>
              <span v-if="isSeatCursed(p)" class="dm-tag is-poison">🕯️诅咒</span>
              <span v-if="isSeatMad(p)" class="dm-tag is-drunk">🌀疯狂</span>
              <span v-if="isSeatMarionette(p)" class="dm-tag is-demon">🎭木偶→{{ roleName(p.role) }}</span>
              <span v-if="isSeatPreached(p)" class="dm-tag is-drunk">🔕失能</span>
              <span v-if="p.user_id === redHerringId" class="dm-tag is-rh">🔮天敌</span>
              <span v-if="p.user_id === demonId" class="dm-tag is-demon">恶魔</span>
              <span v-if="p.butler_master" class="dm-tag is-master">主:{{ seatOf(p.butler_master) }}号</span>
              <span
                v-for="(rem, ri) in customReminders(p.reminders)"
                :key="'r-' + ri"
                class="dm-tag"
              >{{ rem }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Demon Bluffs & Hidden Global DM Secrets Bar -->
      <div class="dm-bluffs" v-if="bluffRoles.length || dmSecretHints.length">
        <template v-if="bluffRoles.length">
          <span class="dm-bluffs__label">恶魔伪装：</span>
          <span v-for="b in bluffRoles" :key="b" class="dm-bluffs__item">
            <img v-if="roleIcon(b)" :src="roleIcon(b)" class="dm-bluffs__icon" :alt="roleName(b)" />
            {{ roleName(b) }}
          </span>
        </template>
        <span
          v-for="(hint, hi) in dmSecretHints"
          :key="'sh-' + hi"
          class="dm-bluffs__item is-secret"
        >{{ hint }}</span>
      </div>
    </div>

    <!-- SELECTED PLAYER MANUAL OVERRIDE EDITOR -->
    <div v-if="selectedPlayer" class="dm-editor-card">
      <div class="dm-editor-card__head">
        <div>
          <strong>{{ selectedPlayer.seat_number }}号 {{ selectedPlayer.name }}</strong>
          <span class="dm-muted">
            · 真实：{{ roleName(selectedPlayer.true_role) }}
            <template v-if="selectedPlayer.true_role === 'drunk'">（以为是 {{ roleName(selectedPlayer.role) }}）</template>
            · {{ selectedPlayer.alive ? '存活' : '已死亡' }}
          </span>
        </div>
        <button class="dm-btn" @click="selectedUserId = ''">收起</button>
      </div>

      <!-- Quick Toggles -->
      <div class="dm-editor-toggles">
        <button
          class="dm-btn"
          :class="selectedPlayer.alive ? 'dm-btn--danger' : 'dm-btn--primary'"
          @click="overrideSelected({ alive: selectedPlayer.alive ? 'false' : 'true' })"
        >{{ selectedPlayer.alive ? '☠️ 手动杀死' : '✨ 手动复活' }}</button>

        <button
          class="dm-btn"
          :class="{ 'is-active': selectedPlayer.is_poisoned }"
          @click="overrideSelected({ is_poisoned: selectedPlayer.is_poisoned ? 'false' : 'true' })"
        >{{ selectedPlayer.is_poisoned ? '解除中毒' : '🧪 设为中毒' }}</button>

        <button
          class="dm-btn"
          :class="{ 'is-active': selectedPlayer.is_protected }"
          @click="overrideSelected({ is_protected: selectedPlayer.is_protected ? 'false' : 'true' })"
        >{{ selectedPlayer.is_protected ? '取消保护' : '🛡️ 设为被保护' }}</button>

        <button
          class="dm-btn"
          :class="{ 'is-active': selectedPlayer.user_id === redHerringId }"
          @click="overrideSelected({ red_herring: selectedPlayer.user_id === redHerringId ? 'false' : 'true' })"
        >{{ selectedPlayer.user_id === redHerringId ? '取消天敌' : '🔮 设为占卜天敌' }}</button>

        <button
          v-if="!selectedPlayer.alive"
          class="dm-btn"
          @click="overrideSelected({ has_ghost_vote: selectedPlayer.has_ghost_vote ? 'false' : 'true' })"
        >{{ selectedPlayer.has_ghost_vote ? '扣除幽灵票' : '恢复幽灵票' }}</button>
      </div>

      <!-- Role Swap + Custom Reminder -->
      <div class="dm-editor-row">
        <select v-model="editRoleId" class="dm-select">
          <optgroup :label="`当前剧本：${currentEditionLabel}`">
            <option v-for="r in currentEditionRoles" :key="r.id" :value="r.id">{{ r.name }}（{{ r.teamLabel }}）</option>
          </optgroup>
          <optgroup label="其他剧本角色">
            <option v-for="r in otherEditionRoles" :key="r.id" :value="r.id">{{ r.name }}（{{ r.teamLabel }}）</option>
          </optgroup>
        </select>
        <button class="dm-btn" @click="applyRoleChange">更换角色</button>
      </div>

      <div class="dm-editor-row">
        <input
          v-model="newReminderText"
          class="dm-input"
          placeholder="添加自定义状态标记（如：疯魔、无能力）..."
          @keydown.enter="addCustomReminder"
        />
        <button class="dm-btn" @click="addCustomReminder">贴标记</button>
      </div>

      <div v-if="customReminders(selectedPlayer.reminders).length" class="dm-editor-rem-list">
        <span class="dm-muted">点击移除标记：</span>
        <button
          v-for="(rem, idx) in customReminders(selectedPlayer.reminders)"
          :key="idx"
          class="dm-rem-remove"
          @click="overrideSelected({ remove_reminder: rem })"
        >{{ rem }} ×</button>
      </div>

      <!-- Direct Private Info Card Push -->
      <div class="dm-editor-private">
        <div class="dm-ruling-section__label">📩 向 {{ selectedPlayer.seat_number }}号 单独发送说书人私密信息弹窗</div>
        <div class="dm-editor-row">
          <input
            v-model="customInfoText"
            class="dm-input"
            placeholder="例如：你得知 3号 或 6号 中有一人是 厨师"
            @keydown.enter="sendCustomInfo"
          />
          <button class="dm-btn dm-btn--primary" @click="sendCustomInfo">发送弹窗</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import { mapState } from "vuex";
import apiService from "../services/ApiService";
import { syncRoomState } from "../store/plugins/ws_state_sync";

const ROLE_META = [
  { id: "washerwoman", name: "洗衣妇", type: "townsfolk", teamLabel: "镇民" },
  { id: "librarian", name: "图书管理员", type: "townsfolk", teamLabel: "镇民" },
  { id: "investigator", name: "调查员", type: "townsfolk", teamLabel: "镇民" },
  { id: "chef", name: "厨师", type: "townsfolk", teamLabel: "镇民" },
  { id: "empath", name: "共情者", type: "townsfolk", teamLabel: "镇民" },
  { id: "fortuneteller", name: "占卜师", type: "townsfolk", teamLabel: "镇民" },
  { id: "undertaker", name: "送葬者", type: "townsfolk", teamLabel: "镇民" },
  { id: "monk", name: "僧侣", type: "townsfolk", teamLabel: "镇民" },
  { id: "ravenkeeper", name: "守鸦人", type: "townsfolk", teamLabel: "镇民" },
  { id: "virgin", name: "贞洁者", type: "townsfolk", teamLabel: "镇民" },
  { id: "slayer", name: "猎手", type: "townsfolk", teamLabel: "镇民" },
  { id: "soldier", name: "士兵", type: "townsfolk", teamLabel: "镇民" },
  { id: "mayor", name: "镇长", type: "townsfolk", teamLabel: "镇民" },
  { id: "butler", name: "管家", type: "outsider", teamLabel: "外来者" },
  { id: "drunk", name: "酒鬼", type: "outsider", teamLabel: "外来者" },
  { id: "recluse", name: "陌客", type: "outsider", teamLabel: "外来者" },
  { id: "saint", name: "圣徒", type: "outsider", teamLabel: "外来者" },
  { id: "poisoner", name: "投毒者", type: "minion", teamLabel: "爪牙" },
  { id: "spy", name: "间谍", type: "minion", teamLabel: "爪牙" },
  { id: "scarletwoman", name: "红唇女郎", type: "minion", teamLabel: "爪牙", edition: "tb" },
  { id: "baron", name: "男爵", type: "minion", teamLabel: "爪牙", edition: "tb" },
  { id: "imp", name: "小恶魔", type: "demon", teamLabel: "恶魔", edition: "tb" },
  { id: "grandmother", name: "祖母", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "sailor", name: "水手", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "chambermaid", name: "侍女", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "exorcist", name: "驱魔人", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "innkeeper", name: "旅店老板", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "gambler", name: "赌徒", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "gossip", name: "造谣者", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "courtier", name: "侍臣", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "professor", name: "教授", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "minstrel", name: "吟游诗人", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "tealady", name: "茶艺师", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "pacifist", name: "和平主义者", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "fool", name: "弄臣", type: "townsfolk", teamLabel: "镇民", edition: "bmr" },
  { id: "goon", name: "莽夫", type: "outsider", teamLabel: "外来者", edition: "bmr" },
  { id: "lunatic", name: "疯子", type: "outsider", teamLabel: "外来者", edition: "bmr" },
  { id: "tinker", name: "修补匠", type: "outsider", teamLabel: "外来者", edition: "bmr" },
  { id: "moonchild", name: "月之子", type: "outsider", teamLabel: "外来者", edition: "bmr" },
  { id: "godfather", name: "教父", type: "minion", teamLabel: "爪牙", edition: "bmr" },
  { id: "devilsadvocate", name: "魔鬼代言人", type: "minion", teamLabel: "爪牙", edition: "bmr" },
  { id: "assassin", name: "刺客", type: "minion", teamLabel: "爪牙", edition: "bmr" },
  { id: "mastermind", name: "主谋", type: "minion", teamLabel: "爪牙", edition: "bmr" },
  { id: "zombuul", name: "僵怖", type: "demon", teamLabel: "恶魔", edition: "bmr" },
  { id: "pukka", name: "普卡", type: "demon", teamLabel: "恶魔", edition: "bmr" },
  { id: "shabaloth", name: "沙巴洛斯", type: "demon", teamLabel: "恶魔", edition: "bmr" },
  { id: "po", name: "珀", type: "demon", teamLabel: "恶魔", edition: "bmr" },
  { id: "clockmaker", name: "钟表匠", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "dreamer", name: "筑梦师", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "snakecharmer", name: "舞蛇人", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "mathematician", name: "数学家", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "flowergirl", name: "卖花女孩", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "towncrier", name: "城镇公告员", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "oracle", name: "神谕者", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "savant", name: "博学者", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "seamstress", name: "女裁缝", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "philosopher", name: "哲学家", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "artist", name: "艺术家", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "juggler", name: "杂耍艺人", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "sage", name: "贤者", type: "townsfolk", teamLabel: "镇民", edition: "snv" },
  { id: "mutant", name: "畸形秀演员", type: "outsider", teamLabel: "外来者", edition: "snv" },
  { id: "sweetheart", name: "心上人", type: "outsider", teamLabel: "外来者", edition: "snv" },
  { id: "barber", name: "理发师", type: "outsider", teamLabel: "外来者", edition: "snv" },
  { id: "klutz", name: "呆瓜", type: "outsider", teamLabel: "外来者", edition: "snv" },
  { id: "eviltwin", name: "镜像双子", type: "minion", teamLabel: "爪牙", edition: "snv" },
  { id: "witch", name: "女巫", type: "minion", teamLabel: "爪牙", edition: "snv" },
  { id: "cerenovus", name: "洗脑师", type: "minion", teamLabel: "爪牙", edition: "snv" },
  { id: "pithag", name: "麻脸巫婆", type: "minion", teamLabel: "爪牙", edition: "snv" },
  { id: "fanggu", name: "方古", type: "demon", teamLabel: "恶魔", edition: "snv" },
  { id: "vigormortis", name: "亡骨魔", type: "demon", teamLabel: "恶魔", edition: "snv" },
  { id: "nodashii", name: "诺-达鲺", type: "demon", teamLabel: "恶魔", edition: "snv" },
  { id: "vortox", name: "涡流", type: "demon", teamLabel: "恶魔", edition: "snv" },
  { id: "preacher", name: "传教士", type: "townsfolk", teamLabel: "镇民", edition: "exp" },
  { id: "farmer", name: "农夫", type: "townsfolk", teamLabel: "镇民", edition: "exp" },
  { id: "balloonist", name: "气球驾驶员", type: "townsfolk", teamLabel: "镇民", edition: "exp" },
  { id: "cannibal", name: "食人族", type: "townsfolk", teamLabel: "镇民", edition: "exp" },
  { id: "amnesiac", name: "失忆者", type: "townsfolk", teamLabel: "镇民", edition: "exp" },
  { id: "marionette", name: "提线木偶", type: "minion", teamLabel: "爪牙", edition: "exp" },
  { id: "mezepheles", name: "灵言师", type: "minion", teamLabel: "爪牙", edition: "exp" },
  { id: "widow", name: "寡妇", type: "minion", teamLabel: "爪牙", edition: "exp" }
];
const ROLE_MAP = Object.fromEntries(ROLE_META.map(r => [r.id, r]));

export default {
  name: "StorytellerView",
  data() {
    return {
      allRoles: ROLE_META,
      selectedUserId: "",
      editRoleId: "washerwoman",
      newReminderText: "",
      customInfoText: "",
      showAnnounceBox: false,
      announceText: "",
      mayorBounceTarget: "mayor",
      infoDraftEdits: {},
      submittingRuling: false,
      viewportWidth: typeof window !== "undefined" ? window.innerWidth : 900
    };
  },
  computed: {
    ...mapState(["roomId", "dmSnapshot", "pendingRuling", "edition"]),
    ...mapState("game", ["phase", "dayCount"]),
    currentEditionId() {
      if (this.dmSnapshot && this.dmSnapshot.edition) return this.dmSnapshot.edition;
      return (this.edition && this.edition.id) || "tb";
    },
    currentEditionLabel() {
      const m = { tb: "暗流涌动", bmr: "黯月初升", snv: "梦殒春宵", bc: "残环碎轨", ud: "死无定数", cf: "瓦釜雷鸣" };
      return m[this.currentEditionId] || this.currentEditionId;
    },
    currentEditionRoleSet() {
      const ed = this.$store.getters.editionsByKey && this.$store.getters.editionsByKey.get(this.currentEditionId);
      if (ed && Array.isArray(ed.roles) && ed.roles.length) {
        return new Set(ed.roles);
      }
      return null;
    },
    currentEditionRoles() {
      if (this.currentEditionRoleSet) {
        return this.allRoles.filter(r => this.currentEditionRoleSet.has(r.id));
      }
      return this.allRoles.filter(r => (r.edition || "tb") === this.currentEditionId);
    },
    otherEditionRoles() {
      if (this.currentEditionRoleSet) {
        return this.allRoles.filter(r => !this.currentEditionRoleSet.has(r.id));
      }
      return this.allRoles.filter(r => (r.edition || "tb") !== this.currentEditionId);
    },
    bmrState() {
      return (this.dmSnapshot && this.dmSnapshot.bmr) || null;
    },
    snvState() {
      return (this.dmSnapshot && this.dmSnapshot.snv) || null;
    },
    expState() {
      return (this.dmSnapshot && this.dmSnapshot.exp) || null;
    },
    noDashiiPoisonedSet() {
      const out = new Set();
      const players = this.seatedPlayers;
      const ndIdx = players.findIndex(p => p && p.alive && p.true_role === "nodashii" && !p.is_poisoned);
      if (ndIdx < 0 || players.length < 3) return out;
      [-1, 1].forEach(dir => {
        for (let step = 1; step < players.length; step++) {
          const cand = players[(ndIdx + dir * step + players.length * 2) % players.length];
          if (cand && this.roleType(cand.true_role) === "townsfolk") {
            out.add(cand.user_id);
            break;
          }
        }
      });
      return out;
    },
    dmSecretHints() {
      const hints = [];
      if (this.expState && this.expState.mezepheles_word) {
        hints.push(`🗣️ 灵言密语：「${this.expState.mezepheles_word}」`);
      }
      if (this.expState && this.expState.amnesiac_ability_desc) {
        hints.push(`❓ 失忆者能力：${this.expState.amnesiac_ability_desc}`);
      }
      if (this.snvState && this.snvState.good_twin_id) {
        hints.push(`👯 善良双子：${this.seatOf(this.snvState.good_twin_id)}号`);
      }
      if (this.bmrState && this.bmrState.grandchild_id) {
        hints.push(`👵 祖母孙子：${this.seatOf(this.bmrState.grandchild_id)}号`);
      }
      return hints;
    },
    isNight() {
      return this.phase === "night" || this.phase === "first_night";
    },
    isDay() {
      return this.phase === "day" || this.phase === "nomination";
    },
    phaseLabel() {
      if (this.pendingRuling) return "夜晚待裁决";
      const m = {
        first_night: "首夜",
        night: "夜晚",
        day: `第${this.dayCount}天·白天`,
        nomination: `第${this.dayCount}天·提名`,
        voting: `第${this.dayCount}天·投票`
      };
      return m[this.phase] || this.phase;
    },
    seatedPlayers() {
      const playersMap = (this.dmSnapshot && this.dmSnapshot.players) || {};
      return Object.values(playersMap)
        .filter(p => p && !p.is_dm)
        .sort((a, b) => a.seat_number - b.seat_number);
    },
    aliveCount() {
      return this.seatedPlayers.filter(p => p.alive).length;
    },
    bluffRoles() {
      return (this.dmSnapshot && this.dmSnapshot.bluff_roles) || [];
    },
    demonId() {
      return (this.dmSnapshot && this.dmSnapshot.demon_id) || "";
    },
    redHerringId() {
      return (this.dmSnapshot && this.dmSnapshot.red_herring_id) || "";
    },
    nightActions() {
      return (this.dmSnapshot && this.dmSnapshot.night_actions) || [];
    },
    totalNightActions() {
      return this.nightActions.length;
    },
    completedNightActions() {
      return this.nightActions.filter(a => a.completed).length;
    },
    currentBlockingPlayer() {
      const pending = this.nightActions.find(a => !a.completed);
      if (!pending) return "";
      const p = this.seatedPlayers.find(pl => pl.user_id === pending.user_id);
      if (!p) return this.roleName(pending.role_id);
      return `${p.seat_number}号 ${p.name}（${this.roleName(pending.role_id)}）`;
    },
    selectedPlayer() {
      if (!this.selectedUserId) return null;
      return this.seatedPlayers.find(p => p.user_id === this.selectedUserId) || null;
    },
    circleSize() {
      return this.viewportWidth < 520 ? Math.min(340, this.viewportWidth - 32) : 440;
    }
  },
  watch: {
    pendingRuling: {
      immediate: true,
      handler(draft) {
        this.submittingRuling = false;
        if (!draft) {
          this.infoDraftEdits = {};
          this.mayorBounceTarget = "mayor";
          return;
        }
        this.mayorBounceTarget = draft.default_mayor_bounce_id || "mayor";
        const edits = {};
        (draft.info_drafts || []).forEach(d => {
          edits[d.user_id] = {
            message: d.suggested_message || "",
            isFalse: !!d.is_false
          };
        });
        this.infoDraftEdits = edits;
      }
    }
  },
  mounted() {
    this._onResize = () => { this.viewportWidth = window.innerWidth; };
    window.addEventListener("resize", this._onResize);
    this.refreshState();
  },
  beforeDestroy() {
    if (this._onResize) window.removeEventListener("resize", this._onResize);
  },
  methods: {
    async refreshState() {
      if (!this.roomId) return;
      try {
        const st = await apiService.getRoomState(this.roomId);
        syncRoomState(st, this.$store);
      } catch (_e) { /* ignore */ }
    },
    roleName(id) {
      return (ROLE_MAP[id] && ROLE_MAP[id].name) || id || "未分配";
    },
    isSeatPoisoned(p) {
      if (!p) return false;
      if (p.is_poisoned) return true;
      if (this.noDashiiPoisonedSet.has(p.user_id)) return true;
      if (this.snvState && this.snvState.vigormortis_poisoned_ids && this.snvState.vigormortis_poisoned_ids[p.user_id]) return true;
      if (this.snvState && this.snvState.snake_charmed_old_demon_id === p.user_id) return true;
      if (this.bmrState && this.bmrState.pukka_poisoned_id === p.user_id) return true;
      if (this.expState && this.expState.widow_poisoned_id === p.user_id) return true;
      return false;
    },
    isSeatDrunk(p) {
      if (!p) return false;
      if (p.true_role === "drunk") return true;
      if (this.bmrState && this.bmrState.drunk_turns && this.bmrState.drunk_turns[p.user_id] > 0) return true;
      if (this.bmrState && this.bmrState.minstrel_drunk_active && p.true_role !== "minstrel") return true;
      if (this.snvState && (this.snvState.sweetheart_drunk_id === p.user_id || this.snvState.philosopher_drunk_id === p.user_id)) return true;
      return false;
    },
    isSeatProtected(p) {
      if (!p) return false;
      if (p.is_protected) return true;
      if (this.bmrState && this.bmrState.da_protected_id === p.user_id) return true;
      return false;
    },
    isSeatCursed(p) {
      return !!(p && this.snvState && this.snvState.witch_cursed_id === p.user_id);
    },
    isSeatMad(p) {
      return !!(p && this.snvState && this.snvState.cerenovus_target_id === p.user_id);
    },
    isSeatMarionette(p) {
      return !!(p && (p.true_role === "marionette" || (this.expState && this.expState.marionette_id === p.user_id)));
    },
    isSeatPreached(p) {
      return !!(p && this.expState && this.expState.preached_minions && this.expState.preached_minions[p.user_id]);
    },
    seatOrbBadges(p) {
      const list = [];
      if (this.isSeatPoisoned(p)) list.push({ kind: "poison", icon: "🧪", title: "中毒状态（能力失效/假信息）" });
      if (this.isSeatDrunk(p)) list.push({ kind: "drunk", icon: "🍺", title: "醉酒状态（能力失效/假信息）" });
      if (this.isSeatProtected(p)) list.push({ kind: "protect", icon: "🛡️", title: "受保护（免死）" });
      if (this.isSeatCursed(p)) list.push({ kind: "curse", icon: "🕯️", title: "女巫诅咒" });
      if (this.isSeatMarionette(p)) list.push({ kind: "marionette", icon: "🎭", title: "提线木偶" });
      return list.slice(0, 3);
    },
    roleType(id) {
      return (ROLE_MAP[id] && ROLE_MAP[id].type) || "townsfolk";
    },
    roleIcon(id) {
      if (!id) return "";
      try {
        return require(`../assets/icons/${id}.png`);
      } catch (_e) {
        return "";
      }
    },
    seatOf(uid) {
      const p = this.seatedPlayers.find(pl => pl.user_id === uid);
      return p ? p.seat_number : "?";
    },
    customReminders(reminders) {
      if (!Array.isArray(reminders)) return [];
      return reminders.filter(r => r && !r.startsWith("master:") && r !== "slayer_claim_used");
    },
    seatPosStyle(index, total) {
      if (!total) return {};
      const rad = ((index / total) * 2 * Math.PI) - Math.PI / 2;
      const r = this.circleSize * 0.36;
      const c = this.circleSize / 2;
      return {
        left: `${c + r * Math.cos(rad)}px`,
        top: `${c + r * Math.sin(rad)}px`
      };
    },
    selectSeat(uid) {
      this.selectedUserId = uid;
      const p = this.seatedPlayers.find(pl => pl.user_id === uid);
      if (p && p.true_role) {
        this.editRoleId = p.true_role;
      }
    },
    advanceToNight() {
      this.$store.dispatch("advancePhase", "night");
    },
    async forceSkipNight() {
      const targetRid = this.$store.state.roomId;
      if (!targetRid) return;
      try {
        const res = await apiService.forceSkipNight(targetRid);
        if (res && res.state && this.$store.state.roomId === targetRid) {
          syncRoomState(res.state, this.$store);
        }
        if (res && res.status === 'skipped') {
          const rem = Number(res.remaining) || 0;
          this.$store.commit("ui/showToast", {
            message: rem > 0 ? `已跳过 1 个夜行动（剩余 ${rem} 个）` : "夜晚行动已全部完成",
            type: "info"
          });
        } else if (res && res.status === 'pending_ruling') {
          this.$store.commit("ui/showToast", { message: "夜晚行动已收集完毕，请在上方裁决后天亮", type: "info" });
        } else if (res && (res.status === 'dawn' || res.status === 'already_day')) {
          this.$store.commit("ui/showToast", { message: "已推进到白天", type: "info" });
        }
      } catch (_e) {
        this.$store.commit("sendCommand", {
          type: "force_skip_night_action",
          data: {}
        });
      }
    },
    sendAnnouncement() {
      const msg = (this.announceText || "").trim();
      if (!msg) return;
      this.$store.commit("sendCommand", {
        type: "dm_announce",
        data: { message: msg }
      });
      this.announceText = "";
      this.showAnnounceBox = false;
    },
    confirmNightRuling() {
      if (this.submittingRuling) return;
      this.submittingRuling = true;
      const overrides = {};
      Object.entries(this.infoDraftEdits).forEach(([uid, edit]) => {
        overrides[uid] = {
          message: edit.message,
          is_false: !!edit.isFalse
        };
      });
      this.$store.commit("sendCommand", {
        type: "dm_resolve_night",
        data: {
          mayor_bounce_target: this.mayorBounceTarget === "mayor" ? "" : this.mayorBounceTarget,
          info_overrides: overrides
        }
      });
      setTimeout(() => { this.submittingRuling = false; }, 3000);
    },
    overrideSelected(patch) {
      if (!this.selectedUserId) return;
      this.$store.commit("sendCommand", {
        type: "dm_override_player",
        data: {
          user_id: this.selectedUserId,
          ...patch
        }
      });
    },
    applyRoleChange() {
      if (!this.editRoleId) return;
      this.overrideSelected({ true_role: this.editRoleId });
    },
    addCustomReminder() {
      const text = (this.newReminderText || "").trim();
      if (!text) return;
      this.overrideSelected({ add_reminder: text });
      this.newReminderText = "";
    },
    sendCustomInfo() {
      const msg = (this.customInfoText || "").trim();
      if (!msg || !this.selectedUserId) return;
      this.$store.commit("sendCommand", {
        type: "dm_send_info",
        data: {
          user_id: this.selectedUserId,
          message: msg
        }
      });
      this.customInfoText = "";
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.dm-view {
  height: 100%;
  overflow-y: auto;
  padding: 12px 14px 36px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  -webkit-overflow-scrolling: touch;

  &__toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    background: rgba(20, 20, 30, 0.9);
    border: 2px solid rgba(255, 255, 255, 0.15);
    border-radius: 12px;
    padding: 10px 12px;
  }

  &__toolbar-left {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  &__badge {
    font-size: 0.72rem;
    font-weight: 700;
    padding: 2px 8px;
    border-radius: 999px;
    background: rgba($fabled, 0.2);
    color: $fabled;
  }

  &__phase-meta {
    font-size: 0.82rem;
    opacity: 0.85;
  }

  &__toolbar-actions {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }
}

.dm-btn {
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.2);
  border-radius: 8px;
  color: #fff;
  padding: 5px 10px;
  font-size: 0.78rem;
  cursor: pointer;
  white-space: nowrap;

  &:hover { border-color: rgba(255, 255, 255, 0.45); }
  &.is-active { background: rgba($fabled, 0.22); border-color: $fabled; color: $fabled; }
  &--primary { background: rgba($townsfolk, 0.3); border-color: $townsfolk; }
  &--warn { background: rgba($minion, 0.28); border-color: $minion; color: #ffd4a8; }
  &--danger { background: rgba($demon, 0.3); border-color: $demon; color: #ffb3b3; }
}

.dm-confirm-btn {
  width: 100%;
  font-size: 0.95rem;
  padding: 4px 0;
}

.dm-announce-box {
  display: flex;
  gap: 8px;
}

.dm-input,
.dm-select,
.dm-textarea {
  flex: 1;
  min-width: 0;
  background: rgba(0, 0, 0, 0.45);
  border: 1px solid rgba(255, 255, 255, 0.22);
  border-radius: 8px;
  padding: 7px 10px;
  color: #fff;
  font-size: 0.82rem;
  font-family: inherit;
  outline: none;

  &:focus { border-color: $townsfolk; }
}

.dm-select option {
  background: #1c1f2b;
  color: #fff;
}

.dm-waiting-banner {
  background: rgba($townsfolk, 0.14);
  border: 1px solid rgba($townsfolk, 0.4);
  border-radius: 10px;
  padding: 10px 12px;
  font-size: 0.8rem;
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 6px;
}

.dm-ruling-card {
  background: rgba(20, 20, 30, 0.95);
  border: 2px solid rgba($fabled, 0.65);
  border-radius: 12px;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;

  &__title {
    margin: 0 0 4px;
    font-size: 1rem;
    font-family: PiratesBay, sans-serif;
    letter-spacing: 1px;
    text-align: left;
    color: $fabled;
  }

  &__sub {
    margin: 0;
    font-size: 0.78rem;
    opacity: 0.78;
  }
}

.dm-ruling-section {
  display: flex;
  flex-direction: column;
  gap: 8px;

  &--alert {
    background: rgba($demon, 0.14);
    border: 1px solid rgba($demon, 0.45);
    border-radius: 10px;
    padding: 10px 12px;
  }

  &__label {
    font-size: 0.76rem;
    font-weight: 700;
    opacity: 0.8;
  }
}

.dm-ruling-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.dm-ruling-action-chip {
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.12);
  border-radius: 8px;
  padding: 5px 9px;
  font-size: 0.78rem;
}

.dm-info-editor {
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.14);
  border-radius: 10px;
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;

  &.is-malfunctioning {
    border-color: rgba($minion, 0.65);
    background: rgba($minion, 0.1);
  }

  &__top {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    font-size: 0.82rem;
  }
}

.dm-warn-pill {
  display: inline-block;
  margin-left: 6px;
  font-size: 0.68rem;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba($minion, 0.3);
  color: #ffd39b;
}

.dm-checkbox-label {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 0.75rem;
  cursor: pointer;
}

.dm-grimoire {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;

  &__circle-wrap {
    padding: 20px 0 26px;
  }

  &__circle {
    position: relative;
    border-radius: 50%;
    background: radial-gradient(circle, rgba(255, 233, 31, 0.06) 0%, rgba(0, 0, 0, 0.45) 72%);
    border: 1px dashed rgba(255, 255, 255, 0.16);
  }

  &__center {
    position: absolute;
    left: 50%;
    top: 50%;
    transform: translate(-50%, -50%);
    text-align: center;
    pointer-events: none;
  }

  &__center-title { font-size: 0.95rem; font-weight: 700; opacity: 0.75; }
  &__center-sub { font-size: 0.7rem; opacity: 0.45; margin-top: 2px; }
}

.dm-seat {
  position: absolute;
  transform: translate(-50%, -50%);
  width: 84px;
  display: flex;
  flex-direction: column;
  align-items: center;
  cursor: pointer;

  &.is-selected .dm-seat__token {
    box-shadow: 0 0 0 3px $fabled, 0 0 14px rgba($fabled, 0.65);
  }
  &.has-poison .dm-seat__token {
    box-shadow: 0 0 0 2px #a855f7, 0 0 10px rgba(168, 85, 247, 0.7);
  }
  &.has-drunk .dm-seat__token {
    box-shadow: 0 0 0 2px #f59e0b, 0 0 10px rgba(245, 158, 11, 0.65);
  }
  &.is-dead { opacity: 0.62; }

  &__token-wrap {
    position: relative;
    width: 52px;
    height: 52px;
  }

  &__orb-badges {
    position: absolute;
    top: -6px;
    right: -8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    z-index: 3;
    pointer-events: none;
  }

  &__orb {
    width: 19px;
    height: 19px;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 0.62rem;
    line-height: 1;
    border: 1.5px solid rgba(255, 255, 255, 0.7);
    box-shadow: 0 2px 6px rgba(0, 0, 0, 0.65);

    &.orb--poison { background: #6b21a8; }
    &.orb--drunk { background: #b45309; }
    &.orb--protect { background: #1d4ed8; }
    &.orb--curse { background: #991b1b; }
    &.orb--marionette { background: #7f1d1d; }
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
  &.type--outsider &__token { border-color: $outsider; }
  &.type--minion &__token { border-color: $minion; }
  &.type--demon &__token { border-color: $demon; }

  &__icon { width: 84%; height: 84%; object-fit: contain; }
  &__fallback { font-size: 0.66rem; color: #111; font-weight: 700; text-align: center; }
  &__shroud { position: absolute; top: -4px; left: 50%; transform: translateX(-50%); width: 24px; pointer-events: none; }
  &__num { position: absolute; bottom: -1px; right: -1px; background: rgba(0, 0, 0, 0.85); color: #fff; font-size: 0.65rem; font-weight: 700; padding: 1px 5px; border-radius: 8px; }
  &__name { font-size: 0.7rem; max-width: 84px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-top: 2px; }
  &__role {
    font-size: 0.68rem;
    font-weight: 700;
    &.team--good { color: #8ec1ff; }
    &.team--evil { color: #ff8585; }
  }
  &__tags {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 2px;
    margin-top: 2px;
    max-width: 96px;
  }
}

.dm-tag {
  font-size: 0.6rem;
  padding: 1px 4px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.16);
  color: #eee;
  white-space: nowrap;

  &.is-poison { background: rgba(154, 52, 255, 0.42); color: #e9c9ff; }
  &.is-drunk { background: rgba(255, 165, 0, 0.35); color: #ffd98f; }
  &.is-protect { background: rgba(46, 204, 113, 0.32); color: #9effc7; }
  &.is-rh { background: rgba($fabled, 0.24); color: $fabled; }
  &.is-demon { background: rgba($demon, 0.45); color: #ffc2c2; }
  &.is-master { background: rgba($outsider, 0.28); color: #b5eeff; }
}

.dm-bluffs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  background: rgba($demon, 0.12);
  border: 1px solid rgba($demon, 0.35);
  border-radius: 10px;
  padding: 8px 12px;
  font-size: 0.8rem;

  &__label { color: #ff9c9c; font-weight: 600; }
  &__item { display: inline-flex; align-items: center; gap: 4px; background: rgba(0, 0, 0, 0.3); padding: 3px 8px; border-radius: 8px; }
  &__icon { width: 20px; height: 20px; border-radius: 50%; background: #f5efe0; padding: 1px; object-fit: contain; }
}

.dm-editor-card {
  background: rgba(20, 20, 30, 0.92);
  border: 2px solid rgba(255, 255, 255, 0.15);
  border-radius: 12px;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;

  &__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 0.88rem;
  }
}

.dm-editor-toggles {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.dm-editor-row {
  display: flex;
  gap: 8px;
  align-items: center;
}

.dm-editor-rem-list {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: 0.76rem;
}

.dm-rem-remove {
  background: rgba(255, 255, 255, 0.1);
  border: 1px solid rgba(255, 255, 255, 0.2);
  border-radius: 999px;
  color: #fff;
  padding: 2px 8px;
  font-size: 0.72rem;
  cursor: pointer;
}

.dm-editor-private {
  padding-top: 8px;
  border-top: 1px solid rgba(255, 255, 255, 0.1);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.dm-muted {
  opacity: 0.65;
  font-size: 0.78rem;
}
</style>
