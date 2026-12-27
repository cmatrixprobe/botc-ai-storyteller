<!-- PlayerNode 单个玩家令牌：角色图标、死亡阴影、提名脉冲
  [OUT] PlayerCircle.vue（圆圈子组件）
  [POS] 玩家在城镇广场上的视觉表示 -->
<template>
  <div
    class="player-node"
    :class="nodeClasses"
    :style="nodeStyle"
    role="button"
    :tabindex="0"
    :aria-label="$t('square.seat', { n: player.seatIndex }) + (player.isMe ? ' (' + $t('square.me') + ')' : '') + (!player.isAlive ? ' (' + $t('square.ghost') + ')' : '')"
    @click="handleClick"
    @keydown.enter="handleClick"
    @touchstart.passive="onTouchStart"
    @touchend.passive="onTouchEnd"
  >
    <!-- Token circle + personal deduction icon medallions (e.g. 🧪疑毒/醉, ⚔️双跳, ⚠️高危, ✅已查好) -->
    <div class="player-node__token-wrap">
      <div class="player-node__token">
        <!-- Role icon (only self or annotated) -->
        <img
          v-if="showRoleIcon"
          class="player-node__icon"
          :src="roleIconSrc"
          :alt="roleLabel"
        />
        <!-- Unknown marker -->
        <span v-else class="player-node__unknown">?</span>

        <!-- Death shroud -->
        <img
          v-if="!player.isAlive"
          class="player-node__shroud"
          src="../assets/shroud.png"
          alt="dead"
        />

        <!-- Ghost vote indicator -->
        <span
          v-if="!player.isAlive && player.hasGhostVote"
          class="player-node__ghost-vote"
          :title="$t('square.ghostVote')"
        >&#x1F44B;</span>
      </div>
      <div class="player-node__orbs" v-if="deductionOrbs.length">
        <span
          v-for="(ob, oi) in deductionOrbs"
          :key="oi"
          class="player-node__orb"
          :class="'orb--' + ob.kind"
          :title="ob.title"
        >{{ ob.icon }}</span>
      </div>
    </div>

    <!-- Seat label + player nickname -->
    <span class="player-node__seat">
      {{ isMe ? $t('square.me') : '' }}
      {{ $t('square.seat', { n: player.seatIndex }) }}
      <template v-if="displayNickname">·{{ displayNickname }}</template>
    </span>

    <!-- Evil teammate indicator (only visible to fellow Evil players) -->
    <span
      v-if="evilTeammateTag"
      class="player-node__evil-tag"
      :class="'is-' + evilTeammateKind"
    >{{ evilTeammateTag }}</span>

    <!-- Live Voice / Small Dark Room badge (color-coded per cabin so pairs stand out) -->
    <span
      v-if="voiceCabinLabel"
      class="player-node__voice-tag"
      :class="[{ 'is-speaking': isVoiceSpeaking }, voiceCabinClass]"
    >{{ voiceCabinLabel }}</span>

    <!-- Live Voting Hand badge (Feature #2) -->
    <span
      v-if="liveVoteBadge"
      class="player-node__vote-badge"
      :class="'vote--' + liveVoteBadge.kind"
    >{{ liveVoteBadge.text }}</span>

    <!-- Temporary AI Proxy badge (Feature #5) -->
    <span v-if="isProxied" class="player-node__proxy-tag">🤖 托管</span>

    <!-- Quick inference tag pill (Feature #1) -->
    <span v-if="primaryTagLabel" class="player-node__tag-pill">{{ primaryTagLabel }}</span>

    <!-- Annotation note indicator -->
    <span
      v-if="hasNote"
      class="player-node__note-dot"
      :title="annotation.note"
    ></span>

    <!-- Nomination pulse -->
    <div
      v-if="isNominated(player.seatIndex)"
      class="player-node__nomination-pulse"
    ></div>
  </div>
</template>

<script>
import { mapState, mapGetters } from "vuex";

export default {
  name: "PlayerNode",
  props: {
    player: { type: Object, required: true },
    angle: { type: Number, default: 0 }, // angle in degrees for circle positioning
    radius: { type: Number, default: 120 } // circle radius in px
  },
  data() {
    return {
      touchTimer: null
    };
  },
  computed: {
    ...mapState(["proxyUserIds"]),
    ...mapState("ui", ["identityHidden"]),
    ...mapState("players", ["myRole"]),
    ...mapState("night", ["step", "targets", "selectedTargets", "teamRecognition"]),
    ...mapState("vote", { voteIsActive: "isActive", voteSubPhase: "subPhase", voteList: "votes", voteOnTheBlock: "onTheBlock" }),
    ...mapGetters("annotations", ["forSeat"]),
    ...mapGetters("vote", ["isNominated"]),
    ...mapGetters("voice", ["peerByUserId"]),
    voicePeer() {
      return this.player && this.player.id ? this.peerByUserId(this.player.id) : null;
    },
    isVoiceSpeaking() {
      return !!(this.voicePeer && this.voicePeer.speaking && !this.voicePeer.muted);
    },
    voiceCabinClass() {
      if (!this.voicePeer || !this.voicePeer.channel) return '';
      return this.voicePeer.channel.startsWith('cabin-') ? `is-${this.voicePeer.channel}` : '';
    },
    voiceCabinLabel() {
      if (!this.voicePeer) return '';
      if (this.voicePeer.channel && this.voicePeer.channel.startsWith('cabin-')) {
        const n = this.voicePeer.channel.replace('cabin-', '');
        return `🚪${n}屋`;
      }
      return this.isVoiceSpeaking ? '🎙️' : '';
    },
    isProxied() {
      return !!(this.player && this.player.id && Array.isArray(this.proxyUserIds) && this.proxyUserIds.includes(this.player.id));
    },
    liveVoteBadge() {
      if (!this.voteIsActive || (this.voteSubPhase !== 'voting' && this.voteSubPhase !== 'resolved')) {
        if (this.voteOnTheBlock && this.voteOnTheBlock.seatNumber === this.player.seatIndex) {
          return { kind: 'block', text: `⚖️ 待处决(${this.voteOnTheBlock.votesFor})` };
        }
        return null;
      }
      const entry = (this.voteList || []).find(v => v && v.seatIndex === this.player.seatIndex);
      if (!entry) return null;
      if (entry.vote) {
        return !this.player.isAlive
          ? { kind: 'ghost', text: '👻 幽灵票' }
          : { kind: 'yes', text: '✋ 举手' };
      }
      return { kind: 'no', text: '弃权' };
    },
    primaryTagLabel() {
      const tags = this.annotation && Array.isArray(this.annotation.tags) ? this.annotation.tags : [];
      if (!tags.length) return '';
      return tags.length > 1 ? `${tags[0]}+${tags.length - 1}` : tags[0];
    },
    deductionOrbs() {
      const tags = this.annotation && Array.isArray(this.annotation.tags) ? this.annotation.tags : [];
      if (!tags.length) return [];
      const orbs = [];
      if (tags.includes('疑醉/毒')) orbs.push({ kind: 'poison', icon: '🧪', title: '怀疑中毒/醉酒' });
      if (tags.includes('高危怀疑')) orbs.push({ kind: 'danger', icon: '⚠️', title: '高危怀疑' });
      if (tags.includes('双跳')) orbs.push({ kind: 'claim', icon: '⚔️', title: '双跳' });
      if (tags.includes('已查好')) orbs.push({ kind: 'good', icon: '✅', title: '已查好' });
      return orbs.slice(0, 2);
    },
    isMe() {
      return this.player.isMe;
    },
    displayNickname() {
      const n = (this.player.name || '').trim();
      if (!n || n === 'Player' || n === `玩家${this.player.seatIndex}`) return '';
      return n.length > 6 ? n.slice(0, 6) + '…' : n;
    },
    evilTeammateKind() {
      if (this.identityHidden) return '';
      if (this.isMe || !this.myRole || this.myRole.team !== 'evil' || !this.teamRecognition) return '';
      if (this.teamRecognition.demonId && this.player.id === this.teamRecognition.demonId) return 'demon';
      if (Array.isArray(this.teamRecognition.minionIds) && this.teamRecognition.minionIds.includes(this.player.id)) return 'minion';
      return '';
    },
    evilTeammateTag() {
      if (this.evilTeammateKind === 'demon') return '恶魔队友';
      if (this.evilTeammateKind === 'minion') return '爪牙队友';
      return '';
    },
    annotation() {
      return this.forSeat(this.player.seatIndex);
    },
    hasNote() {
      return this.annotation && this.annotation.note;
    },
    showRoleIcon() {
      if (this.isMe && this.myRole) return !this.identityHidden;
      if (this.annotation && this.annotation.guessedRoleId) return true;
      if (this.evilTeammateKind === 'demon') return true;
      return false;
    },
    roleIconSrc() {
      if (this.isMe && this.myRole) {
        if (this.identityHidden) return '';
        try {
          return require(`../assets/icons/${this.myRole.roleId}.png`);
        } catch (e) {
          return '';
        }
      }
      if (this.annotation && this.annotation.guessedRoleId) {
        try {
          return require(`../assets/icons/${this.annotation.guessedRoleId}.png`);
        } catch (e) {
          return '';
        }
      }
      if (this.evilTeammateKind === 'demon') {
        try {
          return require(`../assets/icons/imp.png`);
        } catch (e) {
          return '';
        }
      }
      return '';
    },
    roleLabel() {
      if (this.isMe && this.myRole) {
        if (this.identityHidden) return '?';
        const key = 'roles.' + this.myRole.roleId;
        return this.$te(key) ? this.$t(key) : this.myRole.roleName;
      }
      if (this.annotation && this.annotation.guessedRoleId) {
        const key = 'roles.' + this.annotation.guessedRoleId;
        return this.$te(key) ? this.$t(key) : this.annotation.guessedRoleId;
      }
      if (this.evilTeammateKind === 'demon') return '小恶魔';
      return '?';
    },
    teamColor() {
      if (this.isMe && this.myRole) return this.identityHidden ? '' : this.myRole.team;
      if (this.evilTeammateKind) return this.evilTeammateKind;
      if (this.annotation && this.annotation.guessedTeam) return this.annotation.guessedTeam;
      return '';
    },
    isAnnotated() {
      return !this.isMe && this.annotation && (this.annotation.guessedRoleId || this.annotation.guessedTeam);
    },
    isNightSelectable() {
      if (this.step !== 'selecting' || !Array.isArray(this.targets)) return false;
      return this.targets.some(target => target && target.seatIndex === this.player.seatIndex);
    },
    isNightSelected() {
      if (this.step !== 'selecting' || !Array.isArray(this.selectedTargets)) return false;
      return this.selectedTargets.some(target => target && target.seatIndex === this.player.seatIndex);
    },
    nodeClasses() {
      return {
        'is-me': this.isMe,
        'is-dead': !this.player.isAlive,
        'is-annotated': this.isAnnotated,
        'is-nominated': this.isNominated(this.player.seatIndex),
        'is-night-selectable': this.isNightSelectable,
        'is-night-selected': this.isNightSelected,
        'is-voice-speaking': this.isVoiceSpeaking,
        [`team-${this.teamColor}`]: !!this.teamColor
      };
    },
    nodeStyle() {
      // Position on circle using angle and radius
      const rad = (this.angle - 90) * (Math.PI / 180);
      const x = Math.cos(rad) * this.radius;
      const y = Math.sin(rad) * this.radius;
      return {
        transform: `translate(${x}px, ${y}px)`
      };
    }
  },
  methods: {
    handleClick() {
      this.$emit("click", this.player);
    },
    onTouchStart() {
      this.touchTimer = setTimeout(() => {
        this.$emit("longpress", this.player);
      }, 500);
    },
    onTouchEnd() {
      clearTimeout(this.touchTimer);
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.player-node {
  position: absolute;
  display: flex;
  flex-direction: column;
  align-items: center;
  cursor: pointer;
  transition: transform 0.5s ease;
  user-select: none;
  -webkit-tap-highlight-color: transparent;

  &__token-wrap {
    position: relative;
    width: 54px;
    height: 54px;
  }

  &__orbs {
    position: absolute;
    top: -5px;
    right: -7px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    z-index: 4;
    pointer-events: none;
  }

  &__orb {
    width: 18px;
    height: 18px;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 0.58rem;
    border: 1.5px solid rgba(255, 255, 255, 0.72);
    box-shadow: 0 2px 6px rgba(0, 0, 0, 0.65);

    &.orb--poison { background: #6b21a8; }
    &.orb--danger { background: #991b1b; }
    &.orb--claim { background: #b45309; }
    &.orb--good { background: #15803d; }
  }

  &__token {
    width: 54px;
    height: 54px;
    border-radius: 50%;
    background: rgba(0, 0, 0, 0.6);
    border: 3px solid rgba(255, 255, 255, 0.2);
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: hidden;
    transition: all 200ms;
  }

  &.is-voice-speaking &__token {
    border-color: #2ecc71;
    box-shadow: 0 0 12px rgba(46, 204, 113, 0.7);
  }

  &__voice-tag {
    margin-top: 2px;
    padding: 0 5px;
    border-radius: 999px;
    font-size: 0.6rem;
    background: rgba($fabled, 0.22);
    border: 1px solid rgba($fabled, 0.5);
    color: $fabled;
    line-height: 1.35;

    &.is-speaking {
      background: rgba(46, 204, 113, 0.25);
      border-color: #2ecc71;
      color: #b7f7cf;
    }

    &.is-cabin-1 { background: rgba($townsfolk, 0.28); border-color: rgba($townsfolk, 0.7); color: #9fd0ff; }
    &.is-cabin-2 { background: rgba($fabled, 0.25); border-color: rgba($fabled, 0.7); color: #ffe399; }
    &.is-cabin-3 { background: rgba(168, 85, 247, 0.28); border-color: rgba(192, 132, 252, 0.75); color: #e9d5ff; }
    &.is-cabin-4 { background: rgba(34, 197, 94, 0.25); border-color: rgba(74, 222, 128, 0.7); color: #bbf7d0; }
  }

  &__vote-badge {
    margin-top: 2px;
    padding: 0 5px;
    border-radius: 999px;
    font-size: 0.58rem;
    font-weight: 700;
    line-height: 1.35;
    white-space: nowrap;

    &.vote--yes { background: rgba($fabled, 0.28); border: 1px solid rgba($fabled, 0.75); color: #ffe699; }
    &.vote--ghost { background: rgba(168, 85, 247, 0.3); border: 1px solid rgba(192, 132, 252, 0.75); color: #f3e8ff; }
    &.vote--no { background: rgba(255, 255, 255, 0.08); color: rgba(255, 255, 255, 0.55); }
    &.vote--block { background: rgba($demon, 0.85); color: #fff; }
  }

  &__proxy-tag {
    margin-top: 2px;
    padding: 0 5px;
    border-radius: 999px;
    font-size: 0.56rem;
    background: rgba($outsider, 0.28);
    border: 1px solid rgba($outsider, 0.6);
    color: #b7ebff;
    white-space: nowrap;
  }

  &__tag-pill {
    margin-top: 2px;
    padding: 0 5px;
    border-radius: 999px;
    font-size: 0.56rem;
    background: rgba(255, 255, 255, 0.12);
    border: 1px solid rgba(255, 255, 255, 0.24);
    color: rgba(255, 255, 255, 0.9);
    white-space: nowrap;
  }

  &__icon {
    width: 80%;
    height: 80%;
    object-fit: contain;
    pointer-events: none;
  }

  &__unknown {
    font-size: 1.4rem;
    opacity: 0.3;
    font-weight: bold;
  }

  &__evil-tag {
    margin-top: 2px;
    font-size: 0.62rem;
    font-weight: 700;
    padding: 1px 6px;
    border-radius: 999px;
    white-space: nowrap;

    &.is-demon {
      background: rgba($demon, 0.85);
      color: #fff;
    }
    &.is-minion {
      background: rgba($minion, 0.85);
      color: #fff;
    }
  }

  &__shroud {
    position: absolute;
    width: 36px;
    height: auto;
    top: -4px;
    opacity: 0.8;
    pointer-events: none;
    z-index: 2;
  }

  &__ghost-vote {
    position: absolute;
    bottom: -2px;
    right: -2px;
    font-size: 0.7rem;
    z-index: 3;
  }

  &__seat {
    margin-top: 4px;
    font-size: 0.55rem;
    opacity: 0.7;
    white-space: nowrap;
    text-align: center;
    line-height: 1.1;
  }

  &__note-dot {
    position: absolute;
    top: 0;
    right: 0;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: $fabled;
    z-index: 3;
  }

  &__nomination-pulse {
    position: absolute;
    top: -3px;
    left: -3px;
    right: -3px;
    bottom: -3px;
    border-radius: 50%;
    border: 3px solid $demon;
    animation: nomination-pulse 1s ease-in-out infinite;
    pointer-events: none;
  }

  // States
  &.is-me .player-node__token {
    border-width: 3px;
    border-style: solid;
  }

  &.is-annotated .player-node__token {
    border-width: 3px;
    border-style: dashed;
    opacity: 0.85;
  }

  &.is-dead {
    opacity: 0.5;
    .player-node__token {
      filter: grayscale(50%);
    }
  }

  &.is-nominated .player-node__token {
    border-color: $demon;
  }

  &.is-night-selectable .player-node__token {
    border-color: rgba($townsfolk, 0.95);
    box-shadow:
      0 0 0 2px rgba($townsfolk, 0.25),
      0 0 12px rgba($townsfolk, 0.9),
      0 0 20px rgba($townsfolk, 0.45);
    animation: target-glow 1.1s ease-in-out infinite;
  }

  &.is-night-selected .player-node__token {
    border-color: $fabled;
    box-shadow:
      0 0 0 2px rgba($fabled, 0.35),
      0 0 14px rgba($fabled, 0.95),
      0 0 24px rgba($fabled, 0.6);
    animation: none;
  }

  // Team colors
  &.team-townsfolk .player-node__token { border-color: $townsfolk; }
  &.team-outsider .player-node__token { border-color: $outsider; }
  &.team-minion .player-node__token { border-color: $minion; }
  &.team-demon .player-node__token { border-color: $demon; }
  &.team-traveler .player-node__token { border-color: $traveler; }

  &:active {
    .player-node__token {
      transform: scale(0.9);
    }
  }
}

@keyframes nomination-pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.5; transform: scale(1.1); }
}

@keyframes target-glow {
  0%, 100% { box-shadow: 0 0 0 2px rgba($townsfolk, 0.2), 0 0 10px rgba($townsfolk, 0.72), 0 0 18px rgba($townsfolk, 0.38); }
  50% { box-shadow: 0 0 0 2px rgba($townsfolk, 0.38), 0 0 16px rgba($townsfolk, 1), 0 0 28px rgba($townsfolk, 0.68); }
}
</style>
