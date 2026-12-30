package engine

import (
	"context"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

func interactionPlayer(id, role, team string, seat int) Player {
	return Player{UserID: id, Role: role, TrueRole: role, Team: team, SeatNumber: seat, Alive: true, HasGhostVote: true}
}

func TestExorcistChangesRealDemonWakeNotLunatic(t *testing.T) {
	for _, poisoned := range []bool{false, true} {
		name := "healthy"
		if poisoned {
			name = "poisoned"
		}
		t.Run(name, func(t *testing.T) {
			s := NewState("room")
			s.Edition = string(game.EditionUncertainDeath)
			s.Phase = PhaseNight
			s.NightCount = 2
			s.DemonID = "d"
			s.Players["d"] = interactionPlayer("d", "po", "evil", 1)
			s.Players["l"] = interactionPlayer("l", "lunatic", "good", 2)
			s.Players["x"] = interactionPlayer("x", "exorcist", "good", 3)
			s.Players["p"] = interactionPlayer("p", "poisoner", "evil", 4)
			s.Players["g"] = interactionPlayer("g", "artist", "good", 5)
			xTarget := "d"
			poisonTarget := "g"
			if poisoned {
				poisonTarget = "x"
			}
			s.NightActions = []NightAction{
				{UserID: "p", RoleID: "poisoner", Completed: true, TargetIDs: []string{poisonTarget}},
				{UserID: "x", RoleID: "exorcist", Completed: true, TargetIDs: []string{xTarget}},
				{UserID: "d", RoleID: "po"},
				{UserID: "l", RoleID: "po"},
			}
			cmd := regCmd(s.RoomID, "x", "ability", nil)
			events, prompted := nextNightWake(&s, cmd, nil)
			if !prompted {
				t.Fatal("next waking player missing")
			}
			if got := s.NightActions[2].Completed; got == poisoned {
				t.Fatalf("Demon completion=%t for poisoned=%t", got, poisoned)
			}
			if len(events) == 0 || s.NightActions[3].Completed {
				t.Fatal("Lunatic must not be suppressed")
			}
			if !poisoned {
				s.NightActions[3].Completed = true
				applyEventsToState(&s, resolveNightAuto(s, cmd, nil))
				if s.BMR.WokeTonight["d"] || !s.BMR.WokeTonight["l"] {
					t.Fatalf("incorrect Chambermaid wake set: %v", s.BMR.WokeTonight)
				}
			}
		})
	}
}

type volunteerRulingJudge struct {
	game.StorytellerJudge
	misregister     bool
	expectedMadness []string
}

func (j *volunteerRulingJudge) JudgeMisregistration(_ context.Context, r game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	return &game.MisregistrationDecision{ShouldMisregister: j.misregister, ApparentRoleID: "chef"}, nil
}
func (j *volunteerRulingJudge) JudgeSnVDecision(_ context.Context, r game.SnVDecisionRequest) (*game.SnVDecisionResult, error) {
	j.expectedMadness = append(j.expectedMadness, r.ExpectedRole)
	return &game.SnVDecisionResult{BoolResult: r.ExpectedRole == "outsider"}, nil
}

func TestSpyRegistrationForVirginAndConvertedTownsfolk(t *testing.T) {
	s := NewState("room")
	s.Edition = "tb"
	s.Players["s"] = interactionPlayer("s", "spy", "evil", 1)
	j := &volunteerRulingJudge{misregister: true}
	if !registersAsVirginTownsfolk(s, s.Players["s"], "v", j) {
		t.Fatal("healthy Spy may register as Townsfolk")
	}
	j.misregister = false
	if registersAsVirginTownsfolk(s, s.Players["s"], "v", j) {
		t.Fatal("negative ruling still registered")
	}
	j.misregister = true
	s.Reduce(EventPayload{Type: "player.poisoned", Payload: map[string]string{"user_id": "s"}})
	if registersAsVirginTownsfolk(s, s.Players["s"], "v", j) {
		t.Fatal("poisoned Spy registered")
	}
	if !registersAsVirginTownsfolk(s, interactionPlayer("e", "chef", "evil", 2), "v", j) {
		t.Fatal("alignment change does not change character type")
	}
}

func TestDualMadnessExecutionReplaysIntoGodfatherDayDeath(t *testing.T) {
	s := NewState("room")
	s.Edition = "ud"
	s.Phase = PhaseDay
	s.DayCount = 1
	s.NightCount = 1
	s.DemonID = "d"
	s.Players["m"] = interactionPlayer("m", "mutant", "good", 1)
	s.Players["c"] = interactionPlayer("c", "cerenovus", "evil", 2)
	s.Players["d"] = interactionPlayer("d", "pukka", "evil", 3)
	s.Players["g"] = interactionPlayer("g", "godfather", "evil", 4)
	s.Players["f"] = interactionPlayer("f", "chef", "good", 5)
	s.Players["o"] = interactionPlayer("o", "oracle", "good", 6)
	s.SnV = &SnVState{CerenovusTargetID: "m", CerenovusMadRole: "sweetheart", CerenovusChallengePending: true}
	j := &volunteerRulingJudge{}
	evs := checkSnVMadnessPublicChat(s, regCmd(s.RoomID, "m", "public_chat", nil), "我是心上人，我是外来者。", j)
	applyEventsToState(&s, evs)
	if len(j.expectedMadness) != 2 || j.expectedMadness[0] != "sweetheart" || j.expectedMadness[1] != "outsider" {
		t.Fatalf("rules checked: %v", j.expectedMadness)
	}
	if s.Players["m"].Alive || !s.ExecutionOccurredToday || !s.DaytimeOutsiderDeath || s.SnV.CerenovusChallengePending {
		t.Fatal("madness execution state not persisted")
	}
	dusk, _ := resolveBMRExecutionAndDusk(s, regCmd(s.RoomID, "c", "advance_phase", nil), nil)
	applyEventsToState(&s, dusk)
	if !s.BMR.OutsiderExecutedToday {
		t.Fatal("Godfather did not track madness execution")
	}
}

func TestDawnPayloadReportsAbsoluteDayOnEachPath(t *testing.T) {
	state := NewState("room")
	state.DayCount = 2
	state.NightCount = 3
	state.Phase = PhaseNight
	state.PendingNightDeathSeats = []int{4}
	standard := buildPhaseDayPayload(state, nil)
	afterWake := buildPhaseDayPayloadFromRecordedDeaths(state)
	if standard["day_count"] != "3" || afterWake["day_count"] != "3" || afterWake["night_deaths"] != "[4]" {
		t.Fatalf("dawn payloads do not agree: regular=%v, late wake=%v", standard, afterWake)
	}
}
