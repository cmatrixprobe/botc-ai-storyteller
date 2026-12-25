<!-- MeView 个人角色展示：能力、鬼牌、笔记
  [OUT] GameScreen.vue（主布局子组件）
  [POS] 玩家个人信息面板，查看自己的角色与能力 -->
<template>
  <div class="me-view">
    <!-- Role card -->
    <div class="me-view__role-card" v-if="myRole">
      <div class="me-view__role-header" :class="'team-' + myRole.team">
        <img
          v-if="roleIcon"
          class="me-view__role-icon"
          :src="roleIcon"
          :alt="myRole.roleName"
        />
        <div class="me-view__role-info">
          <h3 class="me-view__role-name">{{ roleDisplayName }}</h3>
          <span class="me-view__role-team">{{ $t('teams.' + myRole.team) }}</span>
        </div>
      </div>
      <div class="me-view__ability">
        <span class="me-view__label">{{ $t('me.ability') }}</span>
        <p class="me-view__ability-text">{{ abilityText }}</p>
      </div>
    </div>

    <!-- No role yet -->
    <div class="me-view__no-role" v-else>
      <p>{{ $t('me.noRole') }}</p>
    </div>

    <!-- Evil Teammates (visible throughout the game for Demon & Minions) -->
    <div class="me-view__teammates" v-if="isEvil && evilTeammateRows.length">
      <span class="me-view__section-title">邪恶阵营队友</span>
      <div class="me-view__teammate-list">
        <div
          v-for="(item, idx) in evilTeammateRows"
          :key="idx"
          class="me-view__teammate"
          :class="'is-' + item.kind"
        >
          <span class="me-view__teammate-role">{{ item.label }}</span>
          <span class="me-view__teammate-seat">{{ item.seatText }}</span>
        </div>
      </div>
    </div>

    <!-- Demon bluffs -->
    <div class="me-view__bluffs" v-if="bluffs.some(b => b)">
      <span class="me-view__section-title">{{ $t('me.bluffs') }}</span>
      <div class="me-view__bluff-list">
        <span
          v-for="(bluff, i) in bluffs"
          :key="i"
          class="me-view__bluff"
        >{{ bluffName(bluff) }}</span>
      </div>
    </div>

    <!-- Notes -->
    <div class="me-view__notes">
      <span class="me-view__section-title">{{ $t('me.notes') }}</span>
      <textarea
        class="me-view__notes-input"
        v-model="notesText"
        :placeholder="$t('me.notesPlaceholder')"
        rows="4"
        @input="saveNotes"
      ></textarea>
    </div>

    <!-- Quick links -->
    <div class="me-view__links">
      <button class="me-view__link" @click="openSettings">
        <font-awesome-icon icon="cog" />
        {{ $t('me.settings') }}
      </button>
    </div>
  </div>
</template>

<script>
import { mapState } from "vuex";

