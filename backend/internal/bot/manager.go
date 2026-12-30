// Package bot Bot 生命周期管理，跨房间创建/事件分发/移除
//
// [IN]  internal/types（Event 与 CommandEnvelope 类型）
// [OUT] api（添加 Bot 端点）
// [POS] Bot 集合管理器，协调多房间 Bot 的生命周期

package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// BotNames is the default set of bot display names.
var BotNames = []string{
	"Alice", "Bob", "Charlie", "Diana", "Eve",
	"Frank", "Grace", "Henry", "Ivy", "Jack",
	"Kate", "Leo", "Mia", "Noah", "Olivia",
}

// Manager manages bot players across rooms.
type Manager struct {
	mu     sync.RWMutex
	bots   map[string][]*Bot // roomID -> bots
	logger *slog.Logger
}

type stateProvider interface {
	GetState() engine.State
}

// NewManager creates a new bot manager.
func NewManager(logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		bots:   make(map[string][]*Bot),
		logger: logger,
	}
}

// AddBotsRequest is the request to add bots to a room.
type AddBotsRequest struct {
	RoomID      string      `json:"room_id"`
	Count       int         `json:"count"`
	Personality Personality `json:"personality,omitempty"`
}

// AddBots creates and adds bot players to a room.
// Returns the list of bot user IDs created.
func (m *Manager) AddBots(ctx context.Context, req AddBotsRequest, dispatcher CommandDispatcher) ([]string, error) {
	if req.Count <= 0 {
		return nil, fmt.Errorf("count must be positive")
	}
	if req.Count > 14 {
		return nil, fmt.Errorf("cannot add more than 14 bots")
	}

	personality := req.Personality
	if personality == "" {
		personality = PersonalityRandom
	}

	var existingPlayers map[string]engine.Player
	if provider, ok := dispatcher.(stateProvider); ok {
		existingPlayers = provider.GetState().Players
	}

	m.mu.Lock()
	existing := len(m.bots[req.RoomID])
	if existing+req.Count > 14 {
		m.mu.Unlock()
		return nil, fmt.Errorf("too many bots: have %d, adding %d, max 14", existing, req.Count)
	}

	// Collect already-occupied display names from both live room state AND in-flight registered bots
	// so concurrent +1 clicks, kicking, or restarting never produce duplicate "Alice" bots.
	usedNames := make(map[string]bool, len(existingPlayers)+existing+req.Count)
	for _, p := range existingPlayers {
		if p.Name != "" {
			usedNames[p.Name] = true
		}
	}
	for _, b := range m.bots[req.RoomID] {
		if b.Name() != "" {
			usedNames[b.Name()] = true
		}
	}
	pickUniqueBotName := func(fallbackIdx int) string {
		for _, candidate := range BotNames {
			if !usedNames[candidate] {
				usedNames[candidate] = true
				return candidate
			}
		}
		for suffix := 2; suffix < 100; suffix++ {
			candidate := fmt.Sprintf("%s_%d", BotNames[fallbackIdx%len(BotNames)], suffix)
			if !usedNames[candidate] {
				usedNames[candidate] = true
				return candidate
			}
		}
		return fmt.Sprintf("Bot_%d", fallbackIdx+1)
	}

	var newBots []*Bot
	for i := 0; i < req.Count; i++ {
		name := pickUniqueBotName(existing + i)

		botID := fmt.Sprintf("bot-%s", uuid.NewString()[:8])
		b := NewBot(BotConfig{
			UserID:      botID,
			Name:        name,
			Personality: personality,
			Logger:      m.logger,
		})
		b.SetDispatcher(dispatcher, req.RoomID)
		for userID, player := range existingPlayers {
			if player.IsDM {
				continue
			}
			b.knownPlayers[userID] = knownPlayer{Alive: player.Alive}
		}

		newBots = append(newBots, b)
	}
	m.bots[req.RoomID] = append(m.bots[req.RoomID], newBots...)
	m.mu.Unlock()

	var joinedBotIDs []string
	var failedIDs map[string]bool
	var lastErr error
	for i, b := range newBots {
		joinPayload, _ := json.Marshal(map[string]string{
			"name":        b.Name(),
			"seat_number": fmt.Sprintf("%d", existing+i+1),
			"role":        "player",
		})
		if err := dispatcher.DispatchAsync(types.CommandEnvelope{
			CommandID:   fmt.Sprintf("bot-join-%s", b.UserID()),
			RoomID:      req.RoomID,
			Type:        "join",
			ActorUserID: b.UserID(),
			Payload:     joinPayload,
		}); err != nil {
			m.logger.Error("bot failed to join", "bot", b.Name(), "error", err)
			lastErr = err
			if failedIDs == nil {
				failedIDs = make(map[string]bool)
			}
			failedIDs[b.UserID()] = true
			continue
		}
		joinedBotIDs = append(joinedBotIDs, b.UserID())
	}

	if len(failedIDs) > 0 {
		m.mu.Lock()
		list := m.bots[req.RoomID]
		kept := list[:0]
		for _, b := range list {
			if !failedIDs[b.UserID()] {
				kept = append(kept, b)
			}
		}
		m.bots[req.RoomID] = kept
		m.mu.Unlock()
	}
	if len(joinedBotIDs) == 0 && lastErr != nil {
		return nil, lastErr
	}

	m.logger.Info("bots added", "room", req.RoomID, "count", len(joinedBotIDs), "total", existing+len(joinedBotIDs))
	return joinedBotIDs, nil
}

