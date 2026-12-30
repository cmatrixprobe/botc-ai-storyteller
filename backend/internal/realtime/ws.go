// Package realtime WebSocket 服务器，管理连接、订阅、事件推送与命令转发
//
// [IN]  internal/auth（JWT 连接认证）
// [IN]  internal/observability（连接与延迟指标）
// [IN]  internal/projection（事件可见性过滤）
// [IN]  internal/room（房间订阅与命令分发）
// [IN]  internal/store（历史事件加载）
// [IN]  internal/types（Viewer 与 ProjectedEvent）
// [OUT] api（WebSocket 路由注册）
// [POS] 实时通信层，WebSocket 长连接处理事件推送与命令接收
package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/projection"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/room"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type WSMessage struct {
	Type      string          `json:"type"`
	RequestID string          `json:"request_id,omitempty"`
	Payload   json.RawMessage `json:"payload"`
}

type SubscribePayload struct {
	RoomID  string `json:"room_id"`
	LastSeq int64  `json:"last_seq"`
}

type CommandPayload struct {
	CommandID      string          `json:"command_id"`
	IdempotencyKey string          `json:"idempotency_key"`
	RoomID         string          `json:"room_id"`
	Type           string          `json:"type"`
	LastSeenSeq    int64           `json:"last_seen_seq"`
	Data           json.RawMessage `json:"data"`
}

const (
	wsReadWait       = 45 * time.Second
	wsPingPeriod     = 15 * time.Second
	wsWriteWait      = 15 * time.Second
	wsEnqueueTimeout = 2 * time.Second
	wsSendBufSize    = 512
	wsWorkBufSize    = 64
	wsHistoryBatch   = 200
	wsMaxMessageSize = 64 * 1024
)

// isMatchScopedEvent returns true for gameplay/phase/chat events belonging to a single match
// that should not be replayed from earlier finished games before the latest room.reset.
func isMatchScopedEvent(eventType string) bool {
	switch eventType {
	case "game.started", "phase.first_night", "phase.night", "phase.day", "phase.nomination",
		"nomination.created", "defense.progress", "defense.ended", "vote.cast",
		"nomination.resolved", "execution.resolved", "player.died", "player.executed",
		"player.revived", "role.assigned", "role.changed", "bluffs.assigned",
		"team.recognition", "night.action.prompt", "night.action.completed", "night.info",
		"game.ended", "game.recap", "slayer.shot", "time.extended", "timer.set",
		"reminder.added", "player.alignment.changed", "public.chat", "whisper.sent",
		"evil_team.chat":
		return true
	default:
		return false
	}
}

type WSServer struct {
	upgrader       websocket.Upgrader
	jwt            *auth.JWTManager
	store          *store.Store
	roomMgr        *room.RoomManager
	logger         *zap.Logger
	metrics        *observability.Metrics
	voiceHub       *VoiceHub
	allowedOrigins []string
	dispatchHook   func(ra *room.RoomActor, cmd types.CommandEnvelope) room.CommandResponse
	sessionsMu     sync.Mutex
	sessions       map[string]*Session
}

func NewWSServer(jwt *auth.JWTManager, st *store.Store, roomMgr *room.RoomManager, logger *zap.Logger, metrics *observability.Metrics) *WSServer {
	ws := &WSServer{
		jwt:      jwt,
		store:    st,
		roomMgr:  roomMgr,
		logger:   logger,
		metrics:  metrics,
		voiceHub: NewVoiceHub(),
		sessions: make(map[string]*Session),
	}
	ws.upgrader = websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     ws.checkOrigin,
	}
	return ws
}

// SetAllowedOrigins restricts WebSocket origin checks to the provided allowlist.
func (ws *WSServer) SetAllowedOrigins(origins []string) {
	ws.allowedOrigins = origins
}

