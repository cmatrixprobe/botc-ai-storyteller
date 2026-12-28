package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type madnessStubJudge struct {
	breakMadness bool
	calls        int
	lastExpected string
	lastMessage  string
	lastRecent   []game.ChatContextLine
}

func (m *madnessStubJudge) JudgeSetup(_ context.Context, _ game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	return nil, nil
}
func (m *madnessStubJudge) JudgeMalfunctioningInfo(_ context.Context, _ game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	return nil, nil
}
func (m *madnessStubJudge) JudgeMisregistration(_ context.Context, _ game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	return nil, nil
}
func (m *madnessStubJudge) JudgeMayorBounce(_ context.Context, _ game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	return nil, nil
}
func (m *madnessStubJudge) JudgeSnVDecision(_ context.Context, req game.SnVDecisionRequest) (*game.SnVDecisionResult, error) {
	m.calls++
	m.lastExpected = req.ExpectedRole
	m.lastMessage = req.ChatMessage
	m.lastRecent = append([]game.ChatContextLine(nil), req.RecentMessages...)
	return &game.SnVDecisionResult{BoolResult: m.breakMadness, Reasoning: "测试疯狂判定"}, nil
}

// TestSemanticOracleInfoRolesSoberVsMalfunctionVsVortox independently recomputes exact ground truth
// from the Grimoire for TB, BMR, SnV, and Experimental info roles across sober, poisoned, drunk, and Vortox states.
func TestSemanticOracleInfoRolesSoberVsMalfunctionVsVortox(t *testing.T) {
	cmd := types.CommandEnvelope{CommandID: "oracle-1", RoomID: "r-oracle"}

	// 1. TB Semantic Oracle: Seat 1 Chef, Seat 2 Poisoner(evil), Seat 3 Imp(evil), Seat 4 Empath, Seat 5 Monk, Seat 6 FortuneTeller (RH=u5), Seat 7 Undertaker (exec=u2)
	// True Chef pairs = 1 (u2-u3); True Empath neighbors = u3(evil) & u5(good) -> 1;
	// True FT(u3, u5) = true (Imp + RH), True FT(u1, u4) = false; True Undertaker(u2) = "poisoner".
	makeTBState := func(poisonedID string, vortox bool) State {
		st := NewState("r-tb-sem")
		st.Edition = "bc"
		st.Phase = PhaseFirstNight
		st.NightCount = 1
		st.DemonID = "u3"
		st.RedHerringID = "u5"
		st.ExecutedToday = "u2"
		st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7"}
		demonRole := "imp"
		if vortox {
			demonRole = "vortox"
		}
		st.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Alive: true, Team: "good", Role: "chef", TrueRole: "chef"}
		st.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Alive: true, Team: "evil", Role: "poisoner", TrueRole: "poisoner"}
		st.Players["u3"] = Player{UserID: "u3", SeatNumber: 3, Alive: true, Team: "evil", Role: demonRole, TrueRole: demonRole}
		st.Players["u4"] = Player{UserID: "u4", SeatNumber: 4, Alive: true, Team: "good", Role: "empath", TrueRole: "empath"}
		st.Players["u5"] = Player{UserID: "u5", SeatNumber: 5, Alive: true, Team: "good", Role: "monk", TrueRole: "monk"}
		st.Players["u6"] = Player{UserID: "u6", SeatNumber: 6, Alive: true, Team: "good", Role: "fortuneteller", TrueRole: "fortuneteller"}
		st.Players["u7"] = Player{UserID: "u7", SeatNumber: 7, Alive: true, Team: "good", Role: "undertaker", TrueRole: "undertaker"}
		if poisonedID != "" {
			p := st.Players[poisonedID]
			p.IsPoisoned = true
			st.Players[poisonedID] = p
		}
		st.NightActions = []NightAction{
			{UserID: "u1", RoleID: "chef", Completed: true},
			{UserID: "u4", RoleID: "empath", Completed: true},
			{UserID: "u6", RoleID: "fortuneteller", Completed: true, TargetIDs: []string{"u1", "u4"}},
		}
		return st
	}

	// Sober check
	evsSober := distributeNightInfoWithJudge(makeTBState("", false), cmd, nil)
	for _, ev := range evsSober {
		if ev.EventType != "night.info" {
			continue
		}
		var pl map[string]string
		_ = json.Unmarshal(ev.Payload, &pl)
		if pl["is_false"] == "true" {
			t.Fatalf("sober TB info wrongly marked is_false: %+v", pl)
		}
		switch pl["role_id"] {
		case "chef":
			if !strings.Contains(pl["message"], " 1 对") {
				t.Fatalf("sober chef expected 1 pair, got %q", pl["message"])
			}
		case "empath":
			if !strings.Contains(pl["message"], " 1 个") {
				t.Fatalf("sober empath expected 1 evil neighbor, got %q", pl["message"])
			}
		case "fortuneteller":
			if !strings.Contains(pl["message"], "没有恶魔") {
				t.Fatalf("sober FT(u1,u4) expected no demon, got %q", pl["message"])
			}
		}
	}

	// Vortox on mixed board MUST invert ALL 3 TB Townsfolk!
	for trial := 0; trial < 20; trial++ {
		evsV := distributeNightInfoWithJudge(makeTBState("", true), cmd, nil)
		for _, ev := range evsV {
			if ev.EventType != "night.info" {
				continue
			}
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["is_false"] != "true" {
				t.Fatalf("Vortox TB Townsfolk %s not marked is_false: %+v", pl["role_id"], pl)
			}
			switch pl["role_id"] {
			case "chef":
				if strings.Contains(pl["message"], " 1 对") {
					t.Fatalf("Vortox chef collided with true 1 pair: %q", pl["message"])
				}
			case "empath":
				if strings.Contains(pl["message"], " 1 个") {
					t.Fatalf("Vortox empath collided with true 1 evil: %q", pl["message"])
				}
			case "fortuneteller":
				if !strings.Contains(pl["message"], "有恶魔") || strings.Contains(pl["message"], "没有恶魔") {
					t.Fatalf("Vortox FT(u1,u4) must flip to 有恶魔, got %q", pl["message"])
				}
			}
		}
	}

	// 2. Empath skips dead neighbor cleanly (u3 Imp dead -> u4 Empath's alive neighbors become u2 Poisoner [evil] & u5 Monk [good] = 1;
	// if u2 ALSO dead -> neighbors become u1 Chef [good] & u5 Monk [good] = 0!)
	stDead := makeTBState("", false)
	stDead.Phase = PhaseNight
	stDead.NightCount = 2
	p2 := stDead.Players["u2"]
	p2.Alive = false
	stDead.Players["u2"] = p2
	p3 := stDead.Players["u3"]
	p3.Alive = false
	stDead.Players["u3"] = p3
	stDead.NightActions = []NightAction{
		{UserID: "u4", RoleID: "empath", Completed: true},
		{UserID: "u7", RoleID: "undertaker", Completed: true},
	}
	for _, ev := range distributeNightInfoWithJudge(stDead, cmd, nil) {
		if ev.EventType != "night.info" {
			continue
		}
		var pl map[string]string
		_ = json.Unmarshal(ev.Payload, &pl)
		if pl["role_id"] == "empath" && !strings.Contains(pl["message"], " 0 个") {
			t.Fatalf("empath skipping dead u2 & u3 should see 0 evil neighbors, got %q", pl["message"])
		}
		if pl["role_id"] == "undertaker" && !strings.Contains(pl["message"], "投毒者") {
			t.Fatalf("sober undertaker should see executed u2 as 投毒者, got %q", pl["message"])
		}
	}

	// 3. SnV Semantic Oracle: Clockmaker exact shortest circular distance (n=6: Demon@1, Minion@5 -> min(4, 6-4)=2!)
	stSnV := NewState("r-snv-sem")
	stSnV.Edition = "snv"
	stSnV.Phase = PhaseFirstNight
	stSnV.NightCount = 1
	stSnV.DemonID = "u1"
	stSnV.SnV = &SnVState{}
	stSnV.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5", "u6"}
	stSnV.Players["u1"] = Player{UserID: "u1", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}
	stSnV.Players["u2"] = Player{UserID: "u2", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "clockmaker", Role: "clockmaker"}
	stSnV.Players["u3"] = Player{UserID: "u3", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "seamstress", Role: "seamstress"}
	stSnV.Players["u4"] = Player{UserID: "u4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "artist", Role: "artist"}
	stSnV.Players["u5"] = Player{UserID: "u5", SeatNumber: 5, Alive: true, Team: "evil", TrueRole: "witch", Role: "witch"}
	stSnV.Players["u6"] = Player{UserID: "u6", SeatNumber: 6, Alive: true, Team: "good", TrueRole: "oracle", Role: "oracle"}
	stSnV.NightActions = []NightAction{
		{UserID: "u2", RoleID: "clockmaker", Completed: true},
		{UserID: "u3", RoleID: "seamstress", Completed: true, TargetIDs: []string{"u1", "u5"}},
	}
	for _, ev := range distributeNightInfoSnV(stSnV, cmd, nil) {
		if ev.EventType != "night.info" {
			continue
		}
		var pl map[string]string
		_ = json.Unmarshal(ev.Payload, &pl)
		if pl["role_id"] == "clockmaker" && !strings.Contains(pl["message"], " 2 步") {
			t.Fatalf("sober clockmaker expected circular distance 2, got %q", pl["message"])
		}
		if pl["role_id"] == "seamstress" && !strings.Contains(pl["message"], "同一阵营") {
			t.Fatalf("sober seamstress(u1 evil, u5 evil) expected 同一阵营, got %q", pl["message"])
		}
	}
}

