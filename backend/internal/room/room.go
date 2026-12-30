// Package room 房间 Actor 模型：命令队列串行处理、事件持久化、订阅者广播
//
// [IN]  internal/agent（Auto-DM 事件回调）
// [IN]  internal/engine（HandleCommand 与 State）
// [IN]  internal/observability（指标采集）
// [IN]  internal/projection（广播前事件过滤）
// [IN]  internal/store（事件持久化与快照）
// [IN]  internal/types（命令与事件类型）
// [OUT] api（RoomManager 路由命令）
// [OUT] realtime（订阅/取消订阅与命令转发）
// [POS] 并发控制核心，每房间一个 Actor 消除竞态条件
package room

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/projection"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type CommandRequest struct {
	Cmd      types.CommandEnvelope
	Response chan CommandResponse
}

type CommandResponse struct {
	Result *types.CommandResult
	Err    error
}

type Subscriber struct {
	UserID string
	IsDM   bool
	Send   func(types.ProjectedEvent)
}

type RoomActor struct {
	RoomID      string
	ctx         context.Context
	cancel      context.CancelFunc
	onCrash     func(roomID string)
	subsMu      sync.RWMutex
	stateMu     sync.RWMutex
	state       engine.State
	store       *store.Store
	logger      *zap.Logger
	metrics     *observability.Metrics
	cmdCh       chan CommandRequest
	subs        map[string]*Subscriber
	snapshot    int64
	autoDM      *agent.AutoDM
	composer    game.Composer
	judge       game.StorytellerJudge
	phaseTimer  *PhaseTimer
	botNotifier BotEventNotifier
	onGameEnded GameEndedHook
}

func NewRoomActor(loadCtx context.Context, loopCtx context.Context, roomID string, deps RoomDeps, onCrash func(roomID string)) (*RoomActor, error) {
	if loopCtx == nil {
		loopCtx = context.Background()
	}
	if loadCtx == nil {
		loadCtx = context.Background()
	}
	actorCtx, actorCancel := context.WithCancel(loopCtx)
	ra := &RoomActor{
		RoomID:      roomID,
		ctx:         actorCtx,
		cancel:      actorCancel,
		onCrash:     onCrash,
		store:       deps.Store,
		logger:      deps.Logger,
		metrics:     deps.Metrics,
		cmdCh:       make(chan CommandRequest, 256),
		subs:        make(map[string]*Subscriber),
		snapshot:    deps.SnapshotInterval,
		autoDM:      deps.AutoDM,
		composer:    deps.Composer,
		judge:       deps.Judge,
		botNotifier: deps.BotNotifier,
		onGameEnded: deps.OnGameEnded,
	}
	// PhaseTimer dispatches timeout commands through the actor's serial loop.
	ra.phaseTimer = NewPhaseTimer(roomID, func(cmd types.CommandEnvelope) {
		ra.Dispatch(cmd)
	}, deps.Logger)

	if err := ra.loadState(loadCtx); err != nil {
		actorCancel()
		return nil, err
	}
	ra.recoverTimeoutFromState()

	go ra.loop(actorCtx)
	if deps.OnStateLoaded != nil {
		deps.OnStateLoaded(actorCtx, roomID, ra.GetState(), ra)
	}
	return ra, nil
}

// recoverTimeoutFromState re-schedules the appropriate phase timer
// after loading persisted state (e.g., after server restart).
// Night timeout is explicitly disabled in the current version, so
// first_night / night phases are intentionally skipped here.
func (ra *RoomActor) recoverTimeoutFromState() {
	state := ra.state
	if state.Phase == "" || state.Phase == engine.PhaseLobby || state.Phase == engine.PhaseEnded {
		return
	}
	cfg := state.Config
	switch state.Phase {
	case engine.PhaseFirstNight, engine.PhaseNight:
		return
	case engine.PhaseDay:
		switch state.SubPhase {
		case engine.SubPhaseDefense:
			if cfg.DefenseDurationSec <= 0 {
				return
			}
			dur := time.Duration(cfg.DefenseDurationSec) * time.Second
			ra.phaseTimer.Schedule(dur, "end_defense", nil)
		case engine.SubPhaseVoting:
			if cfg.VotingDurationSec <= 0 {
				return
			}
			dur := time.Duration(cfg.VotingDurationSec) * time.Second * time.Duration(len(state.Players))
			ra.phaseTimer.Schedule(dur, "close_vote", nil)
		case engine.SubPhaseNominationOpen:
			if cfg.NominationPhaseDurationSec <= 0 {
				return
			}
			dur := time.Duration(cfg.NominationPhaseDurationSec) * time.Second
			ra.phaseTimer.Schedule(dur, "advance_phase", map[string]string{"phase": "night"})
		default:
			durSec := state.EffectiveDiscussionDurationSec()
			if durSec <= 0 {
				return
			}
			dur := time.Duration(durSec) * time.Second
			ra.phaseTimer.Schedule(dur, "advance_phase", map[string]string{"phase": "nomination"})
		}
	case engine.PhaseNomination:
		if cfg.NominationPhaseDurationSec <= 0 {
			return
		}
		dur := time.Duration(cfg.NominationPhaseDurationSec) * time.Second
		ra.phaseTimer.Schedule(dur, "advance_phase", map[string]string{"phase": "night"})
	}
	ra.logger.Info("recovered phase timer from state",
		zap.String("room_id", ra.RoomID),
		zap.String("phase", string(state.Phase)),
		zap.String("sub_phase", string(state.SubPhase)),
	)
}