func originMatchesHost(origin, candidateHost string) bool {
	host := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
	if idx := strings.IndexByte(host, '/'); idx >= 0 {
		host = host[:idx]
	}
	host = strings.TrimSpace(host)
	cand := strings.TrimSpace(candidateHost)
	if host == "" || cand == "" {
		return false
	}
	if strings.EqualFold(host, cand) {
		return true
	}
	strip := func(h string) string {
		if strings.HasPrefix(h, "[") {
			if end := strings.IndexByte(h, ']'); end >= 0 {
				return h[:end+1]
			}
			return h
		}
		if idx := strings.LastIndexByte(h, ':'); idx >= 0 {
			return h[:idx]
		}
		return h
	}
	return strings.EqualFold(strip(host), strip(cand))
}

func firstForwardedHost(raw string) string {
	if idx := strings.IndexByte(raw, ','); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimSpace(raw)
}

func (ws *WSServer) checkOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// Non-browser clients (Android WebView/native/tests) omit Origin.
		return true
	}
	if len(ws.allowedOrigins) > 0 {
		for _, allowed := range ws.allowedOrigins {
			if allowed == "*" || strings.EqualFold(allowed, origin) {
				return true
			}
		}
		return false
	}
	if originMatchesHost(origin, r.Host) {
		return true
	}
	if fwdHost := firstForwardedHost(r.Header.Get("X-Forwarded-Host")); fwdHost != "" {
		return originMatchesHost(origin, fwdHost)
	}
	return false
}

// Close terminates all active WebSocket sessions cleanly during server shutdown.
func (ws *WSServer) Close() {
	ws.sessionsMu.Lock()
	active := make([]*Session, 0, len(ws.sessions))
	for _, s := range ws.sessions {
		active = append(active, s)
	}
	ws.sessions = make(map[string]*Session)
	ws.sessionsMu.Unlock()
	for _, s := range active {
		s.closeSession()
	}
}

