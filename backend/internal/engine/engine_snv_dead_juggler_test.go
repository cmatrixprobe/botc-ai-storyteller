
package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// 复现线上 bug：杂耍艺人当夜被邪魔杀死，仍应在当夜得知猜中几个（BOTC：死亡不清除能力）
func TestSnVDeadJugglerStillLearnsCorrectCount(t *testing.T) {
	state := NewState("snv-juggler-dead")
	state.Edition = "snv"
	state.Phase = PhaseNight
	state.NightCount = 2
	state.SeatOrder = []string{"demon", "jug", "witch", "p4", "p5"}
	state.DemonID = "demon"
	state.Players["demon"] = Player{UserID: "demon", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}
	// 杂耍艺人已被邪魔杀死：Alive=false，且不会排进夜晚行动队列
	state.Players["jug"] = Player{UserID: "jug", SeatNumber: 2, Alive: false, Team: "good", TrueRole: "juggler", Role: "juggler"}
	state.Players["witch"] = Player{UserID: "witch", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "witch", Role: "witch"}
	state.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "dreamer", Role: "dreamer"}
	state.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Alive: true, Team: "good", TrueRole: "artist", Role: "artist"}
	state.SnV = &SnVState{
		JugglerUserID: "jug",
		// 白天公开猜了 2 条，其中 1 条（3号=witch）完全正确
		JugglerGuesses: []JugglerGuess{
			{UserID: "witch", RoleID: "witch"},
			{UserID: "p4", RoleID: "artist"},
		},
	}

	evs := distributeNightInfoSnV(state, types.CommandEnvelope{CommandID: "n2", RoomID: state.RoomID}, nil)
	found := false
	for _, ev := range evs {
		if ev.EventType != "night.info" {
			continue
		}
		var pl map[string]string
		if err := json.Unmarshal(ev.Payload, &pl); err != nil {
			continue
		}
		if pl["role_id"] != "juggler" {
			continue
		}
		found = true
		if pl["user_id"] != "jug" {
			t.Fatalf("info sent to wrong user: %+v", pl)
		}
		if !strings.Contains(pl["message"], "1") {
			t.Fatalf("expected dead juggler to be told 1 correct guess, got message %q", pl["message"])
		}
	}
	if !found {
		t.Fatalf("dead juggler got no night.info event (bug reproduced)")
	}
}
