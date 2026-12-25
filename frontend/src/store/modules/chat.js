// Vuex 模块：多频道聊天（公共/邪恶/密语/AI 助手），未读计数
//
// [OUT] store/index.js（模块注册）
// [POS] 聊天状态管理，支持四种频道与未读通知

const state = () => ({
  channels: {
    public: { messages: [], unread: 0 },
    evil: { messages: [], unread: 0 },
    assistant: { messages: [], unread: 0 },
    whispers: {}
    // whispers: { seatIndex -> { messages: [], unread: 0 } }
  },
  activeChannel: 'public',
  activeWhisperTarget: null, // seatIndex
  chatVisible: false, // true only when ChatView is currently on screen
  assistantLoading: false
});

const createMessage = (data) => ({
  id: data.id || Math.random().toString(36).substr(2, 10),
  seatIndex: data.seatIndex != null ? data.seatIndex : -1, // -1 for system/AI
  text: data.text || '',
  timestamp: data.timestamp || Date.now(),
  isSystem: data.isSystem || false,
  isMe: data.isMe || false
});

const mutations = {
  setChatVisible(state, visible) {
    state.chatVisible = !!visible;
    if (state.chatVisible) {
      if (state.activeChannel === 'whisper' && state.activeWhisperTarget != null) {
        const whisper = state.channels.whispers[state.activeWhisperTarget];
        if (whisper) whisper.unread = 0;
      } else if (state.channels[state.activeChannel]) {
        state.channels[state.activeChannel].unread = 0;
      }
    }
  },
  addPublicMessage(state, data) {
    state.channels.public.messages.push(createMessage(data));
    if (!data.isMe && (!state.chatVisible || state.activeChannel !== 'public')) {
      state.channels.public.unread++;
    }
  },
  addEvilMessage(state, data) {
    state.channels.evil.messages.push(createMessage(data));
    if (!data.isMe && (!state.chatVisible || state.activeChannel !== 'evil')) {
      state.channels.evil.unread++;
    }
  },
  addAssistantMessage(state, data) {
    state.channels.assistant.messages.push(createMessage(data));
    if (!data.isMe && (!state.chatVisible || state.activeChannel !== 'assistant')) {
      state.channels.assistant.unread++;
    }
  },
  addWhisperMessage(state, { targetSeat, data }) {
    if (!state.channels.whispers[targetSeat]) {
      state.channels.whispers = {
        ...state.channels.whispers,
        [targetSeat]: { messages: [], unread: 0 }
      };
    }
    state.channels.whispers[targetSeat].messages.push(createMessage(data));
    if (!data.isMe && (!state.chatVisible || state.activeChannel !== 'whisper' || state.activeWhisperTarget !== targetSeat)) {
      state.channels.whispers[targetSeat].unread++;
    }
  },
  setActiveChannel(state, channel) {
    state.activeChannel = channel;
    // Clear unread for the newly active channel if chat panel is visible
    if (state.chatVisible) {
      if (channel === 'whisper' && state.activeWhisperTarget != null) {
        const whisper = state.channels.whispers[state.activeWhisperTarget];
        if (whisper) whisper.unread = 0;
      } else if (state.channels[channel]) {
        state.channels[channel].unread = 0;
      }
    }
  },
  setActiveWhisperTarget(state, seatIndex) {
    state.activeWhisperTarget = seatIndex;
    if (state.chatVisible && state.channels.whispers[seatIndex]) {
      state.channels.whispers[seatIndex].unread = 0;
    }
  },
  setAssistantLoading(state, loading) {
    state.assistantLoading = loading;
  },
  reset(state) {
    state.channels = {
      public: { messages: [], unread: 0 },
      evil: { messages: [], unread: 0 },
      assistant: { messages: [], unread: 0 },
      whispers: {}
    };
    state.activeChannel = 'public';
    state.activeWhisperTarget = null;
    state.chatVisible = false;
    state.assistantLoading = false;
  }
};

const getters = {
  activeMessages: state => {
    if (state.activeChannel === 'whisper' && state.activeWhisperTarget != null) {
      const whisper = state.channels.whispers[state.activeWhisperTarget];
      return whisper ? whisper.messages : [];
    }
    const channel = state.channels[state.activeChannel];
    return channel ? channel.messages : [];
  },
  whisperUnread: state => {
    let count = 0;
    Object.values(state.channels.whispers).forEach(w => {
      count += w.unread;
    });
    return count;
  },
  totalUnread: state => {
    let count = state.channels.public.unread + state.channels.evil.unread + state.channels.assistant.unread;
    Object.values(state.channels.whispers).forEach(w => {
      count += w.unread;
    });
    return count;
  },
  hasEvilChannel: (state, getters, rootState) => {
    const myRole = rootState.players.myRole;
    return myRole && myRole.team === 'evil';
  }
};

export default {
  namespaced: true,
  state,
  mutations,
  getters
};
