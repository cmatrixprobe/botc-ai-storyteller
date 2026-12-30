package engine

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestMadnessExecutionCancelsVoteAndRunsMixedDusk(t *testing.T) {
	s := madnessDayFixture("mutant", "vortox", "godfather", "cannibal", "chef")
	s.Phase, s.SubPhase = PhaseVoting, SubPhaseVoting
	s.Nomination = &Nomination{Nominator: "p3", Nominee: "p1", Votes: map[string]bool{}}
	s.OnTheBlock = &OnTheBlockInfo{UserID: "p3"}
	s.BMR = &BMRState{DrunkTurns: map[string]int{"p3": 2}}
	ghost := interactionPlayer("ghost", "oracle", "good", 6)
	ghost.Alive = false
	s.Players[ghost.UserID] = ghost
	s.SeatOrder = append(s.SeatOrder, ghost.UserID)

	events := breakMadnessForTest(t, &s, "p1", nil)
	if s.Phase != PhaseNight || s.Nomination.Result != "cancelled" || !s.Nomination.Resolved || s.OnTheBlock != nil {
		t.Fatalf("active nomination was not cancelled before night: %v", events)
	}
	assertExecutionResult(t, events, "executed", "p1")
	if s.Players["p1"].Alive || !s.Players["p3"].Alive || !s.BMR.OutsiderExecutedToday || s.BMR.DrunkTurns["p3"] != 1 {
		t.Fatalf("wrong deaths or BMR dusk status: %+v", s.BMR)
	}
	if s.Exp == nil || s.Exp.CannibalLastExecRole != "mutant" || s.Exp.CannibalLastExecID != "p1" {
		t.Fatalf("Cannibal did not gain executed character: %+v", s.Exp)
	}
	if _, _, err := HandleCommand(s, regCmd(s.RoomID, "p4", "nominate", map[string]string{"nominee": "p2"})); !errors.Is(err, ErrInvalidPhase) {
		t.Fatalf("night nomination should be rejected, got %v", err)
	}
	if _, _, err := HandleCommand(s, regCmd(s.RoomID, "ghost", "vote", map[string]string{"vote": "yes"})); err == nil || !s.Players["ghost"].HasGhostVote {
		t.Fatal("cancelled vote must not consume a new ghost vote")
	}
	pendingDay := s.Copy()
	pendingDay.Phase = PhaseDay
	pendingDay.ExecutionOccurredToday = false // legacy state can have only ExecutedToday
	if _, _, err := HandleCommand(pendingDay, regCmd(s.RoomID, "p4", "nominate", map[string]string{"nominee": "p2"})); !errors.Is(err, ErrExecutionAlreadyOccurred) {
		t.Fatalf("daytime state with a previous execution must reject nomination, got %v", err)
	}
}

func TestMadnessExecutionUsesSameProtectionsAsVoteExecution(t *testing.T) {
	for _, tc := range []struct{ name, subject, neighbor string }{
		{"Devils Advocate", "mutant", "devilsadvocate"},
		{"Sailor", "sailor", "chef"},
		{"Fool", "fool", "chef"},
		{"Tea Lady", "mutant", "tealady"},
		{"Pacifist", "mutant", "pacifist"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The Tea Lady's two living neighbours (p1 and p3) are both good.
			s := madnessDayFixture(tc.subject, tc.neighbor, "clockmaker", "vortox", "cerenovus")
			s.DemonID = "p4"
			if tc.neighbor == "devilsadvocate" {
				s.BMR = &BMRState{DAProtectedID: "p1"}
			}
			judge := &stubBMRJudge{results: map[string]*game.BMRDecisionResult{"pacifist_save": {BoolResult: true}}}
			events := breakMadnessForTest(t, &s, "p1", judge)
			assertExecutionResult(t, events, "survived", "p1")
			if hasEventType(events, "player.died") || !s.Players["p1"].Alive || !s.ExecutionOccurredToday || s.ExecutedToday != "" || s.ExecutionTargetToday != "p1" {
				t.Fatal("surviving must count as execution, not death")
			}
			if s.Phase != PhaseNight || hasEventType(events, "game.ended") || s.BMR.DiedToday || s.BMR.OutsiderExecutedToday || s.BMR.DAProtectedID != "" {
				t.Fatalf("execution survival should satisfy Vortox and run dusk without a daytime death: %+v", s.BMR)
			}
			if tc.subject == "fool" && !s.BMR.FoolUsed {
				t.Fatal("Fool's one-time protection was not consumed")
			}
			s.Phase = PhaseDay
			if _, _, err := HandleCommand(s, regCmd(s.RoomID, "p3", "nominate", map[string]string{"nominee": "p1"})); !errors.Is(err, ErrExecutionAlreadyOccurred) {
				t.Fatalf("a survived execution must also reject new nominations: %v", err)
			}
		})
	}
}

