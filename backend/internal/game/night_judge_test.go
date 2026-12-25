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