func (ra *RoomActor) loadState(ctx context.Context) error {
	ra.stateMu.Lock()
	defer ra.stateMu.Unlock()

	snap, err := ra.store.GetLatestSnapshot(ctx, ra.RoomID)
	if err != nil {
		return err
	}
	if snap != nil {
		s, err := engine.UnmarshalState(snap.StateJSON)
		if err != nil {
			return err
		}
		ra.state = s
	} else {
		ra.state = engine.NewState(ra.RoomID)
	}
	// Always reset GameConfig to current defaults (old snapshots may
	// contain non-zero timeout values from before timeouts were disabled).
	ra.state.Config = engine.DefaultGameConfig()

	afterSeq := ra.state.LastSeq
	events, err := ra.store.LoadEventsAfter(ctx, ra.RoomID, afterSeq, 0)
	if err != nil {
		return err
	}
	for _, e := range events {
		payload := toEventPayload(e)
		ra.state.Reduce(payload)
	}
	return nil
}

func toEventPayload(e store.StoredEvent) engine.EventPayload {
	var p map[string]string
	_ = json.Unmarshal([]byte(e.PayloadJSON), &p)
	return engine.EventPayload{
		Seq:     e.Seq,
		Type:    e.EventType,
		Actor:   e.ActorUserID,
		Payload: p,
	}
}

func (ra *RoomActor) loop(ctx context.Context) {
	defer func() {
		if recovered := recover(); recovered != nil {
			ra.logger.Error("room actor crashed",
				zap.String("room_id", ra.RoomID),
				zap.Any("panic", recovered),
				zap.ByteString("stack", debug.Stack()))
			if ra.onCrash != nil {
				go ra.onCrash(ra.RoomID)
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case req := <-ra.cmdCh:
			result, err, fatal := ra.executeCommand(ctx, req.Cmd)
			req.Response <- CommandResponse{Result: result, Err: err}
			if fatal {
				panic(err)
			}
		}
	}
}

func (ra *RoomActor) executeCommand(ctx context.Context, cmd types.CommandEnvelope) (result *types.CommandResult, err error, fatal bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			ra.logger.Error("room actor command panic",
				zap.String("room_id", ra.RoomID),
				zap.String("command_type", cmd.Type),
				zap.Any("panic", recovered),
				zap.ByteString("stack", debug.Stack()))
			err = fmt.Errorf("room actor panic: %v", recovered)
			fatal = true
		}
	}()
	result, err = ra.handleCommand(ctx, cmd)
	return result, err, false
}