func TestMadnessExecutionPersistsBarberDeathAcrossMixedDusk(t *testing.T) {
	s := madnessDayFixture("barber", "po", "godfather", "cannibal", "chef")
	events := breakMadnessForTest(t, &s, "p1", nil)
	assertExecutionResult(t, events, "executed", "p1")
	if s.Phase != PhaseNight || !s.SnV.BarberDied || !s.BMR.OutsiderExecutedToday {
		t.Fatalf("Barber death must survive dusk and feed both night hooks: phase=%s SnV=%+v BMR=%+v", s.Phase, s.SnV, s.BMR)
	}
}

func TestMadnessExecutionTriggersAndResolvesMastermind(t *testing.T) {
	s := madnessDayFixture("pukka", "mastermind", "devilsadvocate", "chef", "mutant")
	s.DemonID = "p1"
	events := breakMadnessForTest(t, &s, "p1", nil)
	assertExecutionResult(t, events, "executed", "p1")
	if s.Phase == PhaseEnded || !hasEventType(events, "phase.night") || !s.BMR.MastermindDayActive || s.BMR.MastermindExtraDay != 3 || s.BMR.MastermindResolving {
		t.Fatalf("Demon madness execution should trigger Mastermind without deciding game immediately: %+v", s.BMR)
	}
	// Complete the extra day's setup with a protected Good target. Mastermind
	// adjudicates the executed target's team even if they did not die.
	s.Phase, s.DayCount = PhaseDay, s.BMR.MastermindExtraDay
	s.ExecutionOccurredToday, s.ExecutedToday, s.ExecutionTargetToday = false, "", ""
	s.BMR.DAProtectedID = "p5"
	events = breakMadnessForTest(t, &s, "p5", nil)
	assertExecutionResult(t, events, "survived", "p5")
	if s.Phase != PhaseEnded || s.Winner != "evil" || !s.Players["p5"].Alive || hasEventType(events, "phase.night") {
		t.Fatalf("protected Good execution should lose on Mastermind extra day: phase=%s winner=%s", s.Phase, s.Winner)
	}
}

func madnessDayFixture(roles ...string) State {
	s := NewState("madness-day")
	s.Edition, s.Phase, s.DayCount, s.NightCount, s.DemonID = "cf", PhaseDay, 2, 2, "p2"
	for i, role := range roles {
		uid := "p" + string(rune('1'+i))
		s.Players[uid] = interactionPlayer(uid, role, string(game.GetRoleByID(role).Team), i+1)
		s.SeatOrder = append(s.SeatOrder, uid)
	}
	s.SnV = &SnVState{CerenovusTargetID: "p1", CerenovusMadRole: "clockmaker", CerenovusChallengePending: true}
	return s
}

func breakMadnessForTest(t *testing.T, s *State, actor string, judge game.StorytellerJudge) []types.Event {
	t.Helper()
	events, _, err := HandleCommandWithJudge(*s, regCmd(s.RoomID, actor, "break_madness", nil), judge)
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(s, events)
	return events
}

func assertExecutionResult(t *testing.T, events []types.Event, want, uid string) {
	t.Helper()
	count := 0
	for _, ev := range events {
		if ev.EventType != "execution.resolved" {
			continue
		}
		count++
		var payload map[string]string
		if err := json.Unmarshal(ev.Payload, &payload); err != nil || payload["result"] != want || payload["executed"] != uid {
			t.Fatalf("execution=%v err=%v, want %s for %s", payload, err, want, uid)
		}
	}
	if count != 1 {
		t.Fatalf("want one execution, got %d", count)
	}
}
