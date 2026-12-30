// Package realtime WebRTC 多人语音房与小黑屋私聊信令中枢
//
// 职责：
//   - 管理每个房间的语音通道成员（square 大广场 + cabin-1..4 四个小黑屋）
//   - 广播全房间的实时语音占用状态（广场上可见谁在哪个小黑屋密聊）
//   - 同房间同通道内安全转发 WebRTC SDP Offer / Answer / ICE Candidate
//   - 支持说书人 / 房主全员闭麦控制，断线自动清理语音席位
package realtime

import (
	"encoding/json"
	"sort"
	"sync"
)

var validVoiceChannels = map[string]bool{
	"square":  true,
	"cabin-1": true,
	"cabin-2": true,
	"cabin-3": true,
	"cabin-4": true,
}

// VoicePeer represents one connected player currently in a voice channel.
type VoicePeer struct {
	UserID     string `json:"user_id"`
	Name       string `json:"name"`
	SeatNumber int    `json:"seat_number"`
	Channel    string `json:"channel"`
	Muted      bool   `json:"muted"`
	Speaking   bool   `json:"speaking"`
	IsDM       bool   `json:"is_dm"`
}

// VoiceStatePayload is broadcast to all room subscribers whenever voice occupancy changes.
type VoiceStatePayload struct {
	RoomID     string      `json:"room_id"`
	ForceMuted bool        `json:"force_muted"`
	Peers      []VoicePeer `json:"peers"`
}

type VoiceJoinPayload struct {
	RoomID     string `json:"room_id"`
	Channel    string `json:"channel"`
	Name       string `json:"name"`
	SeatNumber int    `json:"seat_number"`
	Muted      bool   `json:"muted"`
	IsDM       bool   `json:"is_dm"`
}

type VoiceLeavePayload struct {
	RoomID string `json:"room_id"`
}

type VoiceUpdatePayload struct {
	RoomID   string `json:"room_id"`
	Muted    *bool  `json:"muted,omitempty"`
	Speaking *bool  `json:"speaking,omitempty"`
}

type VoiceSignalPayload struct {
	RoomID     string          `json:"room_id"`
	ToUserID   string          `json:"to_user_id"`
	FromUserID string          `json:"from_user_id,omitempty"`
	Channel    string          `json:"channel,omitempty"`
	SignalType string          `json:"signal_type"` // "offer" | "answer" | "ice"
	SDP        json.RawMessage `json:"sdp,omitempty"`
	Candidate  json.RawMessage `json:"candidate,omitempty"`
}

type VoiceMuteAllPayload struct {
	RoomID string `json:"room_id"`
	Muted  bool   `json:"muted"`
}

type VoiceInvitePayload struct {
	RoomID       string `json:"room_id"`
	ToUserID     string `json:"to_user_id"`
	FromUserID   string `json:"from_user_id,omitempty"`
	FromName     string `json:"from_name,omitempty"`
	FromSeat     int    `json:"from_seat,omitempty"`
	Channel      string `json:"channel"`
}

type voiceRoom struct {
	forceMuted bool
	peers      map[string]VoicePeer     // userID -> VoicePeer
	peerSess   map[string]string        // userID -> sessionID currently holding voice
	sessions   map[string]func([]byte)  // sessionID -> non-blocking send func
	userSess   map[string]map[string]bool // userID -> set of sessionIDs in room
}

func newVoiceRoom() *voiceRoom {
	return &voiceRoom{
		peers:    make(map[string]VoicePeer),
		peerSess: make(map[string]string),
		sessions: make(map[string]func([]byte)),
		userSess: make(map[string]map[string]bool),
	}
}

// VoiceHub coordinates ephemeral WebRTC signaling & channel presence across rooms.
type VoiceHub struct {
	mu    sync.RWMutex
	rooms map[string]*voiceRoom
}

func NewVoiceHub() *VoiceHub {
	return &VoiceHub{
		rooms: make(map[string]*voiceRoom),
	}
}

func (h *VoiceHub) getOrCreateRoomLocked(roomID string) *voiceRoom {
	vr, ok := h.rooms[roomID]
	if !ok {
		vr = newVoiceRoom()
		h.rooms[roomID] = vr
	}
	return vr
}

// RegisterSession attaches a subscribed room WebSocket session so it receives voice_state updates.
func (h *VoiceHub) RegisterSession(roomID, sessionID, userID string, sendFn func([]byte)) VoiceStatePayload {
	h.mu.Lock()
	vr := h.getOrCreateRoomLocked(roomID)
	vr.sessions[sessionID] = sendFn
	if vr.userSess[userID] == nil {
		vr.userSess[userID] = make(map[string]bool)
	}
	vr.userSess[userID][sessionID] = true
	snap := buildVoiceSnapshotLocked(roomID, vr)
	h.mu.Unlock()
	return snap
}

