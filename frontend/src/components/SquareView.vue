<!-- SquareView 城镇广场容器
  [IN]  PlayerCircle（玩家圆圈布局）
  [IN]  AliveCounter（存活计数）
  [IN]  PlayerActionSheet（玩家操作面板）
  [OUT] GameScreen.vue（主布局子组件）
  [POS] 游戏核心视图，展示玩家围坐的城镇广场 -->
<template>
  <div class="square-view">
    <!-- Spectator Banner (mid-game joiners) -->
    <div v-if="isSpectating" class="square-view__spectator-banner">
      <div class="square-view__spectator-text">
        <font-awesome-icon icon="eye" />
        <span v-if="isNightPhase">观战模式 · 🌙 当前为夜晚阶段，等待玩家们完成夜晚行动后天亮</span>
        <span v-else>观战模式 · 对局进行中，可围观广场与公屏（房主可将空缺 Bot 座位直接转让给你）</span>
      </div>
      <button class="square-view__spectator-exit" @click="exitSpectate">退出观战</button>
    </div>

    <!-- Self AI Proxy Banner (if player was temporarily proxied by owner/DM) -->
    <div v-if="isMeProxied" class="square-view__proxy-banner">
      <span>🤖 你当前处于 AI 临时托管中（自动代劳投票与夜晚行动）</span>
      <button class="square-view__spectator-exit" @click="cancelMyProxy">我回来了 · 解除托管</button>
    </div>

    <!-- Daytime Execution Threshold & On-the-Block Status Bar (Feature #2) -->
    <div v-if="showExecutionBar" class="square-view__exec-bar" :class="{ 'has-block': !!onTheBlock }">
      <template v-if="onTheBlock">
        <span class="square-view__exec-main">
          ⚖️ 当前待处决：<strong>{{ onTheBlockLabel }}</strong>（{{ onTheBlock.votesFor }} 票）
        </span>
        <span class="square-view__exec-sub">
          反超需 ≥ {{ onTheBlock.votesFor + 1 }} 票 · 存活 {{ aliveCount }} 人
        </span>
      </template>
      <template v-else>
        <span class="square-view__exec-main">
          ⚖️ 处决门槛：过半需 <strong>{{ majorityNeeded }}</strong> 票（存活 {{ aliveCount }} 人）
        </span>
        <span class="square-view__exec-sub">当前暂无待处决玩家</span>
      </template>
    </div>

    <!-- Player circle -->
    <div class="square-view__circle-container">
      <PlayerCircle
        @node-click="onNodeClick"
        @node-longpress="onNodeLongPress"
      />
    </div>

    <!-- Alive/dead counter -->
    <AliveCounter />

    <div class="square-view__night-targeting" v-if="isNightSelecting">
      <p class="square-view__night-hint">
        <template v-if="roleId === 'barber_swap'">
          理发师死亡触发！可选 2 名玩家互换角色（可选自己或死者，不能选另一名恶魔；也可跳过）
        </template>
        <template v-else-if="actionType === 'select_role'">
          {{ roleId === 'philosopher' ? '选择一个善良角色以获得其能力（或跳过）' : '请选择一个要使其醉酒三天三夜的角色（或跳过）' }}
        </template>
        <template v-else-if="actionType === 'select_dead'">请选择一名已死亡的玩家尝试复活（或跳过）</template>
        <template v-else-if="actionType === 'select_one_and_role'">
          {{ roleId === 'cerenovus' ? '请选择 1 名玩家和 1 个善良角色（令其疯狂）' : roleId === 'pithag' ? '请选择 1 名玩家和 1 个要变成的不在场角色' : '请选择 1 名玩家并猜测他的角色' }}
        </template>
        <template v-else>{{ $t('night.selectionHint', { action: actionVerb }) }}</template>
      </p>
      <!-- Widow First Night: collapsible live Grimoire right above the target circle (M-04) -->
      <div v-if="widowGrimoirePlayers.length" class="square-view__widow-grim">
        <button type="button" class="square-view__widow-grim-toggle" @click="widowGrimOpen = !widowGrimOpen">
          <span>魔典一览（查看全员身份后选下毒目标）</span>
          <span>{{ widowGrimOpen ? '收起 ▲' : '展开 ▼' }}</span>
        </button>
        <div v-if="widowGrimOpen" class="square-view__widow-grim-list">
          <div
            v-for="gp in widowGrimoirePlayers"
            :key="gp.user_id || gp.seat_index"
            class="square-view__widow-grim-item"
          >
            <span>{{ gp.seat_index }}号 {{ gp.name || '' }}</span>
            <strong>{{ roleLabelById(gp.role) }}</strong>
          </div>
        </div>
      </div>
      <p class="square-view__night-progress" v-if="requiredCount > 0">
        {{ $t('night.selectedCount', { count: selectedCount, required: requiredCount }) }}
        <span v-if="selectedTargetLabels">（{{ selectedTargetLabels }}）</span>
      </p>
      <!-- Role picker for Gambler (select_one_and_role) and Courtier (select_role) -->
      <div class="square-view__role-pick" v-if="needsRoleChoice">
        <select v-model="selectedTargetRole" class="square-view__role-select">
          <option value="" disabled>请选择一个角色...</option>
          <option v-for="r in editionRoleOptions" :key="r.id" :value="r.id">
            {{ r.name }}
          </option>
        </select>
      </div>
      <div class="square-view__night-actions">
        <button
          class="square-view__night-btn"
          :class="{ disabled: !canSubmitNightSelection }"
          @click="submitNightSelection"
        >
          {{ $t('night.confirm') }}
        </button>
        <button
          v-if="showNightSkipAction"
          class="square-view__night-btn square-view__night-btn--skip"
          @click="skipNightSelection"
        >
          {{ roleId === 'po' && actionType === 'select_one' ? '跳过（蓄力下夜杀3人）' : $t('night.skip') }}
        </button>
      </div>
    </div>

    <!-- Phase action: advance to night -->
    <div class="square-view__phase-action" v-if="canAdvanceToNight">
      <button
        class="square-view__advance-btn"
        @click="advanceToNight"
      >
        {{ $t('game.advanceToNight') }}
      </button>
    </div>
  </div>
</template>

<script>
import { mapState } from "vuex";
import PlayerCircle from "./PlayerCircle";
import AliveCounter from "./AliveCounter";
import apiService from "../services/ApiService";

export default {
  name: "SquareView",
  components: { PlayerCircle, AliveCounter },
  data() {
    return {
      selectedTargetRole: "",
      widowGrimOpen: true
    };
  },
  computed: {
    ...mapState(["roomId", "playerId", "edition", "isDM", "seatIndex", "proxyUserIds"]),
    ...mapState("game", ["phase"]),
    ...mapState("vote", { voteSubPhase: "subPhase", onTheBlock: "onTheBlock" }),
    ...mapState("players", ["myRole", "players"]),
    isSpectating() {
      return !this.isDM && this.seatIndex < 1;
    },
    isMeProxied() {
      return !!(this.playerId && Array.isArray(this.proxyUserIds) && this.proxyUserIds.includes(this.playerId));
    },
    isNightPhase() {
      return this.phase === "first_night" || this.phase === "night";
    },
    showExecutionBar() {
      return this.phase === "day" || this.phase === "nomination" || this.phase === "voting";
    },
    aliveCount() {
      return (this.players || []).filter(p => p && p.isAlive).length;
    },
    majorityNeeded() {
      return Math.max(1, Math.ceil(this.aliveCount / 2));
    },
    onTheBlockLabel() {
      if (!this.onTheBlock) return "";
      const pl = (this.players || []).find(p => p && p.seatIndex === this.onTheBlock.seatNumber);
      const name = pl && pl.name && pl.name !== "Player" && pl.name !== `玩家${pl.seatIndex}` ? ` ${pl.name}` : "";
      return `${this.onTheBlock.seatNumber}号${name}`;
    },
    ...mapState("night", ["step", "targets", "selectedTargets", "roleId", "actionType"]),
    isNightSelecting() {
      return this.step === 'selecting';
    },
    needsRoleChoice() {
      return this.actionType === 'select_one_and_role' || this.actionType === 'select_role';
    },
    editionRoleOptions() {
      const rolesMap = this.$store.getters.currentRoles;
      if (!rolesMap) return [];
      return Array.from(rolesMap.values())
        .filter(r => r && r.team !== 'traveler' && r.team !== 'fabled')
        .map(r => {
          const key = 'roles.' + r.id;
          return { id: r.id, name: this.$te(key) ? this.$t(key) : r.name };
        });
    },
    requiredCount() {
      if (this.actionType === 'select_three') return 3;
      if (this.actionType === 'select_two') return 2;
      if (this.actionType === 'select_one' || this.actionType === 'select_dead' || this.actionType === 'select_one_and_role') return 1;
      return 0;
    },
    selectedCount() {
      return Array.isArray(this.selectedTargets) ? this.selectedTargets.length : 0;
    },
    selectedTargetLabels() {
      if (!Array.isArray(this.selectedTargets) || !this.selectedTargets.length) return '';
      const players = this.$store.state.players.players || [];
      return this.selectedTargets.map(t => {
        const seat = t && t.seatIndex ? t.seatIndex : t;
        const p = players.find(pl => pl.seatIndex === seat);
        const name = p && p.name && p.name !== 'Player' && p.name !== `玩家${seat}` ? ` ${p.name}` : '';
        return `${seat}号${name}`;
      }).join('、');
    },
    canSubmitNightSelection() {
      if (this.actionType === 'select_role') {
        return !!this.selectedTargetRole;
      }
      if (this.actionType === 'select_one_and_role') {
        return this.selectedCount === 1 && !!this.selectedTargetRole;
      }
      return this.requiredCount > 0 && this.selectedCount === this.requiredCount;
    },
    showNightSkipAction() {
      if (this.roleId === 'po' && this.actionType === 'select_one') return true;
      if (['courtier', 'professor', 'assassin', 'seamstress', 'philosopher', 'barber_swap'].includes(this.roleId)) return true;
      const isEvilTeam = !!this.myRole && this.myRole.team === 'evil';
      return !isEvilTeam;
    },
    widowGrimoirePlayers() {
      if (this.roleId !== 'widow') return [];
      const hist = this.$store.state.night.grimoireHistory || [];
      if (!hist.length) return [];
      const latest = hist[hist.length - 1];
      const list = latest && latest.content && Array.isArray(latest.content.players)
        ? latest.content.players
        : [];
      return [...list].sort((a, b) => (a.seat_index || 0) - (b.seat_index || 0));
    },
    actionVerb() {
      const roleVerbMap = {
        imp: '击杀',
        zombuul: '击杀',
        shabaloth: '击杀',
        po: '击杀',
        pukka: '下毒',
        fanggu: '击杀',
        vigormortis: '击杀',
        nodashii: '击杀',
        vortox: '击杀',
        poisoner: '投毒',
        assassin: '必杀',
        godfather: '击杀',
        witch: '诅咒',
        cerenovus: '洗脑',
        pithag: '变身',
        dreamer: '筑梦',
        snakecharmer: '舞蛇',
        seamstress: '查验同阵营',
        monk: '保护',
        innkeeper: '保护',
        devilsadvocate: '保护(免处决)',
        sailor: '共饮',
        exorcist: '驱魔',
        chambermaid: '查验',
        professor: '复活',
        gambler: '赌博猜身份',
        ravenkeeper: '查验',
        fortuneteller: '查验',
        washerwoman: '查验',
        librarian: '查验',
        investigator: '查验',
        butler: '指定',
        preacher: '布道',
        widow: '下毒',
        barber_swap: '交换角色'
      };
      const mapped = roleVerbMap[this.roleId] || (this.actionType === 'select_two' ? '查验' : '选择');
      return mapped;
    },
    canAdvanceToNight() {
      const isDay = this.phase === 'day' || this.phase === 'nomination';
      const noActiveVote = this.voteSubPhase === 'none' || this.voteSubPhase === 'resolved';
      return isDay && noActiveVote && this.$store.state.isRoomOwner;
    }
  },
  methods: {
    roleLabelById(id) {
      if (!id) return "";
      const key = "roles." + id;
      return this.$te(key) ? this.$t(key) : id;
    },
    exitSpectate() {
      this.$store.dispatch("resetAll");
    },
    async cancelMyProxy() {
      if (!this.roomId || !this.playerId) return;
      try {
        const res = await apiService.togglePlayerProxy(this.roomId, this.playerId, false);
        if (res && Array.isArray(res.proxy_user_ids)) {
          this.$store.commit("setProxyUserIds", res.proxy_user_ids);
        }
      } catch (e) {
        this.$store.commit("ui/showToast", { message: (e && e.message) || "解除托管失败", type: "error" });
      }
    },
    isNightTargetSelectable(player) {
      if (!this.isNightSelecting || !Array.isArray(this.targets)) return false;
      return this.targets.some(target => target && target.seatIndex === player.seatIndex);
    },
    getNightSelectedTargetBySeat(seatIndex) {
      if (!Array.isArray(this.selectedTargets)) return null;
      return this.selectedTargets.find(target => target && target.seatIndex === seatIndex) || null;
    },
    submitNightSelection() {
      if (!this.canSubmitNightSelection) return;
      const targetRole = this.needsRoleChoice ? this.selectedTargetRole : "";
      this.$store.dispatch('sendNightAction', {
        targets: this.selectedTargets,
        targetRole
      });
      this.selectedTargetRole = "";
    },
    skipNightSelection() {
      this.selectedTargetRole = "";
      this.$store.dispatch('sendNightAction', { targets: [], targetRole: "" });
    },
    onNodeClick(player) {
      if (this.isNightSelecting) {
        if (!this.isNightTargetSelectable(player)) return;
        const selectedTarget = this.getNightSelectedTargetBySeat(player.seatIndex);
        if (selectedTarget) {
          this.$store.commit('night/removeTarget', selectedTarget);
          return;
        }
        const target = this.targets.find(item => item && item.seatIndex === player.seatIndex);
        if (!target) return;
        this.$store.commit('night/selectTarget', target);
        return;
      }
      // Open action sheet for any player (including self — allows self-nomination)
      this.$store.commit("ui/openModal", {
        modal: "playerAction",
        data: { seatIndex: player.seatIndex }
      });
    },
    onNodeLongPress(player) {
      if (this.isNightSelecting) return;
      if (!player.isMe) {
        this.$store.commit("chat/setActiveChannel", "whisper");
        this.$store.commit("chat/setActiveWhisperTarget", player.seatIndex);
        this.$store.commit("ui/setActiveTab", "chat");
      }
    },
    advanceToNight() {
      this.$store.dispatch("advancePhase", "night");
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.square-view {
  height: 100%;
  display: flex;
  flex-direction: column;
  padding: 12px 0;

  &__spectator-banner {
    margin: 0 12px 8px;
    padding: 7px 12px;
    border-radius: 8px;
    background: rgba($fabled, 0.16);
    border: 1px solid rgba($fabled, 0.48);
    color: $fabled;
    font-size: 0.75rem;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
  }

  &__spectator-text {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  &__spectator-exit {
    padding: 3px 9px;
    border-radius: 6px;
    border: 1px solid rgba($fabled, 0.65);
    background: rgba(0, 0, 0, 0.35);
    color: #fff;
    font-size: 0.72rem;
    cursor: pointer;
    white-space: nowrap;
    &:hover { background: rgba($demon, 0.35); border-color: $demon; }
  }

  &__proxy-banner {
    margin: 0 12px 6px;
    padding: 6px 12px;
    border-radius: 8px;
    background: rgba($outsider, 0.16);
    border: 1px solid rgba($outsider, 0.45);
    color: #b7ebff;
    font-size: 0.74rem;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
  }

  &__exec-bar {
    margin: 0 12px 4px;
    padding: 5px 12px;
    border-radius: 8px;
    background: rgba(20, 20, 30, 0.82);
    border: 1px solid rgba(255, 255, 255, 0.14);
    font-size: 0.73rem;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;

    &.has-block {
      background: rgba($demon, 0.18);
      border-color: rgba($demon, 0.55);
      color: #ffd5d5;
    }
  }

  &__exec-main {
    font-weight: 600;
  }

  &__exec-sub {
    opacity: 0.72;
    font-size: 0.7rem;
  }

  &__circle-container {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: hidden;
  }

  &__phase-action {
    text-align: center;
    padding: 8px 16px;
  }

  &__night-targeting {
    margin: 8px 12px 0;
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid rgba($townsfolk, 0.45);
    background: rgba(0, 0, 0, 0.45);
    text-align: center;
  }

  &__night-hint {
    margin: 0;
    font-size: 0.82rem;
  }

  &__widow-grim {
    margin: 8px auto 0;
    max-width: 380px;
    border-radius: 8px;
    background: rgba(18, 12, 28, 0.86);
    border: 1px solid rgba(180, 120, 255, 0.35);
    padding: 6px 10px;
    text-align: left;
  }

  &__widow-grim-toggle {
    width: 100%;
    background: none;
    border: none;
    padding: 0;
    color: #d8b4fe;
    font-size: 0.74rem;
    font-weight: 600;
    display: flex;
    justify-content: space-between;
    align-items: center;
    cursor: pointer;
  }

  &__widow-grim-list {
    margin-top: 6px;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 4px 8px;
    max-height: 120px;
    overflow-y: auto;
    font-size: 0.74rem;
  }

  &__widow-grim-item {
    display: flex;
    justify-content: space-between;
    gap: 4px;
    padding: 2px 6px;
    border-radius: 5px;
    background: rgba(255, 255, 255, 0.06);
    color: rgba(255, 255, 255, 0.88);

    strong {
      color: #fbbf24;
      font-weight: 600;
    }
  }

  &__night-progress {
    margin: 6px 0 0;
    font-size: 0.72rem;
    opacity: 0.75;
  }

  &__role-pick {
    margin-top: 8px;
  }

  &__role-select {
    width: 100%;
    max-width: 260px;
    background: rgba(0, 0, 0, 0.55);
    border: 1px solid rgba(255, 255, 255, 0.25);
    border-radius: 8px;
    padding: 6px 10px;
    color: #fff;
    font-size: 0.82rem;

    option {
      background: #1c1f2b;
      color: #fff;
    }
  }

  &__night-actions {
    margin-top: 8px;
    display: flex;
    gap: 8px;
    justify-content: center;
  }

  &__night-btn {
    min-width: 88px;
    padding: 6px 10px;
    border-radius: 8px;
    border: 1px solid rgba($townsfolk, 0.55);
    color: white;
    background: rgba($townsfolk, 0.14);
    cursor: pointer;
    transition: all 160ms ease;

    &.disabled {
      opacity: 0.35;
      cursor: not-allowed;
    }
  }

  &__night-btn--skip {
    border-color: rgba(255, 255, 255, 0.25);
    background: rgba(255, 255, 255, 0.06);
  }

  &__advance-btn {
    padding: 10px 24px;
    border: 2px solid $fabled;
    border-radius: 8px;
    background: rgba($fabled, 0.1);
    color: white;
    font-size: 0.9rem;
    cursor: pointer;
    transition: all 200ms;

    &:active {
      background: rgba($fabled, 0.25);
      transform: scale(0.95);
    }
  }
}
</style>