// OnEvent broadcasts an event to all bots in a room.
// If a bot is kicked/leaves via player.left or replaced via bot.taken_over, also removes it from memory.
func (m *Manager) OnEvent(ctx context.Context, roomID string, ev types.Event) {
	if ev.EventType == "player.left" || ev.EventType == "bot.taken_over" || ev.EventType == "seat.rebound" {
		var pl map[string]string
		_ = json.Unmarshal(ev.Payload, &pl)
		removeUID := ""
		if ev.EventType == "bot.taken_over" {
			removeUID = pl["bot_user_id"]
		} else if ev.EventType == "seat.rebound" {
			removeUID = pl["old_user_id"]
		} else {
			removeUID = pl["user_id"]
			if removeUID == "" {
				removeUID = ev.ActorUserID
			}
		}
		if removeUID != "" {
			var removed []*Bot
			m.mu.Lock()
			list := m.bots[roomID]
			kept := list[:0]
			for _, b := range list {
				if b.UserID() != removeUID {
					kept = append(kept, b)
				} else {
					removed = append(removed, b)
				}
			}
			m.bots[roomID] = kept
			m.mu.Unlock()
			for _, b := range removed {
				b.Stop()
			}
		}
	}

	m.mu.RLock()
	bots := append([]*Bot(nil), m.bots[roomID]...)
	m.mu.RUnlock()

	for _, b := range bots {
		b.OnEvent(ctx, ev)
	}
}

// GetBots returns a snapshot copy of all bots in a room.
func (m *Manager) GetBots(roomID string) []*Bot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.bots[roomID]
	if len(src) == 0 {
		return nil
	}
	return append([]*Bot(nil), src...)
}

// RemoveBots stops and removes all bots from a room.
func (m *Manager) RemoveBots(roomID string) {
	m.mu.Lock()
	removed := m.bots[roomID]
	delete(m.bots, roomID)
	m.mu.Unlock()
	for _, b := range removed {
		b.Stop()
	}
}

// BotCount returns the number of bots in a room.
func (m *Manager) BotCount(roomID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.bots[roomID])
}

