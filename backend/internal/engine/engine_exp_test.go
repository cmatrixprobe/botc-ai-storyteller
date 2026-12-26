package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

func TestExp_AllThreeNewEditionsRegisteredAndStartable(t *testing.T) {
	cases := []struct {
		ed         game.Edition
		expectRole int
	}{
		{game.EditionBrokenCircles, 25},
		{game.EditionUncertainDeath, 23},
		{game.EditionCatfishing, 25},
	}
	for _, tc := range cases {
		roles := game.GetRolesByEdition(tc.ed)
		if len(roles) != tc.expectRole {
			t.Fatalf("edition %s expected %d roles, got %d", tc.ed, tc.expectRole, len(roles))
		}
		st := NewState("test-" + string(tc.ed))
		st.Edition = string(tc.ed)
		st.Phase = PhaseLobby
		st.OwnerID = "u1"
		for i := 1; i <= 7; i++ {
			uid := "u" + string(rune('0'+i))
			st.Players[uid] = Player{UserID: uid, Name: uid, SeatNumber: i, Alive: true}
			st.SeatOrder = append(st.SeatOrder, uid)
		}
		evs, _, err := HandleCommand(st, makeCmd(st.RoomID, "u1", "start_game", map[string]string{"edition": string(tc.ed)}))
		if err != nil {
			t.Fatalf("start_game for %s failed: %v", tc.ed, err)
		}
		applyEventsToState(&st, evs)
		if st.Phase != PhaseFirstNight && st.Phase != PhaseDay {
			t.Fatalf("edition %s unexpected phase after start_game: %s", tc.ed, st.Phase)
		}
	}
}

func TestExp_MarionetteAdjacentAndDemonNotified(t *testing.T) {
	sa := game.NewSetupAgent(game.SetupConfig{
		Edition:     "ud",
		PlayerCount: 7,
		CustomRoles: []string{"clockmaker", "empath", "monk", "slayer", "oracle", "marionette", "nodashii"},
	})
	users := []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7"}
	seats := []int{1, 2, 3, 4, 5, 6, 7}
	res, err := sa.GenerateAssignments(users, seats)
	if err != nil {
		t.Fatalf("GenerateAssignments failed: %v", err)
	}
	if res.MarionetteID == "" {
		t.Fatal("expected MarionetteID to be set")
	}
	mar := res.Assignments[res.MarionetteID]
	if mar.PerceivedRole == "marionette" || mar.PerceivedRole == "" {
		t.Fatalf("Marionette must perceive an out-of-play Townsfolk, got %+v", mar)
	}
	var demonSeat int
	for _, a := range res.Assignments {
		if a.TrueRole == "nodashii" {
			demonSeat = a.SeatNumber
		}
	}
	diff := mar.SeatNumber - demonSeat
	if diff < 0 {
		diff = -diff
	}
	if diff != 1 && diff != 6 {
		t.Fatalf("Marionette (seat %d) must neighbor Demon (seat %d)", mar.SeatNumber, demonSeat)
	}
}