func (ra *RoomActor) handleCommand(ctx context.Context, cmd types.CommandEnvelope) (*types.CommandResult, error) {
	if cmd.RoomID != ra.RoomID {
		return nil, fmt.Errorf("room mismatch: actor=%s command=%s", ra.RoomID, cmd.RoomID)
	}

	if cmd.IdempotencyKey == "" && cmd.CommandID != "" {
		cmd.IdempotencyKey = cmd.CommandID
	}

	if cmd.IdempotencyKey != "" {
		dedup, err := ra.store.GetDedupRecord(ctx, cmd.RoomID, cmd.ActorUserID, cmd.IdempotencyKey, cmd.Type)
		if err != nil {
			return nil, err
		}
		if dedup != nil {
			ra.metrics.DedupHitTotal.Inc()
			var result types.CommandResult
			_ = json.Unmarshal([]byte(dedup.ResultJSON), &result)
			return &result, nil
		}
	}
	// Intercept start_game to inject AI-composed roles
	if cmd.Type == "start_game" {
		cmd = ra.enrichStartGame(ctx, cmd)
	}

	currentState := ra.GetState()
	if cmd.ReclaimSeatFrom != "" {
		for _, uid := range ra.OnlineUserIDs() {
			if uid == cmd.ReclaimSeatFrom {
				return nil, fmt.Errorf("原座位玩家已在线")
			}
		}
	}

	events, result, err := engine.HandleCommandWithJudge(currentState, cmd, ra.judge)
	if err != nil {
		ra.metrics.CommandReject.WithLabelValues("engine").Inc()
		return nil, err
	}
	storedEvents := make([]store.StoredEvent, len(events))
	for i, e := range events {
		storedEvents[i] = store.StoredEvent{
			RoomID:           e.RoomID,
			EventID:          e.EventID,
			EventType:        e.EventType,
			ActorUserID:      e.ActorUserID,
			CausationCommand: e.CausationCommand,
			PayloadJSON:      string(e.Payload),
			ServerTime:       time.Now().UTC(),
		}
	}
	dedupRec := store.DedupRecord{
		RoomID:         cmd.RoomID,
		ActorUserID:    cmd.ActorUserID,
		IdempotencyKey: cmd.IdempotencyKey,
		CommandType:    cmd.Type,
		CommandID:      cmd.CommandID,
		Status:         result.Status,
		ResultJSON:     "",
		CreatedAt:      time.Now().UTC(),
	}
	nextState := currentState.Copy()
	for i := range storedEvents {
		storedEvents[i].Seq = currentState.LastSeq + int64(i+1)
		payload := toEventPayload(storedEvents[i])
		nextState.Reduce(payload)
	}

	if len(storedEvents) > 0 {
		result.AppliedSeqFrom = storedEvents[0].Seq
		result.AppliedSeqTo = storedEvents[len(storedEvents)-1].Seq
	}
	rj, _ := json.Marshal(result)
	dedupRec.ResultJSON = string(rj)

	var snap *store.Snapshot
	if len(storedEvents) > 0 && ra.snapshot > 0 && nextState.LastSeq > 0 && nextState.LastSeq%ra.snapshot == 0 {
		stateJSON, _ := engine.MarshalState(nextState)
		snap = &store.Snapshot{
			RoomID:    ra.RoomID,
			LastSeq:   nextState.LastSeq,
			StateJSON: stateJSON,
			CreatedAt: time.Now().UTC(),
		}
	}
	var dedupPtr *store.DedupRecord
	if cmd.IdempotencyKey != "" {
		dedupPtr = &dedupRec
	}
	if err := ra.store.AppendEvents(ctx, ra.RoomID, storedEvents, dedupPtr, snap); err != nil {
		return nil, err
	}

	ra.stateMu.Lock()
	ra.state = nextState
	stateSnapshot := ra.state.Copy()
	ra.stateMu.Unlock()

	if ra.onGameEnded != nil {
		for _, e := range storedEvents {
			if e.EventType == "game.ended" {
				ra.onGameEnded(ra.RoomID, e.Seq, stateSnapshot, e.ServerTime)
			}
		}
	}

	ra.broadcast(ctx, storedEvents, stateSnapshot)
	ra.scheduleTimeouts(storedEvents, stateSnapshot.Config)
	if ra.judge != nil && len(events) > 0 {
		go engine.PrefetchJudgeDecisions(ra.ctx, stateSnapshot, events, ra.judge)
	}
	return result, nil
}

func (ra *RoomActor) broadcast(ctx context.Context, events []store.StoredEvent, state engine.State) {
	ra.subsMu.RLock()
	defer ra.subsMu.RUnlock()

	for _, e := range events {
		ev := types.Event{
			RoomID:            e.RoomID,
			Seq:               e.Seq,
			EventID:           e.EventID,
			EventType:         e.EventType,
			ActorUserID:       e.ActorUserID,
			CausationCommand:  e.CausationCommand,
			Payload:           json.RawMessage(e.PayloadJSON),
			ServerTimestampMs: e.ServerTime.UnixMilli(),
		}

		// Notify subscribers (WebSocket clients) — derive viewer dynamically so claiming DM in lobby upgrades visibility immediately
		for _, sub := range ra.subs {
			viewer := projection.ViewerForState(state, sub.UserID)
			projected := projection.Project(ev, state, viewer)
			if projected != nil {
				sub.Send(*projected)
			}
		}

		// Notify AutoDM to respond to game events (skip when a human Storyteller is hosting)
		humanDM := false
		for _, p := range state.Players {
			if p.IsDM {
				humanDM = true
				break
			}
		}
		if ra.autoDM != nil && ra.autoDM.Enabled() && !humanDM {
			go ra.autoDM.OnEvent(ctx, ev, state)
		}

		// Notify bots to respond to game events
		if ra.botNotifier != nil {
			go ra.botNotifier.OnEvent(ctx, ra.RoomID, ev)
		}
	}
}

