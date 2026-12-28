package projection

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestProjection_D05_PhilosopherAbilityProjectedStrictlyToSelf(t *testing.T) {
	st := engine.NewState("proj-d05")
	st.Phase = engine.PhaseDay
	st.Players["ph"] = engine.Player{UserID: "ph", SeatNumber: 1, Role: "philosopher", TrueRole: "philosopher", Team: "good", Alive: true}
	st.Players["g2"] = engine.Player{UserID: "g2", SeatNumber: 2, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st.SnV = &engine.SnVState{
		PhilosopherUsed:        true,
		PhilosopherID:          "ph",
		PhilosopherAbilityRole: "savant",
		PhilosopherDrunkID:     "g2",
	}

	// Philosopher sees own philosopher_ability_role
	phProj := ProjectedState(st, types.Viewer{UserID: "ph", IsDM: false})
	if phProj.Players["ph"].PhilosopherAbilityRole != "savant" {
		t.Fatalf("D05 failed: Philosopher must receive own philosopher_ability_role, got %q", phProj.Players["ph"].PhilosopherAbilityRole)
	}
	if phProj.SnV != nil {
		t.Fatal("D05/N01 failed: SnV internal state must still be hidden from non-DM")
	}

	// Other player must NOT see Philosopher's gained role
	otherProj := ProjectedState(st, types.Viewer{UserID: "g2", IsDM: false})
	if otherProj.Players["ph"].PhilosopherAbilityRole != "" || otherProj.Players["g2"].PhilosopherAbilityRole != "" {
		t.Fatalf("D05 leak: non-Philosopher saw philosopher_ability_role: %+v", otherProj.Players)
	}
}

func TestProjection_N01_NoSecretStateLeakToNonDM(t *testing.T) {
	st := engine.NewState("proj-n01")
	st.Phase = engine.PhaseDay
	st.Players["p1"] = engine.Player{
		UserID:      "p1",
		SeatNumber:  1,
		Role:        "slayer",
		TrueRole:    "slayer",
		Team:        "good",
		Alive:       true,
		IsPoisoned:  true,
		IsProtected: true,
		Reminders:   []string{"slayer_claim_used", "no_ability"},
	}
	st.Players["p2"] = engine.Player{
		UserID:      "p2",
		SeatNumber:  2,
		Role:        "empath",
		TrueRole:    "marionette",
		Team:        "evil",
		Alive:       true,
		IsPoisoned:  true,
		IsProtected: true,
		Reminders:   []string{"secret_mark"},
	}

	proj := ProjectedState(st, types.Viewer{UserID: "p1", IsDM: false})
	if proj.Players["p1"].IsPoisoned || proj.Players["p1"].IsProtected {
		t.Fatalf("N01 leak: player saw own poison/protection flags: %+v", proj.Players["p1"])
	}
	if proj.Players["p2"].IsPoisoned || proj.Players["p2"].IsProtected || len(proj.Players["p2"].Reminders) != 0 {
		t.Fatalf("N01 leak: player saw other player's poison/protection/reminders: %+v", proj.Players["p2"])
	}
	if len(proj.Players["p1"].Reminders) != 1 || proj.Players["p1"].Reminders[0] != "slayer_claim_used" {
		t.Fatalf("N01 failed: expected only safe self UI reminder slayer_claim_used, got %v", proj.Players["p1"].Reminders)
	}

	// night.info must strip is_false, is_poisoned, is_drunk for non-DM!
	raw, _ := json.Marshal(map[string]string{
		"user_id":     "p1",
		"role_id":     "empath",
		"message":     "邻居有 1 名邪恶玩家",
		"is_false":    "true",
		"is_poisoned": "true",
		"is_drunk":    "true",
	})
	pe := Project(types.Event{EventType: "night.info", Payload: raw}, st, types.Viewer{UserID: "p1", IsDM: false})
	if pe == nil {
		t.Fatal("expected projected night.info for p1")
	}
	var out map[string]string
	_ = json.Unmarshal(pe.Data, &out)
	if out["is_false"] != "" || out["is_poisoned"] != "" || out["is_drunk"] != "" {
		t.Fatalf("N01 leak: night.info leaked secret flags: %+v", out)
	}

	// Marionette must NOT see evil_team.chat!
	evilMsg := types.Event{EventType: "evil_team.chat", Payload: []byte(`{"message":"kill 1"}`)}
	if Project(evilMsg, st, types.Viewer{UserID: "p2", IsDM: false}) != nil {
		t.Fatal("N01/Marionette leak: Marionette must NOT receive evil_team.chat!")
	}

	// red_herring.assigned and poison.cleared must NEVER be broadcast to non-DM players!
	rhEv := types.Event{EventType: "red_herring.assigned", Payload: []byte(`{"user_id":"p1"}`)}
	if Project(rhEv, st, types.Viewer{UserID: "p1", IsDM: false}) != nil {
		t.Fatal("privacy leak: red_herring.assigned must NOT be visible to non-DM players")
	}
	if Project(rhEv, st, types.Viewer{UserID: "dm", IsDM: true}) == nil {
		t.Fatal("expected DM to receive red_herring.assigned")
	}
	pcEv := types.Event{EventType: "poison.cleared", Payload: []byte(`null`)}
	if Project(pcEv, st, types.Viewer{UserID: "p1", IsDM: false}) != nil {
		t.Fatal("privacy leak: poison.cleared must NOT be visible to non-DM players")
	}

	// reminder.added: Butler master reminder only visible to that player & DM, never other players; secret reminders blocked for all non-DM!
	masterEv := types.Event{EventType: "reminder.added", Payload: []byte(`{"user_id":"p1","reminder":"master:p2"}`)}
	if Project(masterEv, st, types.Viewer{UserID: "p2", IsDM: false}) != nil {
		t.Fatal("privacy leak: Butler master reminder leaked to another player")
	}
	if Project(masterEv, st, types.Viewer{UserID: "p1", IsDM: false}) == nil {
		t.Fatal("expected Butler to receive own master reminder")
	}
	secretRemEv := types.Event{EventType: "reminder.added", Payload: []byte(`{"user_id":"p1","reminder":"slayer_real_used"}`)}
	if Project(secretRemEv, st, types.Viewer{UserID: "p1", IsDM: false}) != nil {
		t.Fatal("privacy leak: secret reminder must NOT be visible to non-DM player")
	}

	// CerenovusMadRole & MezephelesWord must be projected STRICTLY to the respective player only!
	stSec := engine.NewState("r-proj-mad-mez")
	stSec.Phase = engine.PhaseDay
	stSec.SnV = &engine.SnVState{CerenovusTargetID: "p1", CerenovusMadRole: "chef"}
	stSec.Exp = &engine.ExpState{MezephelesWord: "星尘"}
	stSec.Players["p1"] = engine.Player{UserID: "p1", SeatNumber: 1, Alive: true, Team: "good", Role: "oracle", TrueRole: "oracle"}
	stSec.Players["p2"] = engine.Player{UserID: "p2", SeatNumber: 2, Alive: true, Team: "evil", Role: "mezepheles", TrueRole: "mezepheles"}
	stSec.Players["p3"] = engine.Player{UserID: "p3", SeatNumber: 3, Alive: true, Team: "good", Role: "chef", TrueRole: "chef"}

	v1 := ProjectedState(stSec, types.Viewer{UserID: "p1", IsDM: false})
	if v1.Players["p1"].CerenovusMadRole != "chef" || v1.Players["p2"].MezephelesWord != "" || v1.Players["p1"].MezephelesWord != "" {
		t.Fatalf("unexpected projection for p1: %+v", v1.Players)
	}
	v2 := ProjectedState(stSec, types.Viewer{UserID: "p2", IsDM: false})
	if v2.Players["p2"].MezephelesWord != "星尘" || v2.Players["p1"].CerenovusMadRole != "" {
		t.Fatalf("unexpected projection for p2: %+v", v2.Players)
	}
	v3 := ProjectedState(stSec, types.Viewer{UserID: "p3", IsDM: false})
	if v3.Players["p1"].CerenovusMadRole != "" || v3.Players["p2"].MezephelesWord != "" {
		t.Fatalf("privacy leak: p3 saw CerenovusMadRole or MezephelesWord: %+v", v3.Players)
	}

	// PendingNightPrompt must be projected STRICTLY to the currently-blocking player (zero leak to others)
	stNight := engine.NewState("r-proj-prompt")
	stNight.Phase = engine.PhaseNight
	stNight.NightCount = 2
	stNight.Players["p1"] = engine.Player{UserID: "p1", SeatNumber: 1, Alive: true, Team: "evil", Role: "poisoner", TrueRole: "poisoner"}
	stNight.Players["p2"] = engine.Player{UserID: "p2", SeatNumber: 2, Alive: true, Team: "good", Role: "fortuneteller", TrueRole: "fortuneteller"}
	stNight.NightActions = []engine.NightAction{
		{UserID: "p1", RoleID: "poisoner", ActionType: "select_one", Order: 1, Completed: true},
		{UserID: "p2", RoleID: "fortuneteller", ActionType: "select_two", Order: 2, Completed: false},
	}
	vp1 := ProjectedState(stNight, types.Viewer{UserID: "p1", IsDM: false})
	if vp1.PendingNightPrompt != nil {
		t.Fatalf("privacy leak: p1 should NOT see p2's PendingNightPrompt, got %+v", vp1.PendingNightPrompt)
	}
	vp2 := ProjectedState(stNight, types.Viewer{UserID: "p2", IsDM: false})
	if vp2.PendingNightPrompt == nil || vp2.PendingNightPrompt.RoleID != "fortuneteller" || vp2.PendingNightPrompt.ActionType != "select_two" {
		t.Fatalf("expected p2 to recover PendingNightPrompt(fortuneteller/select_two), got %+v", vp2.PendingNightPrompt)
	}

	// Ravenkeeper second-phase wake also projects strictly to Ravenkeeper
	stNight.AwaitingRavenkeeper = true
	stNight.RavenkeeperPendingID = "p2"
	vp2RK := ProjectedState(stNight, types.Viewer{UserID: "p2", IsDM: false})
	if vp2RK.PendingNightPrompt == nil || vp2RK.PendingNightPrompt.RoleID != "ravenkeeper" || vp2RK.PendingNightPrompt.ActionType != "select_one" {
		t.Fatalf("expected p2 to recover ravenkeeper PendingNightPrompt, got %+v", vp2RK.PendingNightPrompt)
	}
	if ProjectedState(stNight, types.Viewer{UserID: "p1", IsDM: false}).PendingNightPrompt != nil {
		t.Fatal("privacy leak: p1 should NOT see p2's ravenkeeper PendingNightPrompt")
	}
}