func TestExp_PreacherWidowFarmerMezephelesBalloonistCannibalAmnesiac(t *testing.T) {
	// 1. Mezepheles secret word in public_chat -> converts Good player to Evil on following night!
	st := NewState("exp-mez")
	st.Edition = "bc"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "GoodP", SeatNumber: 1, Role: "farmer", TrueRole: "farmer", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Mez", SeatNumber: 2, Role: "mezepheles", TrueRole: "mezepheles", Team: "evil", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Preacher", SeatNumber: 3, Role: "preacher", TrueRole: "preacher", Team: "good", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Balloon", SeatNumber: 4, Role: "balloonist", TrueRole: "balloonist", Team: "good", Alive: true}
	st.Players["u5"] = Player{UserID: "u5", Name: "Amn", SeatNumber: 5, Role: "amnesiac", TrueRole: "amnesiac", Team: "good", Alive: true}
	st.Players["u6"] = Player{UserID: "u6", Name: "Imp", SeatNumber: 6, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5", "u6"}
	st.DemonID = "u6"
	st.Exp = &ExpState{
		MezephelesWord:      "星辰",
		MezephelesWordSent:  true,
		PreachedMinions:     map[string]bool{},
		AmnesiacAbilityID:   "even_seat_evil",
		AmnesiacAbilityDesc: "每夜得知所有偶数座位中共有几名邪恶玩家",
		AmnesiacKeywords:    []string{"偶数", "邪恶"},
	}

	// Amnesiac guesses daytime ability accurately -> receives private "完全命中" info
	guessEvs, _, err := HandleCommand(st, makeCmd("exp-mez", "u5", "amnesiac_guess", map[string]string{"guess": "偶数座位的邪恶人数"}))
	if err != nil {
		t.Fatalf("amnesiac_guess failed: %v", err)
	}
	foundHit := false
	for _, ev := range guessEvs {
		if ev.EventType == "night.info" && strings.Contains(string(ev.Payload), "完全命中") {
			foundHit = true
		}
	}
	if !foundHit {
		t.Fatalf("expected Amnesiac accurate guess to get 完全命中 reply, got %+v", guessEvs)
	}

	// Good player u1 says "星辰" in public chat -> silently sets MezephelesPendingID = "u1"
	chatEvs, _, err := HandleCommand(st, makeCmd("exp-mez", "u1", "public_chat", map[string]string{"message": "我觉得今晚星辰很亮"}))
	if err != nil {
		t.Fatalf("public_chat failed: %v", err)
	}
	applyEventsToState(&st, chatEvs)
	if st.Exp.MezephelesPendingID != "u1" {
		t.Fatalf("expected MezephelesPendingID=u1 after speaking secret word, got %+v", st.Exp)
	}

	// Night 2: Imp kills Farmer u1 -> Farmer converts another good player into Farmer; Mezepheles converts u1 to Evil!
	st.Phase = PhaseNight
	st.NightCount = 2
	st.NightActions = []NightAction{
		{UserID: "u6", RoleID: "imp", Order: 1, Completed: true, TargetIDs: []string{"u1"}},
		{UserID: "u3", RoleID: "preacher", Order: 2, Completed: true, TargetIDs: []string{"u2"}},
	}
	resEvs := resolveNightAuto(st, makeCmd("exp-mez", "u3", "ability.use", nil), nil)
	applyEventsToState(&st, resEvs)

	if st.Players["u1"].Alive {
		t.Fatal("expected Farmer u1 to die from Imp attack")
	}
	if st.Exp.FarmerConvertedID == "" || st.Players[st.Exp.FarmerConvertedID].TrueRole != "farmer" {
		t.Fatalf("expected dead Farmer to convert a living good player into Farmer, got %+v", st.Exp)
	}
	if !st.Exp.PreachedMinions["u2"] {
		t.Fatalf("expected Preacher to disable Minion u2, got %+v", st.Exp.PreachedMinions)
	}

	// Info distribution gives Balloonist & Amnesiac their night.info (unless Farmer happened to convert one of them!)
	infoEvs := distributeNightInfoAuto(st, makeCmd("exp-mez", "u3", "ability.use", nil), nil)
	gotBalloon, gotAmn, gotFarmerNotice := false, false, false
	for _, ev := range infoEvs {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["user_id"] == "u4" && pl["info_type"] == "balloonist" {
				gotBalloon = true
			}
			if pl["user_id"] == "u5" && pl["info_type"] == "amnesiac" {
				gotAmn = true
			}
			if pl["user_id"] == st.Exp.FarmerConvertedID && pl["info_type"] == "farmer_converted" {
				gotFarmerNotice = true
			}
		}
	}
	if !gotFarmerNotice {
		t.Fatal("expected newly converted Farmer to receive private farmer_converted notice")
	}
	if st.Players["u4"].TrueRole == "balloonist" && !gotBalloon {
		t.Fatal("expected Balloonist u4 to receive night.info")
	}
	if st.Players["u5"].TrueRole == "amnesiac" && !gotAmn {
		t.Fatal("expected Amnesiac u5 to receive night.info")
	}
}

func TestExp_WidowAndCannibal(t *testing.T) {
	// Widow First Night poisons u1 & sends Grimoire + notifies Good player; Cannibal absorbs executed Good role
	st := NewState("exp-wc")
	st.Edition = "cf"
	st.Phase = PhaseFirstNight
	st.NightCount = 1
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "Chef", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Cannibal", SeatNumber: 2, Role: "cannibal", TrueRole: "cannibal", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Widow", SeatNumber: 3, Role: "widow", TrueRole: "widow", Team: "evil", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Imp", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4"}
	st.DemonID = "u4"
	st.Exp = &ExpState{WidowNotifiedGoodID: "u2", PreachedMinions: map[string]bool{}}
	st.NightActions = []NightAction{
		{UserID: "u3", RoleID: "widow", Order: 1, Completed: true, TargetIDs: []string{"u1"}},
	}

	resEvs := resolveNightAuto(st, makeCmd("exp-wc", "u3", "ability.use", nil), nil)
	applyEventsToState(&st, resEvs)
	if st.Exp.WidowPoisonedID != "u1" || !st.Players["u1"].IsPoisoned {
		t.Fatalf("expected Widow to permanently poison u1, exp=%+v u1=%+v", st.Exp, st.Players["u1"])
	}
	infoEvs := distributeNightInfoAuto(st, makeCmd("exp-wc", "u3", "ability.use", nil), nil)
	gotGrim, gotAlert := false, false
	for _, ev := range infoEvs {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["user_id"] == "u3" && pl["info_type"] == "grimoire" {
				gotGrim = true
			}
			if pl["user_id"] == "u2" && pl["info_type"] == "widow_alert" {
				gotAlert = true
			}
		}
	}
	if !gotGrim || !gotAlert {
		t.Fatalf("expected Widow grimoire (%v) and Good widow_alert (%v)", gotGrim, gotAlert)
	}

	// Day 1 executes Chef u1 -> dusk tracks CannibalLastExecRole="chef", CannibalPoisoned=false
	st.Phase = PhaseDay
	st.DayCount = 1
	st.OnTheBlock = &OnTheBlockInfo{UserID: "u1", SeatNumber: 1, VotesFor: 3}
	duskEvs, ended := resolveMixedExecutionAndDusk(st, makeCmd("exp-wc", "u2", "advance_phase", map[string]string{"phase": "night"}), nil)
	if ended {
		t.Fatal("game should not end on executing Chef u1")
	}
	applyEventsToState(&st, duskEvs)
	if st.Exp.CannibalLastExecRole != "chef" || st.Exp.CannibalPoisoned {
		t.Fatalf("expected Cannibal to absorb sober 'chef' from executed u1, got %+v", st.Exp)
	}
	st.Phase = PhaseNight
	st.NightCount = 2
	n2Infos := distributeNightInfoAuto(st, makeCmd("exp-wc", "u2", "ability.use", nil), nil)
	gotCannibal := false
	for _, ev := range n2Infos {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["user_id"] == "u2" && pl["info_type"] == "cannibal" {
				gotCannibal = true
			}
		}
	}
	if !gotCannibal {
		t.Fatal("expected Cannibal u2 to receive absorbed night.info on Night 2")
	}
}

func TestExp_MixedNight2WithActionInfoRolesCompletesCleanly(t *testing.T) {
	// Regression for live bc Night 2 stall: ActionInfo roles (mezepheles/balloonist/oracle)
	// queued with Completed=true MUST also emit night.action.completed so allDone reaches true!
	st := NewState("bc-n2-regression")
	st.Edition = "bc"
	st.Phase = PhaseDay
	st.DayCount = 1
	st.NightCount = 1
	st.OwnerID = "u1"
	st.Players["u1"] = Player{UserID: "u1", Name: "Preacher", SeatNumber: 1, Role: "preacher", TrueRole: "preacher", Team: "good", Alive: true}
	st.Players["u2"] = Player{UserID: "u2", Name: "Monk", SeatNumber: 2, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
	st.Players["u3"] = Player{UserID: "u3", Name: "Mez", SeatNumber: 3, Role: "mezepheles", TrueRole: "mezepheles", Team: "evil", Alive: true}
	st.Players["u4"] = Player{UserID: "u4", Name: "Pukka", SeatNumber: 4, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: true}
	st.Players["u5"] = Player{UserID: "u5", Name: "Farmer", SeatNumber: 5, Role: "farmer", TrueRole: "farmer", Team: "good", Alive: true}
	st.SeatOrder = []string{"u1", "u2", "u3", "u4", "u5"}
	st.DemonID = "u4"
	st.BMR = &BMRState{}
	st.Exp = &ExpState{MezephelesWord: "星辰", MezephelesWordSent: true, PreachedMinions: map[string]bool{}}

	evs, _, err := HandleCommand(st, makeCmd(st.RoomID, "u1", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatalf("advance_phase failed: %v", err)
	}
	applyEventsToState(&st, evs)
	if st.Phase != PhaseNight {
		t.Fatalf("expected PhaseNight, got %s", st.Phase)
	}

	// Execute every remaining uncompleted night action in exact sequential order -> MUST reach Day 2!
	for step := 0; step < 10 && st.Phase == PhaseNight; step++ {
		var nextAct *NightAction
		for i := range st.NightActions {
			if !st.NightActions[i].Completed {
				nextAct = &st.NightActions[i]
				break
			}
		}
		if nextAct == nil {
			t.Fatal("all NightActions marked completed but phase is still PhaseNight")
		}
		target := "u5"
		if nextAct.UserID == "u5" {
			target = "u1"
		}
		aEvs, _, aErr := HandleCommand(st, makeCmd(st.RoomID, nextAct.UserID, "ability.use", map[string]string{
			"targets": `["` + target + `"]`,
		}))
		if aErr != nil {
			t.Fatalf("ability.use for %s (%s) failed: %v", nextAct.UserID, nextAct.RoleID, aErr)
		}
		applyEventsToState(&st, aEvs)
	}
	if st.Phase != PhaseDay || st.DayCount != 2 {
		t.Fatalf("expected Night 2 to resolve cleanly into Day 2, got phase=%s day=%d actions=%+v", st.Phase, st.DayCount, st.NightActions)
	}
}