func (ws *WSServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var claims *auth.Claims
	if token := strings.TrimSpace(r.URL.Query().Get("token")); token != "" {
		parsed, err := ws.jwt.Parse(token)
		if err != nil || parsed == nil || auth.IsReservedUserID(parsed.UserID) {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		claims = parsed
	}
	conn, err := ws.upgrader.Upgrade(w, r, nil)
	if err != nil {
		ws.logger.Warn("upgrade failed", zap.Error(err))
		return
	}
	conn.SetReadLimit(wsMaxMessageSize)

	// Support first-frame authentication when ?token= is omitted so JWTs stay out of proxy URL logs.
	if claims == nil {
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, data, readErr := conn.ReadMessage()
		if readErr != nil {
			_ = conn.Close()
			return
		}
		var authFrame struct {
			Type  string `json:"type"`
			Token string `json:"token"`
		}
		if err := json.Unmarshal(data, &authFrame); err != nil || authFrame.Type != "auth" || strings.TrimSpace(authFrame.Token) == "" {
			_ = conn.WriteJSON(WSMessage{Type: "error", Payload: json.RawMessage(`{"code":"unauthorized","message":"auth frame required"}`)})
			_ = conn.Close()
			return
		}
		parsed, err := ws.jwt.Parse(strings.TrimSpace(authFrame.Token))
		if err != nil || parsed == nil || auth.IsReservedUserID(parsed.UserID) {
			_ = conn.WriteJSON(WSMessage{Type: "error", Payload: json.RawMessage(`{"code":"unauthorized","message":"invalid token"}`)})
			_ = conn.Close()
			return
		}
		claims = parsed
		_ = conn.WriteJSON(WSMessage{Type: "auth_ok", Payload: json.RawMessage(`{}`)})
	}

	sessionID := uuid.NewString()
	session := &Session{
		id:           sessionID,
		userID:       claims.UserID,
		scope:        claims.Scope,
		scopedRoomID: claims.RoomID,
		conn:         conn,
		store:        ws.store,
		roomMgr:      ws.roomMgr,
		logger:       ws.logger.With(zap.String("session_id", sessionID), zap.String("user_id", claims.UserID)),
		metrics:      ws.metrics,
		voiceHub:     ws.voiceHub,
		dispatchHook: ws.dispatchHook,
		send:         make(chan []byte, wsSendBufSize),
		workCh:       make(chan WSMessage, wsWorkBufSize),
		done:         make(chan struct{}),
		limiter:      NewTokenBucket(50, 20),
	}
	ws.sessionsMu.Lock()
	ws.sessions[sessionID] = session
	ws.sessionsMu.Unlock()
	defer func() {
		ws.sessionsMu.Lock()
		delete(ws.sessions, sessionID)
		ws.sessionsMu.Unlock()
	}()

	ws.metrics.ActiveConnections.Inc()
	go session.writePump()
	go session.workPump()
	session.readPump()
	ws.metrics.ActiveConnections.Dec()
}

type Session struct {
	id           string
	userID       string
	scope        string
	scopedRoomID string
	conn         *websocket.Conn
	store        *store.Store
	roomMgr      *room.RoomManager
	logger       *zap.Logger
	metrics      *observability.Metrics
	voiceHub     *VoiceHub
	dispatchHook func(ra *room.RoomActor, cmd types.CommandEnvelope) room.CommandResponse
	send         chan []byte
	workCh       chan WSMessage
	done         chan struct{}
	closeOnce    sync.Once
	subMu        sync.RWMutex
	closed       bool
	subRoom      string
	subID        string
	limiter      *TokenBucket
}

// closeSession idempotently signals all session goroutines to exit and closes the socket.
// Never closes s.send directly so concurrent broadcasters can never panic on send-to-closed-channel.
func (s *Session) closeSession() {
	s.closeOnce.Do(func() {
		s.subMu.Lock()
		s.closed = true
		s.subMu.Unlock()
		close(s.done)
		_ = s.conn.Close()
	})
}

func (s *Session) isClosed() bool {
	s.subMu.RLock()
	defer s.subMu.RUnlock()
	return s.closed
}

func (s *Session) detachSubscription() {
	s.subMu.Lock()
	s.closed = true
	subRoom, subID := s.subRoom, s.subID
	s.subRoom = ""
	s.subID = ""
	s.subMu.Unlock()
	if subRoom != "" && s.voiceHub != nil {
		s.voiceHub.UnregisterSession(subRoom, s.id, s.userID)
	}
	if subID != "" && subRoom != "" {
		if ra := s.roomMgr.Get(subRoom); ra != nil {
			ra.Unsubscribe(subID)
		}
	}
}

func (s *Session) getSubscription() (roomID, subID string) {
	s.subMu.RLock()
	defer s.subMu.RUnlock()
	return s.subRoom, s.subID
}

func (s *Session) setSubscriptionIfOpen(roomID, subID string) (oldRoom, oldSubID string, ok bool) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	if s.closed {
		return "", "", false
	}
	oldRoom, oldSubID = s.subRoom, s.subID
	s.subRoom = roomID
	s.subID = subID
	return oldRoom, oldSubID, true
}

// enqueue pushes an outbound frame onto s.send with done-guard and bounded timeout
// so slow/stalled clients can never deadlock readPump or workPump.
func (s *Session) enqueue(b []byte) bool {
	select {
	case <-s.done:
		return false
	case s.send <- b:
		return true
	default:
	}
	timer := time.NewTimer(wsEnqueueTimeout)
	defer timer.Stop()
	select {
	case <-s.done:
		return false
	case s.send <- b:
		return true
	case <-timer.C:
		s.logger.Warn("ws send buffer full, closing slow session")
		s.closeSession()
		return false
	}
}

// enqueueNonBlocking is used by room/voice broadcasters so a slow client never stalls RoomActor.
func (s *Session) enqueueNonBlocking(b []byte) bool {
	select {
	case <-s.done:
		return false
	case s.send <- b:
		return true
	default:
		s.logger.Warn("ws broadcast buffer overflow, closing slow session")
		s.closeSession()
		return false
	}
}