// RestoreFromState rehydrates any bot-* players present in a persisted room state after a
// server/container restart and resumes any in-flight night action, defense, or voting turn.
func (m *Manager) RestoreFromState(ctx context.Context, roomID string, state engine.State, dispatcher CommandDispatcher) int {
	if state.Phase == engine.PhaseEnded || len(state.Players) == 0 || dispatcher == nil {
		return 0
	}

	m.mu.Lock()
	existingSet := make(map[string]bool, len(m.bots[roomID]))
	for _, b := range m.bots[roomID] {
		existingSet[b.UserID()] = true
	}

	var restored []*Bot
	for uid, p := range state.Players {
		if !strings.HasPrefix(uid, "bot-") || existingSet[uid] {
			continue
		}
		name := p.Name
		if name == "" {
			name = uid
		}
		b := NewBot(BotConfig{
			UserID:      uid,
			Name:        name,
			Personality: PersonalityRandom,
			Logger:      m.logger,
		})
		b.SetDispatcher(dispatcher, roomID)

		b.mu.Lock()
		b.role = p.Role
		b.trueRole = p.TrueRole
		if b.trueRole == "" {
			b.trueRole = p.Role
		}
		b.team = p.Team
		b.alive = p.Alive
		b.hasGhostVote = p.HasGhostVote
		b.phase = string(state.Phase)
		b.dayCount = state.DayCount
		if p.Team == "evil" {
			b.demonID = state.DemonID
			b.teammates = append([]string(nil), state.MinionIDs...)
			b.bluffs = append([]string(nil), state.BluffRoles...)
		}
		for otherID, op := range state.Players {
			if op.IsDM {
				continue
			}
			b.knownPlayers[otherID] = knownPlayer{Alive: op.Alive}
		}
		if state.Nomination != nil && !state.Nomination.Resolved {
			b.lastNominator = state.Nomination.Nominator
			b.lastNominee = state.Nomination.Nominee
			b.lastVoteOrder = append([]string(nil), state.Nomination.VoteOrder...)
			if _, voted := state.Nomination.Votes[uid]; voted {
				b.hasVoted = true
			}
		}
		b.mu.Unlock()

		restored = append(restored, b)
		m.bots[roomID] = append(m.bots[roomID], b)
	}
	m.mu.Unlock()

	if len(restored) == 0 {
		return 0
	}

	restoredMap := make(map[string]*Bot, len(restored))
	for _, b := range restored {
		restoredMap[b.UserID()] = b
	}

	// Resume any pending sequential night action waiting on a restored bot
	if (state.Phase == engine.PhaseFirstNight || state.Phase == engine.PhaseNight) &&
		state.SubPhase != engine.SubPhaseNightRuling {
		for _, act := range state.NightActions {
			if act.Completed {
				continue
			}
			if b, ok := restoredMap[act.UserID]; ok {
				actionType := act.ActionType
				if actionType == "" {
					if r := game.GetRoleByID(act.RoleID); r != nil {
						if state.Phase == engine.PhaseFirstNight {
							actionType = string(r.FirstNightActionType)
						} else {
							actionType = string(r.NightActionType)
						}
					}
				}
				payload := map[string]string{
					"user_id":     act.UserID,
					"role_id":     act.RoleID,
					"action_type": actionType,
				}
				go b.handleNightActionPrompt(ctx, payload)
			}
			break // Sequential night order: only wake the first pending action
		}
	}

	// Resume any pending defense or voting turn waiting on restored bots
	if state.Nomination != nil && !state.Nomination.Resolved {
		nom := state.Nomination
		switch state.SubPhase {
		case engine.SubPhaseDefense:
			if !nom.NominatorEnded {
				if b, ok := restoredMap[nom.Nominator]; ok {
					go b.maybeEndDefenseAfterDelay(ctx)
				}
			} else if !nom.NomineeEnded && nom.Nominee != nom.Nominator {
				if b, ok := restoredMap[nom.Nominee]; ok {
					go b.maybeEndDefenseAfterDelay(ctx)
				}
			}
		case engine.SubPhaseVoting:
			for _, b := range restored {
				b.mu.Lock()
				alreadyVoted := b.hasVoted
				eligible := b.alive || b.hasGhostVote
				if !alreadyVoted && eligible {
					b.voteActive = true
					b.voteRound++
					round := b.voteRound
					b.mu.Unlock()
					go b.maybeVoteAfterDelay(ctx, nom.Nominee, round)
				} else {
					b.mu.Unlock()
				}
			}
		}
	}

	m.logger.Info("restored bots from persisted room state", "room", roomID, "count", len(restored), "phase", string(state.Phase))
	return len(restored)
}

