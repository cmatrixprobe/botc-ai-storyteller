<!-- SkillsView 技能面板：提供白天公共技能宣称入口
  [IN]  store（角色、阶段、玩家列表）
  [OUT] GameScreen.vue（主布局右侧/移动端标签页）
  [POS] 白天技能交互面板，当前支持暗流涌动剧本的猎手宣称开枪 -->
<template>
  <div class="skills-view">
    <div class="skills-view__card">
      <div class="skills-view__header">
        <h3 class="skills-view__title">{{ $t('skills.title') }}</h3>
        <span class="skills-view__status" v-if="hasUsedSlayerSkill">
          {{ $t('skills.used') }}
        </span>
      </div>

      <!-- Cerenovus Active Tabletop Challenge (anonymously prompts brainwashed victim to double-confirm) -->
      <div class="skills-view__special-card is-madness" v-if="canCerenovusChallengeCard">
        <p class="skills-view__hint">
          <strong>洗脑师核对提醒（每天一次）</strong>：
          <template v-if="cerenovusCanChallenge">
            昨晚你对 <strong>{{ cerenovusTargetSeat }}号</strong> 施加了疯狂；如果觉得对方刚刚口头打破了疯狂，可匿名向对方弹一次二次确认（不暴露你的身份）：
          </template>
          <template v-else>
            今日已向 {{ cerenovusTargetSeat }}号 发送过疯狂核对提醒。
          </template>
        </p>
        <button
          v-if="cerenovusCanChallenge"
          class="skills-view__action"
          :class="{ disabled: !isDaytime }"
          @click="onCerenovusChallengeClick"
        >
          {{ cereChallengeArmed ? `再次点击确认：向 ${cerenovusTargetSeat}号 发起破疯二次确认` : `匿名提醒 ${cerenovusTargetSeat}号 确认是否破疯` }}
        </button>
      </div>

      <!-- Tabletop Madness Voluntary Trigger (Cerenovus target / Mutant — default trust, review audited) -->
      <div class="skills-view__special-card is-madness" v-if="canBreakMadness">
        <p class="skills-view__hint" v-if="cerenovusMadRole">
          <strong>洗脑师疯狂要求</strong>：今日请宣称自己是【{{ roleLabelCN(cerenovusMadRole) }}】（面杀局默认信任自觉遵守，局后复盘核对）。
        </p>
        <p class="skills-view__hint" v-if="myRoleId === 'mutant'">
          <strong>畸形秀演员疯狂规则</strong>：请勿宣称自己是外来者（面杀局默认信任自觉遵守，局后复盘核对）。
        </p>
        <button
          class="skills-view__action skills-view__action--danger"
          :class="{ disabled: !isDaytime || !isMeAlive }"
          @click="onBreakMadnessClick"
        >
          {{ madnessArmed ? '再次点击确认：我已打破疯狂（立即申请处决）' : '我已打破疯狂（申请说书人处决）' }}
        </button>
      </div>

      <!-- Tabletop Mezepheles Verbal Secret-Word Confirmation (no ASR required) -->
      <div class="skills-view__special-card is-mez" v-if="canMezepheles">
        <p class="skills-view__hint">
          <strong>灵言师密语【{{ mezephelesWord }}】</strong>：
          <template v-if="mezephelesConverted">密语已生效，转化已完成。</template>
          <template v-else-if="mezephelesUsed">已登记密语触发，若能力生效，目标将在当晚转为邪恶阵营。</template>
          <template v-else>若线下/语音中有存活善良玩家口头说出了密语，点选其座位即可在今晚悄悄转邪：</template>
        </p>
        <div class="skills-view__target-grid" v-if="!mezephelesUsed && isDaytime && isMeAlive && targetPlayers.length > 0">
          <button
            v-for="player in targetPlayers"
            :key="'mez-' + player.id"
            class="skills-view__target"
            :class="{ 'is-armed': mezConfirmSeat === player.seatIndex }"
            @click="onMezephelesTargetClick(player.seatIndex)"
          >
            {{ mezConfirmSeat === player.seatIndex ? `确认 ${player.seatIndex}号` : $t('square.seat', { n: player.seatIndex }) }}
          </button>
        </div>
        <p class="skills-view__subhint" v-else-if="!mezephelesUsed">仅白天存活时可登记说出密语的玩家。</p>
      </div>

      <p class="skills-view__hint" v-if="!isTroubleBrewing && !isBadMoonRising && !isSectsAndViolets && !isCuratedMixed">
        当前剧本暂无白天主动技能面板。
      </p>

      <!-- Curated Mixed Editions (Broken Circles / Uncertain Death / Catfishing) -->
      <template v-else-if="isCuratedMixed">
        <!-- Amnesiac private ability guess (Catfishing / Mixed) -->
        <div class="skills-view__bmr-block" v-if="canAmnesiac">
          <p class="skills-view__hint">
            <strong>失忆者猜测能力（每天一次）</strong>：结合每晚收到的神秘线索，私下向说书人猜测你的隐藏能力，获取「冷 / 温热 / 命中」反馈。
          </p>
          <input
            v-model="amnesiacGuess"
            class="skills-view__input"
            placeholder="例如：每夜得知偶数座位的邪恶人数 / 存活外来者数量..."
            :disabled="!isDaytime || !isMeAlive"
            @keydown.enter="submitAmnesiacGuess"
          />
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive || !amnesiacGuess.trim() }"
            @click="submitAmnesiacGuess"
          >
            私下向说书人猜测能力
          </button>
        </div>

        <!-- Savant (Catfishing) -->
        <div class="skills-view__bmr-block" v-if="canSavant" style="margin-top: 12px;">
          <p class="skills-view__hint">
            <strong>博学者拜访说书人（每天一次）</strong>：私下获取 2 条陈述（1 真 1 假）。AI 仅依据当前魔典事实生成陈述（角色、阵营、座位、存活、人数等），不涉及前几天投票/夜晚历史。
          </p>
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive }"
            @click="submitSavant"
          >
            拜访说书人获取两条博学者信息
          </button>
        </div>

        <!-- Artist (Broken Circles / Uncertain Death) -->
        <div class="skills-view__bmr-block" v-if="canArtist" style="margin-top: 12px;">
          <p class="skills-view__hint">
            <strong>艺术家提问（每局一次）</strong>：私下向 AI 说书人提出当前场面可判定的是非题（角色、阵营、座位、存活状态等）；请勿提问前几天投票/提名/夜晚行动等历史问题，无法判定的问题不会消耗次数。
          </p>
          <input
            v-model="artistQuestion"
            class="skills-view__input"
            placeholder="例如：1号和2号中有恶魔吗？（建议只问当前场面问题）"
            :disabled="!isDaytime || !isMeAlive"
            @keydown.enter="submitArtist"
          />
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive || !artistQuestion.trim() }"
            @click="submitArtist"
          >
            私下向说书人提问
          </button>
        </div>

        <!-- Gossip (Broken Circles) -->
        <div class="skills-view__bmr-block" v-if="hasEditionRole('gossip')" style="margin-top: 12px;">
          <p class="skills-view__hint">
            <strong>造谣者公开发言（白天）</strong>：任意存活玩家可公开发表声明（真造谣者声明为真时当晚额外死 1 人）。
          </p>
          <input
            v-model="gossipText"
            class="skills-view__input"
            placeholder="例如：3号是恶魔 / 场上有两对邪恶相邻..."
            :disabled="!isDaytime || !isMeAlive"
            @keydown.enter="submitGossip"
          />
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive || !gossipText.trim() }"
            @click="submitGossip"
          >
            公开发表造谣声明
          </button>
        </div>

        <!-- Slayer (Broken Circles / Uncertain Death) -->
        <div class="skills-view__bmr-block" v-if="hasEditionRole('slayer')" style="margin-top: 12px;">
          <p class="skills-view__hint">
            {{ $t('skills.slayerHint') }}
          </p>
          <button
            class="skills-view__action"
            :class="{ disabled: !canUseSlayerAction || submitting }"
            @click="toggleTargetPicker"
          >
            {{ actionLabel }}
          </button>
          <div class="skills-view__targets" v-if="showTargetPicker && canUseSlayerAction">
            <span class="skills-view__target-title">{{ $t('skills.selectTarget') }}</span>
            <div class="skills-view__target-grid" v-if="targetPlayers.length > 0">
              <button
                v-for="player in targetPlayers"
                :key="'mx-' + player.id"
                class="skills-view__target"
                @click="useSlayerShot(player.seatIndex)"
              >
                {{ $t('square.seat', { n: player.seatIndex }) }}
              </button>
            </div>
          </div>
        </div>

        <p
          class="skills-view__hint"
          v-if="!canAmnesiac && !canSavant && !canArtist && !hasEditionRole('gossip') && !hasEditionRole('slayer')"
        >
          你的角色（{{ myRoleNameCN }}）暂无白天主动技能，请按夜晚提示行动。
        </p>

        <p class="skills-view__error" v-if="errorMessage">{{ errorMessage }}</p>
      </template>

      <!-- Sects & Violets daytime skills: Savant, Artist, Juggler, Klutz (+ cross-edition Slayer/Gossip/Amnesiac if mixed in) -->
      <template v-else-if="isSectsAndViolets">
        <p class="skills-view__hint" v-if="!canSavant && !canArtist && !canJuggler && !canKlutz && !canSlayer && !canAmnesiac && !showBluffSkills">
          你的角色（{{ myRoleNameCN }}）没有白天主动技能，请按说书人给你的夜晚提示行动。
        </p>
        <!-- Cross-edition Slayer mixed into SnV custom board (Feedback #6) -->
        <div class="skills-view__bmr-block" v-if="canSlayer" style="margin-bottom: 12px;">
          <p class="skills-view__hint">
            {{ $t('skills.slayerHint') }}
          </p>
          <button
            class="skills-view__action"
            :class="{ disabled: !canUseSlayerAction || submitting }"
            @click="toggleTargetPicker"
          >
            {{ actionLabel }}
          </button>
          <div class="skills-view__targets" v-if="showTargetPicker && canUseSlayerAction">
            <span class="skills-view__target-title">{{ $t('skills.selectTarget') }}</span>
            <div class="skills-view__target-grid" v-if="targetPlayers.length > 0">
              <button
                v-for="player in targetPlayers"
                :key="'snv-sl-' + player.id"
                class="skills-view__target"
                @click="useSlayerShot(player.seatIndex)"
              >
                {{ $t('square.seat', { n: player.seatIndex }) }}
              </button>
            </div>
          </div>
        </div>
        <!-- Cross-edition Amnesiac mixed into SnV custom board -->
        <div class="skills-view__bmr-block" v-if="canAmnesiac" style="margin-bottom: 12px;">
          <p class="skills-view__hint">
            <strong>失忆者猜测能力（每天一次）</strong>：结合每晚收到的神秘线索，私下向说书人猜测你的隐藏能力。
          </p>
          <input
            v-model="amnesiacGuess"
            class="skills-view__input"
            placeholder="例如：每夜得知偶数座位的邪恶人数..."
            :disabled="!isDaytime || !isMeAlive"
            @keydown.enter="submitAmnesiacGuess"
          />
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive || !amnesiacGuess.trim() }"
            @click="submitAmnesiacGuess"
          >
            私下向说书人猜测能力
          </button>
        </div>
        <div v-if="!canJuggler || !canKlutz" class="skills-view__bluff-bar">
          <button class="skills-view__bluff-btn" @click="showBluffSkills = !showBluffSkills">
            <font-awesome-icon icon="theater-masks" />
            <span>{{ showBluffSkills ? '收起假跳公开宣称' : '假跳公开技能（伪装杂耍 / 呆瓜）' }}</span>
          </button>
        </div>
        <!-- 1. Savant -->
        <div class="skills-view__bmr-block" v-if="canSavant">
          <p class="skills-view__hint">
            <strong>博学者拜访说书人（每天一次）</strong>：仅博学者（或获得该能力的哲学家）可私下获取 2 条陈述（1真1假；涡流在场时全假）。AI 仅依据当前魔典事实生成陈述（角色、阵营、座位、存活、人数等），不涉及前几天投票/夜晚历史。
          </p>
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive }"
            @click="submitSavant"
          >
            拜访说书人获取两条博学者信息
          </button>
        </div>

        <!-- 2. Artist -->
        <div class="skills-view__bmr-block" v-if="canArtist" style=" margin-top: 14px; padding-top: 12px; border-top: 1px solid rgba(255,255,255,0.1);">
          <p class="skills-view__hint">
            <strong>艺术家提问（每局一次）</strong>：向 AI 说书人私下提出当前场面可判定的是非问题，AI 对照当前魔典回答「是 / 否」；请勿提问前几天投票/提名/夜晚行动等历史问题，无法判定的问题不会消耗次数。
          </p>
          <input
            v-model="artistQuestion"
            class="skills-view__input"
            placeholder="例如：1号到4号座位之间有恶魔吗？（建议只问当前场面问题）"
            :disabled="!isDaytime || !isMeAlive"
            @keydown.enter="submitArtist"
          />
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive || !artistQuestion.trim() }"
            @click="submitArtist"
          >
            私下向说书人提问
          </button>
        </div>

        <!-- 3. Juggler -->
        <div class="skills-view__bmr-block" v-if="canJuggler || showBluffSkills" style=" margin-top: 14px; padding-top: 12px; border-top: 1px solid rgba(255,255,255,0.1);">
          <p class="skills-view__hint">
            <strong>杂耍艺人公开猜测（首日最多 5 人）</strong>：添加「座位 + 猜测角色」后公开宣布，真杂耍艺人今晚得知猜对几个。
          </p>
          <div class="skills-view__juggler-row">
            <select v-model.number="jugglerSeat" class="skills-view__select">
              <option :value="0" disabled>选座位</option>
              <option v-for="p in allPlayersSorted" :key="'jg-' + p.id" :value="p.seatIndex">
                {{ p.seatIndex }}号 {{ p.name || '' }}
              </option>
            </select>
            <select v-model="jugglerRole" class="skills-view__select">
              <option value="" disabled>猜角色</option>
              <option v-for="r in snvRoleOptions" :key="r.id" :value="r.id">{{ r.name }}</option>
            </select>
            <button class="skills-view__target" @click="addJugglerGuess">+添加</button>
          </div>
          <div v-if="jugglerGuesses.length" class="skills-view__juggler-list">
            <span v-for="(g, gi) in jugglerGuesses" :key="gi" class="skills-view__juggler-chip" @click="jugglerGuesses.splice(gi, 1)">
              {{ g.seatIndex }}号={{ roleLabelCN(g.roleId) }} ×
            </span>
          </div>
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive || !jugglerGuesses.length }"
            @click="submitJuggler"
          >
            公开发布杂耍猜测（{{ jugglerGuesses.length }}/5）
          </button>
        </div>

        <!-- 4. Klutz -->
        <div class="skills-view__bmr-block" v-if="canKlutz || showBluffSkills" style=" margin-top: 14px; padding-top: 12px; border-top: 1px solid rgba(255,255,255,0.1);">
          <p class="skills-view__hint">
            <strong>呆瓜死后指认</strong>：死亡后公开选 1 名存活玩家（若真呆瓜选到邪恶玩家则善良立即失败）。
          </p>
          <div class="skills-view__target-grid" v-if="!isMeAlive && targetPlayers.length > 0">
            <button
              v-for="player in targetPlayers"
              :key="'kl-' + player.id"
              class="skills-view__target"
              @click="submitKlutz(player.seatIndex)"
            >
              {{ $t('square.seat', { n: player.seatIndex }) }}
            </button>
          </div>
          <p class="skills-view__subhint" v-else-if="isMeAlive">仅在你死亡后才可发动呆瓜死后指认。</p>
        </div>

        <p class="skills-view__error" v-if="errorMessage">{{ errorMessage }}</p>
      </template>

      <!-- Bad Moon Rising daytime skills: Gossip statement & Moonchild death pick (+ cross-edition Slayer/Savant/Artist if mixed in) -->
      <template v-else-if="isBadMoonRising">
        <div class="skills-view__bmr-block" v-if="canSlayer" style="margin-bottom: 14px; padding-bottom: 12px; border-bottom: 1px solid rgba(255,255,255,0.1);">
          <p class="skills-view__hint">
            {{ $t('skills.slayerHint') }}
          </p>
          <button
            class="skills-view__action"
            :class="{ disabled: !canUseSlayerAction || submitting }"
            @click="toggleTargetPicker"
          >
            {{ actionLabel }}
          </button>
          <div class="skills-view__targets" v-if="showTargetPicker && canUseSlayerAction">
            <span class="skills-view__target-title">{{ $t('skills.selectTarget') }}</span>
            <div class="skills-view__target-grid" v-if="targetPlayers.length > 0">
              <button
                v-for="player in targetPlayers"
                :key="'bmr-sl-' + player.id"
                class="skills-view__target"
                @click="useSlayerShot(player.seatIndex)"
              >
                {{ $t('square.seat', { n: player.seatIndex }) }}
              </button>
            </div>
          </div>
        </div>
        <div class="skills-view__bmr-block">
          <p class="skills-view__hint">
            <strong>造谣者公开发言（白天）</strong>：任意存活玩家皆可公开发表一条声明（真造谣者若声明为真，当晚 AI 说书人会结算一名玩家死亡）。
          </p>
          <input
            v-model="gossipText"
            class="skills-view__input"
            placeholder="例如：场上有两对邪恶玩家相邻 / 3号是恶魔..."
            :disabled="!isDaytime || !isMeAlive"
            @keydown.enter="submitGossip"
          />
          <button
            class="skills-view__action"
            :class="{ disabled: !isDaytime || !isMeAlive || !gossipText.trim() }"
            @click="submitGossip"
          >
            公开发表造谣声明
          </button>
          <p class="skills-view__subhint" v-if="!isDaytime">仅能在白天阶段发表声明。</p>
          <p class="skills-view__subhint" v-else-if="!isMeAlive">死亡玩家无法发表造谣声明。</p>
        </div>

        <div class="skills-view__bmr-block" style="margin-top: 16px; padding-top: 14px; border-top: 1px solid rgba(255,255,255,0.1);">
          <p class="skills-view__hint">
            <strong>月之子死后指认</strong>：当你死亡后，可公开选择一名存活玩家（若你是真月之子且对方善良，当晚对方死亡）。
          </p>
          <div class="skills-view__target-grid" v-if="!isMeAlive && targetPlayers.length > 0">
            <button
              v-for="player in targetPlayers"
              :key="'mc-' + player.id"
              class="skills-view__target"
              @click="submitMoonchild(player.seatIndex)"
            >
              {{ $t('square.seat', { n: player.seatIndex }) }}
            </button>
          </div>
          <p class="skills-view__subhint" v-else-if="isMeAlive">
            仅在你死亡后才可发动月之子死后指认。
          </p>
        </div>

        <p class="skills-view__error" v-if="errorMessage">{{ errorMessage }}</p>
      </template>

      <template v-else>
        <p class="skills-view__hint">
          {{ $t('skills.slayerHint') }}
        </p>

        <button
          class="skills-view__action"
          :class="{ disabled: !canUseSlayerAction || submitting }"
          @click="toggleTargetPicker"
        >
          {{ actionLabel }}
        </button>

        <p class="skills-view__subhint" v-if="!isDaytime">
          {{ $t('skills.dayOnly') }}
        </p>
        <p class="skills-view__subhint" v-else-if="!isMeAlive">
          你已死亡，幽灵无法发动猎手技能。
        </p>
        <p class="skills-view__subhint" v-else-if="hasUsedSlayerSkill">
          你本局已使用过猎手技能（每局仅限一次）。
        </p>

        <div class="skills-view__targets" v-if="showTargetPicker && canUseSlayerAction">
          <span class="skills-view__target-title">{{ $t('skills.selectTarget') }}</span>
          <div class="skills-view__target-grid" v-if="targetPlayers.length > 0">
            <button
              v-for="player in targetPlayers"
              :key="player.id"
              class="skills-view__target"
              @click="useSlayerShot(player.seatIndex)"
            >
              {{ $t('square.seat', { n: player.seatIndex }) }}
            </button>
          </div>
          <p class="skills-view__subhint" v-else>
            {{ $t('skills.noTargets') }}
          </p>
        </div>

        <p class="skills-view__error" v-if="errorMessage">{{ errorMessage }}</p>
      </template>
    </div>
  </div>
