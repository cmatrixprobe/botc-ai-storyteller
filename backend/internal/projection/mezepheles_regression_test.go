package projection

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestMezephelesRegistrationProjectionDoesNotRevealPoison(t *testing.T) {
	for _, command := range []struct{ kind, actor, body string }{
		{"public_chat", "g", `{"message":"星辰"}`},
		{"mezepheles_confirm", "mez", `{"target":"g"}`},
	} {
		t.Run(command.kind, func(t *testing.T) {
			for _, poisoned := range []bool{false, true} {
				s := engine.NewState("mez-reload")
				s.Phase, s.Exp = engine.PhaseDay, &engine.ExpState{MezephelesWord: "星辰"}
				s.Players["mez"] = engine.Player{UserID: "mez", TrueRole: "mezepheles", Role: "mezepheles", Alive: true, Team: "evil", IsPoisoned: poisoned}
				s.Players["g"] = engine.Player{UserID: "g", TrueRole: "chef", Role: "chef", Alive: true, Team: "good", SeatNumber: 2}
				events, _, err := engine.HandleCommand(s, types.CommandEnvelope{RoomID: s.RoomID, ActorUserID: command.actor, Type: command.kind, Payload: []byte(command.body)})
				if err != nil {
					t.Fatal(err)
				}
				confirmed := false
				for _, ev := range events {
					var payload map[string]string
					if err := json.Unmarshal(ev.Payload, &payload); err != nil {
						t.Fatal(err)
					}
					s.Reduce(engine.EventPayload{Type: ev.EventType, Actor: ev.ActorUserID, Payload: payload})
					if payload["info_type"] == "mezepheles_confirm" {
						confirmed = allowed(ev, s, ViewerForState(s, "mez")) && !allowed(ev, s, ViewerForState(s, "g"))
					}
				}
				view := ProjectedState(s, ViewerForState(s, "mez"))
				own := view.Players["mez"]
				if !confirmed || !own.MezephelesUsed || own.MezephelesConverted || own.IsPoisoned || view.Exp != nil {
					t.Fatalf("private event and refreshed projection differ (poisoned=%t): %+v", poisoned, own)
				}
				if ProjectedState(s, ViewerForState(s, "g")).Players["mez"].MezephelesUsed {
					t.Fatal("an unrelated player saw the registration status")
				}
			}
		})
	}
}
