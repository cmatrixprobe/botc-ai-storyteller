package engine

import (
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

// Review must show dynamic Sects & Violets malfunction: a Townsfolk neighbour of a healthy
// No Dashii is poisoned even though the static IsPoisoned flag stays false.
func TestSnVMalfunctionStatusNoDashiiNeighbour(t *testing.T) {
	state := State{
		Edition: string(game.EditionSectsAndViolet),
		Players: map[string]Player{
			"u1": {UserID: "u1", SeatNumber: 1, TrueRole: "nodashii", Alive: true},
			"u2": {UserID: "u2", SeatNumber: 2, TrueRole: "snakecharmer", Alive: true},
			"u3": {UserID: "u3", SeatNumber: 3, TrueRole: "artist", Alive: true},
			"u4": {UserID: "u4", SeatNumber: 4, TrueRole: "savant", Alive: true},
		},
		DemonID:   "u1",
		SeatOrder: []string{"u1", "u2", "u3", "u4"},
	}

	if poisoned, drunk := SnVMalfunctionStatus(state, "u2"); !poisoned || drunk {
		t.Fatalf("expected neighbour snakecharmer poisoned, got poisoned=%v drunk=%v", poisoned, drunk)
	}
	if poisoned, drunk := SnVMalfunctionStatus(state, "u3"); poisoned || drunk {
		t.Fatalf("expected far artist unaffected, got poisoned=%v drunk=%v", poisoned, drunk)
	}
	if poisoned, drunk := SnVMalfunctionStatus(state, "u1"); poisoned || drunk {
		t.Fatalf("expected healthy demon unaffected, got poisoned=%v drunk=%v", poisoned, drunk)
	}

	// Sweetheart drunk is reported as drunk, not poisoned.
	state.SnV = &SnVState{SweetheartDrunkID: "u4"}
	if poisoned, drunk := SnVMalfunctionStatus(state, "u4"); poisoned || !drunk {
		t.Fatalf("expected sweetheart drunk, got poisoned=%v drunk=%v", poisoned, drunk)
	}
}
