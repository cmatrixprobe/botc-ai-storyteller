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

type WSServer struct {
	upgrader websocket.Upgrader
	jwt      *auth.JWTManager
	store    *store.Store
	roomMgr  *room.RoomManager
	logger   *zap.Logger
	metrics  *observability.Metrics
	voiceHub *VoiceHub
}

func NewWSServer(jwt *auth.JWTManager, st *store.Store, roomMgr *room.RoomManager, logger *zap.Logger, metrics *observability.Metrics) *WSServer {
	return &WSServer{
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
		jwt:      jwt,
		store:    st,
		roomMgr:  roomMgr,
		logger:   logger,
		metrics:  metrics,
		voiceHub: NewVoiceHub(),
	}
}

func (ws *WSServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, "missing token", http.StatusUnauthorized)
		return
	}
	claims, err := ws.jwt.Parse(token)
	if err != nil {
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return
	}
	conn, err := ws.upgrader.Upgrade(w, r, nil)
	if err != nil {
		ws.logger.Warn("upgrade failed", zap.Error(err))
		return
	}
	sessionID := uuid.NewString()
	session := &Session{
		id:       sessionID,
		userID:   claims.UserID,
		conn:     conn,
		store:    ws.store,
		roomMgr:  ws.roomMgr,
		logger:   ws.logger.With(zap.String("session_id", sessionID), zap.String("user_id", claims.UserID)), // FIX-11: Use same session ID
		metrics:  ws.metrics,
		voiceHub: ws.voiceHub,
		send:     make(chan []byte, 128),
		limiter:  NewTokenBucket(50, 20),
	}
	ws.metrics.ActiveConnections.Inc()
	go session.writePump()
	session.readPump()
	ws.metrics.ActiveConnections.Dec()
}

type Session struct {
	id       string
	userID   string
	conn     *websocket.Conn
	store    *store.Store
	roomMgr  *room.RoomManager
	logger   *zap.Logger
	metrics  *observability.Metrics
	voiceHub *VoiceHub
	send     chan []byte
	subRoom  string
	subID    string
	limiter  *TokenBucket
	mu       sync.Mutex
}

func (s *Session) readPump() {
	defer func() {
		if s.subRoom != "" && s.voiceHub != nil {
			s.voiceHub.UnregisterSession(s.subRoom, s.id, s.userID)
		}
		if s.subID != "" {
			ra, _ := s.roomMgr.GetOrCreate(context.Background(), s.subRoom)
			if ra != nil {
				ra.Unsubscribe(s.subID)
			}
		}
		s.conn.Close()
	}()
	s.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	s.conn.SetPongHandler(func(string) error {
		s.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			break
		}
		s.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		if !s.limiter.Allow() {
			s.sendError("", "rate_limited", "too many requests")
			continue
		}
		var msg WSMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			s.sendError("", "bad_request", "invalid json")
			continue
		}
		s.handleMessage(msg)
	}
}

