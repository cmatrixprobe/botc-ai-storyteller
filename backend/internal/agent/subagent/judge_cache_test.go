package subagent

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

type countingFullJudge struct {
	malfCalls   atomic.Int32
	misCalls    atomic.Int32
	mayorCalls  atomic.Int32
	bmrCalls    atomic.Int32
	snvCalls    atomic.Int32
	delay       time.Duration
	failFirst   atomic.Bool
	blockCh     chan struct{}
	enteredCh   chan struct{}
}

func (c *countingFullJudge) JudgeSetup(_ context.Context, _ game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	return &game.SetupJudgeDecision{}, nil
}
func (c *countingFullJudge) JudgeMalfunctioningInfo(_ context.Context, _ game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	if c.enteredCh != nil {
		select {
		case c.enteredCh <- struct{}{}:
		default:
		}
	}
	if c.blockCh != nil {
		<-c.blockCh
	}
	if c.delay > 0 {
		time.Sleep(c.delay)
	}
	c.malfCalls.Add(1)
	if c.failFirst.Swap(false) {
		return nil, errors.New("transient llm error")
	}
	cnt := 0
	return &game.MalfunctionInfoDecision{Count: &cnt, Reasoning: "给0掩护恶魔"}, nil
}
func (c *countingFullJudge) JudgeMisregistration(_ context.Context, _ game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	c.misCalls.Add(1)
	return &game.MisregistrationDecision{ShouldMisregister: true, ApparentRoleID: "chef"}, nil
}
func (c *countingFullJudge) JudgeMayorBounce(_ context.Context, req game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	c.mayorCalls.Add(1)
	target := ""
	if len(req.CandidateTargetIDs) > 0 {
		target = req.CandidateTargetIDs[0]
	}
	return &game.MayorBounceDecision{ShouldBounce: true, BounceTargetID: target}, nil
}
func (c *countingFullJudge) JudgeBMRDecision(_ context.Context, req game.BMRDecisionRequest) (*game.BMRDecisionResult, error) {
	c.bmrCalls.Add(1)
	chosen := ""
	if len(req.CandidateUserIDs) > 0 {
		chosen = req.CandidateUserIDs[0]
	}
	return &game.BMRDecisionResult{BoolResult: true, ChosenUserID: chosen, Reasoning: "bmr平衡"}, nil
}
func (c *countingFullJudge) JudgeSnVDecision(_ context.Context, req game.SnVDecisionRequest) (*game.SnVDecisionResult, error) {
	c.snvCalls.Add(1)
	if req.Kind == "savant_statements" {
		return &game.SnVDecisionResult{StatementIDs: []int{1, 4}, Reasoning: "一真一假"}, nil
	}
	return &game.SnVDecisionResult{BoolResult: true, Reasoning: "实答"}, nil
}

