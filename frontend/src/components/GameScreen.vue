<!-- GameScreen 游戏主布局，移动端 Tab 切换 / 桌面端多栏
  [IN]  SquareView（城镇广场）
  [IN]  ChatView（聊天面板）
  [IN]  TimelineView（时间线）
  [IN]  MeView（个人信息）
  [OUT] App.vue（屏幕路由，懒加载）
  [POS] 游戏进行中的主容器，组织四个核心视图 -->
<template>
  <div class="game-screen" :class="{ 'is-wide': !isMobile }">
    <!-- Mobile: tab-switched views -->
    <template v-if="isMobile">
      <StorytellerView v-if="isDM" v-show="activeTab === 'square'" />
      <SquareView v-else v-show="activeTab === 'square'" />
      <ChatView v-show="activeTab === 'chat'" />
      <TimelineView v-show="activeTab === 'timeline'" />
      <SkillsView v-show="activeTab === 'skills'" />
      <div v-show="activeTab === 'me'" class="game-screen__me-pane">
        <MeView @open-settings="$emit('open-settings')" />
        <NightInfoLog />
      </div>
    </template>

    <!-- Tablet/Desktop: multi-column layout -->
    <template v-else>
      <!-- Left sidebar (desktop only, via CSS) -->
      <div class="game-screen__sidebar" v-if="!isDM">
        <MeView @open-settings="$emit('open-settings')" />
        <NightInfoLog />
      </div>

      <!-- Center: Storyteller Grimoire (for DM) or Town Square (for players) -->
      <div class="game-screen__center">
        <StorytellerView v-if="isDM" />
        <SquareView v-else />
      </div>

      <!-- Right panel: Chat / Timeline tabs -->
      <div class="game-screen__right">
        <div class="game-screen__right-tabs">
          <button
            class="game-screen__right-tab"
            :class="{ active: rightTab === 'chat' }"
            @click="rightTab = 'chat'"
          >
            {{ $t('nav.chat') }}
            <span class="game-screen__tab-badge" v-if="totalUnread > 0">
              {{ totalUnread > 99 ? '99+' : totalUnread }}
            </span>
          </button>
          <button
            class="game-screen__right-tab"
            :class="{ active: rightTab === 'timeline' }"
            @click="rightTab = 'timeline'"
          >{{ $t('nav.timeline') }}</button>
          <button
            class="game-screen__right-tab"
            :class="{ active: rightTab === 'skills' }"
            @click="rightTab = 'skills'"
          >{{ $t('nav.skills') }}</button>
        </div>
        <div class="game-screen__right-content">
          <ChatView v-show="rightTab === 'chat'" />
          <TimelineView v-show="rightTab === 'timeline'" />
          <SkillsView v-show="rightTab === 'skills'" />
        </div>
      </div>
    </template>
  </div>
</template>

<script>
import { mapState, mapGetters } from "vuex";
import SquareView from "./SquareView";
import StorytellerView from "./StorytellerView";
import ChatView from "./ChatView";
import TimelineView from "./TimelineView";
import SkillsView from "./SkillsView";
import MeView from "./MeView";
import NightInfoLog from "./NightInfoLog";

export default {
  name: "GameScreen",
  components: { SquareView, StorytellerView, ChatView, TimelineView, SkillsView, MeView, NightInfoLog },
  data() {
    return {
      rightTab: 'chat'
    };
  },
  computed: {
    ...mapState(["isDM"]),
    ...mapState("ui", ["activeTab", "isMobile"]),
    ...mapGetters("chat", ["totalUnread"]),
    isChatVisible() {
      return this.isMobile ? this.activeTab === 'chat' : this.rightTab === 'chat';
    }
  },
  watch: {
    isChatVisible: {
      immediate: true,
      handler(visible) {
        this.$store.commit("chat/setChatVisible", visible);
      }
    }
  },
  beforeDestroy() {
    this.$store.commit("chat/setChatVisible", false);
  }
};
</script>

<style lang="scss" scoped>
@import "../vars";

.game-screen {
  height: 100%;
  display: flex;
  flex-direction: column;

  &__me-pane {
    height: 100%;
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
  }

  &__tab-badge {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 16px;
    height: 16px;
    margin-left: 4px;
    padding: 0 4px;
    border-radius: 999px;
    background: $demon;
    color: #fff;
    font-size: 0.65rem;
    font-weight: 700;
  }
}
</style>