// SetProxyBot enables or disables a temporary AI proxy Bot controlling a seated human player
// (e.g., when a friend steps away mid-game so the whole table doesn't stall).
func (m *Manager) SetProxyBot(ctx context.Context, roomID, userID string, state engine.State, dispatcher CommandDispatcher, enabled bool) bool {
	if roomID == "" || userID == "" || strings.HasPrefix(userID, "bot-") {
		return false
	}
	if !enabled {
		var removed []*Bot
		m.mu.Lock()
		list := m.bots[roomID]
		kept := list[:0]
		for _, b := range list {
			if b.UserID() == userID {
				removed = append(removed, b)
				continue
			}
			kept = append(kept, b)
		}
		m.bots[roomID] = kept
		m.mu.Unlock()
		for _, b := range removed {
			b.Stop()
		}
		return len(removed) > 0
	}

	p, ok := state.Players[userID]
	if !ok || p.IsDM || dispatcher == nil || state.Phase == engine.PhaseEnded {
		return false
	}

	m.mu.Lock()
	for _, b := range m.bots[roomID] {
		if b.UserID() == userID {
			m.mu.Unlock()
			return true
		}
	}
	name := p.Name
	if name == "" {
		name = userID
	}
	b := NewBot(BotConfig{
		UserID:      userID,
		Name:        name,
		Personality: PersonalityRandom,
		Logger:      m.logger,
	})
	b.SetDispatcher(dispatcher, roomID)

	b.mu.Lock()
	b.role = p.Role
	b.trueRole = p.TrueRole
	if b.trueRole == "" {
		b.trueRole = p.Role
	}
	b.team = p.Team
	b.alive = p.Alive
	b.hasGhostVote = p.HasGhostVote
	b.phase = string(state.Phase)
	b.dayCount = state.DayCount
	if p.Team == "evil" {
		b.demonID = state.DemonID
		b.teammates = append([]string(nil), state.MinionIDs...)
		b.bluffs = append([]string(nil), state.BluffRoles...)
	}
	for otherID, op := range state.Players {
		if op.IsDM {
			continue
		}
		b.knownPlayers[otherID] = knownPlayer{Alive: op.Alive}
	}
	if state.Nomination != nil && !state.Nomination.Resolved {
		b.lastNominator = state.Nomination.Nominator
		b.lastNominee = state.Nomination.Nominee
		b.lastVoteOrder = append([]string(nil), state.Nomination.VoteOrder...)
		if _, voted := state.Nomination.Votes[userID]; voted {
			b.hasVoted = true
		}
	}
	b.mu.Unlock()

	m.bots[roomID] = append(m.bots[roomID], b)
	m.mu.Unlock()

	// Immediately resume any pending turn currently waiting on this proxied player
	if (state.Phase == engine.PhaseFirstNight || state.Phase == engine.PhaseNight) &&
		state.SubPhase != engine.SubPhaseNightRuling {
		for _, act := range state.NightActions {
			if act.Completed {
				continue
			}
			if act.UserID == userID {
				actionType := act.ActionType
				if actionType == "" {
					if r := game.GetRoleByID(act.RoleID); r != nil {
						if state.Phase == engine.PhaseFirstNight {
							actionType = string(r.FirstNightActionType)
						} else {
							actionType = string(r.NightActionType)
						}
					}
				}
				go b.handleNightActionPrompt(ctx, map[string]string{
					"user_id":     act.UserID,
					"role_id":     act.RoleID,
					"action_type": actionType,
				})
			}
			break
		}
	}
	if state.Nomination != nil && !state.Nomination.Resolved {
		nom := state.Nomination
		switch state.SubPhase {
		case engine.SubPhaseDefense:
			if (!nom.NominatorEnded && nom.Nominator == userID) || (nom.NominatorEnded && !nom.NomineeEnded && nom.Nominee == userID) {
				go b.maybeEndDefenseAfterDelay(ctx)
			}
		case engine.SubPhaseVoting:
			b.mu.Lock()
			alreadyVoted := b.hasVoted
			eligible := b.alive || b.hasGhostVote
			if !alreadyVoted && eligible {
				b.voteActive = true
				b.voteRound++
				round := b.voteRound
				b.mu.Unlock()
				go b.maybeVoteAfterDelay(ctx, nom.Nominee, round)
			} else {
				b.mu.Unlock()
			}
		}
	}
	m.logger.Info("enabled temporary AI proxy for human player", "room", roomID, "user_id", userID)
	return true
}

// ProxyUserIDs returns the user IDs of seated human players currently controlled by a temporary AI proxy.
func (m *Manager) ProxyUserIDs(roomID string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]string, 0)
	for _, b := range m.bots[roomID] {
		if !strings.HasPrefix(b.UserID(), "bot-") {
			out = append(out, b.UserID())
		}
	}
	return out
}
