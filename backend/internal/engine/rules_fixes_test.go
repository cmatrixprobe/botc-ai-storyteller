package engine

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestScarletWomanNotQueuedNight2Plus(t *testing.T) {
	assignments := map[string]game.Assignment{
		"sw":  {UserID: "sw", TrueRole: "scarletwoman", PerceivedRole: "scarletwoman", Team: game.TeamEvil},
		"imp": {UserID: "imp", TrueRole: "imp", PerceivedRole: "imp", Team: game.TeamEvil},
	}
	actions := game.GenerateNightOrder(game.GetAllRoles(), assignments, false)
	for _, a := range actions {
		if a.RoleID == "scarletwoman" {
			t.Fatalf("passive Scarlet Woman must not be queued on Night 2+, got %+v", a)
		}
	}
	engineActs := buildEngineNightActions(actions, false)
	for _, a := range engineActs {
		if a.RoleID == "scarletwoman" {
			t.Fatalf("passive Scarlet Woman must not appear in engine night queue, got %+v", a)
		}
	}
}

func TestMayorWinDuskOnlyAndBlockedByEvilTwin(t *testing.T) {
	st := NewState("mayor-win")
	st.Phase = PhaseDay
	st.DayCount = 3
	st.ExecutionOccurredToday = false
	st.Players["m"] = Player{UserID: "m", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "mayor", Role: "mayor"}
	st.Players["d"] = Player{UserID: "d", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "imp", Role: "imp"}
	st.Players["v"] = Player{UserID: "v", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "chef", Role: "chef"}

	// Mid-day check must NOT award Mayor win
	if ended, _, _ := st.CheckWinCondition(); ended {
		t.Fatalf("Mayor must not win mid-day before dusk")
	}
	// Dusk check DOES award Mayor win
	if ended, winner, _ := st.CheckWinConditionAtDusk(); !ended || winner != "good" {
		t.Fatalf("expected Mayor good win at dusk, got ended=%v winner=%s", ended, winner)
	}
	// Evil Twin pair active blocks Mayor win even at dusk
	st.Players["et"] = Player{UserID: "et", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "eviltwin", Role: "eviltwin"}
	st.SnV = &SnVState{EvilTwinID: "et", GoodTwinID: "m"}
	if ended, _, _ := st.CheckWinConditionAtDusk(); ended {
		t.Fatalf("Evil Twin pair must block Mayor dusk win")
	}
}

func TestDeadVirginDoesNotTrigger(t *testing.T) {
	st := NewState("dead-virgin")
	st.Phase = PhaseNomination
	st.SubPhase = SubPhaseNominationOpen
	st.Players["v"] = Player{UserID: "v", SeatNumber: 1, Alive: false, Team: "good", TrueRole: "virgin", Role: "virgin"}
	st.Players["tf"] = Player{UserID: "tf", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "chef", Role: "chef"}
	st.Players["d"] = Player{UserID: "d", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "imp", Role: "imp"}
	st.SeatOrder = []string{"v", "tf", "d"}

	evs, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID: "nom1", RoomID: st.RoomID, Type: "nominate", ActorUserID: "tf",
		Payload: json.RawMessage(`{"nominee":"v"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.EventType == "player.died" || ev.EventType == "execution.resolved" {
			t.Fatalf("dead Virgin must not execute nominator, got event %s", ev.EventType)
		}
	}
}

func TestNightTargetValidation_MonkAndButlerSelfRejected(t *testing.T) {
	st := NewState("val-targets")
	st.Phase = PhaseNight
	st.Players["m"] = Player{UserID: "m", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "monk", Role: "monk"}
	st.Players["b"] = Player{UserID: "b", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "butler", Role: "butler"}

	if err := validateNightActionTargets(st, "m", "monk", []string{"m"}, ""); err == nil {
		t.Fatalf("Monk self-protection must be rejected")
	}
	if err := validateNightActionTargets(st, "b", "butler", []string{"b"}, ""); err == nil {
		t.Fatalf("Butler self-master must be rejected")
	}
}

func TestPukkaGoonOrderSavesPrevVictim(t *testing.T) {
	st := NewState("pukka-goon")
	st.Edition = "bmr"
	st.Phase = PhaseNight
	st.NightCount = 2
	st.DemonID = "pukka"
	st.Players["pukka"] = Player{UserID: "pukka", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "pukka", Role: "pukka"}
	st.Players["prev"] = Player{UserID: "prev", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "sailor", Role: "sailor"}
	st.Players["goon"] = Player{UserID: "goon", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "goon", Role: "goon"}
	st.SeatOrder = []string{"pukka", "prev", "goon"}
	st.BMR = &BMRState{PukkaPoisonedID: "prev", DrunkTurns: map[string]int{}}
	st.NightActions = []NightAction{
		{UserID: "pukka", RoleID: "pukka", TargetIDs: []string{"goon"}, Completed: true},
	}

	evs := resolveNightBMRDemon(st, types.CommandEnvelope{CommandID: "n2", RoomID: st.RoomID}, nil, &bmrNightRunCtx{})
	for _, ev := range evs {
		if ev.EventType == "player.died" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["user_id"] == "prev" {
				t.Fatalf("Pukka picking Goon must become drunk immediately and NOT kill prevVictim")
			}
		}
	}
}
