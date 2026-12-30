package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func savantTruthCount(t *testing.T, st State, statements []string) int {
	t.Helper()
	truth := map[string]bool{}
	for _, c := range game.SavantCandidates(game.BuildBoardSnapshot(buildGameContext(st))) {
		truth[c.Text] = c.IsTrue
	}
	count := 0
	for _, s := range statements {
		isTrue, ok := truth[s]
		if !ok {
			t.Fatalf("statement is not backed by a current-board fact: %q", s)
		}
		if isTrue {
			count++
		}
	}
	return count
}

func TestArtistWithoutValidAnswerCanRetryAndExplicitNoCounts(t *testing.T) {
	st := NewState("artist-retry")
	st.Edition, st.Phase, st.DayCount = "snv", PhaseDay, 1
	st.Players["artist"] = Player{TrueRole: "artist", Alive: true}
	cmd := types.CommandEnvelope{Type: "artist_ask", RoomID: st.RoomID, ActorUserID: "artist", Payload: []byte(`{"question":"1号是恶魔吗？"}`)}
	for _, judge := range []game.StorytellerJudge{nil, &stubSnVJudge{artistCannotAnswer: true}} {
		events, _, err := HandleCommandWithJudge(st, cmd, judge)
		if err != nil || len(events) != 1 || !strings.Contains(string(events[0].Payload), "artist_unanswerable") {
			t.Fatalf("expected a retryable reply only: %+v, %v", events, err)
		}
		applyEventsToState(&st, events)
	}
	events, _, err := HandleCommandWithJudge(st, cmd, &stubSnVJudge{artistAnswer: false})
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&st, events)
	if !st.SnV.ArtistUsedBy["artist"] || st.Players["artist"].NightInfo["content"] != `{"answer":false}` {
		t.Fatalf("explicit false should be a valid, charged answer: %+v", st.Players["artist"].NightInfo)
	}
}

func TestSavantFallbackAfterFangGuJumpUsesCurrentRoles(t *testing.T) {
	st := NewState("savant-current")
	st.Players["old"] = Player{SeatNumber: 1, TrueRole: "fanggu", Team: "evil"}
	st.Players["new"] = Player{SeatNumber: 2, TrueRole: "fanggu", Team: "evil", Alive: true} // formerly an Outsider
	st.Players["savant"] = Player{SeatNumber: 3, TrueRole: "savant", Team: "good", Alive: true}
	board := game.BuildBoardSnapshot(buildGameContext(st))
	candidates := game.SavantCandidates(board)
	if candidates[0].Text != "当前场上恰好有 0 名外来者（含已死亡玩家）" || !candidates[0].IsTrue {
		t.Fatalf("Savant must describe the current Outsiders, not the initial setup: %+v", candidates[0])
	}
	// The first candidates for the two count facts are both true for the fake output below.
	trueIDs := make([]int, 0, 2)
	for _, c := range candidates {
		if c.IsTrue && len(trueIDs) < 2 {
			trueIDs = append(trueIDs, c.ID)
		}
	}
	stmts, source := generateSavantStatements(st, "savant", false, false, &stubSnVJudge{savantStatementIDs: trueIDs})
	if !strings.HasPrefix(source, "规则兜底") || savantTruthCount(t, st, stmts) != 1 {
		t.Fatalf("invalid model output did not fall back to 1T1F: %q, %v", source, stmts)
	}
}

func TestPhilosopherHasOwnArtistAndSavantUses(t *testing.T) {
	for role, command := range map[string]string{"artist": "artist_ask", "savant": "savant_visit"} {
		t.Run(role, func(t *testing.T) {
			st := NewState("phil-" + role)
			st.Edition, st.Phase, st.DayCount = "snv", PhaseDay, 1
			st.Players["native"] = Player{SeatNumber: 1, TrueRole: role, Alive: true}
			st.Players["phil"] = Player{SeatNumber: 2, TrueRole: "philosopher", Alive: true}
			st.SnV = &SnVState{PhilosopherUsed: true, PhilosopherID: "phil", PhilosopherAbilityRole: role, PhilosopherDrunkID: "native"}
			judge := &stubSnVJudge{artistAnswer: true}
			use := func(userID string) error {
				cmd := types.CommandEnvelope{Type: command, RoomID: st.RoomID, ActorUserID: userID, Payload: []byte(`{"question":"2号存活吗？"}`)}
				events, _, err := HandleCommandWithJudge(st, cmd, judge)
				if err == nil {
					applyEventsToState(&st, events)
				}
				return err
			}
			for _, uid := range []string{"native", "phil"} {
				if err := use(uid); err != nil {
					t.Fatalf("%s should have independent uses: %v", uid, err)
				}
				if err := use(uid); err == nil {
					t.Fatalf("%s should not be able to use the ability twice", uid)
				}
			}
			st.DayCount++
			if err := use("phil"); (err == nil) != (role == "savant") {
				t.Fatalf("expected daily reset only for Savant, got %v", err)
			}
		})
	}
}

