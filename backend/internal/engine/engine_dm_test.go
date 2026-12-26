package engine

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestHumanStorytellerClaimManualNightRulingAndGrimoireOverride(t *testing.T) {
	state := NewState("482915")
	state.OwnerID = "dm-user"
	state.SeatOrder = []string{"dm-user", "p1", "p2", "p3", "p4", "p5"}
	state.Players["dm-user"] = Player{UserID: "dm-user", Name: "房主", SeatNumber: 1, Alive: true}
	state.Players["p1"] = Player{UserID: "p1", Name: "甲", SeatNumber: 2, Alive: true, Team: "evil", TrueRole: "imp", Role: "imp"}
	state.Players["p2"] = Player{UserID: "p2", Name: "乙", SeatNumber: 3, Alive: true, Team: "good", TrueRole: "mayor", Role: "mayor"}
	state.Players["p3"] = Player{UserID: "p3", Name: "丙", SeatNumber: 4, Alive: true, Team: "good", TrueRole: "drunk", Role: "empath"}
	state.Players["p4"] = Player{UserID: "p4", Name: "丁", SeatNumber: 5, Alive: true, Team: "good", TrueRole: "chef", Role: "chef"}
	state.Players["p5"] = Player{UserID: "p5", Name: "戊", SeatNumber: 6, Alive: true, Team: "evil", TrueRole: "poisoner", Role: "poisoner"}
	state.DemonID = "p1"

	// 1. Claim DM in lobby vacates seat and removes from SeatOrder
	evs, _, err := HandleCommand(state, types.CommandEnvelope{
		CommandID:   "dm-1",
		RoomID:      state.RoomID,
		Type:        "claim_dm",
		ActorUserID: "dm-user",
	})
	if err != nil {
		t.Fatalf("claim_dm failed: %v", err)
	}
	applyEventsToState(&state, evs)
	if !state.Players["dm-user"].IsDM || state.Players["dm-user"].SeatNumber != 0 {
		t.Fatalf("expected dm-user to be DM with seat 0, got %+v", state.Players["dm-user"])
	}

	// 2. Night 2: Imp attacks Mayor, Drunk-Empath acts -> engine pauses at SubPhaseNightRuling instead of auto-dawn!
	state.Phase = PhaseNight
	state.NightCount = 2
	state.NightActions = []NightAction{
		{UserID: "p1", RoleID: "imp", Order: 24, ActionType: "select_one", Completed: true, TargetIDs: []string{"p2"}},
		{UserID: "p3", RoleID: "empath", Order: 53, ActionType: "info", Completed: false},
	}
	evs, _, err = HandleCommand(state, types.CommandEnvelope{
		CommandID:   "night-last",
		RoomID:      state.RoomID,
		Type:        "ability.use",
		ActorUserID: "p3",
		Payload:     []byte(`{"targets":"[]"}`),
	})
	if err != nil {
		t.Fatalf("ability.use failed: %v", err)
	}
	applyEventsToState(&state, evs)
	if state.SubPhase != SubPhaseNightRuling || state.PendingRuling == nil {
		t.Fatalf("expected pause at night_ruling with draft, got subPhase=%s pending=%+v", state.SubPhase, state.PendingRuling)
	}
	if !state.PendingRuling.MayorAttacked || len(state.PendingRuling.InfoDrafts) != 1 {
		t.Fatalf("expected MayorAttacked=true and 1 info draft, got %+v", state.PendingRuling)
	}

	// 3. Normal player cannot resolve DM ruling
	if _, _, err := HandleCommand(state, types.CommandEnvelope{
		CommandID:   "bad-resolve",
		RoomID:      state.RoomID,
		Type:        "dm_resolve_night",
		ActorUserID: "p1",
	}); err == nil {
		t.Fatal("expected non-DM dm_resolve_night to be rejected")
	}

	// 4. DM manually bounces Mayor kill to p4 and sends custom fake info to Drunk-Empath p3!
	resolvePayload, _ := json.Marshal(map[string]interface{}{
		"mayor_bounce_target": "p4",
		"info_overrides": map[string]interface{}{
			"p3": map[string]interface{}{
				"message":  "你得知：你存活的邻居中有 2 个邪恶玩家",
				"is_false": true,
			},
		},
	})
	evs, _, err = HandleCommand(state, types.CommandEnvelope{
		CommandID:   "dm-resolve",
		RoomID:      state.RoomID,
		Type:        "dm_resolve_night",
		ActorUserID: "dm-user",
		Payload:     resolvePayload,
	})
	if err != nil {
		t.Fatalf("dm_resolve_night failed: %v", err)
	}
	applyEventsToState(&state, evs)
	if state.Phase != PhaseDay {
		t.Fatalf("expected PhaseDay after dm_resolve_night, got %s", state.Phase)
	}
	if state.Players["p4"].Alive {
		t.Fatal("expected DM mayor bounce target p4 to die")
	}
	if !state.Players["p2"].Alive {
		t.Fatal("expected Mayor p2 to stay alive after bounce")
	}
	if state.Players["p3"].NightInfo["message"] != "你得知：你存活的邻居中有 2 个邪恶玩家" {
		t.Fatalf("expected custom DM fake info for p3, got %+v", state.Players["p3"].NightInfo)
	}

	// 5. DM manually revives p4 and poisons p2
	evs, _, err = HandleCommand(state, types.CommandEnvelope{
		CommandID:   "dm-revive",
		RoomID:      state.RoomID,
		Type:        "dm_override_player",
		ActorUserID: "dm-user",
		Payload:     []byte(`{"user_id":"p4","alive":"true","is_poisoned":"true","add_reminder":"疯魔"}`),
	})
	if err != nil {
		t.Fatalf("dm_override_player failed: %v", err)
	}
	applyEventsToState(&state, evs)
	if !state.Players["p4"].Alive || !state.Players["p4"].IsPoisoned {
		t.Fatalf("expected p4 revived and poisoned, got %+v", state.Players["p4"])
	}
}

