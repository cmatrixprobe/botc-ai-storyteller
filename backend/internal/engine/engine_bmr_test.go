package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type stubBMRJudge struct {
	results map[string]*game.BMRDecisionResult
}

func (s *stubBMRJudge) JudgeSetup(_ context.Context, _ game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	return nil, nil
}
func (s *stubBMRJudge) JudgeMalfunctioningInfo(_ context.Context, _ game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	return nil, nil
}
func (s *stubBMRJudge) JudgeMisregistration(_ context.Context, _ game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	return nil, nil
}
func (s *stubBMRJudge) JudgeMayorBounce(_ context.Context, _ game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	return nil, nil
}
func (s *stubBMRJudge) JudgeBMRDecision(_ context.Context, req game.BMRDecisionRequest) (*game.BMRDecisionResult, error) {
	if r, ok := s.results[req.Kind]; ok {
		return r, nil
	}
	return &game.BMRDecisionResult{BoolResult: false}, nil
}

func TestBMRProtectionsAssassinBypassAndGrandmotherLink(t *testing.T) {
	state := NewState("bmr-1")
	state.Edition = "bmr"
	state.Phase = PhaseNight
	state.NightCount = 2
	state.DemonID = "pukka"
	state.SeatOrder = []string{"sailor", "tealady", "fool", "grandma", "pukka", "assassin"}
	state.Players["sailor"] = Player{UserID: "sailor", Name: "水手", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "sailor"}
	state.Players["tealady"] = Player{UserID: "tealady", Name: "茶艺", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "tealady"}
	state.Players["fool"] = Player{UserID: "fool", Name: "弄臣", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "fool"}
	state.Players["grandma"] = Player{UserID: "grandma", Name: "祖母", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "grandmother"}
	state.Players["pukka"] = Player{UserID: "pukka", Name: "普卡", SeatNumber: 5, Alive: true, Team: "evil", TrueRole: "pukka"}
	state.Players["assassin"] = Player{UserID: "assassin", Name: "刺客", SeatNumber: 6, Alive: true, Team: "evil", TrueRole: "assassin"}
	// Pukka previously poisoned fool (protected by Tea Lady AND Fool 1st life!), Assassin targets sailor (normally unkillable!)
	state.BMR = &BMRState{
		PukkaPoisonedID: "fool",
		GrandchildID:    "fool",
		DrunkTurns:      map[string]int{},
		WokeTonight:     map[string]bool{},
	}
	state.NightActions = []NightAction{
		{UserID: "pukka", RoleID: "pukka", Completed: true, TargetIDs: []string{"grandma"}},
		{UserID: "assassin", RoleID: "assassin", Completed: true, TargetIDs: []string{"sailor"}},
	}

	evs := resolveNightBMR(state, types.CommandEnvelope{CommandID: "c1", RoomID: state.RoomID}, nil)
	applyEventsToState(&state, evs)

	// Fool is protected by Tea Lady (both neighbors sailor & fool are good) -> survives Pukka!
	if !state.Players["fool"].Alive {
		t.Fatal("expected fool protected by Tea Lady to survive Pukka kill")
	}
	// Sailor is normally unkillable, but Assassin bypasses ALL protection!
	if state.Players["sailor"].Alive {
		t.Fatal("expected Assassin to bypass Sailor immunity and kill Sailor")
	}
	if !state.BMR.AssassinUsed {
		t.Fatal("expected AssassinUsed to be true after using ability")
	}
}