func TestCachingJudgeHitSingleflightErrorRetryAndIsolation(t *testing.T) {
	base := &countingFullJudge{
		blockCh:   make(chan struct{}),
		enteredCh: make(chan struct{}, 1),
	}
	cj := NewCachingJudge(base)

	req := game.MalfunctionInfoRequest{
		Board: game.BoardSnapshot{
			NightNumber: 1,
			DayNumber:   0,
			Players: []game.BoardPlayer{
				{UserID: "u1", SeatNumber: 1, TrueRole: "empath", Team: "good", Alive: true},
				{UserID: "u2", SeatNumber: 2, TrueRole: "imp", Team: "evil", Alive: true},
			},
		},
		ActorUserID: "u1",
		RoleID:      "empath",
		IsPoisoned:  true,
		TrueSummary: "真实邪恶数=1",
		MinCount:    0,
		MaxCount:    2,
	}

	// 1. Singleflight: 5 concurrent callers share ONE underlying LLM call
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dec, err := cj.JudgeMalfunctioningInfo(context.Background(), req)
			if err != nil || dec == nil || dec.Count == nil || *dec.Count != 0 {
				t.Errorf("unexpected singleflight result: dec=%+v err=%v", dec, err)
			}
		}()
	}
	<-base.enteredCh
	time.Sleep(25 * time.Millisecond)
	close(base.blockCh)
	wg.Wait()

	if got := base.malfCalls.Load(); got != 1 {
		t.Fatalf("expected singleflight to coalesce 5 concurrent requests into 1 LLM call, got %d", got)
	}

	// 2. Subsequent call hits completed cache with 0 extra LLM calls
	dec, err := cj.JudgeMalfunctioningInfo(context.Background(), req)
	if err != nil || dec == nil || *dec.Count != 0 {
		t.Fatalf("expected cache hit, got dec=%+v err=%v", dec, err)
	}
	if got := base.malfCalls.Load(); got != 1 {
		t.Fatalf("expected 0 extra LLM calls on cache hit, got %d", got)
	}

	// 3. Different room/roster must NOT collide with cached entry
	reqOtherRoom := req
	reqOtherRoom.Board.Players = []game.BoardPlayer{
		{UserID: "room2-u1", SeatNumber: 1, TrueRole: "empath", Team: "good", Alive: true},
		{UserID: "room2-u2", SeatNumber: 2, TrueRole: "imp", Team: "evil", Alive: true},
	}
	if _, err := cj.JudgeMalfunctioningInfo(context.Background(), reqOtherRoom); err != nil {
		t.Fatalf("other room call failed: %v", err)
	}
	if got := base.malfCalls.Load(); got != 2 {
		t.Fatalf("expected different room roster to miss cache (calls=2), got %d", got)
	}

	// 4. Failed LLM call is NEVER cached — retry succeeds!
	base2 := &countingFullJudge{}
	base2.failFirst.Store(true)
	cj2 := NewCachingJudge(base2)
	if _, err := cj2.JudgeMalfunctioningInfo(context.Background(), req); err == nil {
		t.Fatal("expected first failing call to return error")
	}
	if dec, err := cj2.JudgeMalfunctioningInfo(context.Background(), req); err != nil || dec == nil {
		t.Fatalf("expected retry after error to succeed, got dec=%+v err=%v", dec, err)
	}
	if got := base2.malfCalls.Load(); got != 2 {
		t.Fatalf("expected error not cached -> 2 calls total, got %d", got)
	}

	// 5. SnV Savant statements ARE cached, while Artist free-text questions are NOT cached
	savReq := game.SnVDecisionRequest{Kind: "savant_statements", Board: req.Board, ActorUserID: "u1"}
	_, _ = cj.JudgeSnVDecision(context.Background(), savReq)
	_, _ = cj.JudgeSnVDecision(context.Background(), savReq)
	if got := base.snvCalls.Load(); got != 1 {
		t.Fatalf("expected savant_statements to hit cache (1 call), got %d", got)
	}
	artReq := game.SnVDecisionRequest{Kind: "artist_question", Board: req.Board, ActorUserID: "u1", Question: "1号是恶魔吗"}
	_, _ = cj.JudgeSnVDecision(context.Background(), artReq)
	_, _ = cj.JudgeSnVDecision(context.Background(), artReq)
	if got := base.snvCalls.Load(); got != 3 {
		t.Fatalf("expected artist_question to bypass cache (total snv calls=3), got %d", got)
	}
}

func TestJudgeCacheSeparatesSnapshotsWithinTheSameDay(t *testing.T) {
	before := game.BoardSnapshot{DayNumber: 1, Players: []game.BoardPlayer{{UserID: "p1", Alive: true}}}
	after := game.BoardSnapshot{DayNumber: 1, Players: []game.BoardPlayer{{UserID: "p1", Alive: false}}}
	if buildSavantKey(game.SnVDecisionRequest{Board: before}) == buildSavantKey(game.SnVDecisionRequest{Board: after}) {
		t.Fatal("Savant must not reuse a decision after a board fact changes")
	}
	gossip := game.BMRDecisionRequest{Kind: "gossip_truth", Statement: "p1仍然存活", CandidateUserIDs: []string{"p2"}, Board: before}
	beforeKey := buildBMRKey(gossip)
	gossip.Board = after
	if beforeKey == buildBMRKey(gossip) {
		t.Fatal("Gossip must distinguish the board at each declaration")
	}
}
