package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func regCmd(roomID, actor, cmdType string, payload map[string]string) types.CommandEnvelope {
	raw, _ := json.Marshal(payload)
	return types.CommandEnvelope{
		CommandID:      fmt.Sprintf("reg-%s-%s", cmdType, actor),
		IdempotencyKey: fmt.Sprintf("reg-%s-%s-%d", cmdType, actor, len(raw)),
		RoomID:         roomID,
		Type:           cmdType,
		ActorUserID:    actor,
		Payload:        raw,
	}
}

func regVoteRound(t *testing.T, st *State, nominator, nominee string, yesCount int) string {
	t.Helper()
	evs, _, err := HandleCommand(*st, regCmd(st.RoomID, nominator, "nominate", map[string]string{"nominee": nominee}))
	if err != nil {
		t.Fatalf("nominate failed: %v", err)
	}
	applyEventsToState(st, evs)
	evs2, _, err := HandleCommand(*st, regCmd(st.RoomID, st.OwnerID, "end_defense", map[string]string{"force": "true"}))
	if err != nil {
		t.Fatalf("end_defense failed: %v", err)
	}
	applyEventsToState(st, evs2)
	order := append([]string(nil), st.Nomination.VoteOrder...)
	yesLeft := yesCount
	for _, voter := range order {
		v := "no"
		if yesLeft > 0 {
			v = "yes"
			yesLeft--
		}
		vevs, _, err := HandleCommand(*st, regCmd(st.RoomID, voter, "vote", map[string]string{"vote": v}))
		if err != nil {
			t.Fatalf("vote failed for %s: %v", voter, err)
		}
		applyEventsToState(st, vevs)
	}
	return st.Nomination.Result
}

func TestRegression_A01_TiePreservesHighWaterMark(t *testing.T) {
	mk := func() State {
		st := NewState("reg-a01")
		st.Phase = PhaseDay
		st.DayCount = 1
		st.OwnerID = "p1"
		for i := 1; i <= 7; i++ {
			uid := fmt.Sprintf("p%d", i)
			st.Players[uid] = Player{UserID: uid, Name: uid, SeatNumber: i, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
			st.SeatOrder = append(st.SeatOrder, uid)
		}
		st.Players["p7"] = Player{UserID: "p7", Name: "p7", SeatNumber: 7, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.DemonID = "p7"
		return st
	}

	// [5, 5, 4] -> tie clears block; 4 < watermark 5 -> must NOT go on the block!
	st1 := mk()
	if r1, r2, r3 := regVoteRound(t, &st1, "p1", "p2", 5), regVoteRound(t, &st1, "p2", "p3", 5), regVoteRound(t, &st1, "p3", "p4", 4); r1 != "on_the_block" || r2 != "tied" || r3 != "not_on_the_block" || st1.OnTheBlock != nil {
		t.Fatalf("A01 [5,5,4] failed: results=(%s,%s,%s) OnTheBlock=%+v", r1, r2, r3, st1.OnTheBlock)
	}
	// [5, 5, 5] -> tie clears block; 5 == watermark 5 -> must NOT go on the block!
	st2 := mk()
	if r3 := func() string {
		regVoteRound(t, &st2, "p1", "p2", 5)
		regVoteRound(t, &st2, "p2", "p3", 5)
		return regVoteRound(t, &st2, "p3", "p4", 5)
	}(); r3 != "not_on_the_block" || st2.OnTheBlock != nil {
		t.Fatalf("A01 [5,5,5] failed: r3=%s OnTheBlock=%+v", r3, st2.OnTheBlock)
	}
	// [5, 5, 6] -> 6 > watermark 5 -> goes on the block!
	st3 := mk()
	regVoteRound(t, &st3, "p1", "p2", 5)
	regVoteRound(t, &st3, "p2", "p3", 5)
	if r3 := regVoteRound(t, &st3, "p3", "p4", 6); r3 != "on_the_block" || st3.OnTheBlock == nil || st3.OnTheBlock.UserID != "p4" {
		t.Fatalf("A01 [5,5,6] failed: r3=%s OnTheBlock=%+v", r3, st3.OnTheBlock)
	}
	// [5, 4, 4] -> p2 stays on the block with 5 votes!
	st4 := mk()
	regVoteRound(t, &st4, "p1", "p2", 5)
	regVoteRound(t, &st4, "p2", "p3", 4)
	regVoteRound(t, &st4, "p3", "p4", 4)
	if st4.OnTheBlock == nil || st4.OnTheBlock.UserID != "p2" || st4.OnTheBlock.VotesFor != 5 {
		t.Fatalf("A01 [5,4,4] failed: OnTheBlock=%+v", st4.OnTheBlock)
	}
}

func TestRegression_A02_C04_E01_NightProtectionClearsAtDawnAndDoesNotBlockExecution(t *testing.T) {
	st := NewState("reg-e01")
	st.Edition = "bc"
	st.Phase = PhaseNight
	st.NightCount = 2
	st.OwnerID = "p1"
	st.Players["p1"] = Player{UserID: "p1", Name: "Monk", SeatNumber: 1, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
	st.Players["p2"] = Player{UserID: "p2", Name: "Gossip", SeatNumber: 2, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
	st.Players["p3"] = Player{UserID: "p3", Name: "Vortox", SeatNumber: 3, Role: "vortox", TrueRole: "vortox", Team: "evil", Alive: true}
	st.Players["p4"] = Player{UserID: "p4", Name: "Chef", SeatNumber: 4, Role: "clockmaker", TrueRole: "clockmaker", Team: "good", Alive: true}
	st.Players["p5"] = Player{UserID: "p5", Name: "Witch", SeatNumber: 5, Role: "witch", TrueRole: "witch", Team: "evil", Alive: true}
	st.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
	st.DemonID = "p3"
	st.BMR = &BMRState{}
	st.SnV = &SnVState{}
	st.NightActions = []NightAction{
		{UserID: "p1", RoleID: "monk", Order: 1, ActionType: "select_one"},
		{UserID: "p3", RoleID: "vortox", Order: 2, ActionType: "select_one"},
	}

	e1, _, err := HandleCommand(st, regCmd(st.RoomID, "p1", "ability.use", map[string]string{"targets": `["p3"]`}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&st, e1)
	e2, _, err := HandleCommand(st, regCmd(st.RoomID, "p3", "ability.use", map[string]string{"targets": `["p4"]`}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&st, e2)
	if st.Phase != PhaseDay || st.Players["p3"].IsProtected {
		t.Fatalf("A02 failed: expected IsProtected cleared at dawn, phase=%s p3.IsProtected=%v", st.Phase, st.Players["p3"].IsProtected)
	}

	// Execute Vortox at dusk -> must die and Good wins!
	st.OnTheBlock = &OnTheBlockInfo{UserID: "p3", SeatNumber: 3, VotesFor: 3}
	duskEvs, _, err := HandleCommand(st, regCmd(st.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&st, duskEvs)
	if st.Players["p3"].Alive || st.Winner != "good" {
		t.Fatalf("E01 failed: expected Vortox dead and Good win, p3.Alive=%v winner=%s reason=%q", st.Players["p3"].Alive, st.Winner, st.WinReason)
	}
}

func TestRegression_A03_F05_PukkaSingleKillWithSnVRolesPresent(t *testing.T) {
	st := NewState("reg-a03")
	st.Edition = "ud"
	st.Phase = PhaseFirstNight
	st.NightCount = 1
	st.OwnerID = "p1"
	st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "empath", TrueRole: "empath", Team: "good", Alive: true}
	st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
	st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "oracle", TrueRole: "oracle", Team: "good", Alive: true}
	st.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "scarletwoman", TrueRole: "scarletwoman", Team: "evil", Alive: true}
	st.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: true}
	st.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
	st.DemonID = "p5"
	st.BMR = &BMRState{DrunkTurns: map[string]int{}}
	st.SnV = &SnVState{}
	st.NightActions = []NightAction{{UserID: "p5", RoleID: "pukka", Order: 1, ActionType: "select_one"}}

	e1, _, _ := HandleCommand(st, regCmd(st.RoomID, "p5", "ability.use", map[string]string{"targets": `["p1"]`}))
	applyEventsToState(&st, e1)
	e2, _, _ := HandleCommand(st, regCmd(st.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	applyEventsToState(&st, e2)
	for i := 0; i < 6 && st.Phase == PhaseNight; i++ {
		var cur *NightAction
		for j := range st.NightActions {
			if !st.NightActions[j].Completed {
				cur = &st.NightActions[j]
				break
			}
		}
		if cur == nil {
			break
		}
		tgt := "p4"
		if cur.UserID == "p5" {
			tgt = "p3"
		}
		ae, _, err := HandleCommand(st, regCmd(st.RoomID, cur.UserID, "ability.use", map[string]string{"targets": fmt.Sprintf(`["%s"]`, tgt)}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, ae)
	}
	if st.Players["p1"].Alive || !st.Players["p3"].Alive {
		t.Fatalf("A03/F05 failed: expected p1 dead & p3 alive (poisoned for next night), got p1.Alive=%v p3.Alive=%v", st.Players["p1"].Alive, st.Players["p3"].Alive)
	}
}

func TestRegression_A04_G01_LunaticCannotOverrideRealImp(t *testing.T) {
	st := NewState("reg-g01")
	st.Edition = "cf"
	st.Phase = PhaseNight
	st.NightCount = 2
	st.OwnerID = "p1"
	st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "imp", TrueRole: "lunatic", Team: "good", Alive: true}
	st.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "widow", TrueRole: "widow", Team: "evil", Alive: true}
	st.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
	st.DemonID = "p3"
	st.BMR = &BMRState{LunaticID: "p4"}
	st.NightActions = []NightAction{
		{UserID: "p3", RoleID: "imp", Order: 1, ActionType: "select_one"},
		{UserID: "p4", RoleID: "imp", Order: 2, ActionType: "select_one"},
	}
	e1, _, _ := HandleCommand(st, regCmd(st.RoomID, "p3", "ability.use", map[string]string{"targets": `["p1"]`}))
	applyEventsToState(&st, e1)
	e2, _, _ := HandleCommand(st, regCmd(st.RoomID, "p4", "ability.use", map[string]string{"targets": `["p2"]`}))
	applyEventsToState(&st, e2)
	if st.Players["p1"].Alive || !st.Players["p2"].Alive {
		t.Fatalf("A04/G01 failed: expected real Imp target p1 dead & Lunatic target p2 alive, got p1=%v p2=%v", st.Players["p1"].Alive, st.Players["p2"].Alive)
	}
}

func TestRegression_A05_E03_G02_PreacherAndWidowPersistAcrossDawn(t *testing.T) {
	// E03: Preacher disables Mezepheles on Night 1 and persists after dawn
	st := NewState("reg-e03")
	st.Edition = "bc"
	st.Phase = PhaseFirstNight
	st.NightCount = 1
	st.OwnerID = "p1"
	st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "preacher", TrueRole: "preacher", Team: "good", Alive: true}
	st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "mezepheles", TrueRole: "mezepheles", Team: "evil", Alive: true}
	st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
	st.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "farmer", TrueRole: "farmer", Team: "good", Alive: true}
	st.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: true}
	st.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
	st.DemonID = "p5"
	st.BMR = &BMRState{}
	st.Exp = &ExpState{MezephelesWord: "星辰", PreachedMinions: map[string]bool{}}
	st.NightActions = []NightAction{
		{UserID: "p1", RoleID: "preacher", Order: 1, ActionType: "select_one"},
		{UserID: "p5", RoleID: "pukka", Order: 2, ActionType: "select_one"},
	}
	e1, _, _ := HandleCommand(st, regCmd(st.RoomID, "p1", "ability.use", map[string]string{"targets": `["p2"]`}))
	applyEventsToState(&st, e1)
	e2, _, _ := HandleCommand(st, regCmd(st.RoomID, "p5", "ability.use", map[string]string{"targets": `["p3"]`}))
	applyEventsToState(&st, e2)
	if !st.Exp.PreachedMinions["p2"] {
		t.Fatalf("E03 failed: PreachedMinions[p2] lost after dawn: %+v", st.Exp)
	}

	// G02: Widow poisons p2 on First Night and WidowPoisonedID persists after dawn
	stW := NewState("reg-g02")
	stW.Edition = "cf"
	stW.Phase = PhaseFirstNight
	stW.NightCount = 1
	stW.OwnerID = "p1"
	stW.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "widow", TrueRole: "widow", Team: "evil", Alive: true}
	stW.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	stW.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "balloonist", TrueRole: "balloonist", Team: "good", Alive: true}
	stW.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	stW.SeatOrder = []string{"p1", "p2", "p3", "p4"}
	stW.DemonID = "p4"
	stW.Exp = &ExpState{WidowNotifiedGoodID: "p2", PreachedMinions: map[string]bool{}}
	stW.NightActions = []NightAction{{UserID: "p1", RoleID: "widow", Order: 1, ActionType: "select_one"}}
	ew, _, _ := HandleCommand(stW, regCmd(stW.RoomID, "p1", "ability.use", map[string]string{"targets": `["p2"]`}))
	applyEventsToState(&stW, ew)
	if stW.Exp.WidowPoisonedID != "p2" {
		t.Fatalf("G02 failed: WidowPoisonedID lost after dawn: %+v", stW.Exp)
	}
	// Verify G03 unified grimoire schema in emitted night.info
	gotGrim := false
	for _, ev := range ew {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["info_type"] == "grimoire" && pl["role_id"] == "widow" {
				var parsed map[string]interface{}
				if err := json.Unmarshal([]byte(pl["content"]), &parsed); err != nil || parsed["players"] == nil {
					t.Fatalf("G03 failed: widow grimoire content must be {players:[...]}, got %s", pl["content"])
				}
				gotGrim = true
			}
		}
	}
	if !gotGrim {
		t.Fatal("G03 failed: expected widow grimoire night.info event")
	}
}

