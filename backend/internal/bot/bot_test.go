package bot

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type testDispatcher struct {
	mu   sync.Mutex
	cmds []types.CommandEnvelope
	ch   chan types.CommandEnvelope
}

func newTestDispatcher() *testDispatcher {
	return &testDispatcher{
		ch: make(chan types.CommandEnvelope, 8),
	}
}

func (d *testDispatcher) DispatchAsync(cmd types.CommandEnvelope) error {
	d.mu.Lock()
	d.cmds = append(d.cmds, cmd)
	d.mu.Unlock()
	d.ch <- cmd
	return nil
}

func waitForBotCommand(t *testing.T, ch <-chan types.CommandEnvelope) types.CommandEnvelope {
	t.Helper()
	select {
	case cmd := <-ch:
		return cmd
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for bot command")
		return types.CommandEnvelope{}
	}
}

func withFastBotDefenseDelay(t *testing.T) {
	t.Helper()
	oldMin := botDefenseDelayMinMs
	oldMax := botDefenseDelayMaxMs
	botDefenseDelayMinMs = 1
	botDefenseDelayMaxMs = 2
	t.Cleanup(func() {
		botDefenseDelayMinMs = oldMin
		botDefenseDelayMaxMs = oldMax
	})
}

func withFastBotNominationDelay(t *testing.T) {
	t.Helper()
	oldMin := botNominationDelayMinMs
	oldMax := botNominationDelayMaxMs
	botNominationDelayMinMs = 1
	botNominationDelayMaxMs = 2
	t.Cleanup(func() {
		botNominationDelayMinMs = oldMin
		botNominationDelayMaxMs = oldMax
	})
}

func withDeterministicNominationChance(t *testing.T, shouldNominate bool) {
	t.Helper()
	oldFn := botRandomChance
	botRandomChance = func(int) bool { return shouldNominate }
	t.Cleanup(func() {
		botRandomChance = oldFn
	})
}

func newSilentLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestBotEndsDefenseWhenBotIsNominator(t *testing.T) {
	withFastBotDefenseDelay(t)

	dispatcher := newTestDispatcher()
	b := NewBot(BotConfig{
		UserID:      "bot-a",
		Name:        "Alice",
		Personality: PersonalityRandom,
		Logger:      newSilentLogger(),
	})
	b.SetDispatcher(dispatcher, "room-1")

	payload, _ := json.Marshal(map[string]string{
		"nominator_user_id": "bot-a",
		"nominee":           "human-b",
	})
	b.OnEvent(context.Background(), types.Event{
		EventType: "nomination.created",
		Payload:   payload,
	})

	cmd := waitForBotCommand(t, dispatcher.ch)
	if cmd.Type != "end_defense" {
		t.Fatalf("expected end_defense, got %s", cmd.Type)
	}
	if cmd.ActorUserID != "bot-a" {
		t.Fatalf("expected bot-a to end defense, got %s", cmd.ActorUserID)
	}
}

func TestBotEndsDefenseWhenBotIsNomineeAfterNominatorProgress(t *testing.T) {
	withFastBotDefenseDelay(t)

	dispatcher := newTestDispatcher()
	b := NewBot(BotConfig{
		UserID:      "bot-b",
		Name:        "Bob",
		Personality: PersonalityRandom,
		Logger:      newSilentLogger(),
	})
	b.SetDispatcher(dispatcher, "room-1")

	createdPayload, _ := json.Marshal(map[string]string{
		"nominator_user_id": "human-a",
		"nominee":           "bot-b",
	})
	b.OnEvent(context.Background(), types.Event{
		EventType: "nomination.created",
		Payload:   createdPayload,
	})

	progressPayload, _ := json.Marshal(map[string]string{
		"user_id": "human-a",
	})
	b.OnEvent(context.Background(), types.Event{
		EventType: "defense.progress",
		Payload:   progressPayload,
	})

	cmd := waitForBotCommand(t, dispatcher.ch)
	if cmd.Type != "end_defense" {
		t.Fatalf("expected end_defense, got %s", cmd.Type)
	}
	if cmd.ActorUserID != "bot-b" {
		t.Fatalf("expected bot-b to end defense, got %s", cmd.ActorUserID)
	}
}

