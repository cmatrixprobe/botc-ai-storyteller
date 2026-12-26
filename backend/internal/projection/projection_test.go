package projection

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestProjectEventStreamHidesOtherPlayersRoleAssignments(t *testing.T) {
	state := engine.NewState("room-1")
	state.Reduce(engine.EventPayload{
		Seq:   1,
		Type:  "player.joined",
		Actor: "viewer",
		Payload: map[string]string{
			"name":        "Viewer",
			"seat_number": "1",
			"role":        "player",
		},
	})
	state.Reduce(engine.EventPayload{
		Seq:   2,
		Type:  "player.joined",
		Actor: "other",
		Payload: map[string]string{
			"name":        "Other",
			"seat_number": "2",
			"role":        "player",
		},
	})

	events := []types.Event{
		{
			RoomID:      "room-1",
			Seq:         3,
			EventType:   "role.assigned",
			ActorUserID: "system",
			Payload: json.RawMessage(`{
				"user_id":"other",
				"role":"chef",
				"true_role":"chef",
				"team":"good"
			}`),
		},
		{
			RoomID:      "room-1",
			Seq:         4,
			EventType:   "role.assigned",
			ActorUserID: "system",
			Payload: json.RawMessage(`{
				"user_id":"viewer",
				"role":"washerwoman",
				"true_role":"drunk",
				"team":"good",
				"is_demon":"false"
			}`),
		},
	}

	projected := ProjectEventStream(state, events, "viewer")
	if len(projected) != 1 {
		t.Fatalf("expected only viewer role assignment to be visible, got %d events", len(projected))
	}

	var payload map[string]string
	if err := json.Unmarshal(projected[0].Data, &payload); err != nil {
		t.Fatalf("failed to decode projected payload: %v", err)
	}
	if payload["user_id"] != "viewer" {
		t.Fatalf("expected viewer role assignment, got %+v", payload)
	}
	if payload["true_role"] != "" || payload["is_demon"] != "" {
		t.Fatalf("expected sensitive fields to be stripped, got %+v", payload)
	}
}

func TestProjectEventStreamKeepsWhisperPrivate(t *testing.T) {
	state := engine.NewState("room-1")
	for idx, userID := range []string{"sender", "recipient", "observer"} {
		state.Reduce(engine.EventPayload{
			Seq:   int64(idx + 1),
			Type:  "player.joined",
			Actor: userID,
			Payload: map[string]string{
				"name":        userID,
				"seat_number": []string{"1", "2", "3"}[idx],
				"role":        "player",
			},
		})
	}

	events := []types.Event{{
		RoomID:      "room-1",
		Seq:         4,
		EventType:   "whisper.sent",
		ActorUserID: "sender",
		Payload: json.RawMessage(`{
			"to_user_id":"recipient",
			"message":"secret"
		}`),
	}}

	if projected := ProjectEventStream(state, events, "observer"); len(projected) != 0 {
		t.Fatalf("expected observer to see no whisper events, got %d", len(projected))
	}
	if projected := ProjectEventStream(state, events, "sender"); len(projected) != 1 {
		t.Fatalf("expected sender to see whisper event, got %d", len(projected))
	}
	if projected := ProjectEventStream(state, events, "recipient"); len(projected) != 1 {
		t.Fatalf("expected recipient to see whisper event, got %d", len(projected))
	}
}

func TestAudit_ProjectionNeverLeaksSecrets(t *testing.T) {
	st := engine.NewState("sec-1")
	st.Phase = engine.PhaseDay
	st.Edition = "snv"
	st.DemonID = "u_demon"
	st.MinionIDs = []string{"u_minion"}
	st.BluffRoles = []string{"chef", "empath", "monk"}
	st.RedHerringID = "u_good"
	st.NightActions = []engine.NightAction{{UserID: "u_demon", RoleID: "fanggu", TargetIDs: []string{"u_good"}}}
	st.BMR = &engine.BMRState{GrandchildID: "u_good"}
	st.SnV = &engine.SnVState{EvilTwinID: "u_minion", GoodTwinID: "u_good"}
	st.Players["u_good"] = engine.Player{UserID: "u_good", SeatNumber: 1, Role: "dreamer", TrueRole: "drunk", Team: "good", Alive: true}
	st.Players["u_minion"] = engine.Player{UserID: "u_minion", SeatNumber: 2, Role: "eviltwin", TrueRole: "eviltwin", Team: "evil", Alive: true}
	st.Players["u_demon"] = engine.Player{UserID: "u_demon", SeatNumber: 3, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}

	// Good player projection must hide ALL secrets
	goodView := ProjectedState(st, ViewerForState(st, "u_good"))
	if goodView.DemonID != "" || len(goodView.MinionIDs) != 0 || len(goodView.BluffRoles) != 0 || goodView.RedHerringID != "" {
		t.Fatalf("good viewer leaked evil/setup secrets: demon=%s minions=%v bluffs=%v rh=%s",
			goodView.DemonID, goodView.MinionIDs, goodView.BluffRoles, goodView.RedHerringID)
	}
	if goodView.BMR != nil || goodView.SnV != nil || len(goodView.NightActions) != 0 {
		t.Fatalf("good viewer leaked internal state: bmr=%v snv=%v actions=%d", goodView.BMR, goodView.SnV, len(goodView.NightActions))
	}
	if goodView.Players["u_good"].TrueRole != "" || goodView.Players["u_good"].Role != "dreamer" {
		t.Fatalf("drunk player must see perceived role 'dreamer' and empty TrueRole, got %+v", goodView.Players["u_good"])
	}
	if goodView.Players["u_demon"].Role != "" || goodView.Players["u_demon"].Team != "" {
		t.Fatalf("good viewer leaked Demon's role/team: %+v", goodView.Players["u_demon"])
	}

	// Minion sees DemonID & MinionIDs, but NOT Demon's BluffRoles!
	minionView := ProjectedState(st, ViewerForState(st, "u_minion"))
	if minionView.DemonID != "u_demon" || len(minionView.BluffRoles) != 0 {
		t.Fatalf("minion viewer should see DemonID but NOT BluffRoles: demon=%s bluffs=%v", minionView.DemonID, minionView.BluffRoles)
	}

	// Demon sees BluffRoles!
	demonView := ProjectedState(st, ViewerForState(st, "u_demon"))
	if len(demonView.BluffRoles) != 3 {
		t.Fatalf("demon viewer should keep 3 BluffRoles, got %v", demonView.BluffRoles)
	}

	// Spectator sees ZERO roles or teams!
	specView := ProjectedState(st, ViewerForState(st, "spectator-99"))
	for uid, p := range specView.Players {
		if p.Role != "" || p.TrueRole != "" || p.Team != "" {
			t.Fatalf("spectator leaked player %s secret: %+v", uid, p)
		}
	}
}
