<!-- LobbyPlayerSlot 单个座位槽，含占用标识与房主徽章
  [OUT] LobbyPlayerGrid.vue（座位格子组件）
  [POS] 单个座位的 UI 展示单元 -->
<template>
  <div
    class="player-slot"
    :class="{
      occupied: isOccupied,
      'is-me': isMe,
      'is-owner': isOwner,
      empty: !isOccupied
    }"
    @click="handleClick"
  >
    <button
      v-if="canTransferOwner"
      class="player-slot__transfer"
      title="将房主转让给该玩家"
      @click.stop="$emit('transfer-owner', seatIndex)"
    >👑</button>
    <button
      v-if="canKick"
      class="player-slot__kick"
      title="移出该玩家"
      @click.stop="$emit('kick', seatIndex)"
    >×</button>
    <div class="player-slot__number">{{ $t('lobby.seat', { n: seatIndex }) }}</div>
    <div class="player-slot__icon">
      <span v-if="isMe" class="player-slot__star">&#11088;</span>
      <span v-else-if="isOccupied" class="player-slot__dot">&#9679;</span>
      <span v-else class="player-slot__empty">{{ $t('lobby.empty') }}</span>
    </div>
    <div class="player-slot__label" v-if="isOccupied" :title="displayLabel">
      {{ displayLabel }}
    </div>
  </div>
</template>

<script>
export default {
  name: "LobbyPlayerSlot",
  props: {
    seatIndex: { type: Number, required: true },
    playerName: { type: String, default: "" },
    isOccupied: { type: Boolean, default: false },
    isMe: { type: Boolean, default: false },
    isOwner: { type: Boolean, default: false },
    canKick: { type: Boolean, default: false },
    canTransferOwner: { type: Boolean, default: false }
  },
  computed: {
    displayLabel() {
      const name = this.playerName || (this.isMe ? this.$t('lobby.you') : '');
      if (this.isMe && this.isOwner) return `${name}(房主)`;
      return name;
    }
  },
  methods: {
    handleClick() {
      this.$emit("click", this.seatIndex);
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.player-slot {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  width: 72px;
  height: 72px;
  border-radius: 12px;
  cursor: pointer;
  transition: all 200ms;
  gap: 2px;

  &.empty {
    border: 2px dashed rgba(255, 255, 255, 0.2);
    background: rgba(255, 255, 255, 0.03);

    &:hover {
      border-color: rgba(255, 255, 255, 0.4);
      background: rgba(255, 255, 255, 0.06);
    }

    &:active {
      transform: scale(0.95);
    }
  }

  &.occupied {
    border: 2px solid rgba(255, 255, 255, 0.3);
    background: rgba(255, 255, 255, 0.08);
  }

  &.is-me {
    border-color: $townsfolk;
    background: rgba($townsfolk, 0.1);
  }

  &__transfer {
    position: absolute;
    top: -6px;
    left: -6px;
    width: 20px;
    height: 20px;
    border-radius: 50%;
    border: 1px solid rgba(251, 191, 36, 0.7);
    background: rgba(24, 18, 8, 0.92);
    font-size: 0.65rem;
    line-height: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    padding: 0;
    z-index: 2;

    &:hover {
      background: rgba(251, 191, 36, 0.25);
      transform: scale(1.08);
    }
  }

  &__number {
    font-size: 0.65rem;
    opacity: 0.6;
    white-space: nowrap;
  }

  &__icon {
    font-size: 1.2rem;
    line-height: 1;
  }

  &__star {
    font-size: 1.1rem;
  }

  &__dot {
    color: rgba(255, 255, 255, 0.6);
  }

  &__empty {
    font-size: 0.65rem;
    opacity: 0.3;
  }

  &__kick {
    position: absolute;
    top: -7px;
    right: -7px;
    width: 22px;
    height: 22px;
    z-index: 2;
    border-radius: 50%;
    border: 1px solid rgba(255, 255, 255, 0.45);
    background: rgba($demon, 0.95);
    color: #fff;
    font-size: 0.85rem;
    font-weight: 700;
    line-height: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    padding: 0;
    box-shadow: 0 2px 6px rgba(0, 0, 0, 0.45);
  }

  &__label {
    font-size: 0.58rem;
    opacity: 0.85;
    max-width: 66px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}
</style>