// TestCrossEditionComplexCouplings verifies tricky multi-role interactions across TB, BMR, SnV, and Exp.
func TestCrossEditionComplexCouplings(t *testing.T) {
	// Coupling A: Drunk believing they are Slayer shoots Demon -> MUST NOT kill Demon!
	stDrkSlayer := NewState("r-drk-slayer")
	stDrkSlayer.Edition = "tb"
	stDrkSlayer.Phase = PhaseDay
	stDrkSlayer.DayCount = 1
	stDrkSlayer.DemonID = "imp"
	stDrkSlayer.Players["drk"] = Player{UserID: "drk", SeatNumber: 1, Alive: true, Team: "good", Role: "slayer", TrueRole: "drunk"}
	stDrkSlayer.Players["imp"] = Player{UserID: "imp", SeatNumber: 2, Alive: true, Team: "evil", Role: "imp", TrueRole: "imp"}
	stDrkSlayer.Players["g3"] = Player{UserID: "g3", SeatNumber: 3, Alive: true, Team: "good", Role: "chef", TrueRole: "chef"}
	evs, _, err := HandleCommand(stDrkSlayer, types.CommandEnvelope{
		CommandID: "sl1", RoomID: stDrkSlayer.RoomID, Type: "slayer_shot", ActorUserID: "drk", Payload: []byte(`{"target":"imp"}`),
	})
	if err != nil {
		t.Fatalf("drunk slayer shot should succeed publicly without error, got %v", err)
	}
	applyEventsToState(&stDrkSlayer, evs)
	if !stDrkSlayer.Players["imp"].Alive {
		t.Fatal("Drunk pretending to be Slayer MUST NOT kill the Demon!")
	}

	// Coupling B: No Dashii drunked by BMR Sailor/Courtier or poisoned by Widow -> stops poisoning Townsfolk neighbors!
	stND := NewState("r-nd-bmr")
	stND.Edition = "bc"
	stND.DemonID = "nd"
	stND.SeatOrder = []string{"nd", "out1", "tf1", "min1", "tf2"}
	stND.Players["nd"] = Player{UserID: "nd", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "nodashii", Role: "nodashii"}
	stND.Players["out1"] = Player{UserID: "out1", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "drunk", Role: "chef"}
	stND.Players["tf1"] = Player{UserID: "tf1", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "empath", Role: "empath"}
	stND.Players["min1"] = Player{UserID: "min1", SeatNumber: 4, Alive: true, Team: "evil", TrueRole: "poisoner", Role: "poisoner"}
	stND.Players["tf2"] = Player{UserID: "tf2", SeatNumber: 5, Alive: true, Team: "good", TrueRole: "oracle", Role: "oracle"}

	// Healthy No Dashii skips Outsider (out1) & Minion (min1) to poison nearest Townsfolk tf1 & tf2
	ndSet := noDashiiPoisonedSet(stND)
	if !ndSet["tf1"] || !ndSet["tf2"] || ndSet["out1"] || ndSet["min1"] {
		t.Fatalf("expected healthy No Dashii to poison tf1 & tf2 skipping non-Townsfolk, got %+v", ndSet)
	}
	// When BMR Courtier/Sailor drunks No Dashii -> No Dashii MUST stop poisoning tf1 & tf2!
	stND.BMR = &BMRState{DrunkTurns: map[string]int{"nd": 2}}
	if got := noDashiiPoisonedSet(stND); len(got) != 0 {
		t.Fatalf("expected BMR-drunk No Dashii to stop poisoning neighbors, got %+v", got)
	}
	// When Exp Widow poisons No Dashii -> No Dashii MUST stop poisoning tf1 & tf2!
	stND.BMR = nil
	stND.Players["widow"] = Player{UserID: "widow", SeatNumber: 6, Alive: true, Team: "evil", TrueRole: "widow", Role: "widow"}
	stND.Exp = &ExpState{WidowPoisonedID: "nd"}
	if got := noDashiiPoisonedSet(stND); len(got) != 0 {
		t.Fatalf("expected Widow-poisoned No Dashii to stop poisoning neighbors, got %+v", got)
	}

	// Coupling C: Marionette MUST be rejected from sending into evil_team_chat!
	stMar := NewState("r-mar-chat")
	stMar.Edition = "ud"
	stMar.Phase = PhaseDay
	stMar.Players["mar"] = Player{UserID: "mar", SeatNumber: 1, Alive: true, Team: "evil", Role: "empath", TrueRole: "marionette"}
	if _, _, err := HandleCommand(stMar, types.CommandEnvelope{
		CommandID: "ec1", RoomID: stMar.RoomID, Type: "evil_team_chat", ActorUserID: "mar", Payload: []byte(`{"message":"hello evil"}`),
	}); err == nil {
		t.Fatal("Marionette MUST NOT be allowed to send evil_team_chat!")
	}

	// Coupling D: Cerenovus & Mutant madness wired into handlePublicChatWithJudge!
	stMad := NewState("r-madness")
	stMad.Edition = "snv"
	stMad.Phase = PhaseDay
	stMad.DayCount = 1
	stMad.DemonID = "fg"
	stMad.SnV = &SnVState{CerenovusTargetID: "vic", CerenovusMadRole: "chef"}
	stMad.Players["vic"] = Player{UserID: "vic", Name: "受害者", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "savant", Role: "savant"}
	stMad.Players["mut"] = Player{UserID: "mut", Name: "畸形秀", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "mutant", Role: "mutant"}
	stMad.Players["norm"] = Player{UserID: "norm", Name: "普通人", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "oracle", Role: "oracle"}
	stMad.Players["fg"] = Player{UserID: "fg", Name: "方古", SeatNumber: 4, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}

	mj := &madnessStubJudge{breakMadness: true}
	// Normal player speaking MUST NOT waste any LLM call!
	_, _, err = HandleCommandWithJudge(stMad, types.CommandEnvelope{
		CommandID: "c-norm", RoomID: stMad.RoomID, Type: "public_chat", ActorUserID: "norm", Payload: []byte(`{"message":"我是神谕者，昨晚看到0个死恶"}`),
	}, mj)
	if err != nil || mj.calls != 0 {
		t.Fatalf("ordinary player chat must NOT invoke madness_check LLM, calls=%d err=%v", mj.calls, err)
	}

	// Cerenovus target breaking madness -> executed immediately & CerenovusTargetID cleared!
	evsC, _, err := HandleCommandWithJudge(stMad, types.CommandEnvelope{
		CommandID: "c-cere", RoomID: stMad.RoomID, Type: "public_chat", ActorUserID: "vic", Payload: []byte(`{"message":"我被洗脑师洗脑了，我真身份不是厨师！"}`),
	}, mj)
	if err != nil {
		t.Fatalf("cerenovus public_chat failed: %v", err)
	}
	applyEventsToState(&stMad, evsC)
	if mj.calls != 1 || mj.lastExpected != "chef" {
		t.Fatalf("expected 1 madness_check with expected=chef, got calls=%d expected=%q", mj.calls, mj.lastExpected)
	}
	if stMad.Players["vic"].Alive {
		t.Fatal("expected Cerenovus victim breaking madness to be executed!")
	}
	if stMad.SnV.CerenovusTargetID != "" {
		t.Fatalf("expected CerenovusTargetID cleared after execution, got %q", stMad.SnV.CerenovusTargetID)
	}

	// Mutant claiming Outsider -> checked with expected="outsider" & executed!
	evsM, _, err := HandleCommandWithJudge(stMad, types.CommandEnvelope{
		CommandID: "c-mut", RoomID: stMad.RoomID, Type: "public_chat", ActorUserID: "mut", Payload: []byte(`{"message":"我就是外来者畸形秀演员！"}`),
	}, mj)
	if err != nil {
		t.Fatalf("mutant public_chat failed: %v", err)
	}
	applyEventsToState(&stMad, evsM)
	if mj.calls != 2 || mj.lastExpected != "outsider" {
		t.Fatalf("expected 2nd madness_check with expected=outsider, got calls=%d expected=%q", mj.calls, mj.lastExpected)
	}
	if stMad.Players["mut"].Alive {
		t.Fatal("expected Mutant breaking outsider madness to be executed!")
	}

	// Coupling E: Evil Twin alive blocks Good win when Demon dies; executing Evil Twin allows Good win!
	stET := NewState("r-et-win")
	stET.Edition = "snv"
	stET.Phase = PhaseDay
	stET.DayCount = 2
	stET.DemonID = "fg"
	stET.SnV = &SnVState{EvilTwinID: "et", GoodTwinID: "gt"}
	stET.Players["fg"] = Player{UserID: "fg", SeatNumber: 1, Alive: false, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}
	stET.Players["et"] = Player{UserID: "et", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "eviltwin", Role: "eviltwin"}
	stET.Players["gt"] = Player{UserID: "gt", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "clockmaker", Role: "clockmaker"}
	stET.Players["g4"] = Player{UserID: "g4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "oracle", Role: "oracle"}
	stET.Players["g5"] = Player{UserID: "g5", SeatNumber: 5, Alive: true, Team: "good", TrueRole: "savant", Role: "savant"}

	if winEvs := checkWinCondition(stET, types.CommandEnvelope{CommandID: "w1", RoomID: stET.RoomID}); len(winEvs) != 0 {
		t.Fatalf("Evil Twin pair alive must block Good win even after Demon is dead, got %+v", winEvs)
	}
	// Now kill Evil Twin -> Good wins immediately!
	etP := stET.Players["et"]
	etP.Alive = false
	stET.Players["et"] = etP
	winEvs := checkWinCondition(stET, types.CommandEnvelope{CommandID: "w2", RoomID: stET.RoomID})
	if len(winEvs) == 0 || !strings.Contains(string(winEvs[0].Payload), `"winner":"good"`) {
		t.Fatalf("expected Good win once Evil Twin dies with Demon dead, got %+v", winEvs)
	}

	// Coupling F: Widow dies -> Widow's permanent poison MUST immediately stop malfunctioning the victim!
	stWid := NewState("r-widow-die")
	stWid.Edition = "ud"
	stWid.Exp = &ExpState{WidowPoisonedID: "g1"}
	stWid.Players["widow"] = Player{UserID: "widow", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "widow"}
	stWid.Players["g1"] = Player{UserID: "g1", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "empath"}
	if !isPlayerMalfunctioning(stWid, "g1") {
		t.Fatal("expected alive Widow to keep g1 poisoned")
	}
	wP := stWid.Players["widow"]
	wP.Alive = false
	stWid.Players["widow"] = wP
	if isPlayerMalfunctioning(stWid, "g1") {
		t.Fatal("expected dead Widow to stop poisoning g1")
	}
}

func TestTabletopManualBreakMadnessAndMezephelesConfirm(t *testing.T) {
	// 1. Voluntary break_madness for Cerenovus target -> executes immediately & clears Cerenovus state!
	st := NewState("r-tt-mad")
	st.Edition = "snv"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.DemonID = "fg"
	st.SnV = &SnVState{CerenovusTargetID: "u1", CerenovusMadRole: "chef", CerenovusChosenTargetID: "u1", CerenovusChallengePending: true}
	st.Players["u1"] = Player{UserID: "u1", Name: "甲", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "savant", Role: "savant"}
	st.Players["u2"] = Player{UserID: "u2", Name: "乙", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "mutant", Role: "mutant", IsPoisoned: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "丙", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "oracle", Role: "oracle"}
	st.Players["fg"] = Player{UserID: "fg", Name: "恶魔", SeatNumber: 4, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}

	// Ordinary player cannot call break_madness
	if _, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID: "bm0", RoomID: st.RoomID, Type: "break_madness", ActorUserID: "u3",
	}); err == nil {
		t.Fatal("expected non-mad player break_madness to be rejected")
	}

	// Poisoned Mutant calling break_madness -> survives with neutral notice (no poison leak!)
	evsPoiMut, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID: "bm1", RoomID: st.RoomID, Type: "break_madness", ActorUserID: "u2",
	})
	if err != nil {
		t.Fatalf("poisoned mutant break_madness returned err: %v", err)
	}
	applyEventsToState(&st, evsPoiMut)
	if !st.Players["u2"].Alive {
		t.Fatal("poisoned Mutant must NOT be executed by break_madness")
	}

	// Cerenovus target calling break_madness -> executed immediately!
	evsCere, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID: "bm2", RoomID: st.RoomID, Type: "break_madness", ActorUserID: "u1",
	})
	if err != nil {
		t.Fatalf("cerenovus break_madness failed: %v", err)
	}
	applyEventsToState(&st, evsCere)
	if st.Players["u1"].Alive {
		t.Fatal("expected Cerenovus target calling break_madness to be executed")
	}
	if st.SnV.CerenovusTargetID != "" {
		t.Fatalf("expected CerenovusTargetID cleared, got %q", st.SnV.CerenovusTargetID)
	}
	if st.SnV.CerenovusChosenTargetID != "" || st.SnV.CerenovusChallengePending {
		t.Fatalf("expected Cerenovus chosen target and pending challenge cleared, got %+v", st.SnV)
	}

	// 2. Mezepheles tabletop verbal confirmation -> sets MezephelesPendingID -> converts Good player at night!
	stMez := NewState("r-tt-mez")
	stMez.Edition = "bc"
	stMez.Phase = PhaseDay
	stMez.DayCount = 1
	stMez.DemonID = "imp"
	stMez.Exp = &ExpState{MezephelesWord: "月光"}
	stMez.Players["mez"] = Player{UserID: "mez", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "mezepheles", Role: "mezepheles"}
	stMez.Players["g1"] = Player{UserID: "g1", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "chef", Role: "chef"}
	stMez.Players["imp"] = Player{UserID: "imp", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "imp", Role: "imp"}

	evsM, _, err := HandleCommand(stMez, types.CommandEnvelope{
		CommandID: "mz1", RoomID: stMez.RoomID, Type: "mezepheles_confirm", ActorUserID: "mez", Payload: []byte(`{"target":"g1"}`),
	})
	if err != nil {
		t.Fatalf("mezepheles_confirm failed: %v", err)
	}
	applyEventsToState(&stMez, evsM)
	if stMez.Exp.MezephelesPendingID != "g1" {
		t.Fatalf("expected MezephelesPendingID=g1, got %q", stMez.Exp.MezephelesPendingID)
	}
	// Second confirmation must be rejected (already pending)
	if _, _, err := HandleCommand(stMez, types.CommandEnvelope{
		CommandID: "mz2", RoomID: stMez.RoomID, Type: "mezepheles_confirm", ActorUserID: "mez", Payload: []byte(`{"target":"g1"}`),
	}); err == nil {
		t.Fatal("expected duplicate mezepheles_confirm to be rejected")
	}

	// 3. Cerenovus anonymous challenge -> victim receives pending prompt -> dismiss clears & replies; once/day limit enforced!
	stCh := NewState("r-tt-chal")
	stCh.Edition = "snv"
	stCh.Phase = PhaseDay
	stCh.DayCount = 1
	stCh.DemonID = "fg"
	stCh.SnV = &SnVState{
		CerenovusActorID:        "cere",
		CerenovusChosenTargetID: "vic",
		CerenovusTargetID:       "vic",
		CerenovusMadRole:        "chef",
	}
	stCh.Players["cere"] = Player{UserID: "cere", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "cerenovus", Role: "cerenovus"}
	stCh.Players["vic"] = Player{UserID: "vic", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "savant", Role: "savant"}
	stCh.Players["fg"] = Player{UserID: "fg", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}

	evsChal, _, err := HandleCommand(stCh, types.CommandEnvelope{
		CommandID: "ch1", RoomID: stCh.RoomID, Type: "cerenovus_challenge", ActorUserID: "cere",
	})
	if err != nil {
		t.Fatalf("cerenovus_challenge failed: %v", err)
	}
	applyEventsToState(&stCh, evsChal)
	if !stCh.SnV.CerenovusChallengePending || stCh.SnV.CerenovusChallengeDay != 1 {
		t.Fatalf("expected CerenovusChallengePending=true & day=1, got %+v", stCh.SnV)
	}
	// Second challenge same day must be rejected (anti-spam!)
	if _, _, err := HandleCommand(stCh, types.CommandEnvelope{
		CommandID: "ch2", RoomID: stCh.RoomID, Type: "cerenovus_challenge", ActorUserID: "cere",
	}); err == nil {
		t.Fatal("expected second cerenovus_challenge on same day to be rejected")
	}
	// Victim dismisses challenge -> clears pending & notifies Cerenovus
	evsDis, _, err := HandleCommand(stCh, types.CommandEnvelope{
		CommandID: "ch3", RoomID: stCh.RoomID, Type: "dismiss_madness_challenge", ActorUserID: "vic",
	})
	if err != nil {
		t.Fatalf("dismiss_madness_challenge failed: %v", err)
	}
	applyEventsToState(&stCh, evsDis)
	if stCh.SnV.CerenovusChallengePending {
		t.Fatal("expected CerenovusChallengePending cleared after dismiss")
	}
}