export default {
  name: "MeView",
  data() {
    return {
      notesText: '',
      saveDebounce: null
    };
  },
  computed: {
    ...mapState("players", ["myRole", "bluffs", "players"]),
    ...mapState("night", ["teamRecognition"]),
    ...mapState("ui", ["notes"]),
    isEvil() {
      return this.myRole && this.myRole.team === 'evil';
    },
    evilTeammateRows() {
      if (!this.isEvil || !this.teamRecognition) return [];
      const me = this.players.find(p => p.isMe);
      const myId = me ? me.id : '';
      const rows = [];
      const fmtSeat = uid => {
        const p = this.players.find(pl => pl.id === uid);
        if (!p) return uid;
        return p.name ? `${p.seatIndex}号 (${p.name})` : `${p.seatIndex}号`;
      };
      if (this.teamRecognition.demonId && this.teamRecognition.demonId !== myId) {
        rows.push({
          kind: 'demon',
          label: '恶魔',
          seatText: fmtSeat(this.teamRecognition.demonId)
        });
      }
      const minions = (this.teamRecognition.minionIds || []).filter(id => id && id !== myId);
      minions.forEach(mid => {
        rows.push({
          kind: 'minion',
          label: '爪牙队友',
          seatText: fmtSeat(mid)
        });
      });
      return rows;
    },
    roleDisplayName() {
      if (!this.myRole || !this.myRole.roleId) return '';
      const key = 'roles.' + this.myRole.roleId;
      return this.$te(key) ? this.$t(key) : this.myRole.roleName;
    },
    abilityText() {
      if (!this.myRole || !this.myRole.roleId) return '';
      const key = 'roles.' + this.myRole.roleId + '_ability';
      return this.$te(key) ? this.$t(key) : this.myRole.ability;
    },
    roleIcon() {
      if (!this.myRole || !this.myRole.roleId) return '';
      try {
        return require(`../assets/icons/${this.myRole.roleId}.png`);
      } catch (_e) {
        return '';
      }
    }
  },
  watch: {
    notes: {
      immediate: true,
      handler(val) {
        this.notesText = val || '';
      }
    }
  },
  methods: {
    saveNotes() {
      clearTimeout(this.saveDebounce);
      this.saveDebounce = setTimeout(() => {
        this.$store.commit("ui/setNotes", this.notesText);
      }, 500);
    },
    bluffName(bluff) {
      if (!bluff) return '—';
      const key = 'roles.' + bluff;
      return this.$te(key) ? this.$t(key) : bluff;
    },
    openSettings() {
      this.$emit("open-settings");
    }
  },
  beforeDestroy() {
    clearTimeout(this.saveDebounce);
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.me-view {
  height: auto;
  padding: 16px 16px 8px;

  &__role-card {
    background: rgba(0, 0, 0, 0.4);
    border: 2px solid rgba(255, 255, 255, 0.15);
    border-radius: 12px;
    overflow: hidden;
    margin-bottom: 16px;
  }

  &__role-header {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 16px;

    &.team-good,
    &.team-townsfolk { background: rgba($townsfolk, 0.12); border-bottom: 2px solid rgba($townsfolk, 0.35); }
    &.team-outsider { background: rgba($outsider, 0.12); border-bottom: 2px solid rgba($outsider, 0.35); }
    &.team-minion { background: rgba($minion, 0.12); border-bottom: 2px solid rgba($minion, 0.35); }
    &.team-evil,
    &.team-demon { background: rgba($demon, 0.14); border-bottom: 2px solid rgba($demon, 0.4); }
  }

  &__role-icon {
    width: 64px;
    height: 64px;
    object-fit: contain;
  }

  &__role-info {
    flex: 1;
  }

  &__role-name {
    font-size: 1.2rem;
    text-align: left;
    margin-bottom: 4px;
  }

  &__role-team {
    font-size: 0.75rem;
    opacity: 0.6;
  }

  &__ability {
    padding: 12px 16px;
  }

  &__label {
    font-size: 0.7rem;
    opacity: 0.4;
    text-transform: uppercase;
    letter-spacing: 1px;
    display: block;
    margin-bottom: 6px;
  }

  &__ability-text {
    font-size: 0.85rem;
    line-height: 1.5;
    font-family: Papyrus, serif;
    margin: 0;
  }

  &__no-role {
    text-align: center;
    padding: 40px 0;
    opacity: 0.4;
    font-size: 0.9rem;
  }

  &__teammates {
    margin-bottom: 16px;
    background: rgba($demon, 0.12);
    border: 1px solid rgba($demon, 0.4);
    border-radius: 10px;
    padding: 10px 12px;
  }

  &__teammate-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  &__teammate {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 0.82rem;
    padding: 4px 8px;
    border-radius: 6px;
    background: rgba(0, 0, 0, 0.28);

    &.is-demon .me-view__teammate-role { color: #ff7e7e; font-weight: 700; }
    &.is-minion .me-view__teammate-role { color: #ffb37a; font-weight: 700; }
  }

  &__teammate-seat {
    font-weight: 600;
    color: #fff;
  }

  &__bluffs {
    margin-bottom: 16px;
  }

  &__section-title {
    font-size: 0.7rem;
    opacity: 0.4;
    text-transform: uppercase;
    letter-spacing: 1px;
    display: block;
    margin-bottom: 8px;
  }

  &__bluff-list {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }

  &__bluff {
    padding: 4px 12px;
    background: rgba(255, 255, 255, 0.08);
    border-radius: 6px;
    font-size: 0.8rem;
  }

  &__notes {
    margin-bottom: 16px;
  }

  &__notes-input {
    width: 100%;
    background: rgba(255, 255, 255, 0.05);
    border: 1px solid rgba(255, 255, 255, 0.12);
    border-radius: 8px;
    padding: 12px;
    color: white;
    font-size: 0.85rem;
    resize: vertical;
    outline: none;
    font-family: inherit;
    min-height: 80px;

    &:focus {
      border-color: rgba(255, 255, 255, 0.3);
    }

    &::placeholder {
      color: rgba(255, 255, 255, 0.15);
    }
  }

  &__links {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  &__link {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 16px;
    border: none;
    border-radius: 8px;
    background: rgba(255, 255, 255, 0.06);
    color: rgba(255, 255, 255, 0.7);
    font-size: 0.85rem;
    cursor: pointer;
    transition: all 200ms;

    &:hover {
      background: rgba(255, 255, 255, 0.1);
    }

    svg {
      opacity: 0.5;
    }
  }
}
</style>
