package engine

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestTakeoverBotReplacesAllReferences(t *testing.T) {
	st := NewState("room-takeover")
	st.Phase = PhaseDay
	st.OwnerID = "owner-1"
	st.Players["owner-1"] = Player{UserID: "owner-1", Name: "房主", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.Players["bot-abc"] = Player{UserID: "bot-abc", Name: "Alice", SeatNumber: 2, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true, HasGhostVote: true}
	st.Players["p3"] = Player{UserID: "p3", Name: "Bob", SeatNumber: 3, Role: "butler", TrueRole: "butler", Team: "good", Alive: true, ButlerMaster: "bot-abc"}
	st.SeatOrder = []string{"owner-1", "bot-abc", "p3"}
	st.DemonID = "bot-abc"
	st.OnTheBlock = &OnTheBlockInfo{UserID: "bot-abc", SeatNumber: 2, VotesFor: 3}
	st.Nomination = &Nomination{
		Nominator: "owner-1",
		Nominee:   "bot-abc",
		VoteOrder: []string{"p3", "owner-1", "bot-abc"},
		Votes:     map[string]bool{"bot-abc": true},
	}

	raw, _ := json.Marshal(map[string]string{
		"bot_user_id":    "bot-abc",
		"target_user_id": "human-9",
		"target_name":    "迟到好友",
	})
	evs, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID:   "cmd-1",
		RoomID:      "room-takeover",
		Type:        "takeover_bot",
		ActorUserID: "owner-1",
		Payload:     raw,
	})
	if err != nil || len(evs) != 1 {
		t.Fatalf("takeover_bot failed: evs=%d err=%v", len(evs), err)
	}
	applyEventsToState(&st, evs)

	if _, stillBot := st.Players["bot-abc"]; stillBot {
		t.Fatal("expected bot-abc to be removed from Players")
	}
	np, ok := st.Players["human-9"]
	if !ok || np.SeatNumber != 2 || np.TrueRole != "imp" || np.Name != "迟到好友" {
		t.Fatalf("unexpected taken-over player: %+v", np)
	}
	if st.DemonID != "human-9" {
		t.Fatalf("expected DemonID swapped to human-9, got %s", st.DemonID)
	}
	if st.SeatOrder[1] != "human-9" {
		t.Fatalf("expected SeatOrder[1]=human-9, got %+v", st.SeatOrder)
	}
	if st.Players["p3"].ButlerMaster != "human-9" {
		t.Fatalf("expected ButlerMaster swapped to human-9, got %s", st.Players["p3"].ButlerMaster)
	}
	if st.OnTheBlock.UserID != "human-9" || st.Nomination.Nominee != "human-9" || !st.Nomination.Votes["human-9"] {
		t.Fatalf("expected nomination/onTheBlock swapped: otb=%+v nom=%+v", st.OnTheBlock, st.Nomination)
	}
}

func TestMixedEditionBoardDetection(t *testing.T) {
	st := NewState("mixed-1")
	st.Edition = "tb"
	st.Players["u1"] = Player{UserID: "u1", Role: "washerwoman", TrueRole: "washerwoman"}
	st.Players["u2"] = Player{UserID: "u2", Role: "imp", TrueRole: "imp"}
	if isMixedEditionBoard(st) {
		t.Fatal("pure TB board should not be detected as mixed")
	}
	st.Players["u3"] = Player{UserID: "u3", Role: "dreamer", TrueRole: "dreamer"}
	if !isMixedEditionBoard(st) {
		t.Fatal("TB + SnV board should be detected as mixed")
	}
}

func TestAdvancePhaseNightRejectsDoubleCallDuringNight(t *testing.T) {
	st := NewState("night-guard")
	st.Phase = PhaseNight
	st.OwnerID = "owner-1"
	st.Players["owner-1"] = Player{UserID: "owner-1", SeatNumber: 1, Alive: true}

	_, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID:   "c-dbl",
		RoomID:      "night-guard",
		Type:        "advance_phase",
		ActorUserID: "owner-1",
		Payload:     json.RawMessage(`{"phase":"night"}`),
	})
	if err == nil {
		t.Fatal("expected advance_phase(night) during PhaseNight to be rejected")
	}
}

func TestSnVEmptyNightAutoAdvancesToDay(t *testing.T) {
	// Reproduce R8 Evil Twin endgame: Fang Gu is executed on Day 3 while Evil Twin + Good Twin
	// remain alive, leaving ZERO roles with an other-night action. Night must auto-dawn to Day!
	st := NewState("snv-empty-night")
	st.Edition = "snv"
	st.Phase = PhaseDay
	st.DayCount = 3
	st.NightCount = 3
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "GoodTwin", SeatNumber: 1, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "EvilTwin", SeatNumber: 2, Role: "eviltwin", TrueRole: "eviltwin", Team: "evil", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Savant", SeatNumber: 3, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "FangGu", SeatNumber: 4, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4"}
	st.DemonID = "u4"
	st.OnTheBlock = &OnTheBlockInfo{UserID: "u4", SeatNumber: 4, VotesFor: 3}
	st.SnV = &SnVState{GoodTwinID: "u1", EvilTwinID: "u2"}

	evs, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID:   "c-dusk",
		RoomID:      "snv-empty-night",
		Type:        "advance_phase",
		ActorUserID: "u1",
		Payload:     json.RawMessage(`{"phase":"night"}`),
	})
	if err != nil {
		t.Fatalf("advance_phase failed: %v", err)
	}
	applyEventsToState(&st, evs)
	if st.Phase != PhaseDay || st.DayCount != 4 {
		t.Fatalf("expected empty SnV night to auto-dawn to Day 4, got phase=%s day=%d", st.Phase, st.DayCount)
	}
}

