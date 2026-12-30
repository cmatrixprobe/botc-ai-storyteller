package projection

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestLunaticDisguiseDoesNotGrantRealEvilAccess(t *testing.T) {
	st := engine.NewState("room")
	st.Phase = engine.PhaseNight
	st.DemonID = "d"
	st.MinionIDs = []string{"m"}
	st.Players["l"] = engine.Player{UserID: "l", Role: "po", TrueRole: "lunatic", Team: "good", Alive: true}
	v := ViewerForState(st, "l")
	result := ProjectedState(st, v)
	if p := result.Players["l"]; p.Role != "po" || p.Team != "evil" || p.TrueRole != "" {
		t.Fatalf("own projection=%+v", p)
	}
	if result.DemonID != "" || len(result.MinionIDs) != 0 {
		t.Fatal("real demon or minion disclosed")
	}
	ev := types.Event{EventType: "role.assigned", Payload: json.RawMessage(`{"user_id":"l","role":"po","true_role":"lunatic","team":"good"}`)}
	var d map[string]string
	if err := json.Unmarshal(sanitizePayload(ev, v), &d); err != nil {
		t.Fatal(err)
	}
	if d["team"] != "evil" || d["true_role"] != "" {
		t.Fatalf("role event disagrees with disguise: %v", d)
	}
	if allowed(types.Event{EventType: "evil_team.chat"}, st, v) {
		t.Fatal("Lunatic allowed to read real evil chat")
	}
}
