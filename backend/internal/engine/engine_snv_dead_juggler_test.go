package engine

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// Official SnV rule: a dead Juggler loses their ability and does NOT wake or learn their Day 1 count.
func TestSnVDeadJugglerGetsNoInfo(t *testing.T) {
	state := NewState("snv-juggler-dead")
	state.Edition = "snv"
	state.Phase = PhaseNight
	state.NightCount = 2
	state.SeatOrder = []string{"demon", "jug", "witch", "p4", "p5"}
	state.DemonID = "demon"
	state.Players["demon"] = Player{UserID: "demon", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}
	state.Players["jug"] = Player{UserID: "jug", SeatNumber: 2, Alive: false, Team: "good", TrueRole: "juggler", Role: "juggler"}
	state.Players["witch"] = Player{UserID: "witch", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "witch", Role: "witch"}
	state.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "dreamer", Role: "dreamer"}
	state.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Alive: true, Team: "good", TrueRole: "artist", Role: "artist"}
	state.SnV = &SnVState{
		JugglerUserID: "jug",
		JugglerGuesses: []JugglerGuess{
			{UserID: "witch", RoleID: "witch"},
			{UserID: "p4", RoleID: "artist"},
		},
	}

	evs := distributeNightInfoSnV(state, types.CommandEnvelope{CommandID: "n2", RoomID: state.RoomID}, nil)
	for _, ev := range evs {
		if ev.EventType != "night.info" {
			continue
		}
		var pl map[string]string
		if err := json.Unmarshal(ev.Payload, &pl); err == nil && pl["role_id"] == "juggler" {
			t.Fatalf("expected dead juggler to receive no night.info, got %+v", pl)
		}
	}
}

func TestSnVJugglerRejectedAfterDay1(t *testing.T) {
	state := NewState("snv-juggler-d2")
	state.Edition = "snv"
	state.Phase = PhaseDay
	state.DayCount = 2
	state.Players["jug"] = Player{UserID: "jug", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "juggler", Role: "juggler"}
	state.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "artist", Role: "artist"}
	payload, _ := json.Marshal(map[string]interface{}{
		"guesses": []JugglerGuess{{UserID: "p2", RoleID: "artist"}},
	})
	_, _, err := handleJugglerGuess(state, types.CommandEnvelope{
		CommandID: "g2", RoomID: state.RoomID, ActorUserID: "jug", Payload: payload,
	})
	if err == nil {
		t.Fatalf("expected juggler guess on Day 2 to be rejected")
	}
}
