package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type stubSnVJudge struct {
	artistAnswer       bool
	artistCannotAnswer bool
	savantStatementIDs []int
}

func (s *stubSnVJudge) JudgeSetup(_ context.Context, _ game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	return nil, nil
}
func (s *stubSnVJudge) JudgeMalfunctioningInfo(_ context.Context, _ game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	return nil, nil
}
func (s *stubSnVJudge) JudgeMisregistration(_ context.Context, _ game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	return nil, nil
}
func (s *stubSnVJudge) JudgeMayorBounce(_ context.Context, _ game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	return nil, nil
}
func (s *stubSnVJudge) JudgeSnVDecision(_ context.Context, req game.SnVDecisionRequest) (*game.SnVDecisionResult, error) {
	if req.Kind == "artist_question" {
		return &game.SnVDecisionResult{ArtistTruth: &s.artistAnswer, CannotAnswer: s.artistCannotAnswer, Reasoning: "对照魔典回答"}, nil
	}
	return &game.SnVDecisionResult{StatementIDs: s.savantStatementIDs, Reasoning: "一真一假"}, nil
}

func TestSnVClockmakerVortoxFalseInfoAndNoExecutionEvilWin(t *testing.T) {
	state := NewState("snv-1")
	state.Edition = "snv"
	state.Phase = PhaseFirstNight
	state.NightCount = 1
	state.DemonID = "vortox"
	state.SeatOrder = []string{"vortox", "clock", "witch", "p4", "p5"}
	state.Players["vortox"] = Player{UserID: "vortox", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "vortox", Role: "vortox"}
	state.Players["clock"] = Player{UserID: "clock", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "clockmaker", Role: "clockmaker"}
	state.Players["witch"] = Player{UserID: "witch", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "witch", Role: "witch"}
	state.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "dreamer", Role: "dreamer"}
	state.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Alive: true, Team: "good", TrueRole: "artist", Role: "artist"}
	state.SnV = &SnVState{}

	// True distance from vortox (seat 1) to witch (seat 3) is 2; Vortox forces Clockmaker to get FALSE info (not 2)!
	state.NightActions = []NightAction{
		{UserID: "clock", RoleID: "clockmaker", Completed: true},
	}
	infoEvs := distributeNightInfoSnV(state, types.CommandEnvelope{CommandID: "n1", RoomID: state.RoomID}, nil)
	for _, ev := range infoEvs {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["role_id"] == "clockmaker" {
				if pl["is_false"] != "true" || strings.Contains(pl["message"], " 2 步") {
					t.Fatalf("expected Vortox to force false Clockmaker distance != 2, got %+v", pl)
				}
			}
		}
	}

	// Day 1 with NO execution under Vortox -> Evil wins at dusk!
	state.Phase = PhaseDay
	state.DayCount = 1
	duskEvs, ended := resolveSnVExecutionAndDusk(state, types.CommandEnvelope{CommandID: "d1", RoomID: state.RoomID})
	if !ended || !hasTestEventType(duskEvs, "game.ended") {
		t.Fatalf("expected Vortox no-execution day to trigger evil win, got ended=%v evs=%+v", ended, duskEvs)
	}
}

func TestSnVFangGuJumpSnakeCharmerSwapAndNoDashiiPoison(t *testing.T) {
	// 1. Fang Gu kills 1st Outsider -> Outsider becomes evil Fang Gu, old Fang Gu dies!
	state := NewState("snv-2")
	state.Edition = "snv"
	state.Phase = PhaseNight
	state.NightCount = 2
	state.DemonID = "fg"
	state.SeatOrder = []string{"fg", "out", "p3", "p4", "p5"}
	state.Players["fg"] = Player{UserID: "fg", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}
	state.Players["out"] = Player{UserID: "out", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "mutant", Role: "mutant"}
	state.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "oracle", Role: "oracle"}
	state.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "dreamer", Role: "dreamer"}
	state.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Alive: true, Team: "evil", TrueRole: "witch", Role: "witch"}
	state.SnV = &SnVState{}
	state.NightActions = []NightAction{
		{UserID: "fg", RoleID: "fanggu", Completed: true, TargetIDs: []string{"out"}},
	}

	evs := resolveNightSnV(state, types.CommandEnvelope{CommandID: "n2", RoomID: state.RoomID}, nil)
	applyEventsToState(&state, evs)
	if state.DemonID != "out" || state.Players["out"].Team != "evil" || state.Players["out"].TrueRole != "fanggu" {
		t.Fatalf("expected Fang Gu to jump to Outsider, got demon=%s out=%+v", state.DemonID, state.Players["out"])
	}
	if state.Players["fg"].Alive {
		t.Fatal("expected old Fang Gu to die after jumping")
	}

	// 2. Snake Charmer chooses Demon -> swaps roles & alignments and poisons old Demon!
	state.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "snakecharmer", Role: "snakecharmer"}
	state.NightActions = []NightAction{
		{UserID: "p4", RoleID: "snakecharmer", Completed: true, TargetIDs: []string{"out"}},
	}
	evs = resolveNightSnV(state, types.CommandEnvelope{CommandID: "n3", RoomID: state.RoomID}, nil)
	applyEventsToState(&state, evs)
	if state.DemonID != "p4" || state.Players["p4"].Team != "evil" || state.Players["out"].Team != "good" || !state.Players["out"].IsPoisoned {
		t.Fatalf("expected Snake Charmer swap & poison old demon, got demon=%s p4=%+v out=%+v", state.DemonID, state.Players["p4"], state.Players["out"])
	}
}