func TestHumanDMNightRulingDraftForSnVAndBMR(t *testing.T) {
	// 1. SnV with Clockmaker + Vortox: Human DM should see editable InfoDraft with Vortox warning
	snvState := NewState("snv-dm")
	snvState.Edition = "snv"
	snvState.Phase = PhaseFirstNight
	snvState.NightCount = 1
	snvState.Players["dm1"] = Player{UserID: "dm1", Name: "说书人", IsDM: true, Alive: true}
	snvState.Players["p1"] = Player{UserID: "p1", Name: "小染", SeatNumber: 1, Role: "clockmaker", TrueRole: "clockmaker", Team: "good", Alive: true}
	snvState.Players["p2"] = Player{UserID: "p2", Name: "二号", SeatNumber: 2, Role: "vortox", TrueRole: "vortox", Team: "evil", Alive: true}
	snvState.Players["p3"] = Player{UserID: "p3", Name: "三号", SeatNumber: 3, Role: "witch", TrueRole: "witch", Team: "evil", Alive: true}
	snvState.Players["p4"] = Player{UserID: "p4", Name: "四号", SeatNumber: 4, Role: "artist", TrueRole: "artist", Team: "good", Alive: true}
	snvState.Players["p5"] = Player{UserID: "p5", Name: "五号", SeatNumber: 5, Role: "savant", TrueRole: "savant", Team: "good", Alive: true}
	snvState.SeatOrder = []string{"p1", "p2", "p3", "p4", "p5"}
	snvState.DemonID = "p2"
	snvState.MinionIDs = []string{"p3"}
	snvState.NightActions = []NightAction{
		{UserID: "p1", RoleID: "clockmaker", Order: 40, Completed: true},
	}

	draft := buildNightRulingDraft(snvState, types.CommandEnvelope{RoomID: "snv-dm", CommandID: "c1"}, nil)
	if len(draft.InfoDrafts) == 0 {
		t.Fatalf("expected SnV Human DM draft to contain Clockmaker InfoDraft, got 0")
	}
	if draft.InfoDrafts[0].UserID != "p1" || draft.InfoDrafts[0].RoleID != "clockmaker" {
		t.Fatalf("unexpected SnV draft entry: %+v", draft.InfoDrafts[0])
	}
	if len(draft.InfoDrafts[0].Warnings) == 0 {
		t.Fatalf("expected Vortox warning in SnV Clockmaker draft, got none")
	}

	// Verify DM can override Clockmaker's message and resolve to Day
	snvState.SubPhase = SubPhaseNightRuling
	snvState.PendingRuling = &draft
	payload, _ := json.Marshal(map[string]interface{}{
		"info_overrides": map[string]interface{}{
			"p1": map[string]interface{}{"message": "钟表匠：恶魔与最近爪牙距离为 4 步（说书人定制）"},
		},
	})
	evs, _, err := HandleCommand(snvState, types.CommandEnvelope{
		CommandID:   "dm-snv-ok",
		RoomID:      "snv-dm",
		Type:        "dm_resolve_night",
		ActorUserID: "dm1",
		Payload:     payload,
	})
	if err != nil {
		t.Fatalf("SnV dm_resolve_night failed: %v", err)
	}
	applyEventsToState(&snvState, evs)
	if snvState.Phase != PhaseDay {
		t.Fatalf("expected PhaseDay after SnV dm_resolve_night, got %s", snvState.Phase)
	}
	if snvState.Players["p1"].NightInfo["message"] != "钟表匠：恶魔与最近爪牙距离为 4 步（说书人定制）" {
		t.Fatalf("expected overridden SnV night info, got %+v", snvState.Players["p1"].NightInfo)
	}

	// 2. BMR with Grandmother: Human DM should see Grandmother InfoDraft
	bmrState := NewState("bmr-dm")
	bmrState.Edition = "bmr"
	bmrState.Phase = PhaseFirstNight
	bmrState.NightCount = 1
	bmrState.BMR = &BMRState{GrandchildID: "p2"}
	bmrState.Players["dm1"] = Player{UserID: "dm1", Name: "说书人", IsDM: true, Alive: true}
	bmrState.Players["p1"] = Player{UserID: "p1", Name: "祖母号", SeatNumber: 1, Role: "grandmother", TrueRole: "grandmother", Team: "good", Alive: true}
	bmrState.Players["p2"] = Player{UserID: "p2", Name: "孙子号", SeatNumber: 2, Role: "sailor", TrueRole: "sailor", Team: "good", Alive: true}
	bmrState.Players["p3"] = Player{UserID: "p3", Name: "恶魔号", SeatNumber: 3, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: true}
	bmrState.SeatOrder = []string{"p1", "p2", "p3"}
	bmrState.NightActions = []NightAction{
		{UserID: "p1", RoleID: "grandmother", Order: 39, Completed: true},
	}

	bmrDraft := buildNightRulingDraft(bmrState, types.CommandEnvelope{RoomID: "bmr-dm", CommandID: "c2"}, nil)
	if len(bmrDraft.InfoDrafts) == 0 || bmrDraft.InfoDrafts[0].RoleID != "grandmother" {
		t.Fatalf("expected BMR Grandmother InfoDraft, got %+v", bmrDraft.InfoDrafts)
	}
}

func TestResetRoomForRematchAndShuffleSeats(t *testing.T) {
	state := NewState("rematch-room")
	state.OwnerID = "p1"
	state.Edition = "snv"
	state.Phase = PhaseEnded
	state.Winner = "good"
	state.WinReason = "恶魔被处决"
	state.DayCount = 3
	state.NightCount = 3
	state.SnV = &SnVState{ArtistUsed: true}
	state.Players["dm1"] = Player{UserID: "dm1", Name: "主机说书人", IsDM: true, Alive: true}
	for i := 1; i <= 5; i++ {
		uid := fmt.Sprintf("p%d", i)
		state.Players[uid] = Player{
			UserID:       uid,
			Name:         fmt.Sprintf("玩家%d", i),
			SeatNumber:   i,
			Role:         "artist",
			TrueRole:     "artist",
			Team:         "good",
			Alive:        i != 2,
			HasGhostVote: false,
			IsPoisoned:   i == 3,
			Reminders:    []string{"旧标记"},
		}
		state.SeatOrder = append(state.SeatOrder, uid)
	}

	// Non-owner player cannot reset room
	if _, _, err := HandleCommand(state, types.CommandEnvelope{
		CommandID: "bad-reset", RoomID: state.RoomID, Type: "reset_room", ActorUserID: "p2",
	}); err == nil {
		t.Fatal("expected non-owner reset_room to fail")
	}

	// Owner resets room back to lobby
	evs, _, err := HandleCommand(state, types.CommandEnvelope{
		CommandID: "ok-reset", RoomID: state.RoomID, Type: "reset_room", ActorUserID: "p1",
	})
	if err != nil {
		t.Fatalf("owner reset_room failed: %v", err)
	}
	applyEventsToState(&state, evs)
	if state.Phase != PhaseLobby || state.Winner != "" || state.DayCount != 0 || state.SnV != nil {
		t.Fatalf("room did not reset cleanly: phase=%s winner=%s day=%d snv=%v", state.Phase, state.Winner, state.DayCount, state.SnV)
	}
	if !state.Players["p2"].Alive || !state.Players["p2"].HasGhostVote || state.Players["p3"].IsPoisoned || state.Players["p1"].TrueRole != "" {
		t.Fatalf("player state did not reset cleanly: p2=%+v p3=%+v", state.Players["p2"], state.Players["p3"])
	}
	if !state.Players["dm1"].IsDM || state.Players["p1"].Name != "玩家1" {
		t.Fatalf("expected DM and player names preserved after reset")
	}

	// Shuffle seats in lobby
	shufEvs, _, err := HandleCommand(state, types.CommandEnvelope{
		CommandID: "shuf-1", RoomID: state.RoomID, Type: "shuffle_seats", ActorUserID: "dm1",
	})
	if err != nil {
		t.Fatalf("shuffle_seats failed: %v", err)
	}
	applyEventsToState(&state, shufEvs)
	seen := map[int]bool{}
	for i := 1; i <= 5; i++ {
		uid := fmt.Sprintf("p%d", i)
		sn := state.Players[uid].SeatNumber
		if sn < 1 || sn > 5 || seen[sn] {
			t.Fatalf("invalid seat assignment after shuffle: uid=%s seat=%d", uid, sn)
		}
		seen[sn] = true
	}
	if state.Players["dm1"].SeatNumber != 0 || len(state.SeatOrder) != 5 {
		t.Fatalf("expected DM unseated and 5 SeatOrder entries, got dmSeat=%d order=%v", state.Players["dm1"].SeatNumber, state.SeatOrder)
	}

	// Start Game 2 right in the same room!
	startEvs, _, err := HandleCommand(state, types.CommandEnvelope{
		CommandID:   "start-2",
		RoomID:      state.RoomID,
		Type:        "start_game",
		ActorUserID: "p1",
		Payload:     []byte(`{"edition":"tb"}`),
	})
	if err != nil {
		t.Fatalf("starting Game 2 after reset_room failed: %v", err)
	}
	applyEventsToState(&state, startEvs)
	if state.Phase != PhaseFirstNight {
		t.Fatalf("expected PhaseFirstNight for Game 2, got %s", state.Phase)
	}
}

func TestHumanDMNight1AndNight2DreamerConsistent(t *testing.T) {
	st := NewState("dm-dreamer-consistency")
	st.Edition = "snv"
	st.Phase = PhaseFirstNight
	st.NightCount = 1
	st.Players["dm1"] = Player{UserID: "dm1", Name: "说书人", IsDM: true, Alive: true}
	st.Players["p1"] = Player{UserID: "p1", Name: "筑梦师", SeatNumber: 1, Role: "dreamer", TrueRole: "dreamer", Team: "good", Alive: true}
	st.Players["p2"] = Player{UserID: "p2", Name: "钟表匠", SeatNumber: 2, Role: "clockmaker", TrueRole: "clockmaker", Team: "good", Alive: true}
	st.Players["p3"] = Player{UserID: "p3", Name: "方古", SeatNumber: 3, Role: "fanggu", TrueRole: "fanggu", Team: "evil", Alive: true}
	st.SeatOrder = []string{"p1", "p2", "p3"}
	st.DemonID = "p3"
	st.BluffRoles = []string{"artist", "savant", "sage"}
	st.SnV = &SnVState{}
	st.NightActions = []NightAction{
		{UserID: "p1", RoleID: "dreamer", Order: 1, Completed: true, TargetIDs: []string{"p2"}},
	}

	// Night 1: generate preview ruling draft for Human DM
	cmd1 := types.CommandEnvelope{CommandID: "c1", RoomID: st.RoomID, Type: "ability.use", ActorUserID: "p1"}
	pendingEv1 := buildNightRulingPendingEvent(st, cmd1, nil)
	applyEventsToState(&st, []types.Event{pendingEv1})
	if st.PendingRuling == nil || len(st.PendingRuling.InfoDrafts) == 0 {
		t.Fatal("expected Night 1 PendingRuling with Dreamer InfoDraft")
	}
	night1DraftMsg := ""
	for _, d := range st.PendingRuling.InfoDrafts {
		if d.UserID == "p1" {
			night1DraftMsg = d.SuggestedMessage
		}
	}
	if night1DraftMsg == "" {
		t.Fatal("missing Night 1 Dreamer SuggestedMessage")
	}

	// DM confirms Night 1 ruling (with no override, accepting draft)
	resolveEvs, _, err := HandleCommand(st, types.CommandEnvelope{
		CommandID: "dm-r1", RoomID: st.RoomID, Type: "dm_resolve_night", ActorUserID: "dm1",
		Payload: []byte(`{"info_overrides":{}}`),
	})
	if err != nil {
		t.Fatalf("Night 1 dm_resolve_night failed: %v", err)
	}
	night1DeliveredMsg := ""
	for _, ev := range resolveEvs {
		if ev.EventType == "night.info" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if pl["user_id"] == "p1" {
				night1DeliveredMsg = pl["message"]
			}
		}
	}
	if night1DeliveredMsg != night1DraftMsg {
		t.Fatalf("Night 1 delivered Dreamer msg (%q) != Night 1 DM draft (%q)", night1DeliveredMsg, night1DraftMsg)
	}
	applyEventsToState(&st, resolveEvs)

	// Night 2: Dreamer checks the SAME target p2 again -> DM draft MUST match Night 1 exactly!
	st.Phase = PhaseNight
	st.NightCount = 2
	st.NightActions = []NightAction{
		{UserID: "p1", RoleID: "dreamer", Order: 1, Completed: true, TargetIDs: []string{"p2"}},
	}
	draft2 := buildNightRulingDraft(st, types.CommandEnvelope{CommandID: "c2", RoomID: st.RoomID, Type: "ability.use", ActorUserID: "p1"}, nil)
	night2DraftMsg := ""
	for _, d := range draft2.InfoDrafts {
		if d.UserID == "p1" {
			night2DraftMsg = d.SuggestedMessage
		}
	}
	if night2DraftMsg != night1DraftMsg {
		t.Fatalf("Night 2 DM Dreamer draft (%q) differed from Night 1 (%q)", night2DraftMsg, night1DraftMsg)
	}
}