func TestSeatReboundMidGamePreservesRoleSeatAndNightReference(t *testing.T) {
	st := NewState("room-rebound")
	st.Phase = PhaseFirstNight
	st.OwnerID = "old-seat1"
	st.Players["old-seat1"] = Player{
		UserID: "old-seat1", Name: "Cmatrix", SeatNumber: 1,
		Role: "empath", TrueRole: "empath", Team: "good", Alive: true, HasGhostVote: true,
	}
	st.Players["p2"] = Player{UserID: "p2", Name: "lsh", SeatNumber: 2, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.SeatOrder = []string{"old-seat1", "p2"}
	st.DemonID = "p2"
	st.NightActions = []NightAction{{UserID: "old-seat1", RoleID: "empath", Order: 36, ActionType: "info"}}
	st.CurrentAction = 0
	st.SnV = &SnVState{CerenovusTargetID: "old-seat1", ArtistUsedBy: map[string]bool{"old-seat1": true}, SavantUsedDayBy: map[string]int{"old-seat1": 3}}

	raw, _ := json.Marshal(map[string]string{
		"name": "Cmatrix",
	})
	evs, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID:       "cmd-reclaim-midgame",
		RoomID:          "room-rebound",
		Type:            "join",
		ActorUserID:     "new-seat1",
		Payload:         raw,
		ReclaimSeatFrom: "old-seat1",
	})
	if err != nil || len(evs) != 1 || evs[0].EventType != "seat.rebound" {
		t.Fatalf("expected seat.rebound event, got evs=%+v err=%v", evs, err)
	}
	applyEventsToState(&st, evs)
	if _, oldExists := st.Players["old-seat1"]; oldExists {
		t.Fatal("expected old identity removed from Players")
	}
	np, ok := st.Players["new-seat1"]
	if !ok || np.SeatNumber != 1 || np.Role != "empath" || np.TrueRole != "empath" || np.Team != "good" || np.Name != "Cmatrix" {
		t.Fatalf("expected role/seat preserved on new identity, got %+v", np)
	}
	if st.OwnerID != "new-seat1" {
		t.Fatalf("expected OwnerID transferred, got %q", st.OwnerID)
	}
	if st.SeatOrder[0] != "new-seat1" {
		t.Fatalf("expected SeatOrder preserved with new identity, got %+v", st.SeatOrder)
	}
	if len(st.NightActions) != 1 || st.NightActions[0].UserID != "new-seat1" {
		t.Fatalf("expected pending NightAction rebound to new identity, got %+v", st.NightActions)
	}
	if !st.SnV.ArtistUsedBy["new-seat1"] || st.SnV.ArtistUsedBy["old-seat1"] || st.SnV.SavantUsedDayBy["new-seat1"] != 3 {
		t.Fatalf("expected daytime ability uses to move with the seat: %+v", st.SnV)
	}
	if st.SnV.CerenovusTargetID != "new-seat1" {
		t.Fatalf("expected edition state reference rebound, got %+v", st.SnV)
	}
}

func TestHostCanReassignOfflineHumanSeat(t *testing.T) {
	st := NewState("room-host-rebind")
	st.Phase = PhaseDay
	st.OwnerID = "owner-1"
	st.Players["owner-1"] = Player{UserID: "owner-1", Name: "房主", SeatNumber: 1, Alive: true}
	st.Players["old-human"] = Player{UserID: "old-human", Name: "离线1号", SeatNumber: 2, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.SeatOrder = []string{"owner-1", "old-human"}

	raw, _ := json.Marshal(map[string]string{
		"bot_user_id":    "old-human",
		"target_user_id": "new-man",
		"target_name":    "新玩家",
	})
	evs, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID:   "cmd-host-rebind",
		RoomID:      "room-host-rebind",
		Type:        "takeover_bot",
		ActorUserID: "owner-1",
		Payload:     raw,
	})
	if err != nil || len(evs) != 1 || evs[0].EventType != "seat.rebound" {
		t.Fatalf("expected seat.rebound event, got evs=%+v err=%v", evs, err)
	}
	applyEventsToState(&st, evs)
	np, ok := st.Players["new-man"]
	if !ok || np.SeatNumber != 2 || np.TrueRole != "chef" || np.Name != "新玩家" {
		t.Fatalf("expected human seat reassigned preserving role, got %+v", np)
	}
}