func (s *Session) readPump() {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("ws readPump panic recovered", zap.Any("panic", r))
		}
		s.closeSession()
		s.detachSubscription()
	}()
	_ = s.conn.SetReadDeadline(time.Now().Add(wsReadWait))
	s.conn.SetPongHandler(func(string) error {
		_ = s.conn.SetReadDeadline(time.Now().Add(wsReadWait))
		return nil
	})
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			break
		}
		_ = s.conn.SetReadDeadline(time.Now().Add(wsReadWait))
		if !s.limiter.Allow() {
			s.sendError("", "rate_limited", "too many requests")
			continue
		}
		var msg WSMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			s.sendError("", "bad_request", "invalid json")
			continue
		}
		// Respond to application-level ping immediately in readPump so slow LLM/RoomActor
		// commands in workPump never starve heartbeats!
		if msg.Type == "ping" {
			pongPayload := msg.Payload
			if len(pongPayload) == 0 {
				pongPayload = json.RawMessage("{}")
			}
			s.sendRaw(WSMessage{Type: "pong", RequestID: msg.RequestID, Payload: pongPayload})
			continue
		}
		select {
		case <-s.done:
			return
		case s.workCh <- msg:
		default:
			s.sendError(msg.RequestID, "overloaded", "too many pending commands")
		}
	}
}

// workPump executes subscribe, command, and voice messages sequentially per client
// while keeping readPump free to service pings and WebSocket control frames.
func (s *Session) workPump() {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("ws workPump panic recovered", zap.Any("panic", r))
		}
		s.closeSession()
	}()
	for {
		select {
		case <-s.done:
			return
		case msg := <-s.workCh:
			s.handleMessage(msg)
		}
	}
}

