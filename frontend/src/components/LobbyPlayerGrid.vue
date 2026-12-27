<!-- LobbyPlayerGrid 大厅座位格，显示座位占用状态
  [IN]  LobbyPlayerSlot（单个座位槽）
  [OUT] LobbyScreen.vue（大厅子组件）
  [POS] 座位管理 UI，展示谁坐在哪个座位 -->
<template>
  <div class="player-grid">
    <div class="player-grid__header">
      {{ $t('lobby.seatedPlayers', { count: seatedCount, total: displayTotal }) }}
    </div>
    <div class="player-grid__slots">
      <LobbyPlayerSlot
        v-for="seat in displayTotal"
        :key="seat"
        :seatIndex="seat"
        :playerName="seatPlayerName(seat)"
        :isOccupied="isSeatOccupied(seat)"
        :isMe="isSeatMe(seat)"
        :isOwner="isSeatOwner(seat)"
        :canKick="(isRoomOwner || isDM) && isSeatOccupied(seat) && !isSeatMe(seat)"
        :canTransferOwner="canTransferSeatOwner(seat)"
        @click="onSlotClick"
        @kick="onKickSeat"
        @transfer-owner="onTransferOwnerSeat"
      />
    </div>
  </div>
</template>

<script>
import { mapState, mapGetters } from "vuex";
import LobbyPlayerSlot from "./LobbyPlayerSlot";

export default {
  name: "LobbyPlayerGrid",
  components: { LobbyPlayerSlot },
  computed: {
    ...mapState(["seatCount", "seatIndex", "isRoomOwner", "isDM"]),
    ...mapState("players", ["players"]),
    ...mapGetters("players", ["playerCount"]),
    seatedCount() {
      return this.playerCount;
    },
    displayTotal() {
      let maxSeat = this.seatCount || 7;
      (this.players || []).forEach(p => {
        if (p && p.seatIndex > maxSeat) maxSeat = p.seatIndex;
      });
      return maxSeat;
    }
  },
  methods: {
    seatPlayerName(seat) {
      const p = this.players.find(pl => pl.seatIndex === seat);
      return p ? (p.name || '') : '';
    },
    isSeatOccupied(seat) {
      return this.players.some(p => p.seatIndex === seat);
    },
    onKickSeat(seatIndex) {
      const p = this.players.find(pl => pl.seatIndex === seatIndex);
      if (p && p.id) {
        this.$emit("kick-player", p.id);
      }
    },
    canTransferSeatOwner(seat) {
      if (!this.isRoomOwner || this.isSeatMe(seat)) return false;
      const p = this.players.find(pl => pl.seatIndex === seat);
      return !!(p && p.id && !String(p.id).startsWith("bot-"));
    },
    onTransferOwnerSeat(seatIndex) {
      const p = this.players.find(pl => pl.seatIndex === seatIndex);
      if (p && p.id) {
        this.$emit("transfer-owner", p.id);
      }
    },
    isSeatMe(seat) {
      return this.seatIndex === seat;
    },
    isSeatOwner(seat) {
      // The first player seated is typically the room owner
      // But in our system, room owner is tracked separately
      return this.isRoomOwner && this.seatIndex === seat;
    },
    onSlotClick(seatIndex) {
      if (this.isSeatMe(seatIndex)) {
        // Clicking own seat - option to leave
        this.$emit("leave-seat");
      } else if (!this.isSeatOccupied(seatIndex)) {
        // Clicking empty seat - sit down
        this.$emit("seat-down", seatIndex);
      }
    }
  }
};
</script>

<style lang="scss" scoped>
.player-grid {
  &__header {
    text-align: center;
    font-size: 0.8rem;
    opacity: 0.6;
    margin-bottom: 12px;
    letter-spacing: 1px;
  }

  &__slots {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 8px;
    max-width: 340px;
    margin: 0 auto;
  }
}
</style>