func TestSnVArtistSavantWitchCurseAndKlutzEvilLoss(t *testing.T) {
	state := NewState("snv-3")
	state.Edition = "snv"
	state.Phase = PhaseDay
	state.DayCount = 1
	state.DemonID = "nd"
	state.SeatOrder = []string{"nd", "artist", "savant", "klutz", "witch"}
	state.Players["nd"] = Player{UserID: "nd", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "nodashii", Role: "nodashii"}
	state.Players["artist"] = Player{UserID: "artist", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "artist", Role: "artist"}
	state.Players["savant"] = Player{UserID: "savant", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "savant", Role: "savant"}
	state.Players["klutz"] = Player{UserID: "klutz", SeatNumber: 4, Alive: false, Team: "good", TrueRole: "klutz", Role: "klutz"}
	state.Players["witch"] = Player{UserID: "witch", SeatNumber: 5, Alive: true, Team: "evil", TrueRole: "witch", Role: "witch"}
	state.SnV = &SnVState{WitchCursedID: "savant"}

	// No Dashii poisons nearest Townsfolk neighbors (seat 2 artist & seat 3 savant? Wait: seat 1 is nd, clockwise nearest Townsfolk is seat 2 artist, counterclockwise nearest Townsfolk is seat 3 savant!)
	ndPoison := noDashiiPoisonedSet(state)
	if !ndPoison["artist"] || !ndPoison["savant"] {
		t.Fatalf("expected No Dashii to poison its 2 nearest Townsfolk neighbors, got %+v", ndPoison)
	}

	// Artist asks AI question
	judge := &stubSnVJudge{artistAnswer: true, savantStatementIDs: []int{1, 3}}
	evs, _, err := HandleCommandWithJudge(state, types.CommandEnvelope{
		CommandID: "a1", RoomID: state.RoomID, Type: "artist_ask", ActorUserID: "artist",
		Payload: []byte(`{"question":"1号是恶魔吗？"}`),
	}, judge)
	if err != nil || !hasTestEventType(evs, "night.info") {
		t.Fatalf("artist_ask failed: err=%v evs=%+v", err, evs)
	}

	// Savant visits AI Storyteller
	evs, _, err = HandleCommandWithJudge(state, types.CommandEnvelope{
		CommandID: "s1", RoomID: state.RoomID, Type: "savant_visit", ActorUserID: "savant",
	}, judge)
	if err != nil || !hasTestEventType(evs, "night.info") {
		t.Fatalf("savant_visit failed: err=%v evs=%+v", err, evs)
	}

	// Witch-cursed savant nominates -> dies immediately!
	evs, _, err = HandleCommand(state, types.CommandEnvelope{
		CommandID: "w1", RoomID: state.RoomID, Type: "nominate", ActorUserID: "savant",
		Payload: []byte(`{"nominee":"nd"}`),
	})
	if err != nil || !hasTestEventType(evs, "player.died") {
		t.Fatalf("expected Witch-cursed nominator to die, got err=%v evs=%+v", err, evs)
	}

	// Dead Klutz picks Evil player -> Evil wins immediately!
	evs, _, err = HandleCommand(state, types.CommandEnvelope{
		CommandID: "k1", RoomID: state.RoomID, Type: "klutz_choose", ActorUserID: "klutz",
		Payload: []byte(`{"target":"witch"}`),
	})
	if err != nil || !hasTestEventType(evs, "game.ended") {
		t.Fatalf("expected Klutz picking Evil player to end game for Evil, got err=%v evs=%+v", err, evs)
	}
}

