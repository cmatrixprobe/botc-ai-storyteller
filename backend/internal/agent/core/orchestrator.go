// Package core 核心编排器，协调 5 个子代理处理游戏事件
//
// [IN]  internal/agent/llm（LLM 路由）
// [IN]  internal/agent/memory（记忆管理）
// [IN]  internal/agent/subagent（子代理实现）
// [OUT] agent/autodm（编排器初始化与调用）
// [POS] AI 多代理系统的中枢，协调主持/叙事/规则/摘要/建模子代理

package core

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/memory"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/subagent"
)

type roomContext struct {
	memory    *memory.Manager
	gameState *GameState
}

// Orchestrator coordinates sub-agents with per-room isolated state and memory.
type Orchestrator struct {
	mu sync.RWMutex

	router    *llm.Router
	memConfig memory.Config
	logger    *slog.Logger

	moderator     *subagent.Moderator
	narrator      *subagent.Narrator
	rules         *subagent.Rules
	summarizer    *subagent.Summarizer
	playerModeler *subagent.PlayerModeler

	roomID   string
	rooms    map[string]*roomContext
	isActive bool
}

// GameState represents the current game state.
type GameState struct {
	RoomID      string
	Phase       string
	DayNumber   int
	Players     []Player
	Nominations []Nomination
	Edition     string
	Script      []string
	IsStarted   bool
	IsFinished  bool
}

// Player represents a player in the game.
type Player struct {
	ID        string
	Name      string
	Role      string
	IsAlive   bool
	HasVoted  bool
	Seat      int
	Reminders []string
}

// Nomination represents a nomination.
type Nomination struct {
	Nominator string
	Nominee   string
	Votes     int
	Threshold int
}

// Config for the orchestrator.
type Config struct {
	RoomID       string
	LLMConfig    llm.RoutingConfig
	MemoryConfig memory.Config
	Logger       *slog.Logger
}

// New creates a new Orchestrator.
func New(cfg Config) *Orchestrator {
	router := llm.NewRouterFromConfig(cfg.LLMConfig)

	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &Orchestrator{
		router:        router,
		memConfig:     cfg.MemoryConfig,
		logger:        logger,
		roomID:        cfg.RoomID,
		rooms:         make(map[string]*roomContext),
		moderator:     subagent.NewModerator(router),
		narrator:      subagent.NewNarrator(router),
		rules:         subagent.NewRules(router),
		summarizer:    subagent.NewSummarizer(router),
		playerModeler: subagent.NewPlayerModeler(router),
	}
}

func (o *Orchestrator) getOrCreateRoomLocked(roomID string) *roomContext {
	if roomID == "" {
		roomID = o.roomID
	}
	rc, ok := o.rooms[roomID]
	if !ok {
		rc = &roomContext{
			memory:    memory.NewManager(o.memConfig),
			gameState: &GameState{RoomID: roomID, Phase: "setup"},
		}
		o.rooms[roomID] = rc
	}
	return rc
}

// CleanupRoom releases per-room memory and state when a room is destroyed or evicted.
func (o *Orchestrator) CleanupRoom(roomID string) {
	o.mu.Lock()
	delete(o.rooms, roomID)
	o.mu.Unlock()
}

// Start activates the orchestrator.
func (o *Orchestrator) Start() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.isActive = true
	o.logger.Info("Orchestrator started", "room", o.roomID)
}

// Stop deactivates the orchestrator.
func (o *Orchestrator) Stop() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.isActive = false
	o.logger.Info("Orchestrator stopped", "room", o.roomID)
}

// IsActive returns whether the orchestrator is running.
func (o *Orchestrator) IsActive() bool {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.isActive
}

// UpdateGameState updates the isolated game state for state.RoomID.
func (o *Orchestrator) UpdateGameState(state *GameState) {
	if state == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	rc := o.getOrCreateRoomLocked(state.RoomID)
	rc.gameState = state
}

// Event represents a game event.
type Event struct {
	RoomID      string
	Type        string
	Description string
	PlayerID    string
	Data        map[string]interface{}
}

// Response is the orchestrator's response.
type Response struct {
	Message     string
	Actions     []Action
	ShouldSpeak bool
}

// Action is an action to perform.
type Action struct {
	Type   string
	Target string
	Data   map[string]interface{}
}

// ProcessEvent handles a game event scoped to event.RoomID.
func (o *Orchestrator) ProcessEvent(ctx context.Context, event Event) (*Response, error) {
	o.mu.Lock()
	if !o.isActive {
		o.mu.Unlock()
		return nil, fmt.Errorf("orchestrator not active")
	}
	roomID := event.RoomID
	if roomID == "" {
		roomID = o.roomID
	}
	rc := o.getOrCreateRoomLocked(roomID)
	mem := rc.memory
	phase := rc.gameState.Phase
	dayNumber := rc.gameState.DayNumber
	o.mu.Unlock()

	mem.AddEvent(ctx, roomID, phase, dayNumber, event.Description)
	o.logger.Debug("Processing event", "room", roomID, "type", event.Type, "description", event.Description)

	return o.routeEvent(ctx, roomID, event)
}