// UnregisterSession removes a disconnected session and automatically leaves voice if that session held voice.
func (h *VoiceHub) UnregisterSession(roomID, sessionID, userID string) {
	if roomID == "" || sessionID == "" {
		return
	}
	h.mu.Lock()
	vr, ok := h.rooms[roomID]
	if !ok {
		h.mu.Unlock()
		return
	}
	delete(vr.sessions, sessionID)
	if set := vr.userSess[userID]; set != nil {
		delete(set, sessionID)
		if len(set) == 0 {
			delete(vr.userSess, userID)
		}
	}
	peerChanged := false
	if vr.peerSess[userID] == sessionID {
		delete(vr.peerSess, userID)
		delete(vr.peers, userID)
		peerChanged = true
	}
	var snap VoiceStatePayload
	var recipients []func([]byte)
	if peerChanged {
		snap = buildVoiceSnapshotLocked(roomID, vr)
		recipients = collectRecipientsLocked(vr)
	}
	if len(vr.sessions) == 0 && len(vr.peers) == 0 {
		delete(h.rooms, roomID)
	}
	h.mu.Unlock()

	if peerChanged {
		broadcastVoiceMsg(recipients, WSMessage{Type: "voice_state", Payload: mustMarshal(snap)})
	}
}

// Join places or moves userID into a voice channel (square or cabin-1..4) and broadcasts voice_state.
func (h *VoiceHub) Join(roomID, sessionID, userID string, p VoiceJoinPayload) (VoiceStatePayload, bool) {
	ch := p.Channel
	if ch == "" {
		ch = "square"
	}
	if !validVoiceChannels[ch] {
		return VoiceStatePayload{}, false
	}

	h.mu.Lock()
	vr := h.getOrCreateRoomLocked(roomID)
	muted := p.Muted
	if vr.forceMuted && !p.IsDM {
		muted = true
	}
	vr.peers[userID] = VoicePeer{
		UserID:     userID,
		Name:       p.Name,
		SeatNumber: p.SeatNumber,
		Channel:    ch,
		Muted:      muted,
		Speaking:   false,
		IsDM:       p.IsDM,
	}
	vr.peerSess[userID] = sessionID
	snap := buildVoiceSnapshotLocked(roomID, vr)
	recipients := collectRecipientsLocked(vr)
	h.mu.Unlock()

	broadcastVoiceMsg(recipients, WSMessage{Type: "voice_state", Payload: mustMarshal(snap)})
	return snap, true
}

// Leave removes userID from any voice channel in roomID and broadcasts voice_state.
func (h *VoiceHub) Leave(roomID, userID string) VoiceStatePayload {
	h.mu.Lock()
	vr, ok := h.rooms[roomID]
	if !ok {
		h.mu.Unlock()
		return VoiceStatePayload{RoomID: roomID, Peers: []VoicePeer{}}
	}
	delete(vr.peers, userID)
	delete(vr.peerSess, userID)
	snap := buildVoiceSnapshotLocked(roomID, vr)
	recipients := collectRecipientsLocked(vr)
	h.mu.Unlock()

	broadcastVoiceMsg(recipients, WSMessage{Type: "voice_state", Payload: mustMarshal(snap)})
	return snap
}

// Update refreshes a peer's muted / speaking indicator and broadcasts voice_state.
func (h *VoiceHub) Update(roomID, userID string, p VoiceUpdatePayload) {
	h.mu.Lock()
	vr, ok := h.rooms[roomID]
	if !ok {
		h.mu.Unlock()
		return
	}
	peer, exists := vr.peers[userID]
	if !exists {
		h.mu.Unlock()
		return
	}
	changed := false
	if p.Muted != nil {
		m := *p.Muted
		if vr.forceMuted && !peer.IsDM {
			m = true
		}
		if peer.Muted != m {
			peer.Muted = m
			if m {
				peer.Speaking = false
			}
			changed = true
		}
	}
	if p.Speaking != nil {
		sp := *p.Speaking && !peer.Muted
		if peer.Speaking != sp {
			peer.Speaking = sp
			changed = true
		}
	}
	if !changed {
		h.mu.Unlock()
		return
	}
	vr.peers[userID] = peer
	snap := buildVoiceSnapshotLocked(roomID, vr)
	recipients := collectRecipientsLocked(vr)
	h.mu.Unlock()

	broadcastVoiceMsg(recipients, WSMessage{Type: "voice_state", Payload: mustMarshal(snap)})
}