</template>

<script>
import { mapState } from "vuex";

export default {
  name: "SkillsView",
  data() {
    return {
      showTargetPicker: false,
      showBluffSkills: false,
      submitting: false,
      errorMessage: "",
      gossipText: "",
      artistQuestion: "",
      amnesiacGuess: "",
      jugglerSeat: 0,
      jugglerRole: "",
      jugglerGuesses: [],
      madnessArmed: false,
      madnessArmTimer: null,
      cereChallengeArmed: false,
      cereChallengeTimer: null,
      mezConfirmSeat: 0,
      mezArmTimer: null
    };
  },
  beforeDestroy() {
    clearTimeout(this.madnessArmTimer);
    clearTimeout(this.cereChallengeTimer);
    clearTimeout(this.mezArmTimer);
  },
  computed: {
    ...mapState(["edition"]),
    myRoleId() {
      return (this.myRole && this.myRole.roleId) || "";
    },
    myAbilityRole() {
      const r = this.myRole || {};
      return (
        r.abilityRole ||
        r.ability_role ||
        r.philosopherAbilityRole ||
        r.philosopher_ability_role ||
        ""
      );
    },
    myRoleNameCN() {
      return this.myRoleId ? this.roleLabelCN(this.myRoleId) : "观众";
    },
    canSavant() {
      return this.myRoleId === "savant" || this.myAbilityRole === "savant";
    },
    canArtist() {
      return this.myRoleId === "artist" || this.myAbilityRole === "artist";
    },
    canJuggler() {
      return this.myRoleId === "juggler" || this.myAbilityRole === "juggler";
    },
    canKlutz() {
      return this.myRoleId === "klutz" || this.myAbilityRole === "klutz";
    },
    canAmnesiac() {
      return this.myRoleId === "amnesiac" || this.myAbilityRole === "amnesiac";
    },
    canSlayer() {
      return this.myRoleId === "slayer" || this.myAbilityRole === "slayer";
    },
    cerenovusMadRole() {
      return (this.myRole && this.myRole.cerenovusMadRole) || "";
    },
    cerenovusTargetSeat() {
      return (this.myRole && this.myRole.cerenovusTargetSeat) || 0;
    },
    cerenovusCanChallenge() {
      return !!(this.myRole && this.myRole.cerenovusCanChallenge);
    },
    canCerenovusChallengeCard() {
      return this.myRoleId === "cerenovus" && this.cerenovusTargetSeat > 0;
    },
    canBreakMadness() {
      return !!(this.cerenovusMadRole || this.myRoleId === "mutant");
    },
    mezephelesWord() {
      return (this.myRole && this.myRole.mezephelesWord) || "";
    },
    mezephelesUsed() {
      return !!(this.myRole && this.myRole.mezephelesUsed);
    },
    mezephelesConverted() {
      return !!(this.myRole && this.myRole.mezephelesConverted);
    },
    canMezepheles() {
      return this.myRoleId === "mezepheles" && !!this.mezephelesWord;
    },
    ...mapState("players", ["myRole", "players"]),
    ...mapState("game", ["phase"]),
    isTroubleBrewing() {
      return !!this.edition && this.edition.id === "tb";
    },
    isBadMoonRising() {
      return !!this.edition && this.edition.id === "bmr";
    },
    isSectsAndViolets() {
      return !!this.edition && this.edition.id === "snv";
    },
    isCuratedMixed() {
      return !!this.edition && ["bc", "ud", "cf"].includes(this.edition.id);
    },
    allPlayersSorted() {
      return [...this.players].sort((a, b) => a.seatIndex - b.seatIndex);
    },
    snvRoleOptions() {
      const rolesMap = this.$store.getters.currentRoles;
      if (!rolesMap) return [];
      return Array.from(rolesMap.values())
        .filter(r => r && r.team !== "traveler" && r.team !== "fabled")
        .map(r => {
          const key = "roles." + r.id;
          return { id: r.id, name: this.$te(key) ? this.$t(key) : r.name };
        });
    },
    isDaytime() {
      return ["day", "nomination", "voting"].includes(this.phase);
    },
    isRealSlayer() {
      return !!this.myRole && this.myRole.roleId === "slayer";
    },
    mePlayer() {
      const myId = this.$store.state.playerId;
      return this.players.find(player => player.isMe || (myId && player.id === myId)) || null;
    },
    isMeAlive() {
      return !!this.mePlayer && this.mePlayer.isAlive;
    },
    hasUsedSlayerSkill() {
      const reminders = this.myRole && Array.isArray(this.myRole.reminders)
        ? this.myRole.reminders
        : [];
      return reminders.includes("slayer_claim_used");
    },
    canUseSlayerAction() {
      const slayerAllowed = this.canSlayer || this.isTroubleBrewing || this.hasEditionRole("slayer");
      return slayerAllowed && this.isDaytime && this.isMeAlive && !this.submitting && !this.hasUsedSlayerSkill;
    },
    targetPlayers() {
      return [...this.players]
        .filter(player => player.isAlive && !player.isMe)
        .sort((left, right) => left.seatIndex - right.seatIndex);
    },
    actionLabel() {
      if (this.submitting) return this.$t('skills.submitting');
      if (this.hasUsedSlayerSkill) return this.$t('skills.used');
      return this.$t('skills.fireSlayer');
    }
  },
  methods: {
    toggleTargetPicker() {
      if (!this.canUseSlayerAction) return;
      this.errorMessage = "";
      this.showTargetPicker = !this.showTargetPicker;
    },
    roleLabelCN(roleId) {
      const key = "roles." + roleId;
      return this.$te(key) ? this.$t(key) : roleId;
    },
    async submitSavant() {
      if (!this.isDaytime || !this.isMeAlive) return;
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendSavantVisit");
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "拜访失败";
      }
    },
    async submitArtist() {
      if (!this.isDaytime || !this.isMeAlive || !this.artistQuestion.trim()) return;
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendArtistAsk", this.artistQuestion.trim());
        this.artistQuestion = "";
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "提问失败";
      }
    },
    hasEditionRole(roleId) {
      return !!(this.edition && Array.isArray(this.edition.roles) && this.edition.roles.includes(roleId));
    },
    async submitAmnesiacGuess() {
      if (!this.isDaytime || !this.isMeAlive || !this.amnesiacGuess.trim()) return;
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendAmnesiacGuess", this.amnesiacGuess.trim());
        this.amnesiacGuess = "";
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "猜测提交失败";
      }
    },
    async onCerenovusChallengeClick() {
      if (!this.isDaytime || !this.cerenovusCanChallenge) return;
      if (!this.cereChallengeArmed) {
        this.cereChallengeArmed = true;
        clearTimeout(this.cereChallengeTimer);
        this.cereChallengeTimer = setTimeout(() => { this.cereChallengeArmed = false; }, 5000);
        return;
      }
      this.cereChallengeArmed = false;
      clearTimeout(this.cereChallengeTimer);
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendCerenovusChallenge");
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "发送提醒失败";
      }
    },
    async onBreakMadnessClick() {
      if (!this.isDaytime || !this.isMeAlive || !this.canBreakMadness) return;
      if (!this.madnessArmed) {
        this.madnessArmed = true;
        clearTimeout(this.madnessArmTimer);
        this.madnessArmTimer = setTimeout(() => { this.madnessArmed = false; }, 5000);
        return;
      }
      this.madnessArmed = false;
      clearTimeout(this.madnessArmTimer);
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendBreakMadness");
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "提交失败";
      }
    },
    async onMezephelesTargetClick(seatIndex) {
      if (!this.isDaytime || !this.isMeAlive || !this.canMezepheles || this.mezephelesUsed) return;
      if (this.mezConfirmSeat !== seatIndex) {
        this.mezConfirmSeat = seatIndex;
        clearTimeout(this.mezArmTimer);
        this.mezArmTimer = setTimeout(() => { this.mezConfirmSeat = 0; }, 5000);
        return;
      }
      this.mezConfirmSeat = 0;
      clearTimeout(this.mezArmTimer);
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendMezephelesConfirm", seatIndex);
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "登记密语失败";
      }
    },
    addJugglerGuess() {
      if (!this.jugglerSeat || !this.jugglerRole || this.jugglerGuesses.length >= 5) return;
      this.jugglerGuesses.push({ seatIndex: this.jugglerSeat, roleId: this.jugglerRole });
      this.jugglerSeat = 0;
      this.jugglerRole = "";
    },
    async submitJuggler() {
      if (!this.isDaytime || !this.isMeAlive || !this.jugglerGuesses.length) return;
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendJugglerGuess", this.jugglerGuesses);
        this.jugglerGuesses = [];
        this.$store.commit("ui/setActiveTab", "chat");
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "发送猜测失败";
      }
    },
    async submitKlutz(seatIndex) {
      if (this.isMeAlive) return;
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendKlutzChoose", seatIndex);
        this.$store.commit("ui/setActiveTab", "chat");
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "指认失败";
      }
    },
    async submitGossip() {
      if (!this.isDaytime || !this.isMeAlive || !this.gossipText.trim()) return;
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendGossipClaim", this.gossipText.trim());
        this.gossipText = "";
        this.$store.commit("ui/setActiveTab", "chat");
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "发送失败";
      }
    },
    async submitMoonchild(seatIndex) {
      if (this.isMeAlive) return;
      this.errorMessage = "";
      try {
        await this.$store.dispatch("sendMoonchildChoose", seatIndex);
        this.$store.commit("ui/setActiveTab", "chat");
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : "指认失败";
      }
    },
    async useSlayerShot(seatIndex) {
      if (!this.canUseSlayerAction) return;
      this.submitting = true;
      this.errorMessage = "";
      try {
        await this.$store.dispatch("useSlayerShot", seatIndex);
        this.showTargetPicker = false;
        this.$store.commit("ui/setActiveTab", "timeline");
      } catch (error) {
        this.errorMessage = error && error.message ? error.message : this.$t('skills.failed');
      } finally {
        this.submitting = false;
      }
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.skills-view {
  height: 100%;
  overflow-y: auto;
  padding: 16px;
  -webkit-overflow-scrolling: touch;

  &__special-card {
    margin-bottom: 14px;
    padding: 10px 12px;
    border-radius: 10px;
    background: rgba(154, 52, 255, 0.12);
    border: 1px solid rgba(180, 110, 255, 0.4);

    &.is-mez {
      background: rgba($demon, 0.12);
      border-color: rgba($demon, 0.4);
    }
  }

  &__action--danger {
    background: rgba($demon, 0.28) !important;
    border-color: rgba($demon, 0.65) !important;
    color: #ffd0d0 !important;
  }

  &__target.is-armed {
    border-color: $demon;
    background: rgba($demon, 0.35);
    color: #fff;
  }

  &__card {
    background: rgba(0, 0, 0, 0.35);
    border: 1px solid rgba(255, 255, 255, 0.1);
    border-radius: 12px;
    padding: 16px;
  }

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 12px;
  }

  &__title {
    font-size: 1rem;
    text-align: left;
  }

  &__status {
    color: $outsider;
    font-size: 0.75rem;
    letter-spacing: 1px;
    text-transform: uppercase;
  }

  &__hint,
  &__subhint,
  &__error {
    margin: 0 0 12px;
    font-size: 0.82rem;
    line-height: 1.5;
  }

  &__hint,
  &__subhint {
    opacity: 0.7;
  }

  &__error {
    color: $demon;
  }

  &__input {
    width: 100%;
    margin-bottom: 10px;
    padding: 10px 12px;
    border-radius: 8px;
    border: 1px solid rgba(255, 255, 255, 0.2);
    background: rgba(0, 0, 0, 0.45);
    color: #fff;
    font-size: 0.85rem;
    outline: none;

    &:focus {
      border-color: $townsfolk;
    }
  }

  &__juggler-row {
    display: flex;
    gap: 6px;
    margin-bottom: 8px;
  }

  &__select {
    flex: 1;
    min-width: 0;
    padding: 8px;
    border-radius: 8px;
    border: 1px solid rgba(255, 255, 255, 0.2);
    background: rgba(0, 0, 0, 0.45);
    color: #fff;
    font-size: 0.78rem;

    option {
      background: #1c1f2b;
      color: #fff;
    }
  }

  &__juggler-list {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-bottom: 8px;
  }

  &__juggler-chip {
    background: rgba($townsfolk, 0.22);
    border: 1px solid rgba($townsfolk, 0.5);
    border-radius: 999px;
    padding: 3px 10px;
    font-size: 0.74rem;
    cursor: pointer;
  }

  &__bluff-bar {
    margin-bottom: 10px;
  }

  &__bluff-btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border-radius: 8px;
    border: 1px dashed rgba($fabled, 0.45);
    background: rgba($fabled, 0.1);
    color: $fabled;
    font-size: 0.75rem;
    cursor: pointer;
    &:hover { background: rgba($fabled, 0.2); }
  }

  &__action,
  &__target {
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 10px;
    background: rgba(255, 255, 255, 0.06);
    color: white;
    cursor: pointer;
    transition: all 200ms;
  }

  &__action {
    width: 100%;
    padding: 12px 16px;
    margin-bottom: 10px;
    font-size: 0.9rem;
    text-align: left;

    &.disabled {
      opacity: 0.35;
      cursor: not-allowed;
    }

    &:not(.disabled):hover {
      border-color: rgba($townsfolk, 0.6);
      background: rgba($townsfolk, 0.12);
    }
  }

  &__targets {
    margin-top: 16px;
  }

  &__target-title {
    display: block;
    margin-bottom: 10px;
    font-size: 0.72rem;
    letter-spacing: 1px;
    opacity: 0.5;
    text-transform: uppercase;
  }

  &__target-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
  }

  &__target {
    padding: 10px 8px;
    font-size: 0.82rem;

    &:hover {
      border-color: rgba($demon, 0.7);
      background: rgba($demon, 0.14);
    }
  }
}
</style>