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

type truthReturningJudge struct {
	roleID string
}

func (j *truthReturningJudge) JudgeSetup(_ context.Context, _ game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	return nil, nil
}
func (j *truthReturningJudge) JudgeMalfunctioningInfo(_ context.Context, _ game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	return &game.MalfunctionInfoDecision{RoleID: j.roleID, Reasoning: "故意返回真值测试拦截"}, nil
}
func (j *truthReturningJudge) JudgeMisregistration(_ context.Context, _ game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	return &game.MisregistrationDecision{ShouldMisregister: true, ApparentRoleID: "chef", Reasoning: "间谍伪装厨师"}, nil
}
func (j *truthReturningJudge) JudgeMayorBounce(_ context.Context, _ game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	return nil, nil
}

func TestBMRFalseInfoGrandmotherGodfatherChambermaid(t *testing.T) {
	cmd := types.CommandEnvelope{CommandID: "bmr-fi", RoomID: "r-bmr"}

	// 1. Grandmother under Vortox on mixed board (bc) must get false info and vary across trials (never stuck on 1st role)
	seenRoles := map[string]bool{}
	for i := 0; i < 30; i++ {
		st := NewState("r-bmr-gm")
		st.Edition = "bc"
		st.Phase = PhaseFirstNight
		st.NightCount = 1
		st.DemonID = "vortox"
		st.BMR = &BMRState{GrandchildID: "gc", DrunkTurns: map[string]int{}, WokeTonight: map[string]bool{}}
		st.Players["gm"] = Player{UserID: "gm", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "grandmother", Role: "grandmother"}
		st.Players["gc"] = Player{UserID: "gc", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "gambler", Role: "gambler"}
		st.Players["vortox"] = Player{UserID: "vortox", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "vortox", Role: "vortox"}

		evs := distributeNightInfoBMR(st, cmd, nil)
		found := false
		for _, ev := range evs {
			if ev.EventType != "night.info" {
				continue
			}
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["role_id"] == "grandmother" {
				found = true
				if pl["is_false"] != "true" {
					t.Fatalf("expected Vortox grandmother to be marked is_false=true, got %+v", pl)
				}
				var content map[string]string
				_ = json.Unmarshal([]byte(pl["content"]), &content)
				if content["role"] == "gambler" || content["role"] == "grandmother" {
					t.Fatalf("grandmother false role collided with grandchild or self: %+v", content)
				}
				seenRoles[content["role"]] = true
			}
		}
		if !found {
			t.Fatal("expected grandmother night.info event")
		}
	}
	if len(seenRoles) < 2 {
		t.Fatalf("expected randomized grandmother false roles across 30 trials, only saw %+v", seenRoles)
	}

	// 2. Poisoned Godfather with 1 real Outsider (goon) MUST NOT report exact truth "暴徒"
	for i := 0; i < 20; i++ {
		st := NewState("r-bmr-gf1")
		st.Edition = "bmr"
		st.Phase = PhaseFirstNight
		st.NightCount = 1
		st.BMR = &BMRState{DrunkTurns: map[string]int{}, WokeTonight: map[string]bool{}}
		st.Players["gf"] = Player{UserID: "gf", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "godfather", Role: "godfather", IsPoisoned: true}
		st.Players["goon"] = Player{UserID: "goon", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "goon", Role: "goon"}
		st.Players["po"] = Player{UserID: "po", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "po", Role: "po"}
		evs := distributeNightInfoBMR(st, cmd, nil)
		for _, ev := range evs {
			if ev.EventType == "night.info" {
				var pl map[string]string
				_ = json.Unmarshal(ev.Payload, &pl)
				if pl["role_id"] == "godfather" {
					if pl["is_false"] != "true" {
						t.Fatalf("expected poisoned godfather is_false=true, got %+v", pl)
					}
					if pl["message"] == "你得知在场的外来者有：暴徒" {
						t.Fatalf("poisoned godfather returned exact true outsider list: %q", pl["message"])
					}
				}
			}
		}
	}

	// Poisoned Godfather with 0 real Outsiders MUST NOT report "场上没有外来者"
	stNoOut := NewState("r-bmr-gf0")
	stNoOut.Edition = "bmr"
	stNoOut.Phase = PhaseFirstNight
	stNoOut.NightCount = 1
	stNoOut.BMR = &BMRState{DrunkTurns: map[string]int{}, WokeTonight: map[string]bool{}}
	stNoOut.Players["gf"] = Player{UserID: "gf", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "godfather", Role: "godfather", IsPoisoned: true}
	stNoOut.Players["po"] = Player{UserID: "po", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "po", Role: "po"}
	for _, ev := range distributeNightInfoBMR(stNoOut, cmd, nil) {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["role_id"] == "godfather" {
				if pl["is_false"] != "true" || strings.Contains(pl["message"], "没有外来者") {
					t.Fatalf("poisoned godfather with 0 outsiders must fabricate fake outsider, got %+v", pl)
				}
			}
		}
	}

	// 3. Chambermaid poisoned/Vortox with wokeCount=1 must produce BOTH 0 and 2 and NEVER 1
	seen0, seen2 := false, false
	for i := 0; i < 40; i++ {
		st := NewState("r-bmr-cm")
		st.Edition = "bc"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.DemonID = "vortox"
		st.BMR = &BMRState{DrunkTurns: map[string]int{}, WokeTonight: map[string]bool{"p2": true, "p3": false}}
		st.Players["cm"] = Player{UserID: "cm", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "chambermaid", Role: "chambermaid"}
		st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "gambler", Role: "gambler"}
		st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "fool", Role: "fool"}
		st.Players["vortox"] = Player{UserID: "vortox", SeatNumber: 4, Alive: true, Team: "evil", TrueRole: "vortox", Role: "vortox"}
		st.NightActions = []NightAction{{UserID: "cm", RoleID: "chambermaid", Completed: true, TargetIDs: []string{"p2", "p3"}}}
		for _, ev := range distributeNightInfoBMR(st, cmd, nil) {
			if ev.EventType == "night.info" {
				var pl map[string]string
				_ = json.Unmarshal(ev.Payload, &pl)
				if pl["role_id"] == "chambermaid" {
					if pl["is_false"] != "true" {
						t.Fatalf("expected Vortox chambermaid is_false=true, got %+v", pl)
					}
					if strings.Contains(pl["message"], "共有 1 人") {
						t.Fatalf("Vortox chambermaid collided with true wokeCount=1: %q", pl["message"])
					}
					if strings.Contains(pl["message"], "共有 0 人") {
						seen0 = true
					}
					if strings.Contains(pl["message"], "共有 2 人") {
						seen2 = true
					}
				}
			}
		}
	}
	if !seen0 || !seen2 {
		t.Fatalf("expected chambermaid false count (true=1) to cover both 0 and 2; seen0=%v seen2=%v", seen0, seen2)
	}
}

func TestSnVSavantNoVortoxLeakAndFalseInfoFallbacks(t *testing.T) {
	// 1. Savant under Vortox: MUST keep identical neutral header (never leak "今日两条陈述") & return 2 false statements!
	stV := NewState("r-snv-sav-v")
	stV.Edition = "snv"
	stV.Phase = PhaseDay
	stV.DayCount = 1
	stV.DemonID = "vortox"
	stV.Players["savant"] = Player{UserID: "savant", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "savant", Role: "savant"}
	stV.Players["vortox"] = Player{UserID: "vortox", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "vortox", Role: "vortox"}
	stV.Players["klutz"] = Player{UserID: "klutz", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "klutz", Role: "klutz"}
	stV.SnV = &SnVState{}

	evs, _, err := HandleCommandWithJudge(stV, types.CommandEnvelope{
		CommandID: "sv1", RoomID: stV.RoomID, Type: "savant_visit", ActorUserID: "savant",
	}, nil)
	if err != nil {
		t.Fatalf("savant_visit failed: %v", err)
	}
	for _, ev := range evs {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if !strings.Contains(pl["message"], "博学者信息（一条真、一条假）") {
				t.Fatalf("savant header leaked Vortox or changed format: %q", pl["message"])
			}
			if pl["is_false"] != "true" {
				t.Fatalf("expected Vortox savant is_false=true, got %+v", pl)
			}
			// True outsiders = 1, true dead evil = 0 -> Vortox fallback must NOT contain "为 1 名" or "有 0 名"
			if strings.Contains(pl["message"], "为 1 名") || strings.Contains(pl["message"], "有 0 名") {
				t.Fatalf("Vortox savant fallback leaked a true statement: %q", pl["message"])
			}
		}
	}

	// 2. Poisoned Savant (no Vortox): rule fallback must NEVER return 1 true + 1 false!
	for i := 0; i < 20; i++ {
		stP := NewState("r-snv-sav-p")
		stP.Edition = "snv"
		stP.Phase = PhaseDay
		stP.DayCount = 1
		stP.Players["savant"] = Player{UserID: "savant", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "savant", Role: "savant", IsPoisoned: true}
		stP.Players["klutz"] = Player{UserID: "klutz", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "klutz", Role: "klutz"}
		stP.Players["fg"] = Player{UserID: "fg", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}
		stmts, _ := generateSavantStatements(stP, "savant", false, true, nil)
		// True: outsiders == 1, deadEvil == 0
		s0True := strings.Contains(stmts[0], "为 1 名") || strings.Contains(stmts[0], "有 0 名")
		s1True := strings.Contains(stmts[1], "为 1 名") || strings.Contains(stmts[1], "有 0 名")
		if s0True != s1True {
			t.Fatalf("poisoned savant fallback returned 1T1F (normal sober behavior!): %+v", stmts)
		}
	}

	// 3. Oracle when totalDead=1 and deadEvil=1 (malfunctioning) must report 0 (never impossible 2 or true 1)
	stO := NewState("r-snv-oracle")
	stO.Edition = "snv"
	stO.Phase = PhaseNight
	stO.NightCount = 2
	stO.SnV = &SnVState{}
	stO.Players["oracle"] = Player{UserID: "oracle", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "oracle", Role: "oracle", IsPoisoned: true}
	stO.Players["witch"] = Player{UserID: "witch", SeatNumber: 2, Alive: false, Team: "evil", TrueRole: "witch", Role: "witch"}
	stO.Players["fg"] = Player{UserID: "fg", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "fanggu", Role: "fanggu"}
	stO.NightActions = []NightAction{{UserID: "oracle", RoleID: "oracle", Completed: true}}
	for _, ev := range distributeNightInfoSnV(stO, types.CommandEnvelope{CommandID: "o1", RoomID: stO.RoomID}, nil) {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["role_id"] == "oracle" && !strings.Contains(pl["message"], " 0 名") {
				t.Fatalf("expected poisoned oracle with 1 total dead (1 evil) to report 0, got %q", pl["message"])
			}
		}
	}
}

func TestRavenkeeperTwoPhaseWakeFalseInfoAndSpyMisregistration(t *testing.T) {
	cmd := types.CommandEnvelope{CommandID: "rk-2p", RoomID: "r-rk"}

	// Poisoned Ravenkeeper with AI Judge intentionally returning target's true role "imp" -> must override & vary!
	seen := map[string]bool{}
	for i := 0; i < 25; i++ {
		st := NewState("r-rk")
		st.Edition = "tb"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.RavenkeeperPendingID = "rk"
		st.Players["rk"] = Player{UserID: "rk", Name: "守鸦", SeatNumber: 1, Alive: false, Team: "good", TrueRole: "ravenkeeper", Role: "ravenkeeper", IsPoisoned: true}
		st.Players["imp"] = Player{UserID: "imp", Name: "恶魔", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "imp", Role: "imp"}
		st.Players["chef"] = Player{UserID: "chef", Name: "厨师", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "chef", Role: "chef"}

		evs := resolveRavenkeeperWakeAndChain(st, cmd, []string{"imp"}, false, &truthReturningJudge{roleID: "imp"})
		for _, ev := range evs {
			if ev.EventType == "night.info" {
				var pl map[string]string
				_ = json.Unmarshal(ev.Payload, &pl)
				if pl["role_id"] == "ravenkeeper" {
					if pl["is_false"] != "true" {
						t.Fatalf("expected is_false=true for poisoned ravenkeeper, got %+v", pl)
					}
					var content map[string]string
					_ = json.Unmarshal([]byte(pl["content"]), &content)
					if content["role"] == "imp" {
						t.Fatalf("poisoned ravenkeeper two-phase wake collided with true role imp")
					}
					seen[content["role"]] = true
				}
			}
		}
	}
	if len(seen) < 2 {
		t.Fatalf("expected poisoned ravenkeeper to vary false roles instead of always first role, got %+v", seen)
	}

	// Sober Ravenkeeper checking unpoisoned Spy -> respects Spy misregistration via judge ("chef")!
	stSpy := NewState("r-rk-spy")
	stSpy.Edition = "tb"
	stSpy.Phase = PhaseNight
	stSpy.NightCount = 2
	stSpy.RavenkeeperPendingID = "rk"
	stSpy.Players["rk"] = Player{UserID: "rk", Name: "守鸦", SeatNumber: 1, Alive: false, Team: "good", TrueRole: "ravenkeeper", Role: "ravenkeeper"}
	stSpy.Players["spy"] = Player{UserID: "spy", Name: "间谍", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "spy", Role: "spy"}
	evsSpy := resolveRavenkeeperWakeAndChain(stSpy, cmd, []string{"spy"}, false, &truthReturningJudge{})
	gotChef := false
	for _, ev := range evsSpy {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["role_id"] == "ravenkeeper" && strings.Contains(pl["content"], `"role":"chef"`) && pl["is_false"] == "" {
				gotChef = true
			}
		}
	}
	if !gotChef {
		t.Fatalf("expected sober ravenkeeper checking Spy to honor Spy misregistration as chef, got %+v", evsSpy)
	}
}

func TestExpFalseInfoBalloonistCannibalAmnesiac(t *testing.T) {
	// 1. Poisoned Balloonist with lastType="townsfolk" must pick another townsfolk (violating different-type rule!)
	stB := NewState("r-exp-b")
	stB.Edition = "bc"
	stB.Players["bal"] = Player{UserID: "bal", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "balloonist"}
	stB.Players["tf1"] = Player{UserID: "tf1", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "chef"}
	stB.Players["out1"] = Player{UserID: "out1", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "drunk"}
	stB.Players["imp"] = Player{UserID: "imp", SeatNumber: 4, Alive: true, Team: "evil", TrueRole: "imp"}
	for i := 0; i < 20; i++ {
		uid, rt := pickBalloonistTarget(stB, "bal", "townsfolk", []string{}, true)
		if uid != "tf1" || rt != "townsfolk" {
			t.Fatalf("expected poisoned balloonist (lastType=townsfolk) to repeat townsfolk tf1, got uid=%s rt=%s", uid, rt)
		}
	}

	// 2. Poisoned Cannibal inheriting investigator/librarian must NEVER say "共情者" and must use matching roleType!
	stC := NewState("r-exp-c")
	stC.Edition = "bc"
	stC.SeatOrder = []string{"can", "p2", "p3", "p4", "p5"}
	stC.Players["can"] = Player{UserID: "can", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "cannibal"}
	stC.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "poisoner"}
	stC.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "empath"}
	stC.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "drunk"}
	stC.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Alive: true, Team: "evil", TrueRole: "imp"}
	stC.Exp = &ExpState{CannibalLastExecID: "p3"}

	for _, role := range []string{"investigator", "librarian"} {
		msg := buildCannibalNightInfo(stC, "can", role, true)
		if strings.Contains(msg, "共情者") {
			t.Fatalf("poisoned cannibal (%s) wrongly hardcoded 共情者: %q", role, msg)
		}
	}

	// Poisoned Cannibal empath (true adjacent evil = 2: p2 poisoner & p5 imp) -> never 2, produces both 0 and 1!
	seenC0, seenC1 := false, false
	for i := 0; i < 40; i++ {
		msg := buildCannibalNightInfo(stC, "can", "empath", true)
		if strings.Contains(msg, " 2 名") {
			t.Fatalf("poisoned cannibal empath collided with true count 2: %q", msg)
		}
		if strings.Contains(msg, " 0 名") {
			seenC0 = true
		}
		if strings.Contains(msg, " 1 名") {
			seenC1 = true
		}
	}
	if !seenC0 || !seenC1 {
		t.Fatalf("expected cannibal empath false count (true=2) to cover both 0 and 1; seen0=%v seen1=%v", seenC0, seenC1)
	}

	// 3. Amnesiac all 5 presets: false clue must NEVER equal true count!
	for _, abilityID := range []string{"even_seat_evil", "alive_outsiders", "alive_townsfolk", "evil_pairs", "neighbor_evil"} {
		trueMsg := evaluateAmnesiacClue(stC, "can", abilityID, false)
		for i := 0; i < 20; i++ {
			falseMsg := evaluateAmnesiacClue(stC, "can", abilityID, true)
			if falseMsg == trueMsg {
				t.Fatalf("amnesiac %s false clue collided with true clue: %q", abilityID, falseMsg)
			}
		}
	}

	// Verify pickFalseIntInRange never collides on edge values
	for _, tc := range [][3]int{{0, 0, 2}, {1, 0, 2}, {2, 0, 2}, {1, 1, 3}, {3, 1, 3}, {0, 0, 0}} {
		for i := 0; i < 20; i++ {
			got := pickFalseIntInRange(tc[0], tc[1], tc[2])
			if got == tc[0] {
				t.Fatalf("pickFalseIntInRange(%d, %d, %d) returned true value %d", tc[0], tc[1], tc[2], got)
			}
		}
	}
}

func TestMidGameFortuneTellerAssignsPermanentRedHerring(t *testing.T) {
	// 1. Philosopher chooses out-of-play Fortune Teller when RedHerringID is empty -> assigns fixed Good Red Herring!
	st1 := NewState("r-rh-phil")
	st1.Edition = "bc"
	st1.Phase = PhaseFirstNight
	st1.NightCount = 1
	st1.SnV = &SnVState{}
	st1.Players["phil"] = Player{UserID: "phil", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "philosopher", Role: "philosopher"}
	st1.Players["good2"] = Player{UserID: "good2", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "chef", Role: "chef"}
	st1.Players["imp"] = Player{UserID: "imp", SeatNumber: 3, Alive: true, Team: "evil", TrueRole: "imp", Role: "imp"}
	st1.NightActions = []NightAction{
		{UserID: "phil", RoleID: "philosopher", Completed: true, TargetRole: "fortuneteller"},
	}
	evs1, _ := resolveNightSnVPre(st1, types.CommandEnvelope{CommandID: "p1", RoomID: st1.RoomID})
	applyEventsToState(&st1, evs1)
	if st1.RedHerringID != "good2" {
		t.Fatalf("expected Philosopher gaining fortuneteller to assign RedHerringID=good2, got %q", st1.RedHerringID)
	}

	// 2. Pit-Hag turns a player into out-of-play Fortune Teller when RedHerringID is empty -> assigns fixed Good Red Herring!
	st2 := NewState("r-rh-ph")
	st2.Edition = "bc"
	st2.Phase = PhaseNight
	st2.NightCount = 2
	st2.SnV = &SnVState{}
	st2.Players["ph"] = Player{UserID: "ph", SeatNumber: 1, Alive: true, Team: "evil", TrueRole: "pithag", Role: "pithag"}
	st2.Players["good1"] = Player{UserID: "good1", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "chef", Role: "chef"}
	st2.Players["good2"] = Player{UserID: "good2", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "monk", Role: "monk"}
	st2.Players["imp"] = Player{UserID: "imp", SeatNumber: 4, Alive: true, Team: "evil", TrueRole: "imp", Role: "imp"}
	st2.NightActions = []NightAction{
		{UserID: "ph", RoleID: "pithag", Completed: true, TargetIDs: []string{"good1"}, TargetRole: "fortuneteller"},
	}
	evs2, _ := resolveNightSnVPre(st2, types.CommandEnvelope{CommandID: "p2", RoomID: st2.RoomID})
	applyEventsToState(&st2, evs2)
	if st2.RedHerringID != "good2" {
		t.Fatalf("expected Pit-Hag creating fortuneteller on good1 to assign RedHerringID=good2, got %q", st2.RedHerringID)
	}

	// 3. When RedHerringID was ALREADY set at setup, Pit-Hag/Philosopher must NOT overwrite it!
	st3 := st2.Copy()
	st3.RedHerringID = "good1"
	st3.Players["good1"] = Player{UserID: "good1", SeatNumber: 2, Alive: true, Team: "good", TrueRole: "chef", Role: "chef"}
	evs3 := ensureRedHerringAssignedEvent(&st3, types.CommandEnvelope{CommandID: "p3", RoomID: st3.RoomID}, "good2")
	if len(evs3) != 0 || st3.RedHerringID != "good1" {
		t.Fatalf("expected existing RedHerringID to stay immutable, got %q evs=%+v", st3.RedHerringID, evs3)
	}
}

func TestHumanJoiningFullLobbyReplacesHighestSeatBot(t *testing.T) {
	st := NewState("r-full-bot")
	st.Phase = PhaseLobby
	st.MaxPlayers = 5
	st.Players["h1"] = Player{UserID: "h1", Name: "lsh", SeatNumber: 1}
	st.Players["h2"] = Player{UserID: "h2", Name: "Cmatrix", SeatNumber: 2}
	st.Players["bot-1"] = Player{UserID: "bot-1", Name: "Alice", SeatNumber: 3}
	st.Players["bot-2"] = Player{UserID: "bot-2", Name: "Bob", SeatNumber: 4}
	st.Players["bot-3"] = Player{UserID: "bot-3", Name: "Charlie", SeatNumber: 5}

	// Another bot joining a full lobby must still be rejected
	if _, _, err := handleJoin(st, types.CommandEnvelope{
		CommandID: "j-bot", RoomID: st.RoomID, Type: "join", ActorUserID: "bot-4", Payload: []byte(`{"name":"ExtraBot"}`),
	}); err == nil {
		t.Fatal("expected bot joining a full 5/5 lobby to be rejected")
	}

	// A real human joining a full 5/5 lobby with bots must evict highest-seat bot (bot-3, seat 5) and take seat 5!
	evs, _, err := handleJoin(st, types.CommandEnvelope{
		CommandID: "j-human", RoomID: st.RoomID, Type: "join", ActorUserID: "h3", Payload: []byte(`{"name":"DD"}`),
	})
	if err != nil {
		t.Fatalf("expected human to replace bot in full lobby, got err: %v", err)
	}
	applyEventsToState(&st, evs)
	if _, botStillThere := st.Players["bot-3"]; botStillThere {
		t.Fatal("expected bot-3 (seat 5) to be evicted for human player")
	}
	if p, ok := st.Players["h3"]; !ok || p.SeatNumber != 5 {
		t.Fatalf("expected human h3 to take seat 5, got %+v", p)
	}

	// Reclaiming an offline same-nickname seat in a full lobby keeps exact Seat 1 and transfers OwnerID!
	st.OwnerID = "h1"
	evsReclaim, _, err := handleJoin(st, types.CommandEnvelope{
		CommandID: "j-reclaim", RoomID: st.RoomID, Type: "join", ActorUserID: "h1-new-session",
		Payload: []byte(`{"name":"lsh","replace_offline_user_id":"h1"}`),
	})
	if err != nil {
		t.Fatalf("expected reclaim of offline seat h1 to succeed, got err: %v", err)
	}
	applyEventsToState(&st, evsReclaim)
	if _, oldExists := st.Players["h1"]; oldExists {
		t.Fatal("expected old ghost session h1 to be removed")
	}
	if p, ok := st.Players["h1-new-session"]; !ok || p.SeatNumber != 1 || p.Name != "lsh" {
		t.Fatalf("expected h1-new-session to reclaim seat 1 as lsh, got %+v", p)
	}
	if st.OwnerID != "h1-new-session" {
		t.Fatalf("expected OwnerID transferred to h1-new-session, got %q", st.OwnerID)
	}

	// Duplicate nickname join without reclaim (e.g. another live user typing "LSH") must be rejected!
	if _, _, err := handleJoin(st, types.CommandEnvelope{
		CommandID: "j-dup", RoomID: st.RoomID, Type: "join", ActorUserID: "h-imposter",
		Payload: []byte(`{"name":"LSH"}`),
	}); err == nil {
		t.Fatal("expected duplicate nickname join to be rejected")
	}

	// Renaming to another player's nickname in the same room must also be rejected!
	if _, _, err := handleSetName(st, types.CommandEnvelope{
		CommandID: "rn-dup", RoomID: st.RoomID, Type: "set_name", ActorUserID: "h2",
		Payload: []byte(`{"name":"lsh"}`),
	}); err == nil {
		t.Fatal("expected renaming to duplicate nickname to be rejected")
	}
}

func TestAddBotsOneByOneNeverCollideOnSeat(t *testing.T) {
	st := NewState("r-add-bots-1by1")
	st.Phase = PhaseLobby
	st.MaxPlayers = 7
	st.Players["h1"] = Player{UserID: "h1", Name: "lsh", SeatNumber: 1, Alive: true}
	st.SeatOrder = []string{"h1"}

	botNames := []string{"Alice", "Bob", "Charlie", "Diana", "Eve", "Frank"}
	for i, name := range botNames {
		botUID := fmt.Sprintf("bot-%08d", i+1)
		evs, _, err := handleJoin(st, types.CommandEnvelope{
			CommandID:   fmt.Sprintf("bot-join-%d", i+1),
			RoomID:      st.RoomID,
			Type:        "join",
			ActorUserID: botUID,
			Payload:     []byte(fmt.Sprintf(`{"name":"%s","role":"player"}`, name)),
		})
		if err != nil {
			t.Fatalf("bot %d (%s) join failed: %v", i+1, name, err)
		}
		applyEventsToState(&st, evs)

		expectedSeat := i + 2
		if p := st.Players[botUID]; p.SeatNumber != expectedSeat {
			t.Fatalf("bot %d (%s) expected seat %d, got %d (players=%+v)", i+1, name, expectedSeat, p.SeatNumber, st.Players)
		}
		seenSeats := make(map[int]string, len(st.Players))
		for uid, p := range st.Players {
			if p.IsDM {
				continue
			}
			if prev, dup := seenSeats[p.SeatNumber]; dup {
				t.Fatalf("seat collision on seat %d between %s and %s after adding bot %d", p.SeatNumber, prev, uid, i+1)
			}
			seenSeats[p.SeatNumber] = uid
		}
	}

	// Also verify a human joining a NON-FULL lobby that already contains bots does NOT steal a bot's seat!
	st2 := NewState("r-nonfull-bot-human")
	st2.Phase = PhaseLobby
	st2.MaxPlayers = 7
	st2.Players["h1"] = Player{UserID: "h1", Name: "lsh", SeatNumber: 1, Alive: true}
	st2.Players["bot-1"] = Player{UserID: "bot-1", Name: "Alice", SeatNumber: 2, Alive: true}
	st2.Players["bot-2"] = Player{UserID: "bot-2", Name: "Bob", SeatNumber: 3, Alive: true}
	st2.SeatOrder = []string{"h1", "bot-1", "bot-2"}

	evs, _, err := handleJoin(st2, types.CommandEnvelope{
		CommandID: "h2-join", RoomID: st2.RoomID, Type: "join", ActorUserID: "h2",
		Payload: []byte(`{"name":"DD"}`),
	})
	if err != nil {
		t.Fatalf("human join in non-full lobby failed: %v", err)
	}
	applyEventsToState(&st2, evs)
	if len(st2.Players) != 4 {
		t.Fatalf("expected 4 players (no bot evicted in non-full lobby), got %d", len(st2.Players))
	}
	if st2.Players["h2"].SeatNumber != 4 {
		t.Fatalf("expected h2 to get seat 4, got %d (players=%+v)", st2.Players["h2"].SeatNumber, st2.Players)
	}
	if st2.Players["bot-2"].SeatNumber != 3 {
		t.Fatalf("expected bot-2 to remain untouched at seat 3, got %+v", st2.Players["bot-2"])
	}
}