// scheduleTimeouts inspects emitted events and schedules phase timeouts.
// Each new schedule cancels the previous timer automatically.
// Night timeout is explicitly disabled in the current version, so only
// day / nomination related timers are scheduled here.
func (ra *RoomActor) scheduleTimeouts(events []store.StoredEvent, cfg engine.GameConfig) {
	for _, e := range events {
		switch e.EventType {
		case "phase.first_night", "phase.night":
			ra.phaseTimer.Cancel()

		case "phase.day":
			durSec := ra.GetState().EffectiveDiscussionDurationSec()
			if durSec <= 0 {
				continue
			}
			dur := time.Duration(durSec) * time.Second
			ra.phaseTimer.Schedule(dur, "advance_phase", map[string]string{"phase": "nomination"})

		case "timer.set":
			var pl map[string]string
			_ = json.Unmarshal([]byte(e.PayloadJSON), &pl)
			if pl["timer_type"] == "discussion" || pl["timer_type"] == "" {
				if dl, err := json.Number(pl["deadline"]).Int64(); err == nil {
					if dl <= 0 {
						ra.phaseTimer.Cancel()
					} else if rem := time.Until(time.UnixMilli(dl)); rem > 0 {
						ra.phaseTimer.Schedule(rem, "advance_phase", map[string]string{"phase": "nomination"})
					}
				}
			}

		case "nomination.created":
			if cfg.DefenseDurationSec <= 0 {
				continue
			}
			dur := time.Duration(cfg.DefenseDurationSec) * time.Second
			ra.phaseTimer.Schedule(dur, "end_defense", nil)

		case "defense.ended":
			if cfg.VotingDurationSec <= 0 {
				continue
			}
			dur := time.Duration(cfg.VotingDurationSec) * time.Second * time.Duration(len(ra.state.Players))
			ra.phaseTimer.Schedule(dur, "close_vote", nil)

		case "nomination.resolved":
			if cfg.NominationPhaseDurationSec <= 0 {
				continue
			}
			dur := time.Duration(cfg.NominationPhaseDurationSec) * time.Second
			ra.phaseTimer.Schedule(dur, "advance_phase", map[string]string{"phase": "night"})

		case "time.extended":
			if cfg.ExtensionDurationSec <= 0 {
				continue
			}
			dur := time.Duration(cfg.ExtensionDurationSec) * time.Second
			ra.phaseTimer.Schedule(dur, "advance_phase", map[string]string{"phase": "nomination"})

		case "action.reminder":
			continue

		case "game.ended":
			ra.phaseTimer.Cancel()
		}
	}
}

func (ra *RoomActor) Subscribe(id string, s *Subscriber) {
	ra.subsMu.Lock()
	defer ra.subsMu.Unlock()
	ra.subs[id] = s
}

func (ra *RoomActor) Unsubscribe(id string) {
	ra.subsMu.Lock()
	defer ra.subsMu.Unlock()
	delete(ra.subs, id)
}

func (ra *RoomActor) Dispatch(cmd types.CommandEnvelope) CommandResponse {
	ch := make(chan CommandResponse, 1)
	select {
	case ra.cmdCh <- CommandRequest{Cmd: cmd, Response: ch}:
	case <-ra.ctx.Done():
		return CommandResponse{Err: fmt.Errorf("room actor stopped")}
	}

	select {
	case resp := <-ch:
		return resp
	case <-ra.ctx.Done():
		return CommandResponse{Err: fmt.Errorf("room actor stopped")}
	}
}

// DispatchAsync implements the agent.CommandDispatcher interface.
// It dispatches commands asynchronously without blocking.
func (ra *RoomActor) DispatchAsync(cmd types.CommandEnvelope) error {
	resp := ra.Dispatch(cmd)
	return resp.Err
}

func (ra *RoomActor) GetState() engine.State {
	ra.stateMu.RLock()
	defer ra.stateMu.RUnlock()
	return ra.state.Copy()
}

// OnlineCount returns the number of distinct users with an active WebSocket subscription in this room.
func (ra *RoomActor) OnlineCount() int {
	return len(ra.OnlineUserIDs())
}

// OnlineUserIDs returns distinct user IDs currently subscribed to this room over WebSocket.
func (ra *RoomActor) OnlineUserIDs() []string {
	ra.subsMu.RLock()
	defer ra.subsMu.RUnlock()
	users := make(map[string]struct{}, len(ra.subs))
	for _, sub := range ra.subs {
		if sub != nil && sub.UserID != "" {
			users[sub.UserID] = struct{}{}
		}
	}
	out := make([]string, 0, len(users))
	for uid := range users {
		out = append(out, uid)
	}
	return out
}

