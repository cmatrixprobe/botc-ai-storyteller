package engine

import "testing"

func TestExorcistLeavesDemonActionForHumanStoryteller(t *testing.T) {
	s := exorcistNightFixture("po")
	s.Players["dm"] = Player{UserID: "dm", IsDM: true}
	s.NightActions = append(s.NightActions, NightAction{UserID: "d", RoleID: "po"})
	events, prompted := nextNightWake(&s, regCmd(s.RoomID, "x", "ability", nil), nil)
	if !prompted || !hasEventType(events, "night.action.prompt") || s.NightActions[1].Completed {
		t.Fatalf("human Storyteller must be able to adjudicate the collected Demon action: %v", events)
	}
}

func TestExorcistUsesDemonAfterMixedPreKillActions(t *testing.T) {
	for _, tc := range []struct{ name, role, changedRole string }{
		{"Snake Charmer swap", "snakecharmer", ""},
		{"Pit-Hag replaces character", "pithag", "chef"},
		{"Pit-Hag changes Demon role", "pithag", "po"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := exorcistNightFixture("imp")
			s.Players["swap"] = interactionPlayer("swap", tc.role, "good", 3)
			s.NightActions = append(s.NightActions, NightAction{
				UserID: "swap", RoleID: tc.role, Completed: true, TargetIDs: []string{"d"}, TargetRole: tc.changedRole,
			})
			_, blocked := exorcistWakeGate(s, regCmd(s.RoomID, "x", "ability", nil), nil, NightAction{UserID: "d", RoleID: "imp"})
			if blocked {
				t.Fatal("pre-kill role changes must not suppress a stale Imp prompt")
			}
			if tc.role == "snakecharmer" {
				s.NightActions[0].TargetIDs = []string{"swap"}
				_, blocked = exorcistWakeGate(s, regCmd(s.RoomID, "x", "ability", nil), nil, NightAction{UserID: "swap", RoleID: "imp"})
				if !blocked {
					t.Fatal("Exorcist should block a matching prompt for the new Demon")
				}
			}
		})
	}
}

func exorcistNightFixture(demonRole string) State {
	s := NewState("exorcist-night")
	s.Edition, s.Phase, s.NightCount, s.DemonID = "ud", PhaseNight, 2, "d"
	s.Players["d"] = interactionPlayer("d", demonRole, "evil", 1)
	s.Players["x"] = interactionPlayer("x", "exorcist", "good", 2)
	s.NightActions = []NightAction{{UserID: "x", RoleID: "exorcist", Completed: true, TargetIDs: []string{"d"}}}
	return s
}