func (s *Session) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		s.conn.Close()
	}()
	for {
		select {
		case data, ok := <-s.send:
			if !ok {
				return
			}
			s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := s.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		case <-ticker.C:
			s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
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
	ctx := context.Background()
	ok, _, err := s.store.IsMember(ctx, payload.RoomID, s.userID)
	if err != nil || !ok {
		s.sendError(reqID, "forbidden", "not a member of room")
		return
	}
	ra, err := s.roomMgr.GetOrCreate(ctx, payload.RoomID)
	if err != nil {
		s.sendError(reqID, "internal", "cannot load room")
		return
	}
	s.subRoom = payload.RoomID
	s.subID = s.id
	viewer := projection.ViewerForState(ra.GetState(), s.userID)
	ra.Subscribe(s.subID, &room.Subscriber{
		UserID: s.userID,
		IsDM:   viewer.IsDM,
		Send: func(pe types.ProjectedEvent) {
			b, _ := json.Marshal(WSMessage{Type: "event", Payload: mustMarshal(pe)})
			select {
			case s.send <- b:
			default:
			}
		},
	})
	baseState, err := s.rebuildRoomState(ctx, payload.RoomID, payload.LastSeq)
	if err != nil {
		s.sendError(reqID, "internal", "cannot rebuild room state")
		return
	}
	events, err := s.store.LoadEventsAfter(ctx, payload.RoomID, payload.LastSeq, 200)
	if err != nil {
		s.sendError(reqID, "internal", "cannot load room events")
		return
	}
	for _, pe := range projection.ProjectEventStream(baseState, storedEventsToEvents(events), s.userID) {
		b, _ := json.Marshal(WSMessage{Type: "event", Payload: mustMarshal(pe)})
		s.send <- b
		s.metrics.ResyncEvents.Inc()
	}
	s.sendRaw(WSMessage{Type: "subscribed", RequestID: reqID, Payload: json.RawMessage(`{"status":"ok"}`)})
	if s.voiceHub != nil {
		snap := s.voiceHub.RegisterSession(payload.RoomID, s.id, s.userID, func(b []byte) {
			select {
			case s.send <- b:
			default:
			}
		})
		s.sendRaw(WSMessage{Type: "voice_state", Payload: mustMarshal(snap)})
	}
}

func (s *Session) handleVoiceJoin(reqID string, payload VoiceJoinPayload) {
	roomID := payload.RoomID
	if roomID == "" {
		roomID = s.subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != s.subRoom {
		s.sendError(reqID, "forbidden", "subscribe to room before joining voice")
		return
	}
	// Enrich name / seat / is_dm from authoritative room state when available
	if ra, err := s.roomMgr.GetOrCreate(context.Background(), roomID); err == nil && ra != nil {
		st := ra.GetState()
		if p, ok := st.Players[s.userID]; ok {
			if payload.Name == "" {
				payload.Name = p.Name
			}
			payload.SeatNumber = p.SeatNumber
			payload.IsDM = p.IsDM
		}
	}
	if _, ok := s.voiceHub.Join(roomID, s.id, s.userID, payload); !ok {
		s.sendError(reqID, "bad_request", "invalid voice channel")
	}
}

func (s *Session) handleVoiceLeave(payload VoiceLeavePayload) {
	roomID := payload.RoomID
	if roomID == "" {
		roomID = s.subRoom
	}
	if roomID == "" || s.voiceHub == nil {
		return
	}
	s.voiceHub.Leave(roomID, s.userID)
}

func (s *Session) handleVoiceUpdate(payload VoiceUpdatePayload) {
	roomID := payload.RoomID
	if roomID == "" {
		roomID = s.subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != s.subRoom {
		return
	}
	s.voiceHub.Update(roomID, s.userID, payload)
}

func (s *Session) handleVoiceSignal(payload VoiceSignalPayload) {
	roomID := payload.RoomID
	if roomID == "" {
		roomID = s.subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != s.subRoom {
		return
	}
	s.voiceHub.RelaySignal(roomID, s.userID, payload)
}

func (s *Session) handleVoiceMuteAll(reqID string, payload VoiceMuteAllPayload) {
	roomID := payload.RoomID
	if roomID == "" {
		roomID = s.subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != s.subRoom {
		return
	}
	ra, err := s.roomMgr.GetOrCreate(context.Background(), roomID)
	if err != nil || ra == nil {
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
	roomID := payload.RoomID
	if roomID == "" {
		roomID = s.subRoom
	}
	if roomID == "" || s.voiceHub == nil || roomID != s.subRoom {
		return
	}
	if ra, err := s.roomMgr.GetOrCreate(context.Background(), roomID); err == nil && ra != nil {
		st := ra.GetState()
		if p, ok := st.Players[s.userID]; ok {
			if payload.FromName == "" {
				payload.FromName = p.Name
			}
			if payload.FromSeat == 0 {
				payload.FromSeat = p.SeatNumber
			}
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
	resp := ra.Dispatch(cmd)
	if resp.Err != nil {
		s.sendCommandResult(reqID, &types.CommandResult{CommandID: commandID, Status: "rejected", Reason: resp.Err.Error()})
		return
	}
	s.sendCommandResult(reqID, resp.Result)
}

func (s *Session) sendError(reqID, code, message string) {
	payload := map[string]string{"code": code, "message": message}
	b, _ := json.Marshal(WSMessage{Type: "error", RequestID: reqID, Payload: mustMarshal(payload)})
	s.send <- b
}

func (s *Session) sendCommandResult(reqID string, res *types.CommandResult) {
	b, _ := json.Marshal(WSMessage{Type: "command_result", RequestID: reqID, Payload: mustMarshal(res)})
	s.send <- b
}

func (s *Session) sendRaw(msg WSMessage) {
	b, _ := json.Marshal(msg)
	s.send <- b
}

func mustMarshal(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func (s *Session) rebuildRoomState(ctx context.Context, roomID string, toSeq int64) (engine.State, error) {
	events, err := s.store.LoadEventsUpTo(ctx, roomID, toSeq)
	if err != nil {
		return engine.State{}, err
	}

	state := engine.NewState(roomID)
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
