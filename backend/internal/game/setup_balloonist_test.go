package game

import (
	"slices"
	"testing"
)

func TestBalloonistCanKeepBaseOrAddAnOutsider(t *testing.T) {
	stock := []Role{*GetRoleByID("balloonist"), *GetRoleByID("chef"), *GetRoleByID("widow"), *GetRoleByID("imp")}
	extra := *GetRoleByID("recluse")
	ran := [2]bool{}
	for i := 0; i < 64; i++ {
		dealt := slices.Clone(stock)
		added, err := maybeAddBalloonistOutsider(dealt, []Role{extra})
		if err != nil {
			t.Fatal(err)
		}
		if dealt[0].ID != "balloonist" || dealt[2].ID != "widow" || dealt[3].ID != "imp" {
			t.Fatalf("unexpected replacement %+v", dealt)
		}
		if added {
			ran[1] = true
			if dealt[1].ID != "recluse" {
				t.Fatal("+1 branch didn't add the Outsider")
			}
		} else {
			ran[0] = true
			if dealt[1].ID != "chef" {
				t.Fatal("+0 branch altered the board")
			}
		}
		if ran[0] && ran[1] {
			return
		}
	}
	t.Fatalf("expected both documented setup branches, saw %v", ran)
}