func TestRegression_A06_DaytimeSkillsWorkInMixedEditions(t *testing.T) {
	mk := func(ed, role string) State {
		st := NewState("reg-a06-" + ed)
		st.Edition = ed
		st.Phase = PhaseDay
		st.DayCount = 1
		st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: role, TrueRole: role, Team: "good", Alive: true}
		st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.DemonID = "p2"
		return st
	}
	if _, _, err := HandleCommand(mk("bc", "artist"), regCmd("reg-a06-bc", "p1", "artist_ask", map[string]string{"question": "2号是恶魔吗？"})); err != nil {
		t.Fatalf("A06 bc artist failed: %v", err)
	}
	if _, _, err := HandleCommand(mk("bc", "gossip"), regCmd("reg-a06-bc", "p1", "gossip_claim", map[string]string{"statement": "2号是恶魔"})); err != nil {
		t.Fatalf("A06 bc gossip failed: %v", err)
	}
	if _, _, err := HandleCommand(mk("ud", "artist"), regCmd("reg-a06-ud", "p1", "artist_ask", map[string]string{"question": "2号是恶魔吗？"})); err != nil {
		t.Fatalf("A06 ud artist failed: %v", err)
	}
	if _, _, err := HandleCommand(mk("cf", "savant"), regCmd("reg-a06-cf", "p1", "savant_visit", nil)); err != nil {
		t.Fatalf("A06 cf savant failed: %v", err)
	}
}

