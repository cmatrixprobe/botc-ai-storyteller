<!-- PhaseTransition 全屏阶段切换动画通知
  [OUT] App.vue（全局覆盖层）
  [POS] 阶段切换时的视觉反馈动画 -->
<template>
  <transition name="phase-fade" @after-leave="onTransitionEnd">
    <div
      class="phase-transition"
      v-if="showing"
      :class="phaseClass"
    >
      <div class="phase-transition__content">
        <h1 class="phase-transition__title">{{ phaseTitle }}</h1>
        <p class="phase-transition__subtitle" v-if="phaseSubtitle">{{ phaseSubtitle }}</p>
      </div>
    </div>
  </transition>
</template>

<script>
import { mapState } from "vuex";

export default {
  name: "PhaseTransition",
  data() {
    return {
      showing: false,
      currentPhase: '',
      pendingPhase: '',
      dismissTimer: null
    };
  },
  computed: {
    ...mapState(["isDM", "seatIndex"]),
    ...mapState("game", ["phase", "dayCount"]),
    ...mapState("night", { nightStep: "step" }),
    isNightCardBlocking() {
      if (this.isDM || this.seatIndex < 1) return false;
      return ['role_reveal', 'team_reveal', 'woken', 'result'].includes(this.nightStep);
    },
    phaseClass() {
      if (['night', 'first_night'].includes(this.currentPhase)) return 'night';
      if (this.currentPhase === 'day') return 'day';
      if (this.currentPhase === 'nomination') return 'nomination';
      if (this.currentPhase === 'voting') return 'voting';
      if (this.currentPhase === 'ended') return 'ended';
      return '';
    },
    phaseTitle() {
      return this.$t('game.phases.' + this.currentPhase) || '';
    },
    phaseSubtitle() {
      if (this.currentPhase === 'day') {
        return this.$t('game.dayN', { n: this.dayCount });
      }
      if (this.currentPhase === 'night' && this.dayCount > 0) {
        return this.$t('game.nightN', { n: this.dayCount });
      }
      return '';
    }
  },
  watch: {
    phase(newPhase, oldPhase) {
      if (!newPhase || !oldPhase || newPhase === oldPhase || newPhase === 'lobby') return;
      // Never pop full-screen phase banners ("游戏结束" / "首夜降临") during WS historical catch-up or on Home
      if (this.$store.$ws && this.$store.$ws._isReplaying) return;
      if (this.$store.state.ui && this.$store.state.ui.screen === 'home') return;
      // Don't slam the black curtain on top of first-night role reveal
      if (newPhase === 'first_night' && this.isNightCardBlocking) {
        return;
      }
      // Defer Dawn / phase banner while the player is still reading Night Info / Role / Evil Team card
      if (this.isNightCardBlocking) {
        this.pendingPhase = newPhase;
        return;
      }
      this.pendingPhase = '';
      this.showTransition(newPhase);
    },
    isNightCardBlocking(blocking) {
      if (!blocking && this.pendingPhase) {
        const next = this.pendingPhase;
        this.pendingPhase = '';
        if (next === this.phase) {
          this.showTransition(next);
        }
      }
    }
  },
  methods: {
    showTransition(phase) {
      clearTimeout(this.dismissTimer);
      this.currentPhase = phase;
      this.showing = true;
      this.dismissTimer = setTimeout(() => {
        this.showing = false;
      }, 1500);
    },
    onTransitionEnd() {
      // Cleanup
    }
  },
  beforeDestroy() {
    clearTimeout(this.dismissTimer);
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.phase-transition {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 200;
  pointer-events: none;

  &.night {
    background: radial-gradient(
      ellipse at center,
      rgba(0, 15, 40, 0.95) 0%,
      rgba(0, 0, 0, 0.98) 100%
    );
  }

  &.day {
    background: radial-gradient(
      ellipse at center,
      rgba(60, 40, 10, 0.9) 0%,
      rgba(20, 10, 0, 0.95) 100%
    );
  }

  &.nomination {
    background: rgba(0, 0, 0, 0.85);
  }

  &.voting {
    background: rgba(30, 0, 0, 0.85);
  }

  &.ended {
    background: rgba(0, 0, 0, 0.9);
  }

  &__content {
    text-align: center;
    animation: phase-zoom-in 0.6s ease-out;
  }

  &__title {
    font-size: 2.5rem;
    letter-spacing: 3px;
    text-shadow: 0 0 30px rgba(255, 255, 255, 0.3);
  }

  &__subtitle {
    font-size: 1rem;
    opacity: 0.6;
    margin-top: 8px;
    font-family: Papyrus, serif;
  }
}

.phase-fade-enter-active {
  transition: opacity 500ms ease-in;
}
.phase-fade-leave-active {
  transition: opacity 800ms ease-out;
}
.phase-fade-enter,
.phase-fade-leave-to {
  opacity: 0;
}

@keyframes phase-zoom-in {
  from {
    opacity: 0;
    transform: scale(0.8);
  }
  to {
    opacity: 1;
    transform: scale(1);
  }
}
</style>
