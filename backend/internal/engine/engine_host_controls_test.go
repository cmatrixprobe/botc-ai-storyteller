package engine

import (
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestHostEmergencyControlsRenameKickSkipNightAndSkipVote(t *testing.T) {
	state := NewState("123456")
	state.OwnerID = "host"
	state.SeatOrder = []string{"host", "p2", "p3"}
	state.Players["host"] = Player{UserID: "host", Name: "玩家1", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "chef"}
	state.Players["p2"] = Player{UserID: "p2", Name: "玩家2", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "empath"}
	state.Players["p3"] = Player{UserID: "p3", Name: "玩家3", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "imp"}

	// 1. Rename
	evs, _, err := HandleCommand(state, types.CommandEnvelope{
		CommandID:   "c1",
		RoomID:      state.RoomID,
		Type:        "set_name",
		ActorUserID: "host",
		Payload:     []byte(`{"name":"小明"}`),
	})
	if err != nil {
		t.Fatalf("set_name failed: %v", err)
	}
	applyEventsToState(&state, evs)
	if state.Players["host"].Name != "小明" {
		t.Fatalf("expected renamed host 小明, got %q", state.Players["host"].Name)
	}

	// 2. Kick in lobby (non-owner rejected, owner accepted)
	if _, _, err := HandleCommand(state, types.CommandEnvelope{
		CommandID:   "c2-bad",
		RoomID:      state.RoomID,
		Type:        "kick_player",
		ActorUserID: "p2",
		Payload:     []byte(`{"user_id":"p3"}`),
	}); err == nil {
		t.Fatal("expected non-owner kick to be rejected")
	}
	evs, _, err = HandleCommand(state, types.CommandEnvelope{
		CommandID:   "c2",
		RoomID:      state.RoomID,
		Type:        "kick_player",
		ActorUserID: "host",
		Payload:     []byte(`{"user_id":"p3"}`),
	})
	if err != nil {
		t.Fatalf("owner kick failed: %v", err)
	}
	applyEventsToState(&state, evs)
	if _, stillThere := state.Players["p3"]; stillThere {
		t.Fatal("expected kicked player p3 to be removed")
	}

	// 3. Force skip stuck night action advances to day
	state.Phase = PhaseFirstNight
	state.NightCount = 1
	state.NightActions = []NightAction{{UserID: "p2", RoleID: "empath", Order: 1, ActionType: "info"}}
	evs, _, err = HandleCommand(state, types.CommandEnvelope{
		CommandID:   "c3",
		RoomID:      state.RoomID,
		Type:        "force_skip_night_action",
		ActorUserID: "host",
	})
	if err != nil {
		t.Fatalf("force_skip_night_action failed: %v", err)
	}
	if !hasTestEventType(evs, "phase.day") {
		t.Fatal("expected phase.day after skipping final stuck night action")
	}

	// 4. Force skip stuck voter advances/resolves sequential voting
	state.Phase = PhaseDay
	state.SubPhase = SubPhaseVoting
	state.Nomination = &Nomination{
		Nominator:       "host",
		Nominee:         "p2",
		Votes:           map[string]bool{},
		VoteOrder:       []string{"p2"},
		CurrentVoterIdx: 0,
		Threshold:       1,
	}
	evs, _, err = HandleCommand(state, types.CommandEnvelope{
		CommandID:   "c4",
		RoomID:      state.RoomID,
		Type:        "force_skip_vote",
		ActorUserID: "host",
	})
	if err != nil {
		t.Fatalf("force_skip_vote failed: %v", err)
	}
	if !hasTestEventType(evs, "vote.cast") || !hasTestEventType(evs, "nomination.resolved") {
		t.Fatalf("expected vote.cast and nomination.resolved after force skip vote, got %+v", evs)
	}

	// 5. Force skip when night has NO remaining uncompleted actions still resolves to day instead of stalling!
	stEmptyNight := NewState("empty-night-skip")
	stEmptyNight.OwnerID = "host"
	stEmptyNight.Phase = PhaseNight
	stEmptyNight.NightCount = 2
	stEmptyNight.SeatOrder = []string{"host", "p2", "p3"}
	stEmptyNight.Players["host"] = Player{UserID: "host", Name: "玩家1", SeatNumber: 1, Alive: true, Team: "good", Role: "soldier", TrueRole: "soldier"}
	stEmptyNight.Players["p2"] = Player{UserID: "p2", Name: "玩家2", SeatNumber: 2, Alive: true, Team: "good", Role: "saint", TrueRole: "saint"}
	stEmptyNight.Players["p3"] = Player{UserID: "p3", Name: "玩家3", SeatNumber: 3, Alive: true, Team: "evil", Role: "imp", TrueRole: "imp"}
	stEmptyNight.DemonID = "p3"
	stEmptyNight.NightActions = []NightAction{{UserID: "p3", RoleID: "imp", Order: 1, Completed: true}}
	evsEmpty, _, err := HandleCommand(stEmptyNight, types.CommandEnvelope{
		CommandID:   "c5-empty-night",
		RoomID:      stEmptyNight.RoomID,
		Type:        "force_skip_night_action",
		ActorUserID: "host",
	})
	if err != nil {
		t.Fatalf("force_skip_night_action on empty/completed night failed: %v", err)
	}
	if !hasTestEventType(evsEmpty, "phase.day") {
		t.Fatalf("expected phase.day when force-skipping stalled night with all actions completed, got %+v", evsEmpty)
	}
}
