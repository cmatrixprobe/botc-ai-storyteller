package engine

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/subagent"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type spyAllEditionsJudge struct {
	malfCalls  atomic.Int32
	mayorCalls atomic.Int32
	bmrCalls   atomic.Int32
	snvCalls   atomic.Int32
}

func (s *spyAllEditionsJudge) JudgeSetup(_ context.Context, _ game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	return &game.SetupJudgeDecision{}, nil
}
func (s *spyAllEditionsJudge) JudgeMalfunctioningInfo(_ context.Context, req game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	s.malfCalls.Add(1)
	if req.RoleID == "empath" || req.RoleID == "chef" {
		v := 0
		if req.MinCount == 0 && req.MaxCount >= 2 {
			v = 2
		}
		return &game.MalfunctionInfoDecision{Count: &v, Reasoning: "prefetch"}, nil
	}
	return &game.MalfunctionInfoDecision{RoleID: "monk", Reasoning: "prefetch"}, nil
}
func (s *spyAllEditionsJudge) JudgeMisregistration(_ context.Context, _ game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	return &game.MisregistrationDecision{ShouldMisregister: false}, nil
}
func (s *spyAllEditionsJudge) JudgeMayorBounce(_ context.Context, req game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	s.mayorCalls.Add(1)
	t := ""
	if len(req.CandidateTargetIDs) > 0 {
		t = req.CandidateTargetIDs[0]
	}
	return &game.MayorBounceDecision{ShouldBounce: true, BounceTargetID: t, Reasoning: "弹刀"}, nil
}
func (s *spyAllEditionsJudge) JudgeBMRDecision(_ context.Context, req game.BMRDecisionRequest) (*game.BMRDecisionResult, error) {
	s.bmrCalls.Add(1)
	chosen := ""
	if len(req.CandidateUserIDs) > 0 {
		chosen = req.CandidateUserIDs[0]
	}
	return &game.BMRDecisionResult{BoolResult: true, ChosenUserID: chosen, Reasoning: "bmr预加载"}, nil
}
func (s *spyAllEditionsJudge) JudgeSnVDecision(_ context.Context, _ game.SnVDecisionRequest) (*game.SnVDecisionResult, error) {
	s.snvCalls.Add(1)
	return &game.SnVDecisionResult{Statements: []string{"预加载陈述1", "预加载陈述2"}, Reasoning: "snv预加载"}, nil
}