func TestBotNominatesKnownAlivePlayer(t *testing.T) {
	withFastBotNominationDelay(t)
	withDeterministicNominationChance(t, true)

	dispatcher := newTestDispatcher()
	b := NewBot(BotConfig{
		UserID:      "bot-a",
		Name:        "Alice",
		Personality: PersonalityAggressive,
		Logger:      newSilentLogger(),
	})
	b.SetDispatcher(dispatcher, "room-1")

	for _, userID := range []string{"bot-a", "human-b", "human-c"} {
		b.OnEvent(context.Background(), types.Event{
			EventType:   "player.joined",
			ActorUserID: userID,
			Payload:     json.RawMessage(`{}`),
		})
	}

	b.OnEvent(context.Background(), types.Event{
		EventType: "phase.nomination",
		Payload:   json.RawMessage(`{}`),
	})

	cmd := waitForBotCommand(t, dispatcher.ch)
	if cmd.Type != "nominate" {
		t.Fatalf("expected nominate, got %s", cmd.Type)
	}
	if cmd.ActorUserID != "bot-a" {
		t.Fatalf("expected bot-a to nominate, got %s", cmd.ActorUserID)
	}

	var payload map[string]string
	if err := json.Unmarshal(cmd.Payload, &payload); err != nil {
		t.Fatalf("failed to decode nomination payload: %v", err)
	}
	if payload["nominee"] == "" || payload["nominee"] == "bot-a" {
		t.Fatalf("expected bot to nominate another alive player, got %+v", payload)
	}
}

func TestDeadBotWithGhostVoteStillParticipatesInSequentialVoting(t *testing.T) {
	oldMin, oldMax := botVoteDelayMinMs, botVoteDelayMaxMs
	botVoteDelayMinMs, botVoteDelayMaxMs = 1, 2
	t.Cleanup(func() {
		botVoteDelayMinMs, botVoteDelayMaxMs = oldMin, oldMax
	})

	dispatcher := newTestDispatcher()
	b := NewBot(BotConfig{
		UserID:      "bot-dead",
		Name:        "Bob",
		Personality: PersonalityRandom,
		Logger:      newSilentLogger(),
	})
	b.SetDispatcher(dispatcher, "room-1")

	// Kill the bot (still holds ghost vote!)
	b.OnEvent(context.Background(), types.Event{
		EventType: "player.died",
		Payload:   json.RawMessage(`{"user_id":"bot-dead","cause":"demon"}`),
	})

	// Nomination & defense end -> voting begins
	b.OnEvent(context.Background(), types.Event{
		EventType: "nomination.created",
		Payload:   json.RawMessage(`{"nominator_user_id":"human-1","nominee":"human-3"}`),
	})
	b.OnEvent(context.Background(), types.Event{
		EventType: "defense.ended",
		Payload:   json.RawMessage(`{}`),
	})

	cmd := waitForBotCommand(t, dispatcher.ch)
	if cmd.Type != "vote" || cmd.ActorUserID != "bot-dead" {
		t.Fatalf("expected dead bot with ghost vote to cast vote, got %+v", cmd)
	}
}

func TestManagerRestoreFromStateResumesPendingNightAction(t *testing.T) {
	mgr := NewManager(slog.New(slog.NewTextHandler(io.Discard, nil)))
	dispatcher := &testDispatcher{ch: make(chan types.CommandEnvelope, 4)}

	st := engine.NewState("room-restart-1")
	st.Edition = "snv"
	st.Phase = engine.PhaseNight
	st.NightCount = 2
	st.DayCount = 1
	st.DemonID = "bot-a37c4d12"
	st.Players["human-1"] = engine.Player{UserID: "human-1", Name: "玩家1", SeatNumber: 1, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	st.Players["bot-a37c4d12"] = engine.Player{UserID: "bot-a37c4d12", Name: "Alice", SeatNumber: 2, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st.NightActions = []engine.NightAction{
		{UserID: "human-1", RoleID: "dreamer", Order: 1, Completed: true},
		{UserID: "bot-a37c4d12", RoleID: "fanggu", Order: 2, ActionType: "select_one", Completed: false},
	}

	restored := mgr.RestoreFromState(context.Background(), st.RoomID, st, dispatcher)
	if restored != 1 || mgr.BotCount(st.RoomID) != 1 {
		t.Fatalf("expected 1 restored bot, got restored=%d count=%d", restored, mgr.BotCount(st.RoomID))
	}

	// Restored Fang Gu bot must automatically wake and submit ability.use without stalling!
	select {
	case cmd := <-dispatcher.ch:
		if cmd.Type != "ability.use" || cmd.ActorUserID != "bot-a37c4d12" {
			t.Fatalf("expected bot-a37c4d12 ability.use, got %+v", cmd)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for restored bot to resume pending night action")
	}
}