func TestJudgeBoardDistinguishesVortoxDrunkennessAndPoison(t *testing.T) {
	st := NewState("board")
	st.DemonID = "demon"
	st.Players["demon"] = Player{TrueRole: "vortox", Alive: true}
	st.Players["sober"] = Player{TrueRole: "savant", Alive: true}
	st.Players["drunk"] = Player{TrueRole: "artist", Alive: true}
	st.Players["both"] = Player{TrueRole: "dreamer", Alive: true, IsPoisoned: true}
	st.Players["dm"] = Player{IsDM: true, Alive: true}
	st.BMR = &BMRState{DrunkTurns: map[string]int{"both": 1}}
	st.SnV = &SnVState{SweetheartDrunkID: "drunk"}
	gctx := buildGameContext(st)
	if !gctx.PoisonedIDs["sober"] {
		t.Fatal("changing snapshot facts must not remove Vortox's false-info behavior")
	}
	board := game.BuildBoardSnapshot(gctx)
	if len(board.Players) != 4 {
		t.Fatal("DM must not appear in the players counted by the judge")
	}
	for _, p := range board.Players {
		if p.IsPoisoned != (p.UserID == "both") || p.IsDrunk != (p.UserID == "both" || p.UserID == "drunk") {
			t.Fatalf("wrong snapshot statuses: %+v", p)
		}
	}
}

type gossipSnapshotJudge struct {
	stubBMRJudge
	claim game.BMRDecisionRequest
}

func (j *gossipSnapshotJudge) JudgeBMRDecision(_ context.Context, req game.BMRDecisionRequest) (*game.BMRDecisionResult, error) {
	j.claim = req
	for _, p := range req.Board.Players {
		if p.UserID == "died-later" {
			return &game.BMRDecisionResult{BoolResult: p.Alive, ChosenUserID: "victim"}, nil
		}
	}
	return nil, nil
}

func TestGossipJudgesTheClaimSnapshotButChoosesANightVictim(t *testing.T) {
	st := NewState("gossip-snapshot")
	st.Phase, st.Edition, st.DayCount = PhaseDay, "bmr", 1
	st.Players["gossip"] = Player{SeatNumber: 1, TrueRole: "gossip", Alive: true}
	st.Players["died-later"] = Player{SeatNumber: 2, TrueRole: "fool", Alive: true}
	st.Players["victim"] = Player{SeatNumber: 3, TrueRole: "professor", Alive: true}
	cmd := types.CommandEnvelope{Type: "gossip_claim", RoomID: st.RoomID, ActorUserID: "gossip", Payload: []byte(`{"statement":"2号仍然存活"}`)}
	claim, _, err := handleGossipClaim(st, cmd)
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&st, claim) // Reload the frozen snapshot from the persisted patch, not from a live pointer.
	st.rebindPlayerID("gossip", "new-gossip", "")
	st.Phase, st.NightCount = PhaseNight, 2
	st.Reduce(EventPayload{Type: "player.died", Payload: map[string]string{"user_id": "died-later"}})
	judge := &gossipSnapshotJudge{}
	night := resolveNightBMRPost(st, cmd, judge, &bmrNightRunCtx{})
	applyEventsToState(&st, night)
	if st.Players["victim"].Alive || slices.Contains(judge.claim.CandidateUserIDs, "died-later") || judge.claim.Board.DayNumber != 1 || judge.claim.ActorUserID != "gossip" {
		t.Fatalf("expected truth at declaration time and only current live candidates: %+v", judge.claim)
	}
	if st.BMR.GossipBoard != nil {
		t.Fatal("resolved Gossip should clear its snapshot")
	}
}

func TestArtistTruthInvertedExactlyOnceByEngine(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		vortox, malfunction, want bool
	}{
		{"healthy", false, false, true},
		{"vortox", true, false, false},
		{"malfunction", false, true, false},
		{"vortox and malfunction", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _, ok := answerArtistQuestion(NewState("artist"), "a", "1号还活着吗？", tc.vortox, tc.malfunction, &stubSnVJudge{artistAnswer: true})
			if !ok || got != tc.want {
				t.Fatalf("objective true -> %t (valid=%t), want %t", got, ok, tc.want)
			}
		})
	}
}