func (o *Orchestrator) routeEvent(ctx context.Context, roomID string, event Event) (*Response, error) {
	gsView := o.toGameStateView(roomID)

	switch event.Type {
	case "phase_change":
		return o.handlePhaseChange(ctx, gsView, event)
	case "nomination":
		return o.handleNomination(ctx, gsView, event)
	case "death":
		return o.handleDeath(ctx, gsView, event)
	case "question":
		return o.handleQuestion(ctx, gsView, event)
	default:
		return o.handleGeneral(ctx, gsView, event)
	}
}

func (o *Orchestrator) handlePhaseChange(ctx context.Context, gs subagent.GameStateView, event Event) (*Response, error) {
	newPhase, _ := event.Data["new_phase"].(string)
	oldPhase, _ := event.Data["old_phase"].(string)

	narration, err := o.narrator.NarratePhaseChange(ctx, gs, oldPhase, newPhase)
	if err != nil {
		o.logger.Error("Failed to generate narration", "error", err)
		narration = fmt.Sprintf("The %s phase begins.", newPhase)
	}

	return &Response{Message: narration, ShouldSpeak: true}, nil
}

func (o *Orchestrator) handleNomination(ctx context.Context, gs subagent.GameStateView, event Event) (*Response, error) {
	nominatorID, _ := event.Data["nominator"].(string)
	nomineeID, _ := event.Data["nominee"].(string)

	valid, reason, err := o.moderator.ValidateNomination(ctx, gs, nominatorID, nomineeID)
	if err != nil {
		return nil, err
	}

	if !valid {
		return &Response{Message: fmt.Sprintf("Nomination not valid: %s", reason), ShouldSpeak: true}, nil
	}

	return &Response{Message: "Nomination accepted. " + reason, ShouldSpeak: true}, nil
}

func (o *Orchestrator) handleDeath(ctx context.Context, gs subagent.GameStateView, event Event) (*Response, error) {
	playerName, _ := event.Data["player_name"].(string)
	cause, _ := event.Data["cause"].(string)

	narration, err := o.narrator.NarrateDeath(ctx, gs, playerName, cause)
	if err != nil {
		narration = fmt.Sprintf("%s has died.", playerName)
	}

	return &Response{Message: narration, ShouldSpeak: true}, nil
}

func (o *Orchestrator) handleQuestion(ctx context.Context, gs subagent.GameStateView, event Event) (*Response, error) {
	question := event.Description

	if isRulesQuestion(question) {
		content, err := o.rules.Process(ctx, gs, question)
		if err != nil {
			return nil, err
		}
		return &Response{Message: content, ShouldSpeak: false}, nil
	}

	content, err := o.moderator.Process(ctx, gs, question)
	if err != nil {
		return nil, err
	}

	return &Response{Message: content, ShouldSpeak: true}, nil
}

func (o *Orchestrator) handleGeneral(ctx context.Context, gs subagent.GameStateView, event Event) (*Response, error) {
	content, err := o.moderator.Process(ctx, gs, event.Description)
	if err != nil {
		return nil, err
	}

	return &Response{Message: content, ShouldSpeak: true}, nil
}

func (o *Orchestrator) toGameStateView(roomID string) subagent.GameStateView {
	o.mu.RLock()
	defer o.mu.RUnlock()
	if roomID == "" {
		roomID = o.roomID
	}
	rc, ok := o.rooms[roomID]
	if !ok || rc.gameState == nil {
		return subagent.GameStateView{RoomID: roomID, Phase: "setup"}
	}
	gs := rc.gameState

	players := make([]subagent.PlayerView, len(gs.Players))
	for i, p := range gs.Players {
		players[i] = subagent.PlayerView{
			ID:       p.ID,
			Name:     p.Name,
			Role:     p.Role,
			IsAlive:  p.IsAlive,
			HasVoted: p.HasVoted,
		}
	}

	nominations := make([]subagent.NominationView, len(gs.Nominations))
	for i, n := range gs.Nominations {
		nominations[i] = subagent.NominationView{
			Nominator: n.Nominator,
			Nominee:   n.Nominee,
			Votes:     n.Votes,
			Threshold: n.Threshold,
		}
	}

	return subagent.GameStateView{
		RoomID:      gs.RoomID,
		Phase:       gs.Phase,
		DayNumber:   gs.DayNumber,
		Players:     players,
		Nominations: nominations,
		Edition:     gs.Edition,
		Script:      gs.Script,
	}
}

func isRulesQuestion(q string) bool {
	q = strings.ToLower(q)
	keywords := []string{"rule", "ability", "power", "when does", "how does", "can i"}
	for _, kw := range keywords {
		if strings.Contains(q, kw) {
			return true
		}
	}
	return false
}

// GetSummary returns a summary of the specified room's game.
func (o *Orchestrator) GetSummary(ctx context.Context, roomID string, forDM bool) (string, error) {
	gsView := o.toGameStateView(roomID)
	return o.summarizer.SummarizeGameState(ctx, gsView, forDM)
}

// AnalyzePlayers returns player analysis for the specified room.
func (o *Orchestrator) AnalyzePlayers(ctx context.Context, roomID string) (string, error) {
	gsView := o.toGameStateView(roomID)
	return o.playerModeler.IdentifySuspects(ctx, gsView)
}
