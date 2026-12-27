package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestM01_MixedNightThreePhaseOrdering(t *testing.T) {
	// 1. CF: Snake Charmer picks Imp AND Imp kills Snake Charmer -> Snake Charmer swaps BEFORE Imp kills, survives as new Evil Imp!
	t.Run("CF_SnakeCharmerSwapsImpTargetingSnakeCharmer", func(t *testing.T) {
		st := NewState("m01-cf-sc-self")
		st.Edition = "cf"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.OwnerID = "sc"
		st.Players["sc"] = Player{UserID: "sc", Name: "SC", SeatNumber: 1, Role: "snakecharmer", TrueRole: "snakecharmer", Team: "good", Alive: true}
		st.Players["imp"] = Player{UserID: "imp", Name: "Imp", SeatNumber: 2, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.Players["sav"] = Player{UserID: "sav", Name: "Savant", SeatNumber: 3, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
		st.Players["wid"] = Player{UserID: "wid", Name: "Widow", SeatNumber: 4, Role: "widow", TrueRole: "widow", Team: "evil", Alive: true}
		st.Players["ch"] = Player{UserID: "ch", Name: "Chef", SeatNumber: 5, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.SeatOrder = []string{"sc", "imp", "sav", "wid", "ch"}
		st.DemonID = "imp"
		st.MinionIDs = []string{"wid"}
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{
			{UserID: "sc", RoleID: "snakecharmer", Order: 1, ActionType: "select_one"},
			{UserID: "imp", RoleID: "imp", Order: 2, ActionType: "select_one"},
		}

		e1, _, err := HandleCommand(st, regCmd(st.RoomID, "sc", "ability.use", map[string]string{"targets": `["imp"]`}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, e1)
		e2, _, err := HandleCommand(st, regCmd(st.RoomID, "imp", "ability.use", map[string]string{"targets": `["sc"]`}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, e2)

		if st.Phase != PhaseDay {
			t.Fatalf("expected PhaseDay (game continues), got phase=%s winner=%s", st.Phase, st.Winner)
		}
		if st.DemonID != "sc" || !st.Players["sc"].Alive || st.Players["sc"].TrueRole != "imp" || st.Players["sc"].Team != "evil" {
			t.Fatalf("expected sc to survive as new evil Imp, DemonID=%s sc=%+v", st.DemonID, st.Players["sc"])
		}
		if !st.Players["imp"].Alive || st.Players["imp"].TrueRole != "snakecharmer" || st.Players["imp"].Team != "good" {
			t.Fatalf("expected old imp to become good poisoned snakecharmer, imp=%+v", st.Players["imp"])
		}
	})

	// 2. CF: Snake Charmer picks Imp AND Imp kills Savant -> Savant MUST survive!
	t.Run("CF_SnakeCharmerSwapsImpTargetingSavant", func(t *testing.T) {
		st := NewState("m01-cf-sc-savant")
		st.Edition = "cf"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["sc"] = Player{UserID: "sc", SeatNumber: 1, Role: "snakecharmer", TrueRole: "snakecharmer", Team: "good", Alive: true}
		st.Players["imp"] = Player{UserID: "imp", SeatNumber: 2, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.Players["sav"] = Player{UserID: "sav", SeatNumber: 3, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
		st.Players["ch"] = Player{UserID: "ch", SeatNumber: 4, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.SeatOrder = []string{"sc", "imp", "sav", "ch"}
		st.DemonID = "imp"
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{
			{UserID: "sc", RoleID: "snakecharmer", Order: 1, ActionType: "select_one"},
			{UserID: "imp", RoleID: "imp", Order: 2, ActionType: "select_one"},
		}

		e1, _, _ := HandleCommand(st, regCmd(st.RoomID, "sc", "ability.use", map[string]string{"targets": `["imp"]`}))
		applyEventsToState(&st, e1)
		e2, _, _ := HandleCommand(st, regCmd(st.RoomID, "imp", "ability.use", map[string]string{"targets": `["sav"]`}))
		applyEventsToState(&st, e2)

		if !st.Players["sav"].Alive {
			t.Fatal("M-01 failed: Savant must survive because Snake Charmer swapped with Imp BEFORE Imp acted!")
		}
	})

	// 3. CF: Pit-Hag turns Imp into Dreamer -> Imp's kill is suppressed & Good wins!
	t.Run("CF_PitHagRemovesImpBeforeImpKills", func(t *testing.T) {
		st := NewState("m01-cf-pithag-imp")
		st.Edition = "cf"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["ph"] = Player{UserID: "ph", SeatNumber: 1, Role: "pithag", TrueRole: "pithag", Team: "evil", Alive: true}
		st.Players["imp"] = Player{UserID: "imp", SeatNumber: 2, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.Players["sav"] = Player{UserID: "sav", SeatNumber: 3, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
		st.Players["ch"] = Player{UserID: "ch", SeatNumber: 4, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.SeatOrder = []string{"ph", "imp", "sav", "ch"}
		st.DemonID = "imp"
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{
			{UserID: "ph", RoleID: "pithag", Order: 1, ActionType: "select_one_and_role"},
			{UserID: "imp", RoleID: "imp", Order: 2, ActionType: "select_one"},
		}

		e1, _, _ := HandleCommand(st, regCmd(st.RoomID, "ph", "ability.use", map[string]string{"targets": `["imp"]`, "target_role": "dreamer"}))
		applyEventsToState(&st, e1)
		e2, _, _ := HandleCommand(st, regCmd(st.RoomID, "imp", "ability.use", map[string]string{"targets": `["sav"]`}))
		applyEventsToState(&st, e2)

		if !st.Players["sav"].Alive || st.DemonID != "" || st.Winner != "good" {
			t.Fatalf("M-01 failed: sav.Alive=%v DemonID=%q winner=%s", st.Players["sav"].Alive, st.DemonID, st.Winner)
		}
	})

	// 4. BC: Pit-Hag turns Shabaloth into Vortox (new Demon) -> Shabaloth's 2 kills are completely suppressed!
	t.Run("BC_PitHagCreatesVortoxSuppressesShabalothKills", func(t *testing.T) {
		st := NewState("m01-bc-pithag-shab")
		st.Edition = "bc"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["ph"] = Player{UserID: "ph", SeatNumber: 1, Role: "pithag", TrueRole: "pithag", Team: "evil", Alive: true}
		st.Players["shab"] = Player{UserID: "shab", SeatNumber: 2, Role: "shabaloth", TrueRole: "shabaloth", Team: "evil", Alive: true}
		st.Players["g1"] = Player{UserID: "g1", SeatNumber: 3, Role: "clockmaker", TrueRole: "clockmaker", Team: "good", Alive: true}
		st.Players["g2"] = Player{UserID: "g2", SeatNumber: 4, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
		st.Players["g3"] = Player{UserID: "g3", SeatNumber: 5, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
		st.SeatOrder = []string{"ph", "shab", "g1", "g2", "g3"}
		st.DemonID = "shab"
		st.BMR = &BMRState{}
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{
			{UserID: "ph", RoleID: "pithag", Order: 1, ActionType: "select_one_and_role"},
			{UserID: "shab", RoleID: "shabaloth", Order: 2, ActionType: "select_two"},
		}

		e1, _, _ := HandleCommand(st, regCmd(st.RoomID, "ph", "ability.use", map[string]string{"targets": `["shab"]`, "target_role": "vortox"}))
		applyEventsToState(&st, e1)
		e2, _, _ := HandleCommand(st, regCmd(st.RoomID, "shab", "ability.use", map[string]string{"targets": `["g1","g2"]`}))
		applyEventsToState(&st, e2)

		if !st.Players["g1"].Alive || !st.Players["g2"].Alive || st.Players["shab"].TrueRole != "vortox" {
			t.Fatalf("M-01 failed: g1=%v g2=%v shab.TrueRole=%s", st.Players["g1"].Alive, st.Players["g2"].Alive, st.Players["shab"].TrueRole)
		}
	})
}

func TestM02_CrossEditionDeathHooks(t *testing.T) {
	// 1. BC daytime execution of Barber -> BarberDied=true!
	t.Run("BC_ExecuteBarberSetsBarberDied", func(t *testing.T) {
		st := NewState("m02-bc-barber")
		st.Edition = "bc"
		st.Phase = PhaseDay
		st.DayCount = 1
		st.OwnerID = "p1"
		st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
		st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "barber", TrueRole: "barber", Team: "good", Alive: true}
		st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
		st.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "witch", TrueRole: "witch", Team: "evil", Alive: true}
		st.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "shabaloth", TrueRole: "shabaloth", Team: "evil", Alive: true}
		st.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
		st.DemonID = "p5"
		st.BMR = &BMRState{}
		st.SnV = &SnVState{}
		st.OnTheBlock = &OnTheBlockInfo{UserID: "p2", SeatNumber: 2, VotesFor: 3}

		evs, _, err := HandleCommand(st, regCmd(st.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, evs)
		if st.SnV == nil || !st.SnV.BarberDied {
			t.Fatalf("M-02 failed: executing Barber in BC must set BarberDied=true, SnV=%+v", st.SnV)
		}
		// Verify barber_swap queued for Shabaloth on the very night after execution!
		hasSwap := false
		for _, a := range st.NightActions {
			if a.UserID == "p5" && a.RoleID == "barber_swap" {
				hasSwap = true
			}
		}
		if !hasSwap {
			t.Fatalf("M-02 failed: expected barber_swap queued for Demon after BC Barber execution, actions=%+v", st.NightActions)
		}
	})

	// 2. BC daytime execution of Sweetheart -> SweetheartDrunkID populated!
	t.Run("BC_ExecuteSweetheartDrunksGoodPlayer", func(t *testing.T) {
		st := NewState("m02-bc-sweetheart")
		st.Edition = "bc"
		st.Phase = PhaseDay
		st.DayCount = 1
		st.OwnerID = "p1"
		st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
		st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "sweetheart", TrueRole: "sweetheart", Team: "good", Alive: true}
		st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "monk", TrueRole: "monk", Team: "good", Alive: true}
		st.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "witch", TrueRole: "witch", Team: "evil", Alive: true}
		st.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "shabaloth", TrueRole: "shabaloth", Team: "evil", Alive: true}
		st.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
		st.DemonID = "p5"
		st.BMR = &BMRState{}
		st.SnV = &SnVState{}
		st.OnTheBlock = &OnTheBlockInfo{UserID: "p2", SeatNumber: 2, VotesFor: 3}

		evs, _, err := HandleCommand(st, regCmd(st.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, evs)
		if st.SnV == nil || st.SnV.SweetheartDrunkID == "" {
			t.Fatalf("M-02 failed: executing Sweetheart in BC must set SweetheartDrunkID, SnV=%+v", st.SnV)
		}
	})

	// 3. CF: TB Imp night-kills Sweetheart -> SweetheartDrunkID populated!
	t.Run("CF_ImpKillsSweetheartDrunksGoodPlayer", func(t *testing.T) {
		st := NewState("m02-cf-imp-sh")
		st.Edition = "cf"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["sh"] = Player{UserID: "sh", SeatNumber: 1, Role: "sweetheart", TrueRole: "sweetheart", Team: "good", Alive: true}
		st.Players["sav"] = Player{UserID: "sav", SeatNumber: 2, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
		st.Players["ch"] = Player{UserID: "ch", SeatNumber: 3, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.Players["imp"] = Player{UserID: "imp", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.SeatOrder = []string{"sh", "sav", "ch", "imp"}
		st.DemonID = "imp"
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{{UserID: "imp", RoleID: "imp", Order: 1, ActionType: "select_one"}}

		evs, _, err := HandleCommand(st, regCmd(st.RoomID, "imp", "ability.use", map[string]string{"targets": `["sh"]`}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, evs)
		if st.Players["sh"].Alive || st.SnV.SweetheartDrunkID == "" {
			t.Fatalf("M-02 failed: Imp killing Sweetheart must set SweetheartDrunkID, sh.Alive=%v SnV=%+v", st.Players["sh"].Alive, st.SnV)
		}
	})

	// 4. UD: No Dashii night-kills Grandmother's Grandchild -> sober Grandmother ALSO dies!
	t.Run("UD_NoDashiiKillsGrandchildKillsGrandmother", func(t *testing.T) {
		st := NewState("m02-ud-gm")
		st.Edition = "ud"
		st.Phase = PhaseNight
		st.NightCount = 2
		// Seat Grandmother away from No Dashii's adjacent Townsfolk poison!
		st.Players["c1"] = Player{UserID: "c1", SeatNumber: 1, Role: "chef", TrueRole: "chef", Team: "good", Alive: true}
		st.Players["gm"] = Player{UserID: "gm", SeatNumber: 2, Role: "grandmother", TrueRole: "grandmother", Team: "good", Alive: true}
		st.Players["gc"] = Player{UserID: "gc", SeatNumber: 3, Role: "empath", TrueRole: "empath", Team: "good", Alive: true}
		st.Players["c2"] = Player{UserID: "c2", SeatNumber: 4, Role: "slayer", TrueRole: "slayer", Team: "good", Alive: true}
		st.Players["nd"] = Player{UserID: "nd", SeatNumber: 5, Role: "nodashii", TrueRole: "nodashii", Team: "evil", Alive: true}
		st.SeatOrder = []string{"c1", "gm", "gc", "c2", "nd"}
		st.DemonID = "nd"
		st.BMR = &BMRState{GrandchildID: "gc"}
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{{UserID: "nd", RoleID: "nodashii", Order: 1, ActionType: "select_one"}}

		evs, _, err := HandleCommand(st, regCmd(st.RoomID, "nd", "ability.use", map[string]string{"targets": `["gc"]`}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, evs)
		if st.Players["gc"].Alive || st.Players["gm"].Alive {
			t.Fatalf("M-02 failed: No Dashii killing Grandchild must also kill sober Grandmother, gc.Alive=%v gm.Alive=%v", st.Players["gc"].Alive, st.Players["gm"].Alive)
		}
	})
}

func TestM03_BarberNightKillTwoPhaseWakeAndNightDeaths(t *testing.T) {
	// 1. SnV: Demon kills Barber at night -> pauses for barber_swap -> Demon swaps 2 players -> dawns with Barber seat in night_deaths!
	t.Run("SnV_NightKillBarberSwapAndPreservesNightDeaths", func(t *testing.T) {
		st := NewState("m03-barber-swap")
		st.Edition = "snv"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["b"] = Player{UserID: "b", Name: "Barber", SeatNumber: 1, Role: "barber", TrueRole: "barber", Team: "good", Alive: true}
		st.Players["p2"] = Player{UserID: "p2", Name: "Artist", SeatNumber: 2, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
		st.Players["p3"] = Player{UserID: "p3", Name: "Savant", SeatNumber: 3, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
		st.Players["v"] = Player{UserID: "v", Name: "Vortox", SeatNumber: 4, Role: "vortox", TrueRole: "vortox", Team: "evil", Alive: true}
		st.SeatOrder = []string{"b", "p2", "p3", "v"}
		st.DemonID = "v"
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{{UserID: "v", RoleID: "vortox", Order: 1, ActionType: "select_one"}}

		e1, _, err := HandleCommand(st, regCmd(st.RoomID, "v", "ability.use", map[string]string{"targets": `["b"]`}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, e1)
		if !st.AwaitingBarberSwap || st.BarberSwapDemonID != "v" || st.Phase != PhaseNight {
			t.Fatalf("M-03 phase 1 failed: expected AwaitingBarberSwap pause, awaiting=%v demon=%q phase=%s", st.AwaitingBarberSwap, st.BarberSwapDemonID, st.Phase)
		}

		// Demon swaps dead Barber (seat 1) and alive Artist (seat 2)
		e2, _, err := HandleCommand(st, regCmd(st.RoomID, "v", "ability.use", map[string]string{"targets": `["b","p2"]`}))
		if err != nil {
			t.Fatal(err)
		}
		dayDeaths := ""
		for _, ev := range e2 {
			if ev.EventType == "phase.day" {
				var pl map[string]string
				_ = json.Unmarshal(ev.Payload, &pl)
				dayDeaths = pl["night_deaths"]
			}
		}
		applyEventsToState(&st, e2)
		if st.Phase != PhaseDay || st.AwaitingBarberSwap || st.SnV.BarberDied {
			t.Fatalf("M-03 phase 2 failed: phase=%s awaiting=%v barberDied=%v", st.Phase, st.AwaitingBarberSwap, st.SnV.BarberDied)
		}
		if st.Players["b"].TrueRole != "artist" || st.Players["p2"].TrueRole != "barber" {
			t.Fatalf("M-03 swap failed: b=%s p2=%s", st.Players["b"].TrueRole, st.Players["p2"].TrueRole)
		}
		if dayDeaths != "[1]" {
			t.Fatalf("M-03 night_deaths lost: expected [1], got %q", dayDeaths)
		}
	})

	// 2. SnV: Demon kills Barber at night and chooses to SKIP barber_swap -> cleanly dawns with real night_deaths!
	t.Run("SnV_NightKillBarberSkip", func(t *testing.T) {
		st := NewState("m03-barber-skip")
		st.Edition = "snv"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["b"] = Player{UserID: "b", SeatNumber: 2, Role: "barber", TrueRole: "barber", Team: "good", Alive: true}
		st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
		st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
		st.Players["v"] = Player{UserID: "v", SeatNumber: 4, Role: "vortox", TrueRole: "vortox", Team: "evil", Alive: true}
		st.SeatOrder = []string{"p1", "b", "p3", "v"}
		st.DemonID = "v"
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{{UserID: "v", RoleID: "vortox", Order: 1, ActionType: "select_one"}}

		e1, _, _ := HandleCommand(st, regCmd(st.RoomID, "v", "ability.use", map[string]string{"targets": `["b"]`}))
		applyEventsToState(&st, e1)
		e2, _, err := HandleCommand(st, regCmd(st.RoomID, "v", "ability.use", map[string]string{"targets": `[]`}))
		if err != nil {
			t.Fatal(err)
		}
		dayDeaths := ""
		for _, ev := range e2 {
			if ev.EventType == "phase.day" {
				var pl map[string]string
				_ = json.Unmarshal(ev.Payload, &pl)
				dayDeaths = pl["night_deaths"]
			}
		}
		applyEventsToState(&st, e2)
		if st.Phase != PhaseDay || st.SnV.BarberDied || st.Players["p1"].TrueRole != "artist" || dayDeaths != "[2]" {
			t.Fatalf("M-03 skip failed: phase=%s barberDied=%v dayDeaths=%q", st.Phase, st.SnV.BarberDied, dayDeaths)
		}
	})

	// 3. Same night: Ravenkeeper AND Barber both die -> wakes Ravenkeeper FIRST, then chains into Barber swap, then dawns with BOTH deaths!
	t.Run("Mixed_RavenkeeperAndBarberChainOnSameNight", func(t *testing.T) {
		st := NewState("m03-rk-barber-chain")
		st.Edition = "cf"
		st.Phase = PhaseNight
		st.NightCount = 2
		st.Players["rk"] = Player{UserID: "rk", SeatNumber: 1, Role: "ravenkeeper", TrueRole: "ravenkeeper", Team: "good", Alive: true}
		st.Players["b"] = Player{UserID: "b", SeatNumber: 2, Role: "barber", TrueRole: "barber", Team: "good", Alive: true}
		st.Players["g3"] = Player{UserID: "g3", SeatNumber: 3, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
		st.Players["as"] = Player{UserID: "as", SeatNumber: 4, Role: "assassin", TrueRole: "assassin", Team: "evil", Alive: true}
		st.Players["imp"] = Player{UserID: "imp", SeatNumber: 5, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
		st.SeatOrder = []string{"rk", "b", "g3", "as", "imp"}
		st.DemonID = "imp"
		st.BMR = &BMRState{}
		st.SnV = &SnVState{}
		st.NightActions = []NightAction{
			{UserID: "imp", RoleID: "imp", Order: 1, ActionType: "select_one"},
			{UserID: "as", RoleID: "assassin", Order: 2, ActionType: "select_one"},
		}

		e1, _, _ := HandleCommand(st, regCmd(st.RoomID, "imp", "ability.use", map[string]string{"targets": `["rk"]`}))
		applyEventsToState(&st, e1)
		e2, _, _ := HandleCommand(st, regCmd(st.RoomID, "as", "ability.use", map[string]string{"targets": `["b"]`}))
		applyEventsToState(&st, e2)
		if !st.AwaitingRavenkeeper || st.AwaitingBarberSwap {
			t.Fatalf("expected Ravenkeeper first, got rk=%v barber=%v", st.AwaitingRavenkeeper, st.AwaitingBarberSwap)
		}

		// Ravenkeeper completes -> chains into Barber swap!
		e3, _, err := HandleCommand(st, regCmd(st.RoomID, "rk", "ability.use", map[string]string{"targets": `["imp"]`}))
		if err != nil {
			t.Fatal(err)
		}
		applyEventsToState(&st, e3)
		if st.AwaitingRavenkeeper || !st.AwaitingBarberSwap || st.Phase != PhaseNight {
			t.Fatalf("expected chain to Barber swap, got rk=%v barber=%v phase=%s", st.AwaitingRavenkeeper, st.AwaitingBarberSwap, st.Phase)
		}

		// Demon completes Barber swap -> dawns with BOTH [1,2]!
		e4, _, err := HandleCommand(st, regCmd(st.RoomID, "imp", "ability.use", map[string]string{"targets": `["g3","as"]`}))
		if err != nil {
			t.Fatal(err)
		}
		dayDeaths := ""
		for _, ev := range e4 {
			if ev.EventType == "phase.day" {
				var pl map[string]string
				_ = json.Unmarshal(ev.Payload, &pl)
				dayDeaths = pl["night_deaths"]
			}
		}
		applyEventsToState(&st, e4)
		if st.Phase != PhaseDay || dayDeaths != "[1,2]" || st.Players["g3"].TrueRole != "assassin" || st.Players["as"].TrueRole != "savant" {
			t.Fatalf("expected clean dawn with [1,2] and swapped roles, phase=%s dayDeaths=%q g3=%s as=%s", st.Phase, dayDeaths, st.Players["g3"].TrueRole, st.Players["as"].TrueRole)
		}
	})
}

func TestM05_MastermindExtraDaySurvivedGoodExecutionEvilWins(t *testing.T) {
	st := NewState("m05-mm-da")
	st.Edition = "bmr"
	st.Phase = PhaseDay
	st.DayCount = 2
	st.OwnerID = "p1"
	st.Players["p1"] = Player{UserID: "p1", SeatNumber: 1, Role: "gossip", TrueRole: "gossip", Team: "good", Alive: true}
	st.Players["p2"] = Player{UserID: "p2", SeatNumber: 2, Role: "gambler", TrueRole: "gambler", Team: "good", Alive: true}
	st.Players["p3"] = Player{UserID: "p3", SeatNumber: 3, Role: "devilsadvocate", TrueRole: "devilsadvocate", Team: "evil", Alive: true}
	st.Players["p4"] = Player{UserID: "p4", SeatNumber: 4, Role: "mastermind", TrueRole: "mastermind", Team: "evil", Alive: true}
	st.Players["p5"] = Player{UserID: "p5", SeatNumber: 5, Role: "po", TrueRole: "po", Team: "evil", Alive: false}
	st.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
	st.DemonID = "p5"
	st.BMR = &BMRState{
		MastermindDayActive: true,
		MastermindTriggered: true,
		MastermindExtraDay:  2,
		DAProtectedID:       "p1",
	}
	st.OnTheBlock = &OnTheBlockInfo{UserID: "p1", SeatNumber: 1, VotesFor: 3}

	evs, _, err := HandleCommand(st, regCmd(st.RoomID, "p1", "advance_phase", map[string]string{"phase": "night"}))
	if err != nil {
		t.Fatal(err)
	}
	applyEventsToState(&st, evs)
	if !st.Players["p1"].Alive {
		t.Fatal("expected DA-protected p1 to survive execution")
	}
	if st.Phase != PhaseEnded || st.Winner != "evil" {
		t.Fatalf("M-05 failed: executing a Good player (even if survived via DA) on Mastermind extra day MUST give Evil the win! phase=%s winner=%s reason=%q", st.Phase, st.Winner, st.WinReason)
	}
}

func TestM06_CannibalPoisonedByEvilDoesNotLeakPoisoning(t *testing.T) {
	st := NewState("m06-cannibal")
	st.Edition = "cf"
	st.Phase = PhaseNight
	st.NightCount = 2
	st.Players["can"] = Player{UserID: "can", SeatNumber: 1, Role: "cannibal", TrueRole: "cannibal", Team: "good", Alive: true}
	st.Players["g2"] = Player{UserID: "g2", SeatNumber: 2, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	st.Players["wid"] = Player{UserID: "wid", SeatNumber: 3, Role: "widow", TrueRole: "widow", Team: "evil", Alive: false}
	st.Players["imp"] = Player{UserID: "imp", SeatNumber: 4, Role: "imp", TrueRole: "imp", Team: "evil", Alive: true}
	st.SeatOrder = []string{"can", "g2", "wid", "imp"}
	st.DemonID = "imp"
	st.Exp = &ExpState{CannibalLastExecID: "wid", CannibalLastExecRole: "widow", CannibalPoisoned: true}

	msg := buildCannibalNightInfo(st, "can", "widow", true)
	if msg == "" {
		t.Fatal("M-06 failed: poisoned Cannibal should receive plausible false info")
	}
	if strings.Contains(msg, "邪恶气息") || strings.Contains(msg, "异常指数") || strings.Contains(msg, "中毒") || strings.Contains(msg, "寡妇") {
		t.Fatalf("M-06 failed: poisoned Cannibal message leaked evil/poisoning: %q", msg)
	}
}