// SetForceMute toggles room-wide mute (Storyteller / Room Owner control) and notifies everyone.
func (h *VoiceHub) SetForceMute(roomID string, muted bool) {
	h.mu.Lock()
	vr := h.getOrCreateRoomLocked(roomID)
	vr.forceMuted = muted
	if muted {
		for uid, peer := range vr.peers {
			if !peer.IsDM {
				peer.Muted = true
				peer.Speaking = false
				vr.peers[uid] = peer
			}
		}
	}
	snap := buildVoiceSnapshotLocked(roomID, vr)
	recipients := collectRecipientsLocked(vr)
	h.mu.Unlock()

	broadcastVoiceMsg(recipients, WSMessage{Type: "voice_mute_all", Payload: mustMarshal(VoiceMuteAllPayload{RoomID: roomID, Muted: muted})})
	broadcastVoiceMsg(recipients, WSMessage{Type: "voice_state", Payload: mustMarshal(snap)})
}

// RelaySignal forwards a WebRTC SDP offer/answer or ICE candidate to a peer in the same room & voice channel.
func (h *VoiceHub) RelaySignal(roomID, fromUserID string, sig VoiceSignalPayload) bool {
	if sig.ToUserID == "" || sig.ToUserID == fromUserID {
		return false
	}
	switch sig.SignalType {
	case "offer", "answer", "ice":
	default:
		return false
	}
	if len(sig.SDP) > 32*1024 || len(sig.Candidate) > 4*1024 {
		return false
	}
	h.mu.RLock()
	vr, ok := h.rooms[roomID]
	if !ok {
		h.mu.RUnlock()
		return false
	}
	fromPeer, okFrom := vr.peers[fromUserID]
	toPeer, okTo := vr.peers[sig.ToUserID]
	if !okFrom || !okTo || fromPeer.Channel != toPeer.Channel {
		h.mu.RUnlock()
		return false
	}
	targetSessID := vr.peerSess[sig.ToUserID]
	sendFn := vr.sessions[targetSessID]
	channel := fromPeer.Channel
	h.mu.RUnlock()

	if sendFn == nil {
		return false
	}
	out := VoiceSignalPayload{
		RoomID:     roomID,
		FromUserID: fromUserID,
		ToUserID:   sig.ToUserID,
		Channel:    channel,
		SignalType: sig.SignalType,
		SDP:        sig.SDP,
		Candidate:  sig.Candidate,
	}
	b, err := json.Marshal(WSMessage{Type: "voice_signal", Payload: mustMarshal(out)})
	if err != nil {
		return false
	}
	sendFn(b)
	return true
}

// SendInvite delivers a one-click Small Dark Room (cabin) invitation to target user's WS sessions.
func (h *VoiceHub) SendInvite(roomID, fromUserID string, inv VoiceInvitePayload) bool {
	if inv.ToUserID == "" || inv.ToUserID == fromUserID || !validVoiceChannels[inv.Channel] {
		return false
	}
	h.mu.RLock()
	vr, ok := h.rooms[roomID]
	if !ok {
		h.mu.RUnlock()
		return false
	}
	var targets []func([]byte)
	for sessID := range vr.userSess[inv.ToUserID] {
		if fn := vr.sessions[sessID]; fn != nil {
			targets = append(targets, fn)
		}
	}
	h.mu.RUnlock()
	if len(targets) == 0 {
		return false
	}
	out := VoiceInvitePayload{
		RoomID:     roomID,
		ToUserID:   inv.ToUserID,
		FromUserID: fromUserID,
		FromName:   inv.FromName,
		FromSeat:   inv.FromSeat,
		Channel:    inv.Channel,
	}
	broadcastVoiceMsg(targets, WSMessage{Type: "voice_invite", Payload: mustMarshal(out)})
	return true
}

func buildVoiceSnapshotLocked(roomID string, vr *voiceRoom) VoiceStatePayload {
	peers := make([]VoicePeer, 0, len(vr.peers))
	for _, p := range vr.peers {
		peers = append(peers, p)
	}
	sort.Slice(peers, func(i, j int) bool {
		if peers[i].Channel != peers[j].Channel {
			return peers[i].Channel < peers[j].Channel
		}
		if peers[i].SeatNumber != peers[j].SeatNumber {
			return peers[i].SeatNumber < peers[j].SeatNumber
		}
		return peers[i].UserID < peers[j].UserID
	})
	return VoiceStatePayload{
		RoomID:     roomID,
		ForceMuted: vr.forceMuted,
		Peers:      peers,
	}
}

func collectRecipientsLocked(vr *voiceRoom) []func([]byte) {
	out := make([]func([]byte), 0, len(vr.sessions))
	for _, fn := range vr.sessions {
		if fn != nil {
			out = append(out, fn)
		}
	}
	return out
}

func broadcastVoiceMsg(recipients []func([]byte), msg WSMessage) {
	if len(recipients) == 0 {
		return
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return
	}
	for _, fn := range recipients {
		fn(b)
	}
}
