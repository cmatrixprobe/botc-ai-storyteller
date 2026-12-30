package engine

import "testing"

func TestMezephelesFailedRegistrationCannotConvertOnLaterNight(t *testing.T) {
	for _, mode := range []string{"poisoned public", "poisoned manual", "drunk manual", "poisoned after registration", "died after registration"} {
		t.Run(mode, func(t *testing.T) {
			s := NewState("mez-expiration")
			s.Phase = PhaseDay
			s.Players["mez"] = interactionPlayer("mez", "mezepheles", "evil", 1)
			s.Players["first"] = interactionPlayer("first", "chef", "good", 2)
			s.Players["second"] = interactionPlayer("second", "empath", "good", 3)
			s.Exp = &ExpState{MezephelesWord: "星辰"}
			mez := s.Players["mez"]
			mez.IsPoisoned = mode == "poisoned public" || mode == "poisoned manual"
			s.Players["mez"] = mez
			if mode == "drunk manual" {
				s.BMR = &BMRState{DrunkTurns: map[string]int{"mez": 2}}
			}
			if mode == "poisoned manual" || mode == "drunk manual" {
				evs, _, err := handleMezephelesConfirm(s, regCmd(s.RoomID, "mez", "mezepheles_confirm", map[string]string{"target": "first"}))
				if err != nil {
					t.Fatal(err)
				}
				applyEventsToState(&s, evs)
			} else {
				applyEventsToState(&s, checkMezephelesPublicChat(s, regCmd(s.RoomID, "first", "public_chat", nil), "星辰"))
			}
			pending := s.Exp.MezephelesPendingID
			wantPending := mode == "poisoned after registration" || mode == "died after registration"
			if !s.Exp.MezephelesRegistered || (pending == "first") != wantPending {
				t.Fatalf("private acknowledgement and eligibility disagree: %+v", s.Exp)
			}
			if mode == "poisoned after registration" || mode == "died after registration" {
				mez.IsPoisoned = mode == "poisoned after registration"
				mez.Alive = mode != "died after registration"
				s.Players["mez"] = mez
			}
			if mode == "poisoned public" || mode == "poisoned manual" {
				// A daytime poison can expire before the same night's resolution.
				mez.IsPoisoned = false
				s.Players["mez"] = mez
			}
			s.Phase = PhaseNight
			cmd := regCmd(s.RoomID, "d", "ability", nil)
			applyEventsToState(&s, resolveNightExpPost(s.Copy(), cmd, nil))
			if hasMezephelesRegistration(s.Exp) || s.Players["first"].Team != "good" {
				t.Fatalf("failed registration lingered or converted: %+v", s.Exp)
			}
			mez.IsPoisoned, mez.Alive = false, true
			s.Players["mez"], s.BMR = mez, nil
			applyEventsToState(&s, resolveNightExpPost(s.Copy(), cmd, nil))
			if s.Players["first"].Team != "good" {
				t.Fatal("recovering Mezepheles converted a stale target")
			}
			s.Phase = PhaseDay
			applyEventsToState(&s, checkMezephelesPublicChat(s, regCmd(s.RoomID, "second", "public_chat", nil), "星辰"))
			s.Phase = PhaseNight
			applyEventsToState(&s, resolveNightExpPost(s.Copy(), cmd, nil))
			if s.Exp.MezephelesConvertedID != "second" || s.Players["second"].Team != "evil" {
				t.Fatalf("clean registration for the new speaker should work: %+v", s.Exp)
			}
		})
	}
}

func TestDeadMezephelesDoesNotRegisterSecretWord(t *testing.T) {
	s := NewState("mez-dead")
	s.Phase, s.Exp = PhaseDay, &ExpState{MezephelesWord: "星辰"}
	s.Players["mez"] = Player{UserID: "mez", TrueRole: "mezepheles", Team: "evil"}
	s.Players["good"] = interactionPlayer("good", "chef", "good", 2)
	if evs := checkMezephelesPublicChat(s, regCmd(s.RoomID, "good", "public_chat", nil), "星辰"); len(evs) != 0 {
		t.Fatalf("dead Mezepheles generated a registration: %v", evs)
	}
}
