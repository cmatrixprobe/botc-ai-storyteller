<!-- GameEndScreen 结算与局后复盘屏幕（胜方、胜因、上帝视角魔典复盘）
  [IN]  ReviewPanel（仿 limpy01/townsquare 复盘视角 + 分夜/投票/AI控场日志）
  [OUT] App.vue（屏幕路由，懒加载）
  [POS] 游戏结束画面，自动加载完整上帝视角复盘报告 -->
<template>
  <div class="game-end">
    <div class="game-end__shell">
      <!-- Top Result Banner -->
      <div class="game-end__banner" :class="winner">
        <div class="game-end__banner-text">
          <div class="game-end__eyebrow">{{ $t('game.gameOver') }}</div>
          <h1 class="game-end__winner-text">
            {{ winner === 'good' ? $t('game.goodWins') : $t('game.evilWins') }}
          </h1>
          <p class="game-end__reason" v-if="winReason">{{ winReason }}</p>
        </div>
        <div class="game-end__actions">
          <button class="button" @click="showStats = true">
            历史战绩
          </button>
          <button
            v-if="canRematch"
            class="button townsfolk"
            :class="{ disabled: resetting }"
            :disabled="resetting"
            @click="rematchToLobby"
          >
            {{ resetting ? '正在重置大厅...' : '再来一局（全员回大厅）' }}
          </button>
          <button
            v-if="canRematch"
            class="button demon"
            :class="{ disabled: destroying }"
            :disabled="destroying"
            @click="confirmDestroyRoom"
          >
            {{ destroying ? '销毁中...' : '销毁房间' }}
          </button>
          <button class="button" @click="backToHome">
            {{ $t('game.newGame') }}
          </button>
        </div>
      </div>

      <p v-if="!canRematch" class="game-end__wait-hint">
        等待房主或说书人点击「再来一局」后，将自动全员返回同一房间大厅。
      </p>

      <StatsModal v-if="showStats" :defaultNickname="myNickname" @close="showStats = false" />

      <!-- Post-Game Review Workbench -->
      <div v-if="loadingReview" class="game-end__loading">
        <font-awesome-icon icon="spinner" spin />
        <span>正在加载上帝视角复盘数据...</span>
      </div>

      <div v-else-if="reviewError" class="game-end__error">
        <span>复盘加载失败：{{ reviewError }}</span>
        <button class="button" @click="loadReview">重试</button>
      </div>

      <ReviewPanel
        v-else-if="reviewReport"
        :report="reviewReport"
        :recap="recap"
      />

      <!-- Fallback plain recap if report unavailable -->
      <div class="game-end__recap" v-else-if="recap">
        <h2 class="game-end__recap-title">{{ $t('game.recapTitle') }}</h2>
        <p class="game-end__recap-text">{{ recap }}</p>
      </div>
    </div>
  </div>
</template>

<script>
import { mapState } from "vuex";
import apiService from "../services/ApiService";
import ReviewPanel from "./ReviewPanel";
import StatsModal from "./StatsModal";

export default {
  name: "GameEndScreen",
  components: { ReviewPanel, StatsModal },
  data() {
    return {
      loadingReview: false,
      reviewError: "",
      reviewReport: null,
      showStats: false,
      resetting: false,
      destroying: false
    };
  },
  computed: {
    ...mapState(["roomId", "isRoomOwner", "isDM"]),
    ...mapState("game", ["winner", "winReason", "recap"]),
    canRematch() {
      return !!(this.isRoomOwner || this.isDM);
    },
    myNickname() {
      return apiService.displayName || "";
    }
  },
  mounted() {
    this.loadReview();
  },
  watch: {
    roomId(val) {
      if (val && !this.reviewReport) {
        this.loadReview();
      }
    }
  },
  methods: {
    async loadReview() {
      if (!this.roomId) return;
      this.loadingReview = true;
      this.reviewError = "";
      try {
        this.reviewReport = await apiService.getRoomReview(this.roomId);
      } catch (e) {
        this.reviewError = e.message || "无法获取复盘数据";
      } finally {
        this.loadingReview = false;
      }
    },
    rematchToLobby() {
      if (this.resetting) return;
      this.resetting = true;
      this.$store.dispatch("resetRoomForRematch");
      setTimeout(() => { this.resetting = false; }, 5000);
    },
    confirmDestroyRoom() {
      if (!this.canRematch || this.destroying) return;
      this.$store.commit("ui/openModal", {
        modal: "confirm",
        data: {
          message: "确定要销毁该房间吗？（本局历史战绩已保存，不受影响）",
          onConfirm: async () => {
            this.destroying = true;
            try {
              await this.$store.dispatch("destroyRoom");
            } catch (e) {
              this.$store.commit("ui/showToast", {
                message: (e && e.message) || "销毁房间失败",
                type: "error"
              });
            } finally {
              this.destroying = false;
            }
          }
        }
      });
    },
    backToHome() {
      if (this.roomId) {
        apiService.clearRoomSession(this.roomId);
      }
      this.$store.dispatch("resetAll");
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.game-end {
  height: 100%;
  overflow-y: auto;
  padding: 20px 14px 48px;
  box-sizing: border-box;

  &__shell {
    max-width: 860px;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    gap: 18px;
  }

  &__banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 18px 22px;
    border-radius: 14px;

    &.good {
      background: rgba($townsfolk, 0.16);
      border: 2px solid $townsfolk;
    }
    &.evil {
      background: rgba($demon, 0.16);
      border: 2px solid $demon;
    }
  }

  &__banner-text {
    text-align: left;
  }

  &__eyebrow {
    font-size: 0.75rem;
    opacity: 0.65;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    margin-bottom: 4px;
  }

  &__winner-text {
    font-size: 1.45rem;
    font-family: PiratesBay, sans-serif;
    letter-spacing: 1px;
    margin: 0 0 4px;
  }

  &__reason {
    font-size: 0.86rem;
    opacity: 0.8;
    margin: 0;
  }

  &__actions {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }

  &__wait-hint {
    margin: -8px 0 0;
    font-size: 0.78rem;
    opacity: 0.6;
    text-align: center;
  }

  &__loading,
  &__error {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 10px;
    padding: 24px;
    background: rgba(255, 255, 255, 0.05);
    border-radius: 12px;
    font-size: 0.88rem;
  }

  &__recap {
    text-align: left;
    padding: 18px 20px;
    border-radius: 12px;
    background: rgba(255, 255, 255, 0.06);
    border: 1px solid rgba(255, 255, 255, 0.12);
  }

  &__recap-title {
    font-size: 0.95rem;
    margin: 0 0 10px;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    opacity: 0.7;
  }

  &__recap-text {
    font-size: 0.9rem;
    line-height: 1.6;
    margin: 0;
    white-space: pre-wrap;
  }
}
</style>
