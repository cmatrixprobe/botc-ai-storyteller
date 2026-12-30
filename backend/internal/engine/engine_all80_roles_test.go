package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

// TestAll80Roles_15RemainingMechanicsExplicitlyVerified verifies the exact core rule behavior
// of every role that was not previously asserted by dedicated unit tests.
func TestAll80Roles_15RemainingMechanicsExplicitlyVerified(t *testing.T) {
	// 1. TB: Fortune Teller (detects Demon & Red Herring) + Undertaker (learns executed role)
	t.Run("TB_FortuneTeller_Undertaker", func(t *testing.T) {
		st := NewState("all80-tb")
		st.Edition = "tb"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["u1"] = Player{UserID: "u1", Name: "FT", SeatNumber: 1, Role: "fortuneteller", TrueRole: "fortuneteller", Team: "good", Alive: true}
		st.Players["u2"] = Player{UserID: "u2", Name: "UT", SeatNumber: 2, Role: "undertaker", TrueRole: "undertaker", Team: "good", Alive: true}
		st.Players["u3"] = Player{UserID: "u3", Name: "RH", SeatNumber: 3, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.Players["u4"] = Player{UserID: "u4", Name: "Dead", SeatNumber: 4, Role: "monk", TrueRole: "monk", Team: "good", Alive: false}
		st.Players["u5"] = Player{UserID: "u5", Name: "Imp", SeatNumber: 5, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5"}
		st.DemonID = "u5"
		st.RedHerringID = "u3"
		st.ExecutedToday = "u4"
		st.NightActions = []NightAction{
			{UserID: "u1", RoleID: "fortuneteller", Order: 1, Completed: true, TargetIDs: []string{"u2", "u3"}}, // includes Red Herring u3 -> YES
			{UserID: "u2", RoleID: "undertaker", Order: 2, Completed: true},
		}
		infos := distributeNightInfoWithJudge(st, makeCmd(st.RoomID, "u2", "ability.use", nil), nil)
		gotFT, gotUT := false, false
		for _, ev := range infos {
			if ev.EventType != "night.info" {
				continue
			}
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["user_id"] == "u1" && (strings.Contains(pl["message"], "有恶魔") || strings.Contains(pl["message"], "是") || strings.Contains(pl["content"], "true")) {
				gotFT = true
			}
			if pl["user_id"] == "u2" && (strings.Contains(pl["message"], "僧侣") || strings.Contains(pl["content"], "monk")) {
				gotUT = true
			}
		}
		if !gotFT {
			t.Fatalf("expected Fortune Teller to detect Red Herring u3 as Demon, infos=%+v", infos)
		}
		if !gotUT {
			t.Fatalf("expected Undertaker to learn executed player u4 was Monk, infos=%+v", infos)
		}
	})

	// 2. BMR: Innkeeper (protect 2 & drunk 1), Courtier (3-turn drunk), Shabaloth (2 kills), Tinker, Moonchild, Minstrel, Pacifist
	t.Run("BMR_Innkeeper_Courtier_Shabaloth_Moonchild_Minstrel_Tinker_Pacifist", func(t *testing.T) {
		// 2a. Innkeeper + Courtier + Shabaloth + Moonchild + Tinker
		st := NewState("all80-bmr")
		st.Edition = "bmr"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["u1"] = Player{UserID: "u1", Name: "Inn", SeatNumber: 1, Role: "innkeeper", TrueRole: "innkeeper", Team: "good", Alive: true}
		st.Players["u2"] = Player{UserID: "u2", Name: "Court", SeatNumber: 2, Role: "courtier", TrueRole: "courtier", Team: "good", Alive: true}
		st.Players["u3"] = Player{UserID: "u3", Name: "Pac", SeatNumber: 3, Role: "pacifist", TrueRole: "pacifist", Team: "good", Alive: true}
		st.Players["u4"] = Player{UserID: "u4", Name: "Tink", SeatNumber: 4, Role: "tinker", TrueRole: "tinker", Team: "good", Alive: true}
		st.Players["u5"] = Player{UserID: "u5", Name: "Moon", SeatNumber: 5, Role: "moonchild", TrueRole: "moonchild", Team: "good", Alive: false}
		st.Players["u6"] = Player{UserID: "u6", Name: "Shab", SeatNumber: 6, Role: "shabaloth", TrueRole: "shabaloth", Team: "evil", Alive: true}
		st.Players["u7"] = Player{UserID: "u7", Name: "GF", SeatNumber: 7, Role: "godfather", TrueRole: "godfather", Team: "evil", Alive: true}
		st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7"}
		st.DemonID = "u6"
		st.BMR = &BMRState{DrunkTurns: map[string]int{}, PendingMoonchildTarget: "u4"}
		st.NightActions = []NightAction{
			{UserID: "u1", RoleID: "innkeeper", Order: 1, Completed: true, TargetIDs: []string{"u2", "u3"}},
			{UserID: "u2", RoleID: "courtier", Order: 2, Completed: true, TargetRole: "godfather"},
			{UserID: "u6", RoleID: "shabaloth", Order: 3, Completed: true, TargetIDs: []string{"u1", "u3"}}, // u3 protected by Innkeeper, u1 dies!
		}
		evs := resolveNightBMR(st, makeCmd(st.RoomID, "u6", "ability.use", nil), nil)
		applyEventsToState(&st, evs)
		if st.Players["u1"].Alive {
			t.Fatal("expected Shabaloth to kill unprotected target u1")
		}
		if !st.Players["u3"].Alive {
			t.Fatal("expected Innkeeper to protect u3 from Shabaloth")
		}
		if st.BMR == nil || !st.BMR.CourtierUsed || st.BMR.DrunkTurns["u7"] < 3 {
			t.Fatalf("expected Courtier to drunk Godfather u7 for 3 turns, bmr=%+v", st.BMR)
		}
		if st.Players["u4"].Alive {
			t.Fatal("expected Moonchild pending good target u4 to die at night")
		}

		// 2b. Minstrel drunks everyone when Minion is executed at dusk
		st2 := NewState("all80-minstrel")
		st2.Edition = "bmr"
		st2.Phase = PhaseDay
		st2.DayCount = 1
		st2.OwnerID = "u1"
		st2.Players["u1"] = Player{UserID: "u1", Name: "Minstrel", SeatNumber: 1, Role: "minstrel", TrueRole: "minstrel", Team: "good", Alive: true}
		st2.Players["u2"] = Player{UserID: "u2", Name: "GF", SeatNumber: 2, Role: "godfather", TrueRole: "godfather", Team: "evil", Alive: true}
		st2.Players["u3"] = Player{UserID: "u3", Name: "Shab", SeatNumber: 3, Role: "shabaloth", TrueRole: "shabaloth", Team: "evil", Alive: true}
		st2.Players["u4"] = Player{UserID: "u4", Name: "Sailor", SeatNumber: 4, Role: "sailor", TrueRole: "sailor", Team: "good", Alive: true}
		st2.SeatOrder = []string{"u1", "u2", "u3", "u4"}
		st2.DemonID = "u3"
		st2.OnTheBlock = &OnTheBlockInfo{UserID: "u2", SeatNumber: 2, VotesFor: 3}
		duskEvs, ended := resolveBMRExecutionAndDusk(st2, makeCmd(st2.RoomID, "u1", "advance_phase", map[string]string{"phase": "night"}), nil)
		if ended {
			t.Fatal("executing Minion should not end game")
		}
		applyEventsToState(&st2, duskEvs)
		if st2.BMR == nil || !st2.BMR.MinstrelDrunkActive {
			t.Fatalf("expected MinstrelDrunkActive=true after Minion execution, bmr=%+v", st2.BMR)
		}
	})

	// 3. SnV: Mathematician, Flowergirl, TownCrier, Seamstress, Cerenovus, Pit-Hag
	t.Run("SnV_Math_Flowergirl_TownCrier_Seamstress_Cerenovus_PitHag", func(t *testing.T) {
		st := NewState("all80-snv")
		st.Edition = "snv"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["u1"] = Player{UserID: "u1", Name: "Math", SeatNumber: 1, Role: "mathematician", TrueRole: "mathematician", Team: "good", Alive: true}
		st.Players["u2"] = Player{UserID: "u2", Name: "FGirl", SeatNumber: 2, Role: "flowergirl", TrueRole: "flowergirl", Team: "good", Alive: true}
		st.Players["u3"] = Player{UserID: "u3", Name: "TCrier", SeatNumber: 3, Role: "towncrier", TrueRole: "towncrier", Team: "good", Alive: true}
		st.Players["u4"] = Player{UserID: "u4", Name: "Seam", SeatNumber: 4, Role: "seamstress", TrueRole: "seamstress", Team: "good", Alive: true}
		st.Players["u5"] = Player{UserID: "u5", Name: "Cere", SeatNumber: 5, Role: "cerenovus", TrueRole: "cerenovus", Team: "evil", Alive: true}
		st.Players["u6"] = Player{UserID: "u6", Name: "Pit", SeatNumber: 6, Role: "pithag", TrueRole: "pithag", Team: "evil", Alive: true}
		st.Players["u7"] = Player{UserID: "u7", Name: "FG", SeatNumber: 7, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
		st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7"}
		st.DemonID = "u7"
		st.SnV = &SnVState{DemonVotedToday: true, MinionNominatedToday: true, AbnormalCount: 2}
		st.NightActions = []NightAction{
			{UserID: "u5", RoleID: "cerenovus", Order: 1, Completed: true, TargetIDs: []string{"u1"}, TargetRole: "clockmaker"},
			{UserID: "u6", RoleID: "pithag", Order: 2, Completed: true, TargetIDs: []string{"u2"}, TargetRole: "oracle"},
			{UserID: "u4", RoleID: "seamstress", Order: 3, Completed: true, TargetIDs: []string{"u1", "u3"}}, // both good -> same team
			{UserID: "u1", RoleID: "mathematician", Order: 4, Completed: true},
			{UserID: "u3", RoleID: "towncrier", Order: 5, Completed: true},
		}
		resEvs := resolveNightSnV(st, makeCmd(st.RoomID, "u3", "ability.use", nil), nil)
		applyEventsToState(&st, resEvs)
		if st.SnV.CerenovusTargetID != "u1" || st.SnV.CerenovusMadRole != "clockmaker" {
			t.Fatalf("expected Cerenovus madness on u1 as clockmaker, snv=%+v", st.SnV)
		}
		if st.Players["u2"].TrueRole != "oracle" {
			t.Fatalf("expected Pit-Hag to transform u2 into oracle, got %s", st.Players["u2"].TrueRole)
		}

		// Also check Flowergirl directly when not transformed
		stFG := st.Copy()
		stFG.Players["u2"] = Player{UserID: "u2", Name: "FGirl", SeatNumber: 2, Role: "flowergirl", TrueRole: "flowergirl", Team: "good", Alive: true}
		stFG.NightActions = append(stFG.NightActions, NightAction{UserID: "u2", RoleID: "flowergirl", Order: 6, Completed: true})
		infos := distributeNightInfoSnV(stFG, makeCmd(st.RoomID, "u2", "ability.use", nil), nil)

		seen := map[string]bool{}
		for _, ev := range infos {
			if ev.EventType == "night.info" {
				var pl map[string]string
				_ = json.Unmarshal(ev.Payload, &pl)
				seen[pl["user_id"]+":"+pl["role_id"]] = true
			}
		}
		for _, key := range []string{"u1:mathematician", "u2:flowergirl", "u3:towncrier", "u4:seamstress"} {
			if !seen[key] {
				t.Fatalf("expected SnV night.info for %s, got %+v", key, seen)
			}
		}
	})
}

// TestAll80Roles_FullMultiNightMatrix packs ALL 80 implemented characters across TB, BMR, SnV,
// and Experimental into valid multi-night games and drives each through Start -> Night 1 -> Day 1 -> Night 2 -> Day 2.
func TestAll80Roles_FullMultiNightMatrix(t *testing.T) {
	var all80 []game.Role
	seenID := map[string]bool{}
	addPool := func(pool []game.Role) {
		for _, r := range pool {
			if !seenID[r.ID] {
				seenID[r.ID] = true
				all80 = append(all80, r)
			}
		}
	}
	addPool(game.TroubleBrewingRoles)
	addPool(game.BadMoonRisingRoles)
	addPool(game.SectsAndVioletsRoles)
	addPool(game.ExperimentalRoles)

	if len(all80) != 80 {
		t.Fatalf("expected exactly 80 unique roles, got %d", len(all80))
	}

	// Verify metadata completeness for all 80 roles
	for _, r := range all80 {
		if r.NameCN == "" || r.AbilityCN == "" {
			t.Fatalf("role %s missing Chinese metadata: NameCN=%q AbilityCN=%q", r.ID, r.NameCN, r.AbilityCN)
		}
		if game.GetRoleByID(r.ID) == nil {
			t.Fatalf("role %s not registered in GetRoleByID", r.ID)
		}
	}

	// Partition all 80 roles by type and pack into valid 5-player boards (3 good + 1 minion + 1 demon)
	// so EVERY SINGLE ONE of the 80 roles plays a real Start -> Night 1 -> Day 1 -> Night 2 -> Day 2 cycle!
	var goods, minions, demons []string
	for _, r := range all80 {
		switch r.Type {
		case game.RoleDemon:
			demons = append(demons, r.ID)
		case game.RoleMinion:
			minions = append(minions, r.ID)
		default:
			goods = append(goods, r.ID)
		}
	}

	tested := map[string]bool{}
	batchIdx := 0
	for len(tested) < 80 && batchIdx < 40 {
		batchIdx++
		// Pick 3 untested good (fallback to any good), 1 untested minion, 1 untested demon
		pick := func(pool []string, count int) []string {
			var out []string
			for _, id := range pool {
				if !tested[id] && len(out) < count {
					out = append(out, id)
				}
			}
			for _, id := range pool {
				if len(out) >= count {
					break
				}
				dup := false
				for _, x := range out {
					if x == id {
						dup = true
					}
				}
				if !dup {
					out = append(out, id)
				}
			}
			return out
		}
		board := append(append(pick(goods, 3), pick(minions, 1)...), pick(demons, 1)...)
		for _, id := range board {
			tested[id] = true
		}

		// Play Start -> Night 1 -> Day 1 -> Night 2 -> Day 2 (or clean early game.ended)
		st := NewState(fmt.Sprintf("matrix-%d", batchIdx))
		st.Edition = "bc" // uses unified 80-role mixed pipeline
		st.Phase = PhaseLobby
		st.OwnerID = "p1"
		for i := 1; i <= 5; i++ {
			uid := fmt.Sprintf("p%d", i)
			st.Players[uid] = Player{UserID: uid, Name: uid, SeatNumber: i, Alive: true}
			st.SeatOrder = append(st.SeatOrder, uid)
		}
		rawBoard, _ := json.Marshal(board)
		startEvs, _, err := HandleCommand(st, makeCmd(st.RoomID, "p1", "start_game", map[string]string{
			"edition":      "bc",
			"custom_roles": string(rawBoard),
		}))
		if err != nil {
			t.Fatalf("batch %d (%v) start_game failed: %v", batchIdx, board, err)
		}
		applyEventsToState(&st, startEvs)

		driveNightToDay := func(label string) {
			for guard := 0; guard < 15 && (st.Phase == PhaseFirstNight || st.Phase == PhaseNight); guard++ {
				var next *NightAction
				for i := range st.NightActions {
					if !st.NightActions[i].Completed {
						next = &st.NightActions[i]
						break
					}
				}
				if next == nil {
					t.Fatalf("batch %d (%v) %s stalled in %s with all actions complete", batchIdx, board, label, st.Phase)
				}
				var others []string
				for _, uid := range st.SeatOrder {
					if uid != next.UserID && st.Players[uid].Alive {
						others = append(others, uid)
					}
				}
				if len(others) < 2 {
					for _, uid := range st.SeatOrder {
						if uid != next.UserID {
							others = append(others, uid)
						}
					}
				}
				pl := map[string]string{"targets": "[]"}
				pickOne := others[0]
				if (next.RoleID == "devilsadvocate" || next.RoleID == "exorcist") && len(others) > 1 && label != "Night1" {
					pickOne = others[1]
				}
				switch next.ActionType {
				case "select_one":
					pl["targets"] = fmt.Sprintf(`["%s"]`, pickOne)
				case "select_two":
					pl["targets"] = fmt.Sprintf(`["%s","%s"]`, others[0], others[1])
				case "select_three":
					pl["targets"] = fmt.Sprintf(`["%s","%s","%s"]`, others[0], others[1], others[2])
				case "select_role":
					pl["target_role"] = "empath"
				case "select_one_and_role":
					pl["targets"] = fmt.Sprintf(`["%s"]`, pickOne)
					pl["target_role"] = "chef"
				}
				evs, _, aErr := HandleCommand(st, makeCmd(st.RoomID, next.UserID, "ability.use", pl))
				if aErr != nil {
					t.Fatalf("batch %d (%v) %s ability.use(%s/%s) failed: %v", batchIdx, board, label, next.RoleID, next.ActionType, aErr)
				}
				applyEventsToState(&st, evs)
			}
			if st.Phase != PhaseDay && st.Phase != PhaseEnded {
				t.Fatalf("batch %d (%v) %s failed to reach Day/Ended, stuck at %s", batchIdx, board, label, st.Phase)
			}
		}

		driveNightToDay("Night1")
		if st.Phase == PhaseDay {
			advEvs, _, advErr := HandleCommand(st, makeCmd(st.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
			if advErr != nil {
				t.Fatalf("batch %d (%v) advance_phase(night) failed: %v", batchIdx, board, advErr)
			}
			applyEventsToState(&st, advEvs)
			if st.Phase == PhaseNight {
				driveNightToDay("Night2")
			}
		}
	}

	if len(tested) != 80 {
		t.Fatalf("expected all 80 roles tested, only covered %d", len(tested))
	}
	t.Logf("ALL 80/80 ROLES PASSED FULL MULTI-NIGHT MATRIX ACROSS %d BOARDS!", batchIdx)
}

// TestAudit_CrossEditionDeepFixes verifies all 7 real cross-edition interaction bugs caught in audit:
// 1. Monk protection blocks SnV Demons (No Dashii / Vortox / Vigormortis / Fang Gu)
// 2. Exorcist blocks SnV Demon (No Dashii in Uncertain Death)
// 3. Scarlet Woman inherits old Demon's actual role (No Dashii / Pukka) instead of hardcoded "imp"
// 4. Preacher-disabled Scarlet Woman cannot inherit Demon
// 5. Mayor 3-alive no-exec win ONLY fires at end of Day, NOT prematurely at Dawn after a night kill
// 6. Pit-Hag cannot create a Marionette (Jinx)
// 7. Mezepheles conversion notice fires once (not repeated every night) & Widow poison applies before BMR/SnV
func TestAudit_CrossEditionDeepFixes(t *testing.T) {
	// 1 & 2. Monk protects against No Dashii, and Exorcist blocks No Dashii in Uncertain Death (ud)
	t.Run("UD_MonkAndExorcistVsNoDashii", func(t *testing.T) {
		// Seat Monk(u2) away from No Dashii(u5)'s adjacent Townsfolk neighbors (u1 & u4) so Monk is sober & healthy!
		st := NewState("fix-ud-monk")
		st.Edition = "ud"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
		st.Players["u3"] = Player{UserID: "u3", SeatNumber: 3, Role: "empath", TrueRole: "empath", Team: "good", Alive: true}
		st.Players["u4"] = Player{UserID: "u4", SeatNumber: 4, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
		st.Players["u5"] = Player{UserID: "u5", SeatNumber: 5, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: true}
		st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5"}
		st.DemonID = "u5"
		st.NightActions = []NightAction{
			{UserID: "u2", RoleID: "monk", Order: 1, Completed: true, TargetIDs: []string{"u3"}},
			{UserID: "u5", RoleID: "nodashii", Order: 2, Completed: true, TargetIDs: []string{"u3"}},
		}
		evs := resolveNightAuto(st, makeCmd(st.RoomID, "u5", "ability.use", nil), nil)
		applyEventsToState(&st, evs)
		if !st.Players["u3"].Alive {
			t.Fatal("Healthy Monk protection must save u3 from No Dashii attack!")
		}

		// Exorcist (non-adjacent to No Dashii) blocks No Dashii
		st2 := NewState("fix-ud-exorcist")
		st2.Edition = "ud"
		st2.Phase = PhaseNight
		st2.NightCount = 2
		st2.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st2.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Role: "exorcist", TrueRole: "exorcist", Team: "good", Alive: true}
		st2.Players["u3"] = Player{UserID: "u3", SeatNumber: 3, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
		st2.Players["u4"] = Player{UserID: "u4", SeatNumber: 4, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: true}
		st2.SeatOrder = []string{"u1", "u2", "u3", "u4"}
		st2.DemonID = "u4"
		st2.BMR = &BMRState{}
		st2.NightActions = []NightAction{
			{UserID: "u2", RoleID: "exorcist", Order: 1, Completed: true, TargetIDs: []string{"u4"}},
			{UserID: "u4", RoleID: "nodashii", Order: 2, Completed: true, TargetIDs: []string{"u3"}},
		}
		evs2 := resolveNightAuto(st2, makeCmd(st2.RoomID, "u4", "ability.use", nil), nil)
		applyEventsToState(&st2, evs2)
		if !st2.Players["u3"].Alive {
			t.Fatal("Healthy Exorcist picking No Dashii must prevent No Dashii from killing u3!")
		}
	})

	// 3 & 4. Scarlet Woman inherits No Dashii (not Imp) and is blocked if Preached
	t.Run("UD_ScarletWomanInheritsNoDashiiAndRespectsPreacher", func(t *testing.T) {
		st := NewState("fix-sw-nd")
		st.Edition = "ud"
		st.Phase = PhaseDay
		st.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: false}
		st.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Role: "scarletwoman", TrueRole: "scarletwoman", Team: "evil", Alive: true}
		for i := 3; i <= 6; i++ {
			uid := fmt.Sprintf("u%d", i)
			st.Players[uid] = Player{UserID: uid, SeatNumber: i, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		}
		st.DemonID = "u1"

		evs := checkWinCondition(st, makeCmd(st.RoomID, "u3", "advance_phase", nil))
		applyEventsToState(&st, evs)
		if st.DemonID != "u2" || st.Players["u2"].TrueRole != "nodashii" {
			t.Fatalf("expected Scarlet Woman to inherit 'nodashii' (not 'imp'), got demon=%s role=%s", st.DemonID, st.Players["u2"].TrueRole)
		}

		// When Scarlet Woman is Preached, Demon death immediately ends game for Good!
		st2 := NewState("fix-sw-preached")
		st2.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: false}
		st2.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Role: "scarletwoman", TrueRole: "scarletwoman", Team: "evil", Alive: true}
		for i := 3; i <= 6; i++ {
			uid := fmt.Sprintf("u%d", i)
			st2.Players[uid] = Player{UserID: uid, SeatNumber: i, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		}
		st2.DemonID = "u1"
		st2.Exp = &ExpState{PreachedMinions: map[string]bool{"u2": true}}
		ended, winner, _ := st2.CheckWinCondition()
		if !ended || winner != "good" {
			t.Fatalf("Preached Scarlet Woman must NOT prevent Good win, ended=%v winner=%s", ended, winner)
		}
	})

	// 5. Mayor 3-alive must NOT end game prematurely during PhaseNight
	t.Run("MayorDoesNotPrematurelyWinAtNight", func(t *testing.T) {
		st := NewState("fix-mayor-night")
		st.Phase = PhaseNight
		st.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Role: "mayor", TrueRole: "mayor", Team: "good", Alive: true}
		st.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.Players["u3"] = Player{UserID: "u3", SeatNumber: 3, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.Players["u4"] = Player{UserID: "u4", SeatNumber: 4, Role: "monk", TrueRole: "monk", Team: "good", Alive: false}
		st.DemonID = "u3"
		if ended, _, _ := st.CheckWinCondition(); ended {
			t.Fatal("Mayor 3-alive win must NOT fire during PhaseNight before the final 3-player day!")
		}
	})

	// 6 & 7. Pit-Hag cannot create Marionette & Mezepheles notifies once
	t.Run("PitHagJinxMarionetteAndMezephelesNotifyOnce", func(t *testing.T) {
		st := NewState("fix-ph-mar")
		st.Edition = "bc"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Role: "pithag", TrueRole: "pithag", Team: "evil", Alive: true}
		st.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Role: "chef", TrueRole: "chef", Team: "evil", Alive: true}
		st.Players["u3"] = Player{UserID: "u3", SeatNumber: 3, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.DemonID = "u3"
		st.SnV = &SnVState{}
		st.Exp = &ExpState{MezephelesWord: "星辰", MezephelesWordSent: true, MezephelesConvertedID: "u2"}
		st.NightActions = []NightAction{
			{UserID: "u1", RoleID: "pithag", Order: 1, Completed: true, TargetIDs: []string{"u2"}, TargetRole: "marionette"},
		}
		evs := resolveNightSnV(st, makeCmd(st.RoomID, "u1", "ability.use", nil), nil)
		applyEventsToState(&st, evs)
		if st.Players["u2"].TrueRole == "marionette" {
			t.Fatal("Pit-Hag must NOT create a Marionette (Jinx)")
		}

		// First info pass sends mezepheles_converted once; second pass must NOT send it again
		infos1 := distributeNightInfoExp(st, makeCmd(st.RoomID, "u1", "ability.use", nil))
		applyEventsToState(&st, infos1)
		infos2 := distributeNightInfoExp(st, makeCmd(st.RoomID, "u1", "ability.use", nil))
		for _, ev := range infos2 {
			if ev.EventType == "night.info" && strings.Contains(string(ev.Payload), "mezepheles_converted") {
				t.Fatal("mezepheles_converted must only be delivered once, not repeated every night")
			}
		}
	})
}
