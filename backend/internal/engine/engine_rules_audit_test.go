package engine

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func makeCmd(roomID, actor, cmdType string, payload map[string]string) types.CommandEnvelope {
	raw, _ := json.Marshal(payload)
	return types.CommandEnvelope{
		CommandID:      "cmd-" + cmdType + "-" + actor,
		IdempotencyKey: "idem-" + cmdType + "-" + actor,
		RoomID:         roomID,
		Type:           cmdType,
		ActorUserID:    actor,
		Payload:        raw,
	}
}

// 1. TB: Virgin triggers immediate execution when nominated by Townsfolk, NOT by Outsider/Minion
func TestAudit_TB_VirginTownsfolkVsOutsider(t *testing.T) {
	st := NewState("audit-virgin")
	st.Edition = "tb"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "Outsider", SeatNumber: 1, Role: "saint", TrueRole: "saint", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Virgin", SeatNumber: 2, Role: "virgin", TrueRole: "virgin", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Townsfolk", SeatNumber: 3, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Imp", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4"}

	// First: Townsfolk nominates Virgin -> Townsfolk dies immediately
	stCopy := st.Copy()
	evs, _, err := HandleCommand(stCopy, makeCmd("audit-virgin", "u3", "nominate", map[string]string{"nominee": "u2"}))
	if err != nil {
		t.Fatalf("townsfolk nominate virgin failed: %v", err)
	}
	applyEventsToState(&stCopy, evs)
	if stCopy.Players["u3"].Alive {
		t.Fatalf("expected Townsfolk u3 to be immediately executed by Virgin, events=%d", len(evs))
	}

	// Second: Outsider nominates Virgin -> Outsider does NOT die immediately; normal nomination opens
	stCopy2 := st.Copy()
	evs2, _, err := HandleCommand(stCopy2, makeCmd("audit-virgin", "u1", "nominate", map[string]string{"nominee": "u2"}))
	if err != nil {
		t.Fatalf("outsider nominate virgin failed: %v", err)
	}
	applyEventsToState(&stCopy2, evs2)
	if !stCopy2.Players["u1"].Alive {
		t.Fatalf("Outsider nominating Virgin must NOT trigger immediate execution")
	}
	if stCopy2.Nomination == nil || stCopy2.Nomination.Nominee != "u2" {
		t.Fatalf("expected normal nomination against Virgin to open")
	}
}