// BroadcastSystemEvent pushes a synthetic non-persisted event (e.g. room.destroyed) to all subscribers.
func (ra *RoomActor) BroadcastSystemEvent(eventType string, data map[string]string) {
	raw, _ := json.Marshal(data)
	pe := types.ProjectedEvent{
		RoomID:    ra.RoomID,
		EventType: eventType,
		Data:      raw,
		ServerTS:  time.Now().UnixMilli(),
	}
	ra.subsMu.RLock()
	subs := make([]*Subscriber, 0, len(ra.subs))
	for _, sub := range ra.subs {
		if sub != nil {
			subs = append(subs, sub)
		}
	}
	ra.subsMu.RUnlock()
	for _, sub := range subs {
		sub.Send(pe)
	}
}

// Stop cancels this room actor's loop and phase timer.
func (ra *RoomActor) Stop() {
	if ra.phaseTimer != nil {
		ra.phaseTimer.Cancel()
	}
	if ra.cancel != nil {
		ra.cancel()
	}
}

type RoomManager struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	actors map[string]*RoomActor
	deps   RoomDeps
}

func NewRoomManager(ctx context.Context, deps RoomDeps) *RoomManager {
	if ctx == nil {
		ctx = context.Background()
	}
	actorCtx, cancel := context.WithCancel(ctx)
	return &RoomManager{
		ctx:    actorCtx,
		cancel: cancel,
		actors: make(map[string]*RoomActor),
		deps:   deps,
	}
}

func (m *RoomManager) Close() {
	m.cancel()
}

// SetBotNotifier sets the bot event notifier after construction.
// Must be called before any rooms are created.
func (m *RoomManager) SetBotNotifier(notifier BotEventNotifier) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deps.BotNotifier = notifier
}

// SetOnStateLoaded sets a callback invoked whenever a RoomActor finishes loading persisted state.
func (m *RoomManager) SetOnStateLoaded(hook StateLoadedHook) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deps.OnStateLoaded = hook
}

// OnlineCount returns the live connected user count for a loaded room (0 if not loaded).
func (m *RoomManager) OnlineCount(roomID string) int {
	m.mu.Lock()
	ra, ok := m.actors[roomID]
	m.mu.Unlock()
	if !ok || ra == nil {
		return 0
	}
	return ra.OnlineCount()
}

// DestroyRoom broadcasts room.destroyed to connected subscribers, stops the actor, and removes it from the manager.
func (m *RoomManager) DestroyRoom(roomID, reason string) {
	m.mu.Lock()
	ra, ok := m.actors[roomID]
	if ok {
		delete(m.actors, roomID)
	}
	m.mu.Unlock()
	if !ok || ra == nil {
		return
	}
	ra.BroadcastSystemEvent("room.destroyed", map[string]string{
		"room_id": roomID,
		"reason":  reason,
	})
	ra.Stop()
}

// Get returns an already-loaded RoomActor for roomID, or nil if not loaded / destroyed.
// Use Get instead of GetOrCreate on cleanup/read paths so destroyed or ended rooms never spawn zombie actors.
func (m *RoomManager) Get(roomID string) *RoomActor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.actors[roomID]
}

func (m *RoomManager) GetOrCreate(ctx context.Context, roomID string) (*RoomActor, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ra, ok := m.actors[roomID]; ok {
		return ra, nil
	}
	ra, err := NewRoomActor(ctx, m.ctx, roomID, m.deps, m.handleActorCrash)
	if err != nil {
		return nil, err
	}
	m.actors[roomID] = ra
	return ra, nil
}

func (m *RoomManager) handleActorCrash(roomID string) {
	reloadCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ra, err := NewRoomActor(reloadCtx, m.ctx, roomID, m.deps, m.handleActorCrash)
	if err != nil {
		m.deps.Logger.Error("failed to restart room actor", zap.String("room_id", roomID), zap.Error(err))
		return
	}

	m.mu.Lock()
	m.actors[roomID] = ra
	m.mu.Unlock()

	m.deps.Logger.Warn("room actor restarted", zap.String("room_id", roomID))
}

// DispatchAsync routes a command to the correct room actor by room ID.
func (m *RoomManager) DispatchAsync(cmd types.CommandEnvelope) error {
	ra, err := m.GetOrCreate(context.Background(), cmd.RoomID)
	if err != nil {
		return err
	}
	resp := ra.Dispatch(cmd)
	return resp.Err
}