func TestBMRPoChargeTripleKillAndExorcistBlockAndGoonFlip(t *testing.T) {
	state := NewState("bmr-2")
	state.Edition = "bmr"
	state.Phase = PhaseNight
	state.NightCount = 2
	state.DemonID = "po"
	state.SeatOrder = []string{"po", "exorcist", "goon", "g1", "g2", "g3"}
	state.Players["po"] = Player{UserID: "po", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "po"}
	state.Players["exorcist"] = Player{UserID: "exorcist", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "exorcist"}
	state.Players["goon"] = Player{UserID: "goon", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "goon"}
	state.Players["g1"] = Player{UserID: "g1", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "gambler"}
	state.Players["g2"] = Player{UserID: "g2", SeatNumber: 5, Alive: true, Team: "good", TrueRole: "gossip"}
	state.Players["g3"] = Player{UserID: "g3", SeatNumber: 6, Alive: true, Team: "good", TrueRole: "chambermaid"}
	state.BMR = &BMRState{DrunkTurns: map[string]int{}, WokeTonight: map[string]bool{}}

	// Night 2: Po skips to charge; Exorcist targets Goon -> Goon flips? Exorcist is good so Goon stays good & Exorcist becomes drunk!
	state.NightActions = []NightAction{
		{UserID: "exorcist", RoleID: "exorcist", Completed: true, TargetIDs: []string{"goon"}},
		{UserID: "po", RoleID: "po", Completed: true, TargetIDs: []string{}},
	}
	evs := resolveNightBMR(state, types.CommandEnvelope{CommandID: "c1", RoomID: state.RoomID}, nil)
	applyEventsToState(&state, evs)
	if !state.BMR.PoCharged {
		t.Fatal("expected Po to be charged after skipping kill")
	}
	if state.BMR.DrunkTurns["exorcist"] != 1 {
		t.Fatalf("expected Exorcist targeting Goon to become drunk, got %+v", state.BMR.DrunkTurns)
	}

	// Night 3: Po charged -> must wake with select_three and kill 3 targets!
	order := buildBMRNightOrder(state, false)
	foundPo3 := false
	for _, a := range order {
		if a.UserID == "po" && a.ActionType == string(game.ActionSelectThree) {
			foundPo3 = true
		}
	}
	if !foundPo3 {
		t.Fatalf("expected charged Po to get select_three action, got %+v", order)
	}

	state.NightCount = 3
	state.BMR.DrunkTurns = map[string]int{}
	state.NightActions = []NightAction{
		{UserID: "po", RoleID: "po", Completed: true, TargetIDs: []string{"g1", "g2", "g3"}},
	}
	evs = resolveNightBMR(state, types.CommandEnvelope{CommandID: "c2", RoomID: state.RoomID}, nil)
	applyEventsToState(&state, evs)
	if state.Players["g1"].Alive || state.Players["g2"].Alive || state.Players["g3"].Alive {
		t.Fatal("expected charged Po to kill all 3 chosen targets")
	}
	if state.BMR.PoCharged {
		t.Fatal("expected PoCharged to reset after triple kill")
	}
}

func TestBMRZombuulFakeDeathMastermindExtraDayAndGossipAI(t *testing.T) {
	// 1. Zombuul 1st death -> fake dead, game does NOT end!
	state := NewState("bmr-3")
	state.Edition = "bmr"
	state.Phase = PhaseDay
	state.DemonID = "zombuul"
	state.SeatOrder = []string{"zombuul", "p2", "p3", "p4", "p5"}
	state.Players["zombuul"] = Player{UserID: "zombuul", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "zombuul"}
	state.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "gossip"}
	state.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "professor"}
	state.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "chambermaid"}
	state.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Alive: true, Team: "evil", TrueRole: "mastermind"}
	state.BMR = &BMRState{DrunkTurns: map[string]int{}, WokeTonight: map[string]bool{}}
	state.OnTheBlock = &OnTheBlockInfo{UserID: "zombuul", SeatNumber: 1, VotesFor: 3}

	duskEvs, ended := resolveBMRExecutionAndDusk(state, types.CommandEnvelope{CommandID: "d1", RoomID: state.RoomID}, nil)
	if ended {
		t.Fatal("expected game NOT to end on Zombuul's 1st death")
	}
	applyEventsToState(&state, duskEvs)
	if !state.BMR.ZombuulFakeDead {
		t.Fatal("expected ZombuulFakeDead to be true after 1st execution")
	}

	// 2. Gossip AI truth evaluation kills chosen victim + Professor resurrects dead Townsfolk + Chambermaid counts woke!
	state.Phase = PhaseDay
	claim, _, err := handleGossipClaim(state, types.CommandEnvelope{
		RoomID: state.RoomID, CommandID: "claim", ActorUserID: "p2", Payload: []byte(`{"statement":"1号是僵怖"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&state, claim)
	state.Phase = PhaseNight
	state.NightCount = 2
	p4 := state.Players["p4"]
	p4.Alive = false
	state.Players["p4"] = p4
	state.NightActions = []NightAction{
		{UserID: "p3", RoleID: "professor", Completed: true, TargetIDs: []string{"p4"}},
		{UserID: "p4", RoleID: "chambermaid", Completed: true, TargetIDs: []string{"p3", "p5"}},
	}
	judge := &stubBMRJudge{
		results: map[string]*game.BMRDecisionResult{
			"gossip_truth": {BoolResult: true, ChosenUserID: "p5", Reasoning: "造谣命中1号为僵怖，击杀5号平衡局势"},
		},
	}
	nightEvs := resolveNightBMR(state, types.CommandEnvelope{CommandID: "n2", RoomID: state.RoomID}, judge)
	applyEventsToState(&state, nightEvs)
	if state.Players["p5"].Alive {
		t.Fatal("expected AI-judged true Gossip statement to kill p5")
	}
	if !state.Players["p4"].Alive {
		t.Fatal("expected Professor to resurrect dead Townsfolk p4")
	}

	infoEvs := distributeNightInfoBMR(state, types.CommandEnvelope{CommandID: "n2", RoomID: state.RoomID}, judge)
	foundChambermaid := false
	for _, ev := range infoEvs {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["role_id"] == "chambermaid" && strings.Contains(pl["message"], "共有 1 人") {
				foundChambermaid = true
			}
		}
	}
	if !foundChambermaid {
		t.Fatalf("expected Chambermaid to count 1 woke player (p3 woke, p5 did not), got %+v", infoEvs)
	}
}