// 2. TB: Executing Saint immediately wins for Evil
func TestAudit_TB_SaintExecutedEvilWins(t *testing.T) {
	st := NewState("audit-saint")
	st.Edition = "tb"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "Chef", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Saint", SeatNumber: 2, Role: "saint", TrueRole: "saint", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Empath", SeatNumber: 3, Role: "empath", TrueRole: "empath", Team: "good", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Poisoner", SeatNumber: 4, Role: "poisoner", TrueRole: "poisoner", Team: "evil", Alive: true}
	st.Players["u5"] = Player{UserID: "u5", Name: "Imp", SeatNumber: 5, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5"}
	st.DemonID = "u5"
	st.OnTheBlock = &OnTheBlockInfo{UserID: "u2", SeatNumber: 2, VotesFor: 3}

	evs, _, err := HandleCommand(st, makeCmd("audit-saint", "u1", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatalf("advance_phase failed: %v", err)
	}
	applyEventsToState(&st, evs)
	if st.Phase != PhaseEnded || st.Winner != "evil" {
		t.Fatalf("expected Saint execution to trigger Evil win, got phase=%s winner=%s", st.Phase, st.Winner)
	}
}

// 3. TB: Mayor 3-alive with no daytime execution immediately wins for Good
func TestAudit_TB_MayorThreeAliveNoExecGoodWins(t *testing.T) {
	st := NewState("audit-mayor")
	st.Edition = "tb"
	st.Phase = PhaseDay
	st.DayCount = 2
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "Mayor", SeatNumber: 1, Role: "mayor", TrueRole: "mayor", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Chef", SeatNumber: 2, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Imp", SeatNumber: 3, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Dead1", SeatNumber: 4, Role: "monk", TrueRole: "monk", Team: "good", Alive: false}
	st.Players["u5"] = Player{UserID: "u5", Name: "Dead2", SeatNumber: 5, Role: "poisoner", TrueRole: "poisoner", Team: "evil", Alive: false}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5"}
	st.DemonID = "u3"

	evs, _, err := HandleCommand(st, makeCmd("audit-mayor", "u1", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatalf("advance_phase failed: %v", err)
	}
	applyEventsToState(&st, evs)
	if st.Phase != PhaseEnded || st.Winner != "good" {
		t.Fatalf("expected Mayor 3-alive no-exec to win for Good, got phase=%s winner=%s", st.Phase, st.Winner)
	}
}

// 4. TB: Butler cannot vote YES when Master voted NO
func TestAudit_TB_ButlerMasterVoteRestriction(t *testing.T) {
	st := NewState("audit-butler")
	st.Edition = "tb"
	st.Phase = PhaseDay
	st.SubPhase = SubPhaseVoting
	st.DayCount = 1
	st.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Role: "butler", TrueRole: "butler", Team: "good", Alive: true, ButlerMaster: "u1"}
	st.Players["u3"] = Player{UserID: "u3", SeatNumber: 3, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3"}
	st.Nomination = &Nomination{
		Nominator:       "u1",
		Nominee:         "u3",
		NominatorSeat:   1,
		NomineeSeat:     3,
		Votes:           map[string]bool{"u1": false},
		VoteOrder:       []string{"u1", "u2", "u3"},
		CurrentVoterIdx: 1,
		Threshold:       2,
	}

	_, _, err := HandleCommand(st, makeCmd("audit-butler", "u2", "vote", map[string]string{"vote": "yes"}))
	if err == nil {
		t.Fatal("expected Butler YES vote to be rejected when Master voted NO")
	}
}

// 5. TB: Poisoner killed on same night rolls back poison before info distribution
func TestAudit_TB_PoisonerDeathRollback(t *testing.T) {
	st := NewState("audit-rollback")
	st.Edition = "tb"
	st.Phase = PhaseNight
	st.NightCount = 2
	st.Players["u1"] = Player{UserID: "u1", Name: "Poisoner", SeatNumber: 1, Role: "poisoner", TrueRole: "poisoner", Team: "evil", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Empath", SeatNumber: 2, Role: "empath", TrueRole: "empath", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Imp", SeatNumber: 3, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Chef", SeatNumber: 4, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4"}
	st.DemonID = "u3"
	st.NightActions = []NightAction{
		{UserID: "u1", RoleID: "poisoner", Order: 1, Completed: true, TargetIDs: []string{"u2"}},
		{UserID: "u3", RoleID: "imp", Order: 2, Completed: true, TargetIDs: []string{"u1"}},
		{UserID: "u2", RoleID: "empath", Order: 3, Completed: true},
	}

	cmd := makeCmd("audit-rollback", "u2", "ability.use", nil)
	evs := resolveNightWithJudge(st, cmd, nil)
	hasRollback := false
	for _, e := range evs {
		if e.EventType == "poison.rollback" {
			hasRollback = true
		}
	}
	if !hasRollback {
		t.Fatalf("expected poison.rollback when Poisoner is killed same night, got events: %+v", evs)
	}
}

// 6. BMR: Pukka delayed poison kill + Devil's Advocate execution immunity + Gambler wrong guess death
func TestAudit_BMR_PukkaDelayedKill_DAImmunity_GamblerDeath(t *testing.T) {
	st := NewState("audit-bmr")
	st.Edition = "bmr"
	st.Phase = PhaseNight
	st.NightCount = 2
	st.Players["u1"] = Player{UserID: "u1", Name: "Gambler", SeatNumber: 1, Role: "gambler", TrueRole: "gambler", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Sailor", SeatNumber: 2, Role: "sailor", TrueRole: "sailor", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Victim", SeatNumber: 3, Role: "chambermaid", TrueRole: "chambermaid", Team: "good", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "DA", SeatNumber: 4, Role: "devilsadvocate", TrueRole: "devilsadvocate", Team: "evil", Alive: true}
	st.Players["u5"] = Player{UserID: "u5", Name: "Pukka", SeatNumber: 5, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5"}
	st.DemonID = "u5"
	st.BMR = &BMRState{PukkaPoisonedID: "u3"}
	st.NightActions = []NightAction{
		{UserID: "u5", RoleID: "pukka", Order: 1, Completed: true, TargetIDs: []string{"u2"}},
		{UserID: "u4", RoleID: "devilsadvocate", Order: 2, Completed: true, TargetIDs: []string{"u5"}},
		{UserID: "u1", RoleID: "gambler", Order: 3, Completed: true, TargetIDs: []string{"u5"}, TargetRole: "chambermaid"}, // wrong guess!
	}

	cmd := makeCmd("audit-bmr", "u1", "ability.use", nil)
	evs := resolveNightBMR(st, cmd, nil)
	applyResolveEffects(&st, evs)

	if st.Players["u3"].Alive {
		t.Fatal("expected Pukka's previous poisoned target u3 to die on Night 2")
	}
	if !st.Players["u2"].Alive {
		t.Fatal("expected Pukka's NEW Night 2 target u2 to still be alive tonight (dies next night)")
	}
	if st.Players["u1"].Alive {
		t.Fatal("expected Gambler u1 to die after guessing wrong role")
	}

	// Next day: u5 (protected by DA) is on the block at dusk -> MUST SURVIVE execution!
	st.Phase = PhaseDay
	st.DayCount = 2
	st.OnTheBlock = &OnTheBlockInfo{UserID: "u5", SeatNumber: 5, VotesFor: 3}
	st.OwnerID = "u2"
	duskEvs, ended := resolveBMRExecutionAndDusk(st, makeCmd("audit-bmr", "u2", "advance_phase", map[string]string{"phase": "night"}), nil)
	if ended {
		t.Fatal("DA-protected Demon u5 should survive execution and NOT end game")
	}
	survivedEv := false
	for _, e := range duskEvs {
		if e.EventType == "execution.resolved" {
			var pl map[string]string
			_ = json.Unmarshal(e.Payload, &pl)
			if pl["result"] == "survived" {
				survivedEv = true
			}
		}
	}
	if !survivedEv {
		t.Fatalf("expected execution.resolved result=survived for DA-protected u5")
	}
}

// 7. SnV: EvilTwin Good-Twin execution Evil win + FangGu only jumps ONCE + Vigormortis minion poison + Philosopher drunks original
func TestAudit_SnV_EvilTwin_FangGuOnce_Vigor_Philosopher(t *testing.T) {
	// 7a. Executing Good Twin immediately wins for Evil
	st := NewState("audit-et")
	st.Edition = "snv"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "GoodTwin", SeatNumber: 1, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "EvilTwin", SeatNumber: 2, Role: "eviltwin", TrueRole: "eviltwin", Team: "evil", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "FangGu", SeatNumber: 3, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Clock", SeatNumber: 4, Role: "clockmaker", TrueRole: "clockmaker", Team: "good", Alive: true}
	st.Players["u5"] = Player{UserID: "u5", Name: "Dreamer", SeatNumber: 5, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5"}
	st.DemonID = "u3"
	st.SnV = &SnVState{GoodTwinID: "u1", EvilTwinID: "u2"}
	st.OnTheBlock = &OnTheBlockInfo{UserID: "u1", SeatNumber: 1, VotesFor: 3}

	evs, _, err := HandleCommand(st, makeCmd("audit-et", "u1", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatalf("advance_phase failed: %v", err)
	}
	applyEventsToState(&st, evs)
	if st.Phase != PhaseEnded || st.Winner != "evil" {
		t.Fatalf("expected executing Good Twin to immediately win for Evil, got phase=%s winner=%s", st.Phase, st.Winner)
	}

	// 7b. FangGu already jumped once -> second Outsider kill must NOT jump again!
	st2 := NewState("audit-fg2")
	st2.Edition = "snv"
	st2.Phase = PhaseNight
	st2.NightCount = 3
	st2.Players["u1"] = Player{UserID: "u1", Name: "NewFG", SeatNumber: 1, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st2.Players["u2"] = Player{UserID: "u2", Name: "Outsider2", SeatNumber: 2, Role: "barber", TrueRole: "barber", Team: "good", Alive: true}
	st2.Players["u3"] = Player{UserID: "u3", Name: "Town1", SeatNumber: 3, Role: "clockmaker", TrueRole: "clockmaker", Team: "good", Alive: true}
	st2.SeatOrder = []string{"u1", "u2", "u3"}
	st2.DemonID = "u1"
	st2.SnV = &SnVState{FangGuJumped: true}
	st2.NightActions = []NightAction{
		{UserID: "u1", RoleID: "fanggu", Order: 1, Completed: true, TargetIDs: []string{"u2"}},
	}
	evs2 := resolveNightSnV(st2, makeCmd("audit-fg2", "u1", "ability.use", nil), nil)
	applyResolveEffects(&st2, evs2)
	if !st2.Players["u1"].Alive {
		t.Fatal("FangGu must NOT jump a second time (u1 should stay alive)")
	}
	if st2.Players["u2"].Alive || st2.DemonID != "u1" {
		t.Fatalf("expected Outsider2 u2 to die normally without becoming FangGu, alive=%v demon=%s", st2.Players["u2"].Alive, st2.DemonID)
	}

	// 7c. Vigormortis killing own Minion keeps minion ability & poisons Townsfolk neighbor
	st3 := NewState("audit-vigor")
	st3.Edition = "snv"
	st3.Phase = PhaseNight
	st3.NightCount = 2
	st3.Players["u1"] = Player{UserID: "u1", Name: "Town1", SeatNumber: 1, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	st3.Players["u2"] = Player{UserID: "u2", Name: "Witch", SeatNumber: 2, Role: "witch", TrueRole: "witch", Team: "evil", Alive: true}
	st3.Players["u3"] = Player{UserID: "u3", Name: "Vigor", SeatNumber: 3, Role: "vigormortis", TrueRole: "vigormortis", Team: "evil", Alive: true}
	st3.Players["u4"] = Player{UserID: "u4", Name: "Town2", SeatNumber: 4, Role: "oracle", TrueRole: "oracle", Team: "good", Alive: true}
	st3.SeatOrder = []string{"u1", "u2", "u3", "u4"}
	st3.DemonID = "u3"
	st3.SnV = &SnVState{}
	st3.NightActions = []NightAction{
		{UserID: "u3", RoleID: "vigormortis", Order: 1, Completed: true, TargetIDs: []string{"u2"}},
	}
	evs3 := resolveNightSnV(st3, makeCmd("audit-vigor", "u3", "ability.use", nil), nil)
	applyEventsToState(&st3, evs3)
	if st3.Players["u2"].Alive {
		t.Fatal("expected Witch u2 to die from Vigormortis kill")
	}
	if st3.SnV == nil || !st3.SnV.VigormortisKeptMinions["u2"] {
		t.Fatalf("expected VigormortisKeptMinions[u2]=true, got %+v", st3.SnV)
	}
	if len(st3.SnV.VigormortisPoisonedIDs) == 0 {
		t.Fatalf("expected Vigormortis to poison a Townsfolk neighbor of u2, got %+v", st3.SnV.VigormortisPoisonedIDs)
	}

	// 7d. Philosopher picking in-play Dreamer drunks original Dreamer
	st4 := NewState("audit-philo")
	st4.Edition = "snv"
	st4.Phase = PhaseFirstNight
	st4.NightCount = 1
	st4.Players["u1"] = Player{UserID: "u1", Name: "Philo", SeatNumber: 1, Role: "philosopher", TrueRole: "philosopher", Team: "good", Alive: true}
	st4.Players["u2"] = Player{UserID: "u2", Name: "Dreamer", SeatNumber: 2, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	st4.Players["u3"] = Player{UserID: "u3", Name: "FangGu", SeatNumber: 3, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st4.SeatOrder = []string{"u1", "u2", "u3"}
	st4.DemonID = "u3"
	st4.SnV = &SnVState{}
	st4.NightActions = []NightAction{
		{UserID: "u1", RoleID: "philosopher", Order: 1, Completed: true, TargetRole: "dreamer"},
	}
	evs4 := resolveNightSnV(st4, makeCmd("audit-philo", "u1", "ability.use", nil), nil)
	applyEventsToState(&st4, evs4)
	if st4.SnV == nil || st4.SnV.PhilosopherAbilityRole != "dreamer" || st4.SnV.PhilosopherDrunkID != "u2" {
		t.Fatalf("expected Philosopher to gain dreamer & drunk u2, got %+v", st4.SnV)
	}
}

// 8. Cross-Edition Mixed Board + Jinx Check: ScarletWoman + FangGu jump MUST NOT create two Demons!
func TestAudit_Mixed_FangGuScarletWomanJinxAndNoDupTeamRecog(t *testing.T) {
	st := NewState("audit-jinx-fg-sw")
	st.Edition = "tb"
	st.Phase = PhaseNight
	st.NightCount = 2
	st.Players["u1"] = Player{UserID: "u1", Name: "Washer", SeatNumber: 1, Role: "washerwoman", TrueRole: "washerwoman", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Dreamer", SeatNumber: 2, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Sweetheart", SeatNumber: 3, Role: "sweetheart", TrueRole: "sweetheart", Team: "good", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Chambermaid", SeatNumber: 4, Role: "chambermaid", TrueRole: "chambermaid", Team: "good", Alive: true}
	st.Players["u5"] = Player{UserID: "u5", Name: "ScarletWoman", SeatNumber: 5, Role: "scarletwoman", TrueRole: "scarletwoman", Team: "evil", Alive: true}
	st.Players["u6"] = Player{UserID: "u6", Name: "FangGu", SeatNumber: 6, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5", "u6"}
	st.DemonID = "u6"
	st.MinionIDs = []string{"u5"}
	st.SnV = &SnVState{}
	st.NightActions = []NightAction{
		{UserID: "u6", RoleID: "fanggu", Order: 1, Completed: true, TargetIDs: []string{"u3"}},
		{UserID: "u2", RoleID: "dreamer", Order: 2, Completed: true, TargetIDs: []string{"u1"}},
		{UserID: "u4", RoleID: "chambermaid", Order: 3, Completed: true, TargetIDs: []string{"u1", "u2"}},
	}

	cmd := makeCmd("audit-jinx-fg-sw", "u4", "ability.use", nil)
	resEvs := resolveNightAuto(st, cmd, nil)
	applyEventsToState(&st, resEvs)

	if st.DemonID != "u3" || st.Players["u3"].TrueRole != "fanggu" || st.Players["u3"].Team != "evil" {
		t.Fatalf("expected FangGu jump to make u3 the new evil FangGu, demon=%s u3=%+v", st.DemonID, st.Players["u3"])
	}
	if st.Players["u5"].TrueRole != "scarletwoman" {
		t.Fatalf("JINX VIOLATION: ScarletWoman u5 must NOT become Demon when FangGu jumped to Outsider! u5=%+v", st.Players["u5"])
	}

	// Verify both SnV Dreamer & BMR Chambermaid receive night.info on the same mixed night!
	infoEvs := distributeNightInfoAuto(st, cmd, nil)
	gotDreamer, gotChambermaid := false, false
	for _, ev := range infoEvs {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["user_id"] == "u2" {
				gotDreamer = true
			}
			if pl["user_id"] == "u4" {
				gotChambermaid = true
			}
		}
	}
	if !gotDreamer || !gotChambermaid {
		t.Fatalf("expected both Dreamer (%v) and Chambermaid (%v) to get night.info in mixed board", gotDreamer, gotChambermaid)
	}
}

// 9. Mixed Board Night 2+ wake order MUST include TB + BMR + SnV roles even when room.Edition == "tb"!
func TestAudit_Mixed_Night2WakesAllThreeEditionsAndDuskRules(t *testing.T) {
	st := NewState("audit-mixed-n2")
	st.Edition = "tb"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.NightCount = 1
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "Empath", SeatNumber: 1, Role: "empath", TrueRole: "empath", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Chambermaid", SeatNumber: 2, Role: "chambermaid", TrueRole: "chambermaid", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Dreamer", SeatNumber: 3, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Poisoner", SeatNumber: 4, Role: "poisoner", TrueRole: "poisoner", Team: "evil", Alive: true}
	st.Players["u5"] = Player{UserID: "u5", Name: "FangGu", SeatNumber: 5, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5"}
	st.DemonID = "u5"

	evs, _, err := HandleCommand(st, makeCmd("audit-mixed-n2", "u1", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatalf("mixed advance_phase(night) failed: %v", err)
	}
	queuedRoles := make(map[string]bool)
	for _, ev := range evs {
		if ev.EventType == "night.action.queued" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			queuedRoles[pl["role_id"]] = true
		}
	}
	for _, expected := range []string{"poisoner", "fanggu", "dreamer", "empath", "chambermaid"} {
		if !queuedRoles[expected] {
			t.Fatalf("expected Night 2 mixed board to wake %q, queued=%+v", expected, queuedRoles)
		}
	}
}

// 10. Rematch (reset_room) completely clears TB/BMR/SnV edition state so Match #2 has zero bleed
func TestAudit_RematchClearsAllEditionStates(t *testing.T) {
	st := NewState("audit-rematch")
	st.Edition = "snv"
	st.Phase = PhaseEnded
	st.OwnerID = "u1"
	st.Winner = "evil"
	st.WinReason = "test"
	st.DemonID = "u2"
	st.OnTheBlock = &OnTheBlockInfo{UserID: "u1", SeatNumber: 1, VotesFor: 3}
	st.BMR = &BMRState{PoCharged: true, MastermindDayActive: true}
	st.SnV = &SnVState{FangGuJumped: true, WitchCursedID: "u1", DreamerHistory: map[string][2]string{"u1:chef": {"chef", "imp"}}}
	st.Players["u1"] = Player{UserID: "u1", Name: "P1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: false, IsPoisoned: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "P2", SeatNumber: 2, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}

	evs, _, err := HandleCommand(st, makeCmd("audit-rematch", "u1", "reset_room", nil))
	if err != nil {
		t.Fatalf("reset_room failed: %v", err)
	}
	applyEventsToState(&st, evs)
	if st.Phase != PhaseLobby || st.Winner != "" || st.DemonID != "" || st.OnTheBlock != nil || st.BMR != nil || st.SnV != nil {
		t.Fatalf("reset_room leaked previous match state: phase=%s winner=%s demon=%s otb=%+v bmr=%+v snv=%+v",
			st.Phase, st.Winner, st.DemonID, st.OnTheBlock, st.BMR, st.SnV)
	}
	if !st.Players["u1"].Alive || st.Players["u1"].Role != "" || st.Players["u1"].IsPoisoned {
		t.Fatalf("reset_room did not cleanly reset player state: %+v", st.Players["u1"])
	}
}

// 11. Lobby direct seat switching updates SeatOrder and rejects occupied seats
func TestAudit_LobbyDirectSeatSwitch(t *testing.T) {
	st := NewState("audit-seat-switch")
	st.Phase = PhaseLobby
	st.MaxPlayers = 7
	st.Players["u1"] = Player{UserID: "u1", Name: "P1", SeatNumber: 1, Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "P2", SeatNumber: 6, Alive: true}
	st.SeatOrder = []string{"u1", "u2"}

	// u2 cannot steal u1's occupied seat 1
	if _, _, err := HandleCommand(st, makeCmd("audit-seat-switch", "u2", "claim_seat", map[string]string{"seat_number": "1"})); err == nil {
		t.Fatal("expected claiming occupied seat 1 to fail")
	}

	// u2 switches directly from seat 6 -> seat 2
	evs, _, err := HandleCommand(st, makeCmd("audit-seat-switch", "u2", "claim_seat", map[string]string{"seat_number": "2"}))
	if err != nil {
		t.Fatalf("direct seat switch failed: %v", err)
	}
	applyEventsToState(&st, evs)
	if st.Players["u2"].SeatNumber != 2 {
		t.Fatalf("expected u2 at seat 2, got %d", st.Players["u2"].SeatNumber)
	}
	// u1 switches from seat 1 -> seat 5 -> SeatOrder must reorder to [u2(2), u1(5)]
	evs2, _, err := HandleCommand(st, makeCmd("audit-seat-switch", "u1", "claim_seat", map[string]string{"seat_number": "5"}))
	if err != nil {
		t.Fatalf("u1 seat switch failed: %v", err)
	}
	applyEventsToState(&st, evs2)
	if len(st.SeatOrder) != 2 || st.SeatOrder[0] != "u2" || st.SeatOrder[1] != "u1" {
		t.Fatalf("expected SeatOrder re-sorted to [u2, u1], got %+v", st.SeatOrder)
	}
}

// 12. Dynamic discussion timer (-1) scales with alive player count (clamped 3..15 min)
func TestAudit_DynamicDiscussionTimerScalesWithAliveCount(t *testing.T) {
	st := NewState("audit-dyn-timer")
	st.Config.DiscussionDurationSec = -1
	for i := 1; i <= 10; i++ {
		uid := "u" + string(rune('a'+i))
		st.Players[uid] = Player{UserID: uid, SeatNumber: i, Alive: true}
	}
	if got := st.EffectiveDiscussionDurationSec(); got != 600 {
		t.Fatalf("expected 600s (10 min) for 10 alive players, got %d", got)
	}
	// Kill 8 players leaving 2 alive -> clamped to 180s (3 min)
	killed := 0
	for uid, p := range st.Players {
		if killed < 8 {
			p.Alive = false
			st.Players[uid] = p
			killed++
		}
	}
	if got := st.EffectiveDiscussionDurationSec(); got != 180 {
		t.Fatalf("expected minimum 180s (3 min) clamp for 2 alive players, got %d", got)
	}
}
