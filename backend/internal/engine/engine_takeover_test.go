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