func TestPrefetchJudgeDecisionsHitsCacheAcrossAllEditions(t *testing.T) {
	spy := &spyAllEditionsJudge{}
	cached := subagent.NewCachingJudge(spy)

	// 1. TB First Night: Drunk Empath prefetched on phase.first_night + Poisoner target Chef prefetched on night.action.completed
	stTB := NewState("r-pref-tb")
	stTB.Edition = "tb"
	stTB.Phase = PhaseFirstNight
	stTB.NightCount = 1
	stTB.DemonID = "imp"
	stTB.SeatOrder = []string{"drk", "chef", "pois", "imp", "monk"}
	stTB.Players["drk"] = Player{UserID: "drk", SeatNumber: 1, Alive: true, Team: "good", Role: "empath", TrueRole: "drunk"}
	stTB.Players["chef"] = Player{UserID: "chef", SeatNumber: 2, Alive: true, Team: "good", Role: "chef", TrueRole: "chef"}
	stTB.Players["pois"] = Player{UserID: "pois", SeatNumber: 3, Alive: true, Team: "evil", Role: "poisoner", TrueRole: "poisoner"}
	stTB.Players["imp"] = Player{UserID: "imp", SeatNumber: 4, Alive: true, Team: "evil", Role: "imp", TrueRole: "imp"}
	stTB.Players["monk"] = Player{UserID: "monk", SeatNumber: 5, Alive: true, Team: "good", Role: "monk", TrueRole: "monk"}

	PrefetchJudgeDecisions(context.Background(), stTB, []types.Event{
		{EventType: "phase.first_night"},
		{EventType: "night.action.completed", Payload: []byte(`{"user_id":"pois","role_id":"poisoner","targets":"[\"chef\"]"}`)},
	}, cached)
	if got := spy.malfCalls.Load(); got != 2 {
		t.Fatalf("expected 2 TB prefetches (drunk empath + poisoned chef), got %d", got)
	}

	// Real resolution now runs after Poisoner poisoned chef -> MUST hit cache with 0 extra LLM calls!
	cpChef := stTB.Players["chef"]
	cpChef.IsPoisoned = true
	stTB.Players["chef"] = cpChef
	stTB.NightActions = []NightAction{
		{UserID: "drk", RoleID: "empath", Completed: true},
		{UserID: "chef", RoleID: "chef", Completed: true},
	}
	_ = distributeNightInfoWithJudge(stTB, types.CommandEnvelope{CommandID: "n1", RoomID: stTB.RoomID}, cached)
	if got := spy.malfCalls.Load(); got != 2 {
		t.Fatalf("expected real TB night resolution to hit prefetched cache (still 2 calls), got %d", got)
	}

	// 2. TB Night 2+: Mayor bounce prefetched on phase.night
	stMayor := stTB.Copy()
	stMayor.Phase = PhaseNight
	stMayor.NightCount = 2
	stMayor.Players["monk"] = Player{UserID: "monk", SeatNumber: 5, Alive: true, Team: "good", Role: "mayor", TrueRole: "mayor"}
	PrefetchJudgeDecisions(context.Background(), stMayor, []types.Event{{EventType: "phase.night"}}, cached)
	if got := spy.mayorCalls.Load(); got != 1 {
		t.Fatalf("expected 1 Mayor bounce prefetch, got %d", got)
	}
	_, _, _ = decideMayorBounceTarget("monk", "imp", "", "", "", stMayor, cached)
	if got := spy.mayorCalls.Load(); got != 1 {
		t.Fatalf("expected real Mayor bounce to hit prefetched cache (still 1 call), got %d", got)
	}

	// 3. BMR: Sailor + Innkeeper + Tinker + Shabaloth + Pacifist all prefetch cleanly and hit cache!
	stBMR := NewState("r-pref-bmr")
	stBMR.Edition = "bmr"
	stBMR.Phase = PhaseNight
	stBMR.NightCount = 2
	stBMR.DemonID = "shab"
	stBMR.BMR = &BMRState{ShabalothLastKills: []string{"dead1"}, DrunkTurns: map[string]int{}, WokeTonight: map[string]bool{}}
	stBMR.Players["sailor"] = Player{UserID: "sailor", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "sailor", Role: "sailor"}
	stBMR.Players["inn"] = Player{UserID: "inn", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "innkeeper", Role: "innkeeper"}
	stBMR.Players["tinker"] = Player{UserID: "tinker", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "tinker", Role: "tinker"}
	stBMR.Players["pac"] = Player{UserID: "pac", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "pacifist", Role: "pacifist"}
	stBMR.Players["shab"] = Player{UserID: "shab", SeatNumber: 5, Alive: true, Team: "evil", TrueRole: "shabaloth", Role: "shabaloth"}
	stBMR.Players["dead1"] = Player{UserID: "dead1", SeatNumber: 6, Alive: false, Team: "good", TrueRole: "fool", Role: "fool"}

	PrefetchJudgeDecisions(context.Background(), stBMR, []types.Event{
		{EventType: "phase.night"},
		{EventType: "night.action.completed", Payload: []byte(`{"user_id":"sailor","role_id":"sailor","targets":"[\"tinker\"]"}`)},
		{EventType: "night.action.completed", Payload: []byte(`{"user_id":"inn","role_id":"innkeeper","targets":"[\"sailor\",\"pac\"]"}`)},
	}, cached)
	if got := spy.bmrCalls.Load(); got != 4 {
		t.Fatalf("expected 4 BMR prefetches (tinker, shabaloth, sailor, innkeeper), got %d", got)
	}
	_ = shouldTinkerDieTonight(stBMR, "tinker", cached)
	_ = askBMRRegurgitate(stBMR, cached, []string{"dead1"})
	_ = askBMRTargetChoice(stBMR, cached, "sailor_drunk", "sailor", []string{"sailor", "tinker"})
	_ = askBMRTargetChoice(stBMR, cached, "innkeeper_drunk", "inn", []string{"sailor", "pac"})
	if got := spy.bmrCalls.Load(); got != 4 {
		t.Fatalf("expected all 4 real BMR calls to hit prefetched cache (still 4), got %d", got)
	}

	// Pacifist prefetch on nomination.resolved when Good goes on the block
	stBMRDay := stBMR.Copy()
	stBMRDay.Phase = PhaseDay
	stBMRDay.DayCount = 2
	stBMRDay.OnTheBlock = &OnTheBlockInfo{UserID: "tinker", SeatNumber: 3, VotesFor: 3}
	PrefetchJudgeDecisions(context.Background(), stBMRDay, []types.Event{{EventType: "nomination.resolved"}}, cached)
	if got := spy.bmrCalls.Load(); got != 5 {
		t.Fatalf("expected Pacifist prefetch (total bmr=5), got %d", got)
	}
	_ = shouldPacifistSave(stBMRDay, "tinker", cached)
	if got := spy.bmrCalls.Load(); got != 5 {
		t.Fatalf("expected real Pacifist save to hit cache (still 5), got %d", got)
	}

	// 4. SnV: Savant statements prefetched on phase.day -> handleSavantVisit hits cache with 0 extra LLM calls!
	stSnV := NewState("r-pref-snv")
	stSnV.Edition = "snv"
	stSnV.Phase = PhaseDay
	stSnV.DayCount = 1
	stSnV.DemonID = "fg"
	stSnV.SnV = &SnVState{}
	stSnV.Players["savant"] = Player{UserID: "savant", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "savant", Role: "savant"}
	stSnV.Players["fg"] = Player{UserID: "fg", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}

	PrefetchJudgeDecisions(context.Background(), stSnV, []types.Event{{EventType: "phase.day"}}, cached)
	if got := spy.snvCalls.Load(); got != 1 {
		t.Fatalf("expected 1 Savant prefetch on phase.day, got %d", got)
	}
	_, _, err := HandleCommandWithJudge(stSnV, types.CommandEnvelope{
		CommandID: "sv-hit", RoomID: stSnV.RoomID, Type: "savant_visit", ActorUserID: "savant",
	}, cached)
	if err != nil {
		t.Fatalf("savant_visit failed: %v", err)
	}
	if got := spy.snvCalls.Load(); got != 1 {
		t.Fatalf("expected handleSavantVisit to hit prefetched cache (still 1 snv call), got %d", got)
	}
}
