<!-- EditionPicker 剧本选择器
  [OUT] LobbyScreen.vue（大厅配置区）
  [POS] 游戏剧本选择 UI -->
<template>
  <div class="edition-picker">
    <div class="edition-picker__options">
      <button
        v-for="ed in editions"
        :key="ed.id"
        class="edition-picker__option"
        :class="{ active: currentId === ed.id }"
        @click="select(ed)"
      >
        <img
          v-if="ed.logo"
          class="edition-picker__logo"
          :src="ed.logo"
          :alt="ed.name"
        />
        <span class="edition-picker__name">{{ editionName(ed.id) }}</span>
      </button>
    </div>
  </div>
</template>

<script>
import { mapState, mapGetters } from "vuex";

export default {
  name: "EditionPicker",
  computed: {
    ...mapState(["edition"]),
    ...mapGetters(["editionList"]),
    currentId() {
      return this.edition ? this.edition.id : '';
    },
    editions() {
      return this.editionList.map(e => ({
        id: e.id,
        name: e.name,
        logo: e.logo || null
      }));
    }
  },
  methods: {
    editionName(id) {
      const key = `editions.${id}`;
      const translated = this.$t(key);
      // Fallback to raw name if no translation found
      return translated === key ? (this.editionList.find(e => e.id === id) || {}).name || id : translated;
    },
    select(ed) {
      this.$store.commit("setEdition", ed.id);
      this.$emit("change", ed);
    }
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.edition-picker {
  width: 100%;

  &__options {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
  }

  &__option {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 4px;
    padding: 9px 6px;
    border: 1px solid rgba(255, 255, 255, 0.16);
    border-radius: 10px;
    background: rgba(255, 255, 255, 0.05);
    color: rgba(255, 255, 255, 0.8);
    cursor: pointer;
    transition: all 180ms;

    &:hover {
      border-color: rgba(255, 255, 255, 0.35);
    }

    &.active {
      border-color: $townsfolk;
      background: rgba($townsfolk, 0.22);
      color: #fff;
      font-weight: 600;
    }

    &:active {
      transform: scale(0.97);
    }
  }

  &__logo {
    width: 32px;
    height: 32px;
    object-fit: contain;
  }

  &__name {
    font-size: 0.78rem;
    text-align: center;
    white-space: nowrap;
  }
}
</style>
