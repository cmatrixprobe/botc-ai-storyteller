package game

import (
	"context"
	"strings"
	"testing"
)

type stubJudge struct {
	setupDec   *SetupJudgeDecision
	malfDec    *MalfunctionInfoDecision
	misregDec  *MisregistrationDecision
	mayorDec   *MayorBounceDecision
	setupCalls int
	malfCalls  int
	misCalls   int
	mayorCalls int
}

func (s *stubJudge) JudgeSetup(_ context.Context, _ SetupJudgeRequest) (*SetupJudgeDecision, error) {
	s.setupCalls++
	return s.setupDec, nil
}
func (s *stubJudge) JudgeMalfunctioningInfo(_ context.Context, _ MalfunctionInfoRequest) (*MalfunctionInfoDecision, error) {
	s.malfCalls++
	return s.malfDec, nil
}
func (s *stubJudge) JudgeMisregistration(_ context.Context, _ MisregistrationRequest) (*MisregistrationDecision, error) {
	s.misCalls++
	return s.misregDec, nil
}
func (s *stubJudge) JudgeMayorBounce(_ context.Context, _ MayorBounceRequest) (*MayorBounceDecision, error) {
	s.mayorCalls++
	return s.mayorDec, nil
}

func TestPoisonedImpCannotKillAndNeverLeaksSoldierOrMayor(t *testing.T) {
	ctx := &GameContext{
		Players: map[string]*PlayerState{
			"imp":     {UserID: "imp", SeatNumber: 1, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
			"soldier": {UserID: "soldier", SeatNumber: 2, TrueRole: "soldier", Team: TeamGood, IsAlive: true},
			"mayor":   {UserID: "mayor", SeatNumber: 3, TrueRole: "mayor", Team: TeamGood, IsAlive: true},
			"chef":    {UserID: "chef", SeatNumber: 4, TrueRole: "chef", Team: TeamGood, IsAlive: true},
		},
		DemonID:     "imp",
		PoisonedIDs: map[string]bool{"imp": true},
	}

	na := NewNightAgent(ctx)
	res, err := na.ResolveAbility(AbilityRequest{UserID: "imp", RoleID: "imp", TargetIDs: []string{"chef"}, IsFirstNight: false})
	if err != nil {
		t.Fatalf("ResolveAbility error: %v", err)
	}
	if len(res.Effects) != 0 {
		t.Fatalf("poisoned imp should produce no kill effects, got %+v", res.Effects)
	}

	// Healthy Imp hitting Soldier must not leak Soldier identity
	ctx.PoisonedIDs = map[string]bool{}
	res, err = na.ResolveAbility(AbilityRequest{UserID: "imp", RoleID: "imp", TargetIDs: []string{"soldier"}, IsFirstNight: false})
	if err != nil {
		t.Fatalf("ResolveAbility error: %v", err)
	}
	if len(res.Effects) != 0 {
		t.Fatalf("soldier should block imp kill, got %+v", res.Effects)
	}
	if strings.Contains(res.Message, "士兵") {
		t.Fatalf("imp message leaked soldier identity: %q", res.Message)
	}

	// Healthy Imp hitting Mayor with AI Judge choosing bounce target must not leak Mayor identity
	judge := &stubJudge{
		mayorDec: &MayorBounceDecision{ShouldBounce: true, BounceTargetID: "chef", Reasoning: "保持胶着"},
	}
	ctx.Judge = judge
	res, err = na.ResolveAbility(AbilityRequest{UserID: "imp", RoleID: "imp", TargetIDs: []string{"mayor"}, IsFirstNight: false})
	if err != nil {
		t.Fatalf("ResolveAbility error: %v", err)
	}
	if len(res.Effects) != 1 || res.Effects[0].TargetID != "chef" {
		t.Fatalf("expected AI-judged mayor bounce to chef, got %+v", res.Effects)
	}
	if strings.Contains(res.Message, "市长") || strings.Contains(res.Message, "镇长") {
		t.Fatalf("imp message leaked mayor bounce: %q", res.Message)
	}
}

func TestEmpathDoesNotDoubleCountSingleAliveNeighbor(t *testing.T) {
	ctx := &GameContext{
		Players: map[string]*PlayerState{
			"empath": {UserID: "empath", SeatNumber: 1, TrueRole: "empath", Team: TeamGood, IsAlive: true},
			"dead":   {UserID: "dead", SeatNumber: 2, TrueRole: "chef", Team: TeamGood, IsAlive: false},
			"imp":    {UserID: "imp", SeatNumber: 3, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
		},
		SeatOrder:   []string{"empath", "dead", "imp"},
		PoisonedIDs: map[string]bool{},
	}
	na := NewNightAgent(ctx)
	res, err := na.ResolveAbility(AbilityRequest{UserID: "empath", RoleID: "empath"})
	if err != nil {
		t.Fatalf("ResolveAbility error: %v", err)
	}
	content := res.Information.Content.(map[string]interface{})
	if content["evil_neighbors"] != 1 {
		t.Fatalf("expected 1 evil neighbor without double-counting, got %v", content["evil_neighbors"])
	}
}

func TestPoisonedSpyRegistersAsEvilAndDrunkWakesInNightOrder(t *testing.T) {
	ctx := &GameContext{
		Players: map[string]*PlayerState{
			"empath": {UserID: "empath", SeatNumber: 1, TrueRole: "empath", Team: TeamGood, IsAlive: true},
			"spy":    {UserID: "spy", SeatNumber: 2, TrueRole: "spy", Team: TeamEvil, IsAlive: true},
			"chef":   {UserID: "chef", SeatNumber: 3, TrueRole: "chef", Team: TeamGood, IsAlive: true},
		},
		SeatOrder:   []string{"empath", "spy", "chef"},
		PoisonedIDs: map[string]bool{"spy": true},
	}
	na := NewNightAgent(ctx)
	res, err := na.ResolveAbility(AbilityRequest{UserID: "empath", RoleID: "empath"})
	if err != nil {
		t.Fatalf("ResolveAbility error: %v", err)
	}
	content := res.Information.Content.(map[string]interface{})
	if content["evil_neighbors"] != 1 {
		t.Fatalf("poisoned spy should register as evil, got %v", content["evil_neighbors"])
	}

	// Drunk believing they are Empath must appear in night order!
	assignments := map[string]Assignment{
		"drunk1": {UserID: "drunk1", TrueRole: "drunk", PerceivedRole: "empath", Team: TeamGood},
		"imp1":   {UserID: "imp1", TrueRole: "imp", PerceivedRole: "imp", Team: TeamEvil},
	}
	order := GenerateNightOrder(GetAllRoles(), assignments, true)
	foundDrunk := false
	for _, act := range order {
		if act.UserID == "drunk1" && act.RoleID == "empath" {
			foundDrunk = true
		}
	}
	if !foundDrunk {
		t.Fatalf("expected drunk pretending to be empath to wake on first night, got %+v", order)
	}
}

func TestDrunkInfoUsesAIStorytellerJudgeAndRecordsDecision(t *testing.T) {
	wantCount := 2
	judge := &stubJudge{
		malfDec: &MalfunctionInfoDecision{
			Count:     &wantCount,
			Reasoning: "好人信息偏多，给酒鬼共情报2制造张力",
		},
	}
	ctx := &GameContext{
		Players: map[string]*PlayerState{
			"drunk": {UserID: "drunk", SeatNumber: 1, Role: "empath", TrueRole: "drunk", Team: TeamGood, IsAlive: true},
			"good1": {UserID: "good1", SeatNumber: 2, TrueRole: "chef", Team: TeamGood, IsAlive: true},
			"good2": {UserID: "good2", SeatNumber: 3, TrueRole: "monk", Team: TeamGood, IsAlive: true},
		},
		SeatOrder:   []string{"drunk", "good1", "good2"},
		DrunkID:     "drunk",
		PoisonedIDs: map[string]bool{},
		Judge:       judge,
	}

	na := NewNightAgent(ctx)
	res, err := na.ResolveAbility(AbilityRequest{UserID: "drunk", RoleID: "empath"})
	if err != nil {
		t.Fatalf("ResolveAbility error: %v", err)
	}
	if !res.IsDrunk || res.IsPoisoned {
		t.Fatalf("expected IsDrunk=true IsPoisoned=false, got IsDrunk=%v IsPoisoned=%v", res.IsDrunk, res.IsPoisoned)
	}
	content := res.Information.Content.(map[string]interface{})
	if content["evil_neighbors"] != 2 {
		t.Fatalf("expected AI-judged count 2, got %v", content["evil_neighbors"])
	}
	if len(ctx.Decisions) != 1 || ctx.Decisions[0].Reasoning == "" {
		t.Fatalf("expected AI decision audit log entry, got %+v", ctx.Decisions)
	}
}

func TestMalfunctioningInfoNeverCollidesWithTruthEvenWhenJudgeReturnsTruth(t *testing.T) {
	// 1. Empath (Room 253472 regression): poisoned Empath between 1 Good and 1 Imp (true evilCount=1).
	// Even when AI Judge returns Count=1 (matching truth!), hard guard MUST override to 0 or 2 (and allow 0!).
	truthOne := 1
	seenZero, seenTwo := false, false
	for i := 0; i < 60; i++ {
		judge := &stubJudge{malfDec: &MalfunctionInfoDecision{Count: &truthOne, Reasoning: "误返真值1"}}
		ctx := &GameContext{
			Players: map[string]*PlayerState{
				"p1":     {UserID: "p1", SeatNumber: 1, TrueRole: "chef", Team: TeamGood, IsAlive: true},
				"p2":     {UserID: "p2", SeatNumber: 2, TrueRole: "monk", Team: TeamGood, IsAlive: true},
				"imp":    {UserID: "imp", SeatNumber: 5, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
				"empath": {UserID: "empath", SeatNumber: 6, TrueRole: "empath", Team: TeamGood, IsAlive: true},
			},
			SeatOrder:   []string{"p1", "p2", "imp", "empath"},
			DemonID:     "imp",
			PoisonedIDs: map[string]bool{"empath": true},
			Judge:       judge,
		}
		res, err := NewNightAgent(ctx).ResolveAbility(AbilityRequest{UserID: "empath", RoleID: "empath"})
		if err != nil {
			t.Fatalf("empath error: %v", err)
		}
		if !res.Information.IsFalse {
			t.Fatal("expected IsFalse=true for poisoned empath")
		}
		got := res.Information.Content.(map[string]interface{})["evil_neighbors"].(int)
		if got == 1 {
			t.Fatalf("poisoned empath MUST NOT return true count 1 even when AI judge returned 1")
		}
		if got == 0 {
			seenZero = true
		}
		if got == 2 {
			seenTwo = true
		}
	}
	if !seenZero || !seenTwo {
		t.Fatalf("expected poisoned empath (true=1, adjacent to Imp) to produce both 0 and 2 across 60 trials; seenZero=%v seenTwo=%v", seenZero, seenTwo)
	}

	// 2. Chef: AI judge returns exact true evilPairs=1 -> must be overridden to != 1
	for i := 0; i < 20; i++ {
		judge := &stubJudge{malfDec: &MalfunctionInfoDecision{Count: &truthOne}}
		ctx := &GameContext{
			Players: map[string]*PlayerState{
				"chef":     {UserID: "chef", SeatNumber: 1, TrueRole: "chef", Team: TeamGood, IsAlive: true},
				"imp":      {UserID: "imp", SeatNumber: 2, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
				"poisoner": {UserID: "poisoner", SeatNumber: 3, TrueRole: "poisoner", Team: TeamEvil, IsAlive: true},
				"monk":     {UserID: "monk", SeatNumber: 4, TrueRole: "monk", Team: TeamGood, IsAlive: true},
			},
			SeatOrder:   []string{"chef", "imp", "poisoner", "monk"},
			DemonID:     "imp",
			PoisonedIDs: map[string]bool{"chef": true},
			Judge:       judge,
		}
		res, err := NewNightAgent(ctx).ResolveAbility(AbilityRequest{UserID: "chef", RoleID: "chef", IsFirstNight: true})
		if err != nil {
			t.Fatalf("chef error: %v", err)
		}
		got := res.Information.Content.(map[string]interface{})["pairs"].(int)
		if got == 1 {
			t.Fatalf("poisoned chef MUST NOT return true pairs=1")
		}
	}

	// 3. Fortune Teller: binary direct flip without calling LLM judge!
	truthTrue := true
	ftJudge := &stubJudge{malfDec: &MalfunctionInfoDecision{HasDemon: &truthTrue}}
	ftCtx := &GameContext{
		Players: map[string]*PlayerState{
			"ft":   {UserID: "ft", SeatNumber: 1, TrueRole: "fortuneteller", Team: TeamGood, IsAlive: true},
			"imp":  {UserID: "imp", SeatNumber: 2, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
			"monk": {UserID: "monk", SeatNumber: 3, TrueRole: "monk", Team: TeamGood, IsAlive: true},
			"chef": {UserID: "chef", SeatNumber: 4, TrueRole: "chef", Team: TeamGood, IsAlive: true},
		},
		DemonID:     "imp",
		PoisonedIDs: map[string]bool{"ft": true},
		Judge:       ftJudge,
	}
	resFT1, err := NewNightAgent(ftCtx).ResolveAbility(AbilityRequest{UserID: "ft", RoleID: "fortuneteller", TargetIDs: []string{"imp", "monk"}})
	if err != nil {
		t.Fatalf("ft error: %v", err)
	}
	if resFT1.Information.Content.(map[string]interface{})["has_demon"].(bool) != false {
		t.Fatalf("poisoned fortune teller checking Imp must flip to false, got %+v", resFT1.Information.Content)
	}
	resFT2, err := NewNightAgent(ftCtx).ResolveAbility(AbilityRequest{UserID: "ft", RoleID: "fortuneteller", TargetIDs: []string{"chef", "monk"}})
	if err != nil {
		t.Fatalf("ft error: %v", err)
	}
	if resFT2.Information.Content.(map[string]interface{})["has_demon"].(bool) != true {
		t.Fatalf("poisoned fortune teller checking 2 goods must flip to true, got %+v", resFT2.Information.Content)
	}
	if ftJudge.malfCalls != 0 {
		t.Fatalf("expected binary fortune teller to skip LLM judge call, got %d calls", ftJudge.malfCalls)
	}

	// 4. Washerwoman / Investigator / Librarian: AI returns a pair containing true holder -> must override!
	wwJudge := &stubJudge{malfDec: &MalfunctionInfoDecision{PlayerIDs: []string{"chef", "imp"}, RoleID: "chef"}}
	wwCtx := &GameContext{
		Players: map[string]*PlayerState{
			"ww":   {UserID: "ww", SeatNumber: 1, TrueRole: "washerwoman", Team: TeamGood, IsAlive: true},
			"chef": {UserID: "chef", SeatNumber: 2, TrueRole: "chef", Team: TeamGood, IsAlive: true},
			"imp":  {UserID: "imp", SeatNumber: 3, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
			"monk": {UserID: "monk", SeatNumber: 4, TrueRole: "monk", Team: TeamGood, IsAlive: true},
		},
		PoisonedIDs: map[string]bool{"ww": true},
		Judge:       wwJudge,
	}
	resWW, err := NewNightAgent(wwCtx).ResolveAbility(AbilityRequest{UserID: "ww", RoleID: "washerwoman", IsFirstNight: true})
	if err != nil {
		t.Fatalf("ww error: %v", err)
	}
	wwContent := resWW.Information.Content.(map[string]interface{})
	wwRole := wwContent["role"].(string)
	for _, pid := range wwContent["players"].([]string) {
		if wwCtx.Players[pid].TrueRole == wwRole {
			t.Fatalf("poisoned washerwoman collided with truth: player %s really is %s", pid, wwRole)
		}
	}

	// Librarian with 0 real outsiders: AI returns NoOutsiders=true -> must reject and fabricate fake pair!
	libJudge := &stubJudge{malfDec: &MalfunctionInfoDecision{NoOutsiders: true}}
	libCtx := &GameContext{
		Players: map[string]*PlayerState{
			"lib":  {UserID: "lib", SeatNumber: 1, TrueRole: "librarian", Team: TeamGood, IsAlive: true},
			"chef": {UserID: "chef", SeatNumber: 2, TrueRole: "chef", Team: TeamGood, IsAlive: true},
			"imp":  {UserID: "imp", SeatNumber: 3, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
			"monk": {UserID: "monk", SeatNumber: 4, TrueRole: "monk", Team: TeamGood, IsAlive: true},
		},
		PoisonedIDs: map[string]bool{"lib": true},
		Judge:       libJudge,
	}
	resLib, err := NewNightAgent(libCtx).ResolveAbility(AbilityRequest{UserID: "lib", RoleID: "librarian", IsFirstNight: true})
	if err != nil {
		t.Fatalf("lib error: %v", err)
	}
	if _, hasNoOut := resLib.Information.Content.(map[string]interface{})["no_outsiders"]; hasNoOut {
		t.Fatalf("poisoned librarian MUST NOT return no_outsiders when 0 real outsiders exist")
	}

	// Investigator: AI returns real poisoner + "poisoner" -> must override!
	invJudge := &stubJudge{malfDec: &MalfunctionInfoDecision{PlayerIDs: []string{"pois", "monk"}, RoleID: "poisoner"}}
	invCtx := &GameContext{
		Players: map[string]*PlayerState{
			"inv":  {UserID: "inv", SeatNumber: 1, TrueRole: "investigator", Team: TeamGood, IsAlive: true},
			"pois": {UserID: "pois", SeatNumber: 2, TrueRole: "poisoner", Team: TeamEvil, IsAlive: true},
			"imp":  {UserID: "imp", SeatNumber: 3, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
			"monk": {UserID: "monk", SeatNumber: 4, TrueRole: "monk", Team: TeamGood, IsAlive: true},
		},
		PoisonedIDs: map[string]bool{"inv": true},
		Judge:       invJudge,
	}
	resInv, err := NewNightAgent(invCtx).ResolveAbility(AbilityRequest{UserID: "inv", RoleID: "investigator", IsFirstNight: true})
	if err != nil {
		t.Fatalf("inv error: %v", err)
	}
	invContent := resInv.Information.Content.(map[string]interface{})
	invRole := invContent["role"].(string)
	for _, pid := range invContent["players"].([]string) {
		if invCtx.Players[pid].TrueRole == invRole {
			t.Fatalf("poisoned investigator collided with truth: player %s really is %s", pid, invRole)
		}
	}

	// 5. Undertaker & Ravenkeeper: AI returns target's TrueRole -> must override!
	utJudge := &stubJudge{malfDec: &MalfunctionInfoDecision{RoleID: "poisoner"}}
	utCtx := &GameContext{
		Players: map[string]*PlayerState{
			"ut":   {UserID: "ut", SeatNumber: 1, TrueRole: "undertaker", Team: TeamGood, IsAlive: true},
			"pois": {UserID: "pois", SeatNumber: 2, TrueRole: "poisoner", Team: TeamEvil, IsAlive: false},
			"imp":  {UserID: "imp", SeatNumber: 3, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
		},
		ExecutedToday: "pois",
		PoisonedIDs:   map[string]bool{"ut": true},
		Judge:         utJudge,
	}
	resUT, err := NewNightAgent(utCtx).ResolveAbility(AbilityRequest{UserID: "ut", RoleID: "undertaker", IsFirstNight: false})
	if err != nil {
		t.Fatalf("undertaker error: %v", err)
	}
	if resUT.Information.Content.(map[string]interface{})["role"] == "poisoner" {
		t.Fatalf("poisoned undertaker MUST NOT return executed player's true role poisoner")
	}

	rkJudge := &stubJudge{malfDec: &MalfunctionInfoDecision{RoleID: "imp"}}
	rkCtx := &GameContext{
		Players: map[string]*PlayerState{
			"rk":  {UserID: "rk", SeatNumber: 1, TrueRole: "ravenkeeper", Team: TeamGood, IsAlive: false},
			"imp": {UserID: "imp", SeatNumber: 2, TrueRole: "imp", Team: TeamEvil, IsAlive: true},
		},
		PoisonedIDs: map[string]bool{"rk": true},
		Judge:       rkJudge,
	}
	resRK, err := NewNightAgent(rkCtx).ResolveAbility(AbilityRequest{UserID: "rk", RoleID: "ravenkeeper", TargetIDs: []string{"imp"}})
	if err != nil {
		t.Fatalf("ravenkeeper error: %v", err)
	}
	if resRK.Information.Content.(map[string]interface{})["role"] == "imp" {
		t.Fatalf("poisoned ravenkeeper MUST NOT return target's true role imp")
	}
}
