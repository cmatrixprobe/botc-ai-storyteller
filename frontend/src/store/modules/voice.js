// Vuex 模块：语音房与小黑屋私聊状态

const state = () => ({
  panelOpen: false,
  inVoice: false,
  myChannel: '', // 'square' | 'cabin-1'..'cabin-4'
  muted: false,
  userMuted: false,
  autoNightMuted: false,
  forceMuted: false,
  pttMode: false,
  pttHolding: false,
  peers: [], // [{ user_id, name, seat_number, channel, muted, speaking, is_dm }]
  incomingInvite: null, // { fromUserId, fromName, fromSeat, channel, receivedAt } | null
  error: ''
});

const getters = {
  totalVoicePeers: state => state.peers.length,
  peersByChannel: state => (channel) => state.peers.filter(p => p && p.channel === channel),
  peerByUserId: state => (userId) => state.peers.find(p => p && p.user_id === userId) || null,
  activeCabins: state => {
    const cabins = ['cabin-1', 'cabin-2', 'cabin-3', 'cabin-4'];
    return cabins.map((id, idx) => ({
      id,
      label: `${idx + 1}号小黑屋`,
      peers: state.peers.filter(p => p && p.channel === id)
    }));
  }
};

const mutations = {
  togglePanel(state, force) {
    state.panelOpen = typeof force === 'boolean' ? force : !state.panelOpen;
  },
  setJoined(state, { inVoice, channel }) {
    state.inVoice = !!inVoice;
    state.myChannel = channel || '';
  },
  setLocalStatus(state, { muted, userMuted, autoNightMuted, pttMode, pttHolding }) {
    state.muted = !!muted;
    state.userMuted = !!userMuted;
    state.autoNightMuted = !!autoNightMuted;
    state.pttMode = !!pttMode;
    state.pttHolding = !!pttHolding;
  },
  setRoomVoiceState(state, { forceMuted, peers }) {
    state.forceMuted = !!forceMuted;
    state.peers = Array.isArray(peers) ? peers : [];
  },
  setError(state, msg) {
    state.error = msg || '';
  },
  setIncomingInvite(state, inv) {
    state.incomingInvite = inv || null;
  },
  clearIncomingInvite(state) {
    state.incomingInvite = null;
  },
  reset(state) {
    state.panelOpen = false;
    state.inVoice = false;
    state.myChannel = '';
    state.muted = false;
    state.userMuted = false;
    state.autoNightMuted = false;
    state.forceMuted = false;
    state.pttMode = false;
    state.pttHolding = false;
    state.peers = [];
    state.incomingInvite = null;
    state.error = '';
  }
};

export default {
  namespaced: true,
  state,
  getters,
  mutations
};