func TestSnVDreamerConsistentPairAcrossRepeatedChecks(t *testing.T) {
	state := NewState("snv-dreamer-consistency")
	state.Edition = "snv"
	state.Phase = PhaseFirstNight
	state.NightCount = 1
	state.BluffRoles = []string{"artist", "chef", "savant"}
	state.DemonID = "p2"
	state.SnV = &SnVState{}
	state.Players["p1"] = Player{UserID: "p1", Name: "筑梦师", SeatNumber: 1, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	state.Players["p2"] = Player{UserID: "p2", Name: "方古", SeatNumber: 2, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	state.Players["p3"] = Player{UserID: "p3", Name: "好人", SeatNumber: 3, Role: "clockmaker", TrueRole: "clockmaker", Team: "good", Alive: true}
	state.SeatOrder = []string{"p1", "p2", "p3"}
	state.NightActions = []NightAction{
		{UserID: "p1", RoleID: "dreamer", Completed: true, TargetIDs: []string{"p2"}},
	}

	cmd := types.CommandEnvelope{RoomID: state.RoomID, CommandID: "d1"}
	evs1 := distributeNightInfoSnV(state, cmd, nil)
	applyEventsToState(&state, evs1)
	msg1 := state.Players["p1"].NightInfo["message"]
	if msg1 == "" {
		t.Fatal("expected Night 1 Dreamer message")
	}

	// Night 2: Dreamer checks the exact same target p2 (still fanggu) -> MUST get identical pair, never A+C!
	state.Phase = PhaseNight
	state.NightCount = 2
	evs2 := distributeNightInfoSnV(state, cmd, nil)
	applyEventsToState(&state, evs2)
	msg2 := state.Players["p1"].NightInfo["message"]
	if msg2 != msg1 {
		t.Fatalf("expected consistent Dreamer pair on repeated check, Night1=%q Night2=%q", msg1, msg2)
	}

	// If p2 changes role (e.g. Pit-Hag transformation), Dreamer should see the new true role!
	p2 := state.Players["p2"]
	p2.TrueRole = "witch"
	p2.Role = "witch"
	state.Players["p2"] = p2
	evs3 := distributeNightInfoSnV(state, cmd, nil)
	applyEventsToState(&state, evs3)
	msg3 := state.Players["p1"].NightInfo["message"]
	if msg3 == msg1 {
		t.Fatalf("expected Dreamer info to update after target changed role, still got %q", msg3)
	}
}

func TestSnVArtistUnanswerableRetryDoesNotConsumeAbility(t *testing.T) {
	state := NewState("snv-artist-retry")
	state.Edition = "snv"
	state.Phase = PhaseDay
	state.DayCount = 1
	state.DemonID = "fg"
	state.Players["artist"] = Player{UserID: "artist", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "artist", Role: "artist"}
	state.Players["fg"] = Player{UserID: "fg", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}

	bad := &stubSnVJudge{artistCannotAnswer: true}
	evs, _, err := HandleCommandWithJudge(state, types.CommandEnvelope{
		CommandID: "art-bad", RoomID: state.RoomID, Type: "artist_ask", ActorUserID: "artist",
		Payload: []byte(`{"question":"昨天被处决的是谁？"}`),
	}, bad)
	if err != nil {
		t.Fatalf("unanswerable artist_ask should still be accepted as retry notice: %v", err)
	}
	if !hasTestEventType(evs, "night.info") {
		t.Fatalf("expected artist_unanswerable night.info event, got %+v", evs)
	}
	var retryInfoType string
	for _, ev := range evs {
		if ev.EventType != "night.info" {
			continue
		}
		var payload map[string]string
		_ = json.Unmarshal(ev.Payload, &payload)
		retryInfoType = payload["info_type"]
	}
	if retryInfoType != "artist_unanswerable" {
		t.Fatalf("expected info_type=artist_unanswerable, got %q", retryInfoType)
	}
	applyEventsToState(&state, evs)
	if state.SnV != nil && state.SnV.ArtistUsedBy["artist"] {
		t.Fatal("unanswerable Artist question must NOT consume the once-per-game ability")
	}

	good := &stubSnVJudge{artistAnswer: true}
	evs2, _, err := HandleCommandWithJudge(state, types.CommandEnvelope{
		CommandID: "art-good", RoomID: state.RoomID, Type: "artist_ask", ActorUserID: "artist",
		Payload: []byte(`{"question":"1号是恶魔吗？"}`),
	}, good)
	if err != nil {
		t.Fatalf("answerable artist_ask failed: %v", err)
	}
	applyEventsToState(&state, evs2)
	if state.SnV == nil || !state.SnV.ArtistUsedBy["artist"] {
		t.Fatal("expected answerable Artist question to consume the ability")
	}
}