// writePump is the ONLY goroutine permitted to write to s.conn.
func (s *Session) writePump() {
	ticker := time.NewTicker(wsPingPeriod)
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("ws writePump panic recovered", zap.Any("panic", r))
		}
		ticker.Stop()
		s.closeSession()
	}()
	for {
		select {
		case <-s.done:
			return
		case data := <-s.send:
			_ = s.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := s.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		case <-ticker.C:
			_ = s.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := s.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (s *Session) handleMessage(msg WSMessage) {
	switch msg.Type {
	case "ping":
		// FIX-10: Echo back the client's payload (contains timestamp for latency calculation)
		pongPayload := msg.Payload
		if len(pongPayload) == 0 {
			pongPayload = json.RawMessage("{}")
		}
		s.sendRaw(WSMessage{Type: "pong", RequestID: msg.RequestID, Payload: pongPayload})
	case "subscribe":
		var payload SubscribePayload
		if err := json.Unmarshal(msg.Payload, &payload); err != nil {
			s.sendError(msg.RequestID, "bad_request", "invalid subscribe payload")
			return
		}
		s.handleSubscribe(msg.RequestID, payload)
	case "command":
		var payload CommandPayload
		if err := json.Unmarshal(msg.Payload, &payload); err != nil {
			s.sendError(msg.RequestID, "bad_request", "invalid command payload")
			return
		}
		s.handleCommand(msg.RequestID, payload)
	case "voice_join":
		var payload VoiceJoinPayload
		if err := json.Unmarshal(msg.Payload, &payload); err != nil {
			s.sendError(msg.RequestID, "bad_request", "invalid voice_join payload")
			return
		}
		s.handleVoiceJoin(msg.RequestID, payload)
	case "voice_leave":
		var payload VoiceLeavePayload
		_ = json.Unmarshal(msg.Payload, &payload)
		s.handleVoiceLeave(payload)
	case "voice_update":
		var payload VoiceUpdatePayload
		if err := json.Unmarshal(msg.Payload, &payload); err == nil {
			s.handleVoiceUpdate(payload)
		}
	case "voice_signal":
		var payload VoiceSignalPayload
		if err := json.Unmarshal(msg.Payload, &payload); err == nil {
			s.handleVoiceSignal(payload)
		}
	case "voice_mute_all":
		var payload VoiceMuteAllPayload
		if err := json.Unmarshal(msg.Payload, &payload); err == nil {
			s.handleVoiceMuteAll(msg.RequestID, payload)
		}
	case "voice_invite":
		var payload VoiceInvitePayload
		if err := json.Unmarshal(msg.Payload, &payload); err == nil {
			s.handleVoiceInvite(payload)
		}
	default:
		s.sendError(msg.RequestID, "bad_request", "unknown message type")
	}
}

func (s *Session) handleSubscribe(reqID string, payload SubscribePayload) {
	if s.isClosed() {
		return
	}
	if s.scope == "invite" && payload.RoomID != s.scopedRoomID {
		s.sendError(reqID, "forbidden", "invite token scoped to another room")
		return
	}
	ctx := context.Background()
	ok, _, err := s.store.IsMember(ctx, payload.RoomID, s.userID)
	if err != nil || !ok {
		s.sendError(reqID, "forbidden", "not a member of room")
		return
	}
	if s.isClosed() {
		return
	}
	ra, err := s.roomMgr.GetOrCreate(ctx, payload.RoomID)
	if err != nil {
		s.sendError(reqID, "internal", "cannot load room")
		return
	}
	oldRoom, oldSubID, open := s.setSubscriptionIfOpen(payload.RoomID, s.id)
	if !open {
		return
	}
	if oldRoom != "" && oldSubID != "" && oldRoom != payload.RoomID {
		if s.voiceHub != nil {
			s.voiceHub.UnregisterSession(oldRoom, s.id, s.userID)
		}
		if oldRA := s.roomMgr.Get(oldRoom); oldRA != nil {
			oldRA.Unsubscribe(oldSubID)
		}
	}
	viewer := projection.ViewerForState(ra.GetState(), s.userID)
	ra.Subscribe(s.id, &room.Subscriber{
		UserID: s.userID,
		IsDM:   viewer.IsDM,
		Send: func(pe types.ProjectedEvent) {
			b, _ := json.Marshal(WSMessage{Type: "event", Payload: mustMarshal(pe)})
			s.enqueueNonBlocking(b)
		},
	})
	if s.isClosed() {
		ra.Unsubscribe(s.id)
		return
	}
	baseState, err := s.rebuildRoomState(ctx, payload.RoomID, payload.LastSeq)
	if err != nil {
		s.sendError(reqID, "internal", "cannot rebuild room state")
		return
	}
	// Paginate historical catch-up cleanly across >200 event games without ever blocking on dead clients.
	// When LastSeq == 0:
	//   - Skip all match-scoped events from earlier finished matches before the latest room.reset
	//     (so rejoining a rematch room never replays old game.ended / deaths / night logs!).
	//   - Scope chat replay to the latest match boundary (room.reset or game.started).
	afterSeq := payload.LastSeq
	var replayEvents []types.Event
	lastResetSeq := int64(0)
	lastMatchBoundarySeq := int64(0)
	for {
		batch, err := s.store.LoadEventsAfter(ctx, payload.RoomID, afterSeq, wsHistoryBatch)
		if err != nil {
			s.sendError(reqID, "internal", "cannot load room events")
			return
		}
		if len(batch) == 0 {
			break
		}
		if payload.LastSeq == 0 {
			for _, e := range batch {
				if e.EventType == "room.reset" {
					lastResetSeq = e.Seq
					lastMatchBoundarySeq = e.Seq
				} else if e.EventType == "game.started" {
					lastMatchBoundarySeq = e.Seq
				}
			}
		}
		replayEvents = append(replayEvents, storedEventsToEvents(batch)...)
		afterSeq = batch[len(batch)-1].Seq
		if len(batch) < wsHistoryBatch {
			break
		}
	}
	replay := projection.NewEventReplay(baseState, s.userID, replayEvents)
	for _, event := range replayEvents {
		pe := replay.Project(event)
		if pe == nil || skipReplayEvent(*pe, lastResetSeq, lastMatchBoundarySeq) {
			continue
		}
		b, _ := json.Marshal(WSMessage{Type: "event", Payload: mustMarshal(pe)})
		if !s.enqueue(b) {
			return
		}
		s.metrics.ResyncEvents.Inc()
	}
	if !s.sendRaw(WSMessage{Type: "subscribed", RequestID: reqID, Payload: json.RawMessage(`{"status":"ok"}`)}) {
		return
	}
	if s.voiceHub != nil {
		if s.isClosed() {
			return
		}
		snap := s.voiceHub.RegisterSession(payload.RoomID, s.id, s.userID, func(b []byte) {
			s.enqueueNonBlocking(b)
		})
		if s.isClosed() {
			s.voiceHub.UnregisterSession(payload.RoomID, s.id, s.userID)
			return
		}
		s.sendRaw(WSMessage{Type: "voice_state", Payload: mustMarshal(snap)})
	}
}

func skipReplayEvent(pe types.ProjectedEvent, lastResetSeq, lastMatchBoundarySeq int64) bool {
	if lastResetSeq > 0 && pe.Seq <= lastResetSeq && (isMatchScopedEvent(pe.EventType) || pe.EventType == "room.reset") {
		return true
	}
	return lastMatchBoundarySeq > 0 && pe.Seq < lastMatchBoundarySeq &&
		(pe.EventType == "public.chat" || pe.EventType == "whisper.sent" || pe.EventType == "evil_team.chat")
}

func (s *Session) handleVoiceJoin(reqID string, payload VoiceJoinPayload) {
	if s.isClosed() {
		return
	}
	subRoom, _ := s.getSubscription()
	roomID := payload.RoomID
	if roomID == "" {
		roomID = subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != subRoom {
		s.sendError(reqID, "forbidden", "subscribe to room before joining voice")
		return
	}
	// Enforce authoritative identity & block unseated spectators from private cabin voice channels.
	seated := false
	if ra := s.roomMgr.Get(roomID); ra != nil {
		st := ra.GetState()
		if p, ok := st.Players[s.userID]; ok {
			seated = true
			payload.Name = p.Name
			payload.SeatNumber = p.SeatNumber
			payload.IsDM = p.IsDM
		}
	}
	if !seated {
		if strings.HasPrefix(payload.Channel, "cabin") {
			s.sendError(reqID, "forbidden", "only seated players or DM can join private voice cabins")
			return
		}
		payload.IsDM = false
		payload.SeatNumber = 0
		if len([]rune(payload.Name)) > 20 {
			payload.Name = string([]rune(payload.Name)[:20])
		}
	}
	if _, ok := s.voiceHub.Join(roomID, s.id, s.userID, payload); !ok {
		s.sendError(reqID, "bad_request", "invalid voice channel")
		return
	}
	if s.isClosed() {
		s.voiceHub.UnregisterSession(roomID, s.id, s.userID)
	}
}

func (s *Session) handleVoiceLeave(payload VoiceLeavePayload) {
	subRoom, _ := s.getSubscription()
	roomID := payload.RoomID
	if roomID == "" {
		roomID = subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != subRoom {
		return
	}
	s.voiceHub.Leave(roomID, s.userID)
}

func (s *Session) handleVoiceUpdate(payload VoiceUpdatePayload) {
	subRoom, _ := s.getSubscription()
	roomID := payload.RoomID
	if roomID == "" {
		roomID = subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != subRoom {
		return
	}
	s.voiceHub.Update(roomID, s.userID, payload)
}

func (s *Session) handleVoiceSignal(payload VoiceSignalPayload) {
	subRoom, _ := s.getSubscription()
	roomID := payload.RoomID
	if roomID == "" {
		roomID = subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != subRoom {
		return
	}
	s.voiceHub.RelaySignal(roomID, s.userID, payload)
}

func (s *Session) handleVoiceMuteAll(reqID string, payload VoiceMuteAllPayload) {
	subRoom, _ := s.getSubscription()
	roomID := payload.RoomID
	if roomID == "" {
		roomID = subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != subRoom {
		return
	}
	ra := s.roomMgr.Get(roomID)
	if ra == nil {
		return
	}
	st := ra.GetState()
	isOwner := st.OwnerID == s.userID
	isDM := st.Players[s.userID].IsDM
	if !isOwner && !isDM {
		s.sendError(reqID, "forbidden", "only room owner or DM can mute all")
		return
	}
	s.voiceHub.SetForceMute(roomID, payload.Muted)
}

func (s *Session) handleVoiceInvite(payload VoiceInvitePayload) {
	subRoom, _ := s.getSubscription()
	roomID := payload.RoomID
	if roomID == "" {
		roomID = subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != subRoom {
		return
	}
	if ra := s.roomMgr.Get(roomID); ra != nil {
		st := ra.GetState()
		if p, ok := st.Players[s.userID]; ok {
			payload.FromName = p.Name
			payload.FromSeat = p.SeatNumber
		} else {
			payload.FromSeat = 0
		}
	}
	s.voiceHub.SendInvite(roomID, s.userID, payload)
}

func (s *Session) handleCommand(reqID string, payload CommandPayload) {
	ctx := context.Background()
	ok, _, err := s.store.IsMember(ctx, payload.RoomID, s.userID)
	if err != nil || !ok {
		s.sendError(reqID, "forbidden", "not a member")
		return
	}
	ra, err := s.roomMgr.GetOrCreate(ctx, payload.RoomID)
	if err != nil {
		s.sendError(reqID, "internal", "cannot load room")
		return
	}
	commandID := payload.CommandID
	if commandID == "" {
		commandID = uuid.NewString()
	}
	idempotencyKey := payload.IdempotencyKey
	if idempotencyKey == "" {
		idempotencyKey = commandID
	}
	cmd := types.CommandEnvelope{
		CommandID:      commandID,
		IdempotencyKey: idempotencyKey,
		RoomID:         payload.RoomID,
		Type:           payload.Type,
		LastSeenSeq:    payload.LastSeenSeq,
		ActorUserID:    s.userID,
		Payload:        payload.Data,
	}
	var resp room.CommandResponse
	if s.dispatchHook != nil {
		resp = s.dispatchHook(ra, cmd)
	} else {
		resp = ra.Dispatch(cmd)
	}
	if resp.Err != nil {
		s.sendCommandResult(reqID, &types.CommandResult{CommandID: commandID, Status: "rejected", Reason: resp.Err.Error()})
		return
	}
	s.sendCommandResult(reqID, resp.Result)
}

func (s *Session) sendError(reqID, code, message string) {
	payload := map[string]string{"code": code, "message": message}
	b, _ := json.Marshal(WSMessage{Type: "error", RequestID: reqID, Payload: mustMarshal(payload)})
	s.enqueue(b)
}

func (s *Session) sendCommandResult(reqID string, res *types.CommandResult) {
	b, _ := json.Marshal(WSMessage{Type: "command_result", RequestID: reqID, Payload: mustMarshal(res)})
	s.enqueue(b)
}

func (s *Session) sendRaw(msg WSMessage) bool {
	b, _ := json.Marshal(msg)
	return s.enqueue(b)
}

func mustMarshal(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func (s *Session) rebuildRoomState(ctx context.Context, roomID string, toSeq int64) (engine.State, error) {
	state := engine.NewState(roomID)
	if toSeq <= 0 {
		return state, nil
	}
	events, err := s.store.LoadEventsUpTo(ctx, roomID, toSeq)
	if err != nil {
		return engine.State{}, err
	}

	for _, e := range events {
		var payload map[string]string
		_ = json.Unmarshal([]byte(e.PayloadJSON), &payload)
		state.Reduce(engine.EventPayload{
			Seq:     e.Seq,
			Type:    e.EventType,
			Actor:   e.ActorUserID,
			Payload: payload,
		})
	}

	return state, nil
}

func storedEventsToEvents(events []store.StoredEvent) []types.Event {
	res := make([]types.Event, 0, len(events))
	for _, e := range events {
		res = append(res, types.Event{
			RoomID:            e.RoomID,
			Seq:               e.Seq,
			EventID:           e.EventID,
			EventType:         e.EventType,
			ActorUserID:       e.ActorUserID,
			CausationCommand:  e.CausationCommand,
			Payload:           json.RawMessage(e.PayloadJSON),
			ServerTimestampMs: e.ServerTime.UnixMilli(),
		})
	}
	return res
}

type TokenBucket struct {
	mu       sync.Mutex
	tokens   float64
	capacity float64
	rate     float64
	lastTime time.Time
}

func NewTokenBucket(capacity, rate float64) *TokenBucket {
	return &TokenBucket{tokens: capacity, capacity: capacity, rate: rate, lastTime: time.Now()}
}

func (tb *TokenBucket) Allow() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(tb.lastTime).Seconds()
	tb.tokens += elapsed * tb.rate
	if tb.tokens > tb.capacity {
		tb.tokens = tb.capacity
	}
	tb.lastTime = now
	if tb.tokens >= 1 {
		tb.tokens--
		return true
	}
	return false
}