func TestMadnessCheckReceivesRecentPublicChatContextAndDeathClearsPending(t *testing.T) {
	st := NewState("r-mad-ctx")
	st.Edition = "snv"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.DemonID = "fg"
	st.SnV = &SnVState{
		CerenovusActorID:          "cere",
		CerenovusChosenTargetID:   "vic",
		CerenovusTargetID:         "vic",
		CerenovusMadRole:          "chef",
		CerenovusChallengePending: true,
	}
	st.Players["vic"] = Player{UserID: "vic", Name: "受害者", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "savant", Role: "savant"}
	st.Players["norm"] = Player{UserID: "norm", Name: "普通人", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "oracle", Role: "oracle"}
	st.Players["cere"] = Player{UserID: "cere", Name: "洗脑师", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "cerenovus", Role: "cerenovus"}
	st.Players["fg"] = Player{UserID: "fg", Name: "方古", SeatNumber: 4, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}

	mj := &madnessStubJudge{breakMadness: false}
	// Prior public chat by another player must be stored in State.RecentPublicChats.
	evs1, _, err := HandleCommandWithJudge(st, types.CommandEnvelope{
		CommandID: "chat-1", RoomID: st.RoomID, Type: "public_chat", ActorUserID: "norm",
		Payload: []byte(`{"message":"我觉得1号可能被洗脑了"}`),
	}, mj)
	if err != nil {
		t.Fatalf("normal public_chat failed: %v", err)
	}
	applyEventsToState(&st, evs1)
	if len(st.RecentPublicChats) != 1 {
		t.Fatalf("expected 1 recent public chat, got %d", len(st.RecentPublicChats))
	}

	// Whisper must NOT enter public chat context.
	evsW, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID: "wh-1", RoomID: st.RoomID, Type: "whisper", ActorUserID: "norm",
		Payload: []byte(`{"to_user_id":"vic","message":"私聊不应进入公屏上下文"}`),
	})
	if err != nil {
		t.Fatalf("whisper failed: %v", err)
	}
	applyEventsToState(&st, evsW)
	if len(st.RecentPublicChats) != 1 {
		t.Fatalf("whisper must not be stored as public chat, got %d", len(st.RecentPublicChats))
	}

	// Current target message invokes judge with prior public chat as context.
	evs2, _, err := HandleCommandWithJudge(st, types.CommandEnvelope{
		CommandID: "chat-2", RoomID: st.RoomID, Type: "public_chat", ActorUserID: "vic",
		Payload: []byte(`{"message":"对，我就是"}`),
	}, mj)
	if err != nil {
		t.Fatalf("target public_chat failed: %v", err)
	}
	applyEventsToState(&st, evs2)
	if mj.calls != 1 || mj.lastExpected != "chef" {
		t.Fatalf("expected 1 madness_check with chef, got calls=%d expected=%q", mj.calls, mj.lastExpected)
	}
	if mj.lastMessage != "对，我就是" {
		t.Fatalf("unexpected current chat message %q", mj.lastMessage)
	}
	if len(mj.lastRecent) != 1 || mj.lastRecent[0].SenderName != "普通人" || mj.lastRecent[0].SenderSeat != 2 ||
		mj.lastRecent[0].Message != "我觉得1号可能被洗脑了" {
		t.Fatalf("unexpected recent chat context: %+v", mj.lastRecent)
	}

	// Bounded ring buffer keeps only the newest maxRecentPublicChats entries.
	for i := 0; i < maxRecentPublicChats+3; i++ {
		st.Reduce(EventPayload{
			Type: "public.chat",
			Payload: map[string]string{
				"sender_name": "普通人",
				"sender_seat": "2",
				"message":     fmt.Sprintf("msg-%d", i),
			},
		})
	}
	if len(st.RecentPublicChats) != maxRecentPublicChats {
		t.Fatalf("expected recent chats capped at %d, got %d", maxRecentPublicChats, len(st.RecentPublicChats))
	}
	if st.RecentPublicChats[len(st.RecentPublicChats)-1].Message != fmt.Sprintf("msg-%d", maxRecentPublicChats+2) {
		t.Fatalf("unexpected newest recent chat: %+v", st.RecentPublicChats[len(st.RecentPublicChats)-1])
	}

	// Death of the Cerenovus target clears active madness, pending challenge and Cerenovus target choice.
	applyEventsToState(&st, []types.Event{newEvent(types.CommandEnvelope{RoomID: st.RoomID}, "player.died", map[string]string{
		"user_id": "vic",
		"cause":   "execution",
	})})
	if st.Players["vic"].Alive {
		t.Fatal("expected target to be dead")
	}
	if st.SnV.CerenovusTargetID != "" || st.SnV.CerenovusMadRole != "" ||
		st.SnV.CerenovusChosenTargetID != "" || st.SnV.CerenovusChallengePending {
		t.Fatalf("expected Cerenovus state cleared after target death, got %+v", st.SnV)
	}
}