func TestRegression_B01_B02_B03_B04_B05_TB_CoreRules(t *testing.T) {
	// B01 + B02: Scarlet Woman inherits on BOTH 7p and 5p dusk execution of Imp (4p -> Good wins!)
	for _, n := range []int{7, 5, 4} {
		st := NewState(fmt.Sprintf("reg-sw-%d", n))
		st.Edition = "tb"
		st.Phase = PhaseDay
		st.DayCount = 1
		st.OwnerID = "p1"
		for i := 1; i <= n-2; i++ {
			uid := fmt.Sprintf("p%d", i)
			st.Players[uid] = Player{UserID: uid, SeatNumber: i, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
			st.SeatOrder = append(st.SeatOrder, uid)
		}
		swUID := fmt.Sprintf("p%d", n-1)
		impUID := fmt.Sprintf("p%d", n)
		st.Players[swUID] = Player{UserID: swUID, SeatNumber: n - 1, Role: "scarletwoman", TrueRole: "scarletwoman", Team: "evil", Alive: true}
		st.Players[impUID] = Player{UserID: impUID, SeatNumber: n, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.SeatOrder = append(st.SeatOrder, swUID, impUID)
		st.DemonID = impUID
		st.MinionIDs = []string{swUID}
		st.OnTheBlock = &OnTheBlockInfo{UserID: impUID, SeatNumber: n, VotesFor: 3}

		evs, _, err := HandleCommand(st, regCmd(st.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, evs)
		if n >= 5 {
			if st.Phase == PhaseEnded || st.DemonID != swUID || st.Players[swUID].TrueRole != "imp" {
				t.Fatalf("B01/B02 (%dp) failed: phase=%s DemonID=%s sw.TrueRole=%s", n, st.Phase, st.DemonID, st.Players[swUID].TrueRole)
			}
		} else {
			if st.Phase != PhaseEnded || st.Winner != "good" {
				t.Fatalf("B02 (4p) failed: expected Good win, got phase=%s winner=%s", st.Phase, st.Winner)
			}
		}
	}

	// B03: Imp starpass works at 4 alive players (NO 5-player minimum!)
	st3 := NewState("reg-b03")
	st3.Edition = "tb"
	st3.Phase = PhaseNight
	st3.NightCount = 2
	st3.OwnerID = "p1"
	st3.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st3.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "empath", TrueRole: "empath", Team: "good", Alive: true}
	st3.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "poisoner", TrueRole: "poisoner", Team: "evil", Alive: true}
	st3.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st3.SeatOrder = []string{"p1", "p2", "p3", "p4"}
	st3.DemonID = "p4"
	st3.MinionIDs = []string{"p3"}
	st3.NightActions = []NightAction{{UserID: "p4", RoleID: "imp", Order: 1, ActionType: "select_one"}}
	e3, _, _ := HandleCommand(st3, regCmd(st3.RoomID, "p4", "ability.use", map[string]string{"targets": `["p4"]`}))
	applyEventsToState(&st3, e3)
	if st3.Phase == PhaseEnded || st3.DemonID != "p3" || st3.Players["p3"].TrueRole != "imp" {
		t.Fatalf("B03 (4p starpass) failed: phase=%s DemonID=%s p3.TrueRole=%s", st3.Phase, st3.DemonID, st3.Players["p3"].TrueRole)
	}

	// B04: Virgin execution clears OnTheBlock, consumes execution, and immediately ends day (no 2nd execution!)
	st4 := NewState("reg-b04")
	st4.Edition = "tb"
	st4.Phase = PhaseDay
	st4.DayCount = 1
	st4.OwnerID = "p1"
	st4.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st4.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "virgin", TrueRole: "virgin", Team: "good", Alive: true}
	st4.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "soldier", TrueRole: "soldier", Team: "good", Alive: true}
	st4.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st4.SeatOrder = []string{"p1", "p2", "p3", "p4"}
	st4.DemonID = "p4"
	st4.OnTheBlock = &OnTheBlockInfo{UserID: "p3", SeatNumber: 3, VotesFor: 3}
	e4, _, _ := HandleCommand(st4, regCmd(st4.RoomID, "p1", "nominate", map[string]string{"nominee": "p2"}))
	applyEventsToState(&st4, e4)
	if st4.Players["p1"].Alive || !st4.Players["p3"].Alive || st4.ExecutedToday != "p1" || st4.OnTheBlock != nil || st4.Phase != PhaseNight {
		t.Fatalf("B04 failed: p1.Alive=%v p3.Alive=%v ExecutedToday=%q OnTheBlock=%+v phase=%s", st4.Players["p1"].Alive, st4.Players["p3"].Alive, st4.ExecutedToday, st4.OnTheBlock, st4.Phase)
	}

	// B05: Outsider first nominating Virgin consumes Virgin's one-time ability!
	st5 := NewState("reg-b05")
	st5.Edition = "tb"
	st5.Phase = PhaseDay
	st5.DayCount = 1
	st5.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st5.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "virgin", TrueRole: "virgin", Team: "good", Alive: true}
	st5.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "recluse", TrueRole: "recluse", Team: "good", Alive: true}
	st5.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st5.SeatOrder = []string{"p1", "p2", "p3", "p4"}
	st5.DemonID = "p4"
	e5, _, _ := HandleCommand(st5, regCmd(st5.RoomID, "p3", "nominate", map[string]string{"nominee": "p2"}))
	applyEventsToState(&st5, e5)
	hasNoAb := false
	for _, r := range st5.Players["p2"].Reminders {
		if r == "no_ability" {
			hasNoAb = true
		}
	}
	if !hasNoAb || !st5.Players["p3"].Alive {
		t.Fatalf("B05 failed: expected Virgin ability consumed on Outsider nomination without killing Outsider, reminders=%v", st5.Players["p2"].Reminders)
	}
}

func TestRegression_C01_C02_C03_C05_N03_BMR_Rules(t *testing.T) {
	// C01: Mastermind triggers extra day (does NOT end immediately on Demon execution dusk!), then resolves on Day+1 dusk
	st1 := NewState("reg-c01")
	st1.Edition = "bmr"
	st1.Phase = PhaseDay
	st1.DayCount = 1
	st1.OwnerID = "p1"
	for i := 1; i <= 3; i++ {
		uid := fmt.Sprintf("p%d", i)
		st1.Players[uid] = Player{UserID: uid, SeatNumber: i, Role: "sailor", TrueRole: "sailor", Team: "good", Alive: true}
		st1.SeatOrder = append(st1.SeatOrder, uid)
	}
	st1.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "mastermind", TrueRole: "mastermind", Team: "evil", Alive: true}
	st1.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "po", TrueRole: "po", Team: "evil", Alive: true}
	st1.SeatOrder = append(st1.SeatOrder, "p4", "p5")
	st1.DemonID = "p5"
	st1.BMR = &BMRState{}
	st1.OnTheBlock = &OnTheBlockInfo{UserID: "p5", SeatNumber: 5, VotesFor: 3}

	e1, _, _ := HandleCommand(st1, regCmd(st1.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	applyEventsToState(&st1, e1)
	if st1.Phase == PhaseEnded || !st1.BMR.MastermindDayActive || st1.BMR.MastermindExtraDay != 2 {
		t.Fatalf("C01 Day1 failed: expected extra day active (not ended!), phase=%s bmr=%+v", st1.Phase, st1.BMR)
	}
	// Simulate Day 2 (extra day): execute Good player p1 -> Evil wins!
	st1.Phase = PhaseDay
	st1.DayCount = 2
	st1.ExecutedToday = ""
	st1.ExecutionOccurredToday = false
	st1.OnTheBlock = &OnTheBlockInfo{UserID: "p1", SeatNumber: 1, VotesFor: 3}
	st1.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "gambler", TrueRole: "gambler", Team: "good", Alive: true}
	e1b, _, _ := HandleCommand(st1, regCmd(st1.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	applyEventsToState(&st1, e1b)
	if st1.Phase != PhaseEnded || st1.Winner != "evil" {
		t.Fatalf("C01 Day2 failed: expected Evil win when Good player executed on extra day, phase=%s winner=%s", st1.Phase, st1.Winner)
	}

	// C02: Zombuul 2nd execution clears ZombuulFakeDead and ends game for Good!
	st2 := NewState("reg-c02")
	st2.Edition = "bmr"
	st2.Phase = PhaseDay
	st2.DayCount = 2
	st2.OwnerID = "p1"
	st2.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "chambermaid", TrueRole: "chambermaid", Team: "good", Alive: true}
	st2.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
	st2.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "gambler", TrueRole: "gambler", Team: "good", Alive: true}
	st2.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "zombuul", TrueRole: "zombuul", Team: "evil", Alive: false}
	st2.SeatOrder = []string{"p1", "p2", "p3", "p4"}
	st2.DemonID = "p4"
	st2.BMR = &BMRState{ZombuulFakeDead: true}
	st2.OnTheBlock = &OnTheBlockInfo{UserID: "p4", SeatNumber: 4, VotesFor: 2}
	e2, _, _ := HandleCommand(st2, regCmd(st2.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	applyEventsToState(&st2, e2)
	if st2.BMR.ZombuulFakeDead || st2.Phase != PhaseEnded || st2.Winner != "good" {
		t.Fatalf("C02 failed: expected Zombuul real death & Good win, fakeDead=%v phase=%s winner=%s", st2.BMR.ZombuulFakeDead, st2.Phase, st2.Winner)
	}

	// C03: Fake-dead Zombuul + 2 alive Good players = 3 real living players -> must NOT end for Evil!
	st3 := NewState("reg-c03")
	st3.Edition = "bmr"
	st3.Phase = PhaseDay
	st3.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "chambermaid", TrueRole: "chambermaid", Team: "good", Alive: true}
	st3.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
	st3.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "zombuul", TrueRole: "zombuul", Team: "evil", Alive: false}
	st3.DemonID = "p3"
	st3.BMR = &BMRState{ZombuulFakeDead: true}
	if ended, win, _ := st3.CheckWinCondition(); ended {
		t.Fatalf("C03 failed: fake-dead Zombuul + 2 alive Good must NOT end game (got winner=%s)", win)
	}

	// C05: Pukka kills previously poisoned Fool while STILL poisoned (Fool dies, FoolUsed stays false!)
	st5 := NewState("reg-c05")
	st5.Edition = "bmr"
	st5.Phase = PhaseNight
	st5.NightCount = 2
	st5.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "fool", TrueRole: "fool", Team: "good", Alive: true}
	st5.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
	st5.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: true}
	st5.SeatOrder = []string{"p1", "p2", "p3"}
	st5.DemonID = "p3"
	st5.BMR = &BMRState{PukkaPoisonedID: "p1"}
	st5.NightActions = []NightAction{{UserID: "p3", RoleID: "pukka", Order: 1, Completed: true, TargetIDs: []string{"p2"}}}
	e5 := resolveNightBMR(st5, regCmd(st5.RoomID, "p3", "ability.use", nil), nil)
	applyEventsToState(&st5, e5)
	if st5.Players["p1"].Alive || st5.BMR.FoolUsed {
		t.Fatalf("C05 failed: poisoned Fool must die to Pukka without using Fool ability, alive=%v foolUsed=%v", st5.Players["p1"].Alive, st5.BMR.FoolUsed)
	}

	// N03: Minstrel drunkenness triggered on Day 1 MUST expire at Day 2 dusk even when a Good player is executed on Day 2!
	stM := NewState("reg-n03")
	stM.Edition = "bmr"
	stM.Phase = PhaseDay
	stM.DayCount = 2
	stM.OwnerID = "p1"
	stM.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "minstrel", TrueRole: "minstrel", Team: "good", Alive: true}
	stM.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "gambler", TrueRole: "gambler", Team: "good", Alive: true}
	stM.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
	stM.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "po", TrueRole: "po", Team: "evil", Alive: true}
	stM.SeatOrder = []string{"p1", "p2", "p3", "p4"}
	stM.DemonID = "p4"
	stM.BMR = &BMRState{MinstrelDrunkActive: true, MinstrelTriggeredDay: 1}
	stM.OnTheBlock = &OnTheBlockInfo{UserID: "p2", SeatNumber: 2, VotesFor: 3}
	em, _, _ := HandleCommand(stM, regCmd(stM.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	applyEventsToState(&stM, em)
	if stM.BMR.MinstrelDrunkActive {
		t.Fatal("N03 failed: MinstrelDrunkActive must clear at Day 2 dusk even if a non-Minion died on Day 2!")
	}
}

func TestRegression_D01_D02_D03_D04_SnV_Rules(t *testing.T) {
	// D01: Snake Charmer swaps with Demon who had targeted Snake Charmer -> old Demon's kill is VOID, new Demon survives!
	st1 := NewState("reg-d01")
	st1.Edition = "snv"
	st1.Phase = PhaseNight
	st1.NightCount = 2
	st1.Players["A"] = Player{UserID: "A", SeatNumber: 1, Role: "snakecharmer", TrueRole: "snakecharmer", Team: "good", Alive: true}
	st1.Players["B"] = Player{UserID: "B", SeatNumber: 2, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st1.Players["C"] = Player{UserID: "C", SeatNumber: 3, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
	st1.Players["D"] = Player{UserID: "D", SeatNumber: 4, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st1.SeatOrder = []string{"A", "B", "C", "D"}
	st1.DemonID = "B"
	st1.SnV = &SnVState{}
	st1.NightActions = []NightAction{
		{UserID: "A", RoleID: "snakecharmer", Order: 1, Completed: true, TargetIDs: []string{"B"}},
		{UserID: "B", RoleID: "fanggu", Order: 2, Completed: true, TargetIDs: []string{"A"}},
	}
	e1 := resolveNightSnV(st1, regCmd(st1.RoomID, "B", "ability.use", nil), nil)
	applyEventsToState(&st1, e1)
	if st1.DemonID != "A" || !st1.Players["A"].Alive || st1.Players["A"].TrueRole != "fanggu" {
		t.Fatalf("D01 failed: new Demon A must survive swap, DemonID=%s A=%+v", st1.DemonID, st1.Players["A"])
	}

	// D02: Pit-Hag turns unique Demon into Dreamer -> DemonID cleared & Good wins!
	st2 := NewState("reg-d02")
	st2.Edition = "snv"
	st2.Phase = PhaseNight
	st2.NightCount = 2
	st2.Players["P"] = Player{UserID: "P", SeatNumber: 1, Role: "pithag", TrueRole: "pithag", Team: "evil", Alive: true}
	st2.Players["B"] = Player{UserID: "B", SeatNumber: 2, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st2.Players["C"] = Player{UserID: "C", SeatNumber: 3, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
	st2.Players["D"] = Player{UserID: "D", SeatNumber: 4, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st2.SeatOrder = []string{"P", "B", "C", "D"}
	st2.DemonID = "B"
	st2.SnV = &SnVState{}
	st2.NightActions = []NightAction{
		{UserID: "P", RoleID: "pithag", Order: 1, Completed: true, TargetIDs: []string{"B"}, TargetRole: "dreamer"},
		{UserID: "B", RoleID: "fanggu", Order: 2, Completed: true, TargetIDs: []string{"C"}},
	}
	e2 := resolveNightSnV(st2, regCmd(st2.RoomID, "B", "ability.use", nil), nil)
	applyEventsToState(&st2, e2)
	ended, winner, _ := st2.CheckWinCondition()
	if st2.DemonID != "" || !ended || winner != "good" {
		t.Fatalf("D02 failed: expected DemonID cleared & Good win, DemonID=%q ended=%v winner=%s", st2.DemonID, ended, winner)
	}

	// D03: Vigormortis-killed Evil Twin keeps ability -> Good Twin executed -> Evil wins!
	st3 := NewState("reg-d03")
	st3.Edition = "snv"
	st3.Phase = PhaseDay
	st3.Players["gt"] = Player{UserID: "gt", SeatNumber: 1, Role: "artist", TrueRole: "artist", Team: "good", Alive: false}
	st3.Players["et"] = Player{UserID: "et", SeatNumber: 2, Role: "eviltwin", TrueRole: "eviltwin", Team: "evil", Alive: false}
	st3.Players["vg"] = Player{UserID: "vg", SeatNumber: 3, Role: "vigormortis", TrueRole: "vigormortis", Team: "evil", Alive: true}
	st3.Players["g2"] = Player{UserID: "g2", SeatNumber: 4, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st3.Players["g3"] = Player{UserID: "g3", SeatNumber: 5, Role: "oracle", TrueRole: "oracle", Team: "good", Alive: true}
	st3.DemonID = "vg"
	st3.ExecutedToday = "gt"
	st3.SnV = &SnVState{GoodTwinID: "gt", EvilTwinID: "et", VigormortisKeptMinions: map[string]bool{"et": true}}
	if ended3, win3, _ := st3.CheckWinCondition(); !ended3 || win3 != "evil" {
		t.Fatalf("D03 failed: expected Evil win when Vigormortis-kept Evil Twin active, ended=%v win=%s", ended3, win3)
	}

	// D04: Barber died -> Demon gets barber_swap action in night order and swaps 2 players' characters!
	st4 := NewState("reg-d04")
	st4.Edition = "snv"
	st4.Phase = PhaseNight
	st4.NightCount = 2
	st4.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
	st4.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st4.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "barber", TrueRole: "barber", Team: "good", Alive: false}
	st4.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "vortox", TrueRole: "vortox", Team: "evil", Alive: true}
	st4.SeatOrder = []string{"p1", "p2", "p3", "p4"}
	st4.DemonID = "p4"
	st4.SnV = &SnVState{BarberDied: true}
	q := buildSnVNightOrder(st4, false)
	hasBarber := false
	for _, a := range q {
		if a.UserID == "p4" && a.RoleID == "barber_swap" {
			hasBarber = true
		}
	}
	if !hasBarber {
		t.Fatalf("D04 failed: expected barber_swap in SnV night order, got %+v", q)
	}
	st4.NightActions = []NightAction{
		{UserID: "p4", RoleID: "barber_swap", Order: 1, Completed: true, TargetIDs: []string{"p1", "p2"}},
	}
	e4 := resolveNightSnV(st4, regCmd(st4.RoomID, "p4", "ability.use", nil), nil)
	applyEventsToState(&st4, e4)
	if st4.Players["p1"].TrueRole != "savant" || st4.Players["p2"].TrueRole != "artist" || st4.SnV.BarberDied {
		t.Fatalf("D04 swap failed: p1=%s p2=%s BarberDied=%v", st4.Players["p1"].TrueRole, st4.Players["p2"].TrueRole, st4.SnV.BarberDied)
	}
}

func TestRegression_E02_E04_N02_BC_Rules(t *testing.T) {
	// E02: Witch curse kills nominator in BC!
	st := NewState("reg-e02")
	st.Edition = "bc"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
	st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "witch", TrueRole: "witch", Team: "evil", Alive: true}
	st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "farmer", TrueRole: "farmer", Team: "good", Alive: true}
	st.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
	st.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: true}
	st.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
	st.DemonID = "p5"
	st.SnV = &SnVState{WitchCursedID: "p1"}
	evs, _, _ := HandleCommand(st, regCmd(st.RoomID, "p1", "nominate", map[string]string{"nominee": "p2"}))
	applyEventsToState(&st, evs)
	if st.Players["p1"].Alive {
		t.Fatal("E02 failed: Witch-cursed player nominating in BC must die!")
	}

	// E04: Mezepheles conversion + Farmer death on same night -> Farmer must NOT flip converted player back to Good!
	st4 := NewState("reg-e04")
	st4.Edition = "bc"
	st4.Phase = PhaseDay
	st4.DayCount = 1
	st4.Players["f"] = Player{UserID: "f", SeatNumber: 1, Role: "farmer", TrueRole: "farmer", Team: "good", Alive: true}
	st4.Players["sl"] = Player{UserID: "sl", SeatNumber: 2, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
	st4.Players["g"] = Player{UserID: "g", SeatNumber: 3, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
	st4.Players["m"] = Player{UserID: "m", SeatNumber: 4, Role: "mezepheles", TrueRole: "mezepheles", Team: "evil", Alive: true}
	st4.Players["sh"] = Player{UserID: "sh", SeatNumber: 5, Role: "shabaloth", TrueRole: "shabaloth", Team: "evil", Alive: true}
	st4.SeatOrder = []string{"f", "sl", "g", "m", "sh"}
	st4.DemonID = "sh"
	st4.BMR = &BMRState{}
	st4.Exp = &ExpState{MezephelesWord: "星辰", MezephelesWordSent: true, PreachedMinions: map[string]bool{}}
	cEvs, _, _ := HandleCommand(st4, regCmd(st4.RoomID, "sl", "public_chat", map[string]string{"message": "星辰大海"}))
	applyEventsToState(&st4, cEvs)
	st4.Phase = PhaseNight
	st4.NightCount = 2
	st4.NightActions = []NightAction{{UserID: "sh", RoleID: "shabaloth", Order: 1, ActionType: "select_two"}}
	nEvs, _, _ := HandleCommand(st4, regCmd(st4.RoomID, "sh", "ability.use", map[string]string{"targets": `["g","f"]`}))
	applyEventsToState(&st4, nEvs)
	if st4.Players["sl"].Team != "evil" || st4.Players["sl"].TrueRole == "farmer" {
		t.Fatalf("E04 failed: Mezepheles-converted sl must stay evil & NOT become Farmer! sl=%+v", st4.Players["sl"])
	}

	// N02: Vortox + Devil's Advocate execution survival -> execution DID occur, so Vortox must NOT win!
	stV := NewState("reg-n02")
	stV.Edition = "bc"
	stV.Phase = PhaseDay
	stV.DayCount = 1
	stV.OwnerID = "p1"
	stV.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "clockmaker", TrueRole: "clockmaker", Team: "good", Alive: true}
	stV.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
	stV.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "devilsadvocate", TrueRole: "devilsadvocate", Team: "evil", Alive: true}
	stV.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "vortox", TrueRole: "vortox", Team: "evil", Alive: true}
	stV.SeatOrder = []string{"p1", "p2", "p3", "p4"}
	stV.DemonID = "p4"
	stV.BMR = &BMRState{DAProtectedID: "p2"}
	stV.SnV = &SnVState{}
	stV.OnTheBlock = &OnTheBlockInfo{UserID: "p2", SeatNumber: 2, VotesFor: 3}
	evV, _, _ := HandleCommand(stV, regCmd(stV.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	applyEventsToState(&stV, evV)
	if stV.Phase == PhaseEnded {
		t.Fatalf("N02 failed: DA-survived execution satisfies Vortox — Evil must NOT win! winner=%s reason=%q", stV.Winner, stV.WinReason)
	}
}

func TestRegression_F01_F02_F03_F04_UD_Rules(t *testing.T) {
	// F01: No Dashii poisoned Slayer shooting No Dashii has NO effect!
	st1 := NewState("reg-f01")
	st1.Edition = "ud"
	st1.Phase = PhaseDay
	st1.DayCount = 1
	st1.Players["sl"] = Player{UserID: "sl", SeatNumber: 1, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
	st1.Players["nd"] = Player{UserID: "nd", SeatNumber: 2, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: true}
	st1.Players["g2"] = Player{UserID: "g2", SeatNumber: 3, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
	st1.Players["g3"] = Player{UserID: "g3", SeatNumber: 4, Role: "empath", TrueRole: "empath", Team: "good", Alive: true}
	st1.Players["m1"] = Player{UserID: "m1", SeatNumber: 5, Role: "assassin", TrueRole: "assassin", Team: "evil", Alive: true}
	st1.SeatOrder = []string{"sl", "nd", "g2", "g3", "m1"}
	st1.DemonID = "nd"
	e1, _, _ := HandleCommand(st1, regCmd(st1.RoomID, "sl", "slayer_shot", map[string]string{"target": "nd"}))
	applyEventsToState(&st1, e1)
	if !st1.Players["nd"].Alive || st1.Phase == PhaseEnded {
		t.Fatalf("F01 failed: No Dashii-poisoned Slayer must NOT kill No Dashii! nd.Alive=%v phase=%s", st1.Players["nd"].Alive, st1.Phase)
	}

	// F02: UD Demon votes yes -> Flowergirl DemonVotedToday = true!
	st2 := NewState("reg-f02")
	st2.Edition = "ud"
	st2.Phase = PhaseDay
	st2.SubPhase = SubPhaseVoting
	st2.DayCount = 1
	st2.Players["fg"] = Player{UserID: "fg", SeatNumber: 1, Role: "flowergirl", TrueRole: "flowergirl", Team: "good", Alive: true}
	st2.Players["nd"] = Player{UserID: "nd", SeatNumber: 2, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: true}
	st2.Players["g2"] = Player{UserID: "g2", SeatNumber: 3, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
	st2.SeatOrder = []string{"fg", "nd", "g2"}
	st2.DemonID = "nd"
	st2.SnV = &SnVState{}
	st2.Nomination = &Nomination{Nominator: "fg", Nominee: "g2", VoteOrder: []string{"nd", "fg", "g2"}, Votes: map[string]bool{}, Threshold: 2}
	ev2, _, _ := HandleCommand(st2, regCmd(st2.RoomID, "nd", "vote", map[string]string{"vote": "yes"}))
	applyEventsToState(&st2, ev2)
	if !st2.SnV.DemonVotedToday {
		t.Fatal("F02 failed: UD Demon voting yes must set SnV.DemonVotedToday=true for Flowergirl!")
	}

	// F03: Marionette perceiving Fortune Teller wakes on BOTH first night and other nights!
	asgn := map[string]game.Assignment{
		"mar": {UserID: "mar", SeatNumber: 1, Role: "marionette", TrueRole: "marionette", PerceivedRole: "fortuneteller", Team: game.TeamEvil},
		"nd":  {UserID: "nd", SeatNumber: 2, Role: "nodashii", TrueRole: "nodashii", PerceivedRole: "nodashii", Team: game.TeamEvil},
	}
	fnOrder := game.GenerateNightOrder(game.GetRolesByEdition(game.EditionUncertainDeath), asgn, true)
	st3 := NewState("reg-f03")
	st3.Edition = "ud"
	st3.Players["mar"] = Player{UserID: "mar", SeatNumber: 1, Role: "fortuneteller", TrueRole: "marionette", Team: "evil", Alive: true}
	st3.Players["nd"] = Player{UserID: "nd", SeatNumber: 2, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: true}
	n2Order := buildMixedNightOrder(st3, false)
	marFirst, marSecond := false, false
	for _, a := range fnOrder {
		if a.UserID == "mar" && a.RoleID == "fortuneteller" {
			marFirst = true
		}
	}
	for _, a := range n2Order {
		if a.UserID == "mar" && a.RoleID == "fortuneteller" {
			marSecond = true
		}
	}
	if !marFirst || !marSecond {
		t.Fatalf("F03 failed: Marionette(fortuneteller) must wake on first & other nights, first=%v other=%v", marFirst, marSecond)
	}

	// F04: UD 7p Slayer kills Pukka -> Scarlet Woman becomes Pukka & stays in PhaseDay! Dusk exec Pukka -> Scarlet Woman inherits!
	st4 := NewState("reg-f04")
	st4.Edition = "ud"
	st4.Phase = PhaseDay
	st4.DayCount = 1
	st4.OwnerID = "p1"
	st4.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
	st4.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "flowergirl", TrueRole: "flowergirl", Team: "good", Alive: true}
	st4.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "oracle", TrueRole: "oracle", Team: "good", Alive: true}
	st4.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "exorcist", TrueRole: "exorcist", Team: "good", Alive: true}
	st4.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
	st4.Players["p6"] = Player{UserID: "p6", SeatNumber: 6, Role: "scarletwoman", TrueRole: "scarletwoman", Team: "evil", Alive: true}
	st4.Players["p7"] = Player{UserID: "p7", SeatNumber: 7, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: true}
	st4.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7"}
	st4.DemonID = "p7"
	st4.MinionIDs = []string{"p6"}
	st4.BMR = &BMRState{}
	st4.SnV = &SnVState{}

	stSl := st4.Copy()
	esl, _, err := HandleCommand(stSl, regCmd(st4.RoomID, "p1", "slayer_shot", map[string]string{"target": "p7"}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&stSl, esl)
	if stSl.Phase != PhaseDay || stSl.DemonID != "p6" || stSl.Players["p6"].TrueRole != "pukka" {
		t.Fatalf("F04 Slayer path failed: phase=%s DemonID=%s sw.TrueRole=%s", stSl.Phase, stSl.DemonID, stSl.Players["p6"].TrueRole)
	}

	stDusk := st4.Copy()
	stDusk.OnTheBlock = &OnTheBlockInfo{UserID: "p7", SeatNumber: 7, VotesFor: 4}
	edk, _, err := HandleCommand(stDusk, regCmd(st4.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&stDusk, edk)
	if stDusk.Phase != PhaseNight || stDusk.DemonID != "p6" || stDusk.Players["p6"].TrueRole != "pukka" {
		t.Fatalf("F04 Dusk path failed: phase=%s DemonID=%s sw.TrueRole=%s", stDusk.Phase, stDusk.DemonID, stDusk.Players["p6"].TrueRole)
	}
}

func TestRegression_G04_G05_G06_G07_N06_CF_And_Exp(t *testing.T) {
	// G04: Ravenkeeper killed by Imp at night pauses before dawn, wakes to pick target, learns role, then dawns!
	st4 := NewState("reg-g04")
	st4.Edition = "cf"
	st4.Phase = PhaseNight
	st4.NightCount = 2
	st4.Players["rk"] = Player{UserID: "rk", SeatNumber: 1, Role: "ravenkeeper", TrueRole: "ravenkeeper", Team: "good", Alive: true}
	st4.Players["imp"] = Player{UserID: "imp", SeatNumber: 2, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st4.Players["g2"] = Player{UserID: "g2", SeatNumber: 3, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st4.Players["g3"] = Player{UserID: "g3", SeatNumber: 4, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st4.SeatOrder = []string{"rk", "imp", "g2", "g3"}
	st4.DemonID = "imp"
	st4.NightActions = []NightAction{{UserID: "imp", RoleID: "imp", Order: 1, ActionType: "select_one"}}

	e4a, _, err := HandleCommand(st4, regCmd(st4.RoomID, "imp", "ability.use", map[string]string{"targets": `["rk"]`}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&st4, e4a)
	if !st4.AwaitingRavenkeeper || st4.RavenkeeperPendingID != "rk" || st4.Phase != PhaseNight {
		t.Fatalf("G04 phase 1 failed: expected night pause for Ravenkeeper, awaiting=%v pending=%q phase=%s", st4.AwaitingRavenkeeper, st4.RavenkeeperPendingID, st4.Phase)
	}
	e4b, _, err := HandleCommand(st4, regCmd(st4.RoomID, "rk", "ability.use", map[string]string{"targets": `["imp"]`}))
	if err != nil {
		t.Fatal(err)
	}
	gotRKInfo := false
	for _, ev := range e4b {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["role_id"] == "ravenkeeper" && strings.Contains(pl["content"], `"role":"imp"`) {
				gotRKInfo = true
			}
		}
	}
	applyEventsToState(&st4, e4b)
	if !gotRKInfo || st4.AwaitingRavenkeeper || st4.Phase != PhaseDay {
		t.Fatalf("G04 phase 2 failed: gotRKInfo=%v awaiting=%v phase=%s", gotRKInfo, st4.AwaitingRavenkeeper, st4.Phase)
	}

	// G05 & G07: Cannibal Chef uses real adjacent evil pairs (=1), Clockmaker uses Demon-Minion distance (=1), passive Soldier produces empty (no cheat info!)
	st5 := NewState("reg-g05")
	st5.Edition = "cf"
	st5.Phase = PhaseNight
	st5.NightCount = 2
	st5.Players["can"] = Player{UserID: "can", SeatNumber: 1, Role: "cannibal", TrueRole: "cannibal", Team: "good", Alive: true}
	st5.Players["g2"] = Player{UserID: "g2", SeatNumber: 2, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st5.Players["e1"] = Player{UserID: "e1", SeatNumber: 3, Role: "widow", TrueRole: "widow", Team: "evil", Alive: true}
	st5.Players["e2"] = Player{UserID: "e2", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st5.Players["g5"] = Player{UserID: "g5", SeatNumber: 5, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	st5.Players["g6"] = Player{UserID: "g6", SeatNumber: 6, Role: "chef", TrueRole: "chef", Team: "good", Alive: false}
	st5.SeatOrder = []string{"can", "g2", "e1", "e2", "g5", "g6"}
	st5.DemonID = "e2"
	st5.MinionIDs = []string{"e1"}
	st5.Exp = &ExpState{CannibalLastExecID: "g6", CannibalLastExecRole: "chef", CannibalPoisoned: false}
	if msg := buildCannibalNightInfo(st5, "can", "chef", false); !strings.Contains(msg, "1 对相邻") {
		t.Fatalf("G05 Chef failed: expected 1 adjacent evil pair, got %q", msg)
	}
	if msg := buildCannibalNightInfo(st5, "can", "clockmaker", false); !strings.Contains(msg, "1 步") {
		t.Fatalf("G05 Clockmaker failed: expected distance 1, got %q", msg)
	}
	if msg := buildCannibalNightInfo(st5, "can", "soldier", false); msg != "" {
		t.Fatalf("G07 passive role failed: expected empty night info for Soldier, got %q", msg)
	}

	// G06: Philosopher gaining Balloonist receives Balloonist night.info!
	st6 := NewState("reg-g06")
	st6.Edition = "cf"
	st6.Phase = PhaseNight
	st6.NightCount = 2
	st6.Players["ph"] = Player{UserID: "ph", SeatNumber: 1, Role: "philosopher", TrueRole: "philosopher", Team: "good", Alive: true}
	st6.Players["g2"] = Player{UserID: "g2", SeatNumber: 2, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st6.Players["e1"] = Player{UserID: "e1", SeatNumber: 3, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st6.SeatOrder = []string{"ph", "g2", "e1"}
	st6.DemonID = "e1"
	st6.SnV = &SnVState{PhilosopherUsed: true, PhilosopherID: "ph", PhilosopherAbilityRole: "balloonist"}
	st6.Exp = &ExpState{}
	infos6 := distributeNightInfoAuto(st6, regCmd(st6.RoomID, "ph", "ability.use", nil), nil)
	gotBal := false
	for _, ev := range infos6 {
		if ev.EventType == "night.info" && strings.Contains(string(ev.Payload), `"ph"`) && strings.Contains(string(ev.Payload), `"balloonist"`) {
			gotBal = true
		}
	}
	if !gotBal {
		t.Fatal("G06 failed: Philosopher with Balloonist ability must receive Balloonist night.info!")
	}

	// N06: Mayor poisoned dynamically by No Dashii must NOT win 3-player no-execution dusk!
	stN6 := NewState("reg-n06")
	stN6.Edition = "bc"
	stN6.Phase = PhaseDay
	stN6.DayCount = 3
	stN6.Players["m"] = Player{UserID: "m", SeatNumber: 1, Role: "mayor", TrueRole: "mayor", Team: "good", Alive: true}
	stN6.Players["nd"] = Player{UserID: "nd", SeatNumber: 2, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: true}
	stN6.Players["g2"] = Player{UserID: "g2", SeatNumber: 3, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	stN6.SeatOrder = []string{"m", "nd", "g2"}
	stN6.DemonID = "nd"
	if ended, win, _ := stN6.CheckWinCondition(); ended && win == "good" {
		t.Fatal("N06 failed: No Dashii-poisoned Mayor must NOT trigger 3-player Mayor win!")
	}
}

func TestRegression_UnseatedPlayerCanClaimEmptySeat(t *testing.T) {
	st := NewState("reg-claim-seat")
	st.Phase = PhaseLobby
	st.MaxPlayers = 7
	st.Players["owner"] = Player{UserID: "owner", Name: "房主", SeatNumber: 1, Alive: true}
	st.SeatOrder = []string{"owner"}
	st.OwnerID = "owner"

	// Unseated player "u2" clicks empty seat 4 -> directly joins at seat 4 (no "player not in room"!)
	evs, _, err := HandleCommand(st, regCmd(st.RoomID, "u2", "claim_seat", map[string]string{
		"seat_number": "4",
		"name":        "小王",
	}))
	if err != nil {
		t.Fatalf("unseated claim_seat failed: %v", err)
	}
	applyEventsToState(&st, evs)
	p2, ok := st.Players["u2"]
	if !ok || p2.SeatNumber != 4 || p2.Name != "小王" {
		t.Fatalf("expected u2 seated at 4 with name 小王, got %+v", p2)
	}

	// Player leaves seat, then clicks empty seat 6 -> re-seats cleanly at seat 6!
	leaveEvs, _, err := HandleCommand(st, regCmd(st.RoomID, "u2", "leave", nil))
	if err != nil {
		t.Fatalf("leave failed: %v", err)
	}
	applyEventsToState(&st, leaveEvs)
	if _, stillIn := st.Players["u2"]; stillIn {
		t.Fatal("expected u2 removed after leave")
	}

	reSeatEvs, _, err := HandleCommand(st, regCmd(st.RoomID, "u2", "claim_seat", map[string]string{
		"seat_number": "6",
		"name":        "小王",
	}))
	if err != nil {
		t.Fatalf("re-claim_seat after leaving failed: %v", err)
	}
	applyEventsToState(&st, reSeatEvs)
	if st.Players["u2"].SeatNumber != 6 {
		t.Fatalf("expected u2 re-seated at 6, got %+v", st.Players["u2"])
	}
}

func TestRegression_ButlerSequentialVotingAndDeadOrPoisonedButler(t *testing.T) {
	mk := func() State {
		st := NewState("reg-butler-seq")
		st.Edition = "tb"
		st.Phase = PhaseDay
		st.SubPhase = SubPhaseVoting
		st.DayCount = 1
		st.Players["b"] = Player{UserID: "b", SeatNumber: 1, Role: "butler", TrueRole: "butler", Team: "good", Alive: true, ButlerMaster: "m"}
		st.Players["m"] = Player{UserID: "m", SeatNumber: 2, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.Players["d"] = Player{UserID: "d", SeatNumber: 3, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.SeatOrder = []string{"b", "m", "d"}
		st.DemonID = "d"
		st.Nomination = &Nomination{
			Nominator:       "m",
			Nominee:         "d",
			NominatorSeat:   2,
			NomineeSeat:     3,
			Votes:           map[string]bool{},
			VoteOrder:       []string{"b", "m", "d"}, // Butler votes BEFORE Master!
			CurrentVoterIdx: 0,
			Threshold:       2,
		}
		return st
	}

	// 1. Butler before Master: Butler votes YES, then Master votes YES -> both count (2 votes -> on_the_block)!
	st1 := mk()
	e1, _, err := HandleCommand(st1, regCmd(st1.RoomID, "b", "vote", map[string]string{"vote": "yes"}))
	if err != nil {
		t.Fatalf("Butler before Master must be allowed to vote YES: %v", err)
	}
	applyEventsToState(&st1, e1)
	e2, _, _ := HandleCommand(st1, regCmd(st1.RoomID, "m", "vote", map[string]string{"vote": "yes"}))
	applyEventsToState(&st1, e2)
	e3, _, _ := HandleCommand(st1, regCmd(st1.RoomID, "d", "vote", map[string]string{"vote": "no"}))
	applyEventsToState(&st1, e3)
	if st1.OnTheBlock == nil || st1.OnTheBlock.VotesFor != 2 {
		t.Fatalf("expected 2 YES votes (Butler + Master), got OnTheBlock=%+v", st1.OnTheBlock)
	}

	// 2. Butler before Master: Butler votes YES, then Master votes NO -> Butler's YES is NOT counted (0 votes)!
	st2 := mk()
	e2a, _, _ := HandleCommand(st2, regCmd(st2.RoomID, "b", "vote", map[string]string{"vote": "yes"}))
	applyEventsToState(&st2, e2a)
	e2b, _, _ := HandleCommand(st2, regCmd(st2.RoomID, "m", "vote", map[string]string{"vote": "no"}))
	applyEventsToState(&st2, e2b)
	e2c, _, _ := HandleCommand(st2, regCmd(st2.RoomID, "d", "vote", map[string]string{"vote": "no"}))
	applyEventsToState(&st2, e2c)
	if st2.OnTheBlock != nil || st2.Nomination.Result != "not_on_the_block" {
		t.Fatalf("expected Butler YES invalidated when Master voted NO, OnTheBlock=%+v result=%s", st2.OnTheBlock, st2.Nomination.Result)
	}

	// 3. Dead Butler (ghost vote) -> can vote YES even after Master voted NO!
	st3 := mk()
	bp := st3.Players["b"]
	bp.Alive = false
	bp.HasGhostVote = true
	st3.Players["b"] = bp
	st3.Nomination.VoteOrder = []string{"m", "b", "d"}
	st3.Nomination.Votes["m"] = false
	st3.Nomination.CurrentVoterIdx = 1
	if _, _, err := HandleCommand(st3, regCmd(st3.RoomID, "b", "vote", map[string]string{"vote": "yes"})); err != nil {
		t.Fatalf("dead Butler must be allowed to use ghost vote YES regardless of Master: %v", err)
	}

	// 4. Poisoned Butler -> can vote YES even after Master voted NO!
	st4 := mk()
	bp4 := st4.Players["b"]
	bp4.IsPoisoned = true
	st4.Players["b"] = bp4
	st4.Nomination.VoteOrder = []string{"m", "b", "d"}
	st4.Nomination.Votes["m"] = false
	st4.Nomination.CurrentVoterIdx = 1
	if _, _, err := HandleCommand(st4, regCmd(st4.RoomID, "b", "vote", map[string]string{"vote": "yes"})); err != nil {
		t.Fatalf("poisoned Butler must have no voting restriction: %v", err)
	}
}

func TestRegression_TB_RavenkeeperNotWokenWhenNotKilledAndSingleWakeWhenKilled(t *testing.T) {
	// 1. Pure TB entering Night 2 via advance_phase: Ravenkeeper MUST NOT be statically queued!
	st := NewState("reg-tb-rk")
	st.Edition = "tb"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.OwnerID = "rk"
	st.Players["rk"] = Player{UserID: "rk", Name: "RK", SeatNumber: 1, Role: "ravenkeeper", TrueRole: "ravenkeeper", Team: "good", Alive: true}
	st.Players["ch"] = Player{UserID: "ch", Name: "Chef", SeatNumber: 2, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.Players["g3"] = Player{UserID: "g3", Name: "Soldier", SeatNumber: 3, Role: "soldier", TrueRole: "soldier", Team: "good", Alive: true}
	st.Players["m1"] = Player{UserID: "m1", Name: "Baron", SeatNumber: 4, Role: "baron", TrueRole: "baron", Team: "evil", Alive: true}
	st.Players["imp"] = Player{UserID: "imp", Name: "Imp", SeatNumber: 5, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.SeatOrder = []string{"rk", "ch", "g3", "m1", "imp"}
	st.DemonID = "imp"

	evs, _, err := HandleCommand(st, regCmd(st.RoomID, "rk", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&st, evs)
	for _, a := range st.NightActions {
		if a.RoleID == "ravenkeeper" {
			t.Fatalf("TB Night 2 must NOT statically queue Ravenkeeper before Demon kills! actions=%+v", st.NightActions)
		}
	}

	// Sub-case A: Imp kills Chef (NOT Ravenkeeper) -> dawns directly with Ravenkeeper NEVER woken!
	stA := st.Copy()
	eA, _, err := HandleCommand(stA, regCmd(stA.RoomID, "imp", "ability.use", map[string]string{"targets": `["ch"]`}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&stA, eA)
	if stA.Phase != PhaseDay || stA.AwaitingRavenkeeper || !stA.Players["rk"].Alive {
		t.Fatalf("expected direct dawn without waking surviving Ravenkeeper, phase=%s awaiting=%v rk.Alive=%v", stA.Phase, stA.AwaitingRavenkeeper, stA.Players["rk"].Alive)
	}

	// Sub-case B: Imp kills Ravenkeeper -> wakes Ravenkeeper ONCE via Phase-2 wake, returns target role, then dawns with [1]!
	stB := st.Copy()
	eB1, _, err := HandleCommand(stB, regCmd(stB.RoomID, "imp", "ability.use", map[string]string{"targets": `["rk"]`}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&stB, eB1)
	if !stB.AwaitingRavenkeeper || stB.RavenkeeperPendingID != "rk" || stB.Phase != PhaseNight {
		t.Fatalf("expected single Phase-2 Ravenkeeper wake, awaiting=%v pending=%q phase=%s", stB.AwaitingRavenkeeper, stB.RavenkeeperPendingID, stB.Phase)
	}
	eB2, _, err := HandleCommand(stB, regCmd(stB.RoomID, "rk", "ability.use", map[string]string{"targets": `["imp"]`}))
	if err != nil {
		t.Fatal(err)
	}
	rkInfos := 0
	dayDeaths := ""
	for _, ev := range eB2 {
		var pl map[string]string
		_ = json.Unmarshal(ev.Payload, &pl)
		if ev.EventType == "night.info" && pl["role_id"] == "ravenkeeper" {
			rkInfos++
		}
		if ev.EventType == "phase.day" {
			dayDeaths = pl["night_deaths"]
		}
	}
	applyEventsToState(&stB, eB2)
	if rkInfos != 1 || stB.Phase != PhaseDay || dayDeaths != "[1]" {
		t.Fatalf("expected exactly 1 Ravenkeeper info & dawn with [1], infos=%d phase=%s dayDeaths=%q", rkInfos, stB.Phase, dayDeaths)
	}
}

func TestRegression_TransferOwner(t *testing.T) {
	st := NewState("reg-owner")
	st.Phase = PhaseLobby
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "房主甲", SeatNumber: 1, Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "真人乙", SeatNumber: 2, Alive: true}
	st.Players["bot-1"] = Player{UserID: "bot-1", Name: "Alice", SeatNumber: 3, Alive: true}

	// Non-owner cannot transfer
	if _, _, err := HandleCommand(st, regCmd(st.RoomID, "u2", "transfer_owner", map[string]string{"target_user_id": "u2"})); err == nil {
		t.Fatal("non-owner must not be allowed to transfer ownership")
	}
	// Cannot transfer to a bot
	if _, _, err := HandleCommand(st, regCmd(st.RoomID, "u1", "transfer_owner", map[string]string{"target_user_id": "bot-1"})); err == nil {
		t.Fatal("must not allow transferring ownership to a bot")
	}
	// Owner transfers to human u2 -> OwnerID becomes u2
	evs, _, err := HandleCommand(st, regCmd(st.RoomID, "u1", "transfer_owner", map[string]string{"target_user_id": "u2"}))
	if err != nil {
		t.Fatalf("transfer_owner failed: %v", err)
	}
	applyEventsToState(&st, evs)
	if st.OwnerID != "u2" {
		t.Fatalf("expected OwnerID=u2, got %q", st.OwnerID)
	}
}
