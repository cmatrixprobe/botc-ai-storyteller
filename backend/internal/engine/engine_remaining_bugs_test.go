package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// TB-02: 3人局（镇长 + 清醒士兵 + 小恶魔）小恶魔攻击镇长，弹刀到清醒士兵必须被士兵免疫吸收，形成平安夜。
func TestTB02_MayorBounceToSoberSoldierProducesSafeNight(t *testing.T) {
	state := NewState("room-tb02-soldier")
	state.Edition = string(game.EditionTroubleBrewing)
	state.Phase = PhaseNight
	state.DayCount = 2
	state.DemonID = "imp"
	state.SeatOrder = []string{"imp", "mayor", "soldier"}
	state.Players["imp"] = Player{UserID: "imp", Name: "Imp", Role: "imp", TrueRole: "imp", Alive: true, SeatNumber: 1, Team: "evil"}
	state.Players["mayor"] = Player{UserID: "mayor", Name: "Mayor", Role: "mayor", TrueRole: "mayor", Alive: true, SeatNumber: 2, Team: "good"}
	state.Players["soldier"] = Player{UserID: "soldier", Name: "Soldier", Role: "soldier", TrueRole: "soldier", Alive: true, SeatNumber: 3, Team: "good"}
	state.NightActions = []NightAction{{
		UserID:     "imp",
		RoleID:     "imp",
		Completed:  true,
		TargetIDs:  []string{"mayor"},
		ActionType: "select_one",
	}}

	// 即使 Judge 指定弹给清醒士兵，也必须由士兵免疫吸收而不是杀死士兵或杀回镇长
	events := resolveNightWithJudge(state, types.CommandEnvelope{
		CommandID:   "cmd-tb02-1",
		ActorUserID: "imp",
		RoomID:      state.RoomID,
	}, &dmMayorOverrideJudge{bounceTarget: "soldier"})

	if hasTestEventType(events, "player.died") {
		t.Fatalf("expected peaceful night when mayor bounce hits sober soldier, got events: %+v", events)
	}
}

// TB-02: 镇长弹刀若落到僧侣保护的目标上，也必须被保护吸收，不发 player.died。
func TestTB02_MayorBounceToMonkProtectedTargetProducesSafeNight(t *testing.T) {
	state := NewState("room-tb02-monk")
	state.Edition = string(game.EditionTroubleBrewing)
	state.Phase = PhaseNight
	state.DayCount = 2
	state.DemonID = "imp"
	state.SeatOrder = []string{"imp", "mayor", "monk", "chef"}
	state.Players["imp"] = Player{UserID: "imp", Name: "Imp", Role: "imp", TrueRole: "imp", Alive: true, SeatNumber: 1, Team: "evil"}
	state.Players["mayor"] = Player{UserID: "mayor", Name: "Mayor", Role: "mayor", TrueRole: "mayor", Alive: true, SeatNumber: 2, Team: "good"}
	state.Players["monk"] = Player{UserID: "monk", Name: "Monk", Role: "monk", TrueRole: "monk", Alive: true, SeatNumber: 3, Team: "good"}
	state.Players["chef"] = Player{UserID: "chef", Name: "Chef", Role: "chef", TrueRole: "chef", Alive: true, SeatNumber: 4, Team: "good"}
	state.NightActions = []NightAction{
		{
			UserID:     "monk",
			RoleID:     "monk",
			Completed:  true,
			TargetIDs:  []string{"chef"},
			ActionType: "select_one",
		},
		{
			UserID:     "imp",
			RoleID:     "imp",
			Completed:  true,
			TargetIDs:  []string{"mayor"},
			ActionType: "select_one",
		},
	}

	events := resolveNightWithJudge(state, types.CommandEnvelope{
		CommandID:   "cmd-tb02-2",
		ActorUserID: "imp",
		RoomID:      state.RoomID,
	}, &dmMayorOverrideJudge{bounceTarget: "chef"})

	if hasTestEventType(events, "player.died") {
		t.Fatalf("expected peaceful night when mayor bounce hits monk-protected target, got events: %+v", events)
	}
}

// TB-04: 小恶魔自杀传刀给唯一爪牙投毒者时，投毒者失去 poisoner 角色，当晚施加的毒必须立即回滚。
func TestTB04_ImpStarpassToPoisonerRollsBackPoison(t *testing.T) {
	state := NewState("room-tb04")
	state.Edition = string(game.EditionTroubleBrewing)
	state.Phase = PhaseNight
	state.DayCount = 2
	state.DemonID = "imp"
	state.MinionIDs = []string{"poisoner"}
	state.SeatOrder = []string{"imp", "poisoner", "empath", "chef", "washerwoman"}
	state.Players["imp"] = Player{UserID: "imp", Name: "Imp", Role: "imp", TrueRole: "imp", Alive: true, SeatNumber: 1, Team: "evil"}
	state.Players["poisoner"] = Player{UserID: "poisoner", Name: "Poisoner", Role: "poisoner", TrueRole: "poisoner", Alive: true, SeatNumber: 2, Team: "evil"}
	state.Players["empath"] = Player{UserID: "empath", Name: "Empath", Role: "empath", TrueRole: "empath", Alive: true, SeatNumber: 3, Team: "good"}
	state.Players["chef"] = Player{UserID: "chef", Name: "Chef", Role: "chef", TrueRole: "chef", Alive: true, SeatNumber: 4, Team: "good"}
	state.Players["washerwoman"] = Player{UserID: "washerwoman", Name: "Washerwoman", Role: "washerwoman", TrueRole: "washerwoman", Alive: true, SeatNumber: 5, Team: "good"}
	state.NightActions = []NightAction{
		{
			UserID:     "poisoner",
			RoleID:     "poisoner",
			Completed:  true,
			TargetIDs:  []string{"empath"},
			ActionType: "select_one",
		},
		{
			UserID:     "imp",
			RoleID:     "imp",
			Completed:  true,
			TargetIDs:  []string{"imp"},
			ActionType: "select_one",
		},
	}

	events := resolveNight(state, types.CommandEnvelope{
		CommandID:   "cmd-tb04",
		ActorUserID: "imp",
		RoomID:      state.RoomID,
	})

	if !hasTestEventType(events, "demon.changed") {
		t.Fatalf("expected demon.changed on imp starpass, got %+v", events)
	}
	if !hasTestEventType(events, "poison.rollback") {
		t.Fatalf("expected poison.rollback when poisoner becomes imp via starpass, got %+v", events)
	}

	stateCopy := state.Copy()
	applyResolveEffects(&stateCopy, events)
	if stateCopy.Players["empath"].IsPoisoned {
		t.Fatalf("expected empath poison to be cleared after poisoner became imp")
	}
}

// TB-05: 5 人男爵局唯一镇民是洗衣妇（其余为外来者+邪恶）时，首夜应明确收到“没有其他镇民”而非静默失败。
func TestTB05_WasherwomanSoleTownsfolkIn5PlayerBaronGameGetsExplicitInfo(t *testing.T) {
	state := NewState("room-tb05")
	state.Edition = string(game.EditionTroubleBrewing)
	state.Phase = PhaseFirstNight
	state.DayCount = 1
	state.DemonID = "imp"
	state.MinionIDs = []string{"baron"}
	state.SeatOrder = []string{"ww", "butler", "saint", "baron", "imp"}
	state.Players["ww"] = Player{UserID: "ww", Name: "WW", Role: "washerwoman", TrueRole: "washerwoman", Alive: true, SeatNumber: 1, Team: "good"}
	state.Players["butler"] = Player{UserID: "butler", Name: "Butler", Role: "butler", TrueRole: "butler", Alive: true, SeatNumber: 2, Team: "good"}
	state.Players["saint"] = Player{UserID: "saint", Name: "Saint", Role: "saint", TrueRole: "saint", Alive: true, SeatNumber: 3, Team: "good"}
	state.Players["baron"] = Player{UserID: "baron", Name: "Baron", Role: "baron", TrueRole: "baron", Alive: true, SeatNumber: 4, Team: "evil"}
	state.Players["imp"] = Player{UserID: "imp", Name: "Imp", Role: "imp", TrueRole: "imp", Alive: true, SeatNumber: 5, Team: "evil"}
	state.NightActions = []NightAction{{
		UserID:     "ww",
		RoleID:     "washerwoman",
		Completed:  true,
		ActionType: "none",
	}}

	events := distributeNightInfo(state, types.CommandEnvelope{
		CommandID:   "cmd-tb05",
		ActorUserID: "system",
		RoomID:      state.RoomID,
	})

	found := false
	for _, ev := range events {
		if ev.EventType == "night.info" {
			var p map[string]string
			_ = json.Unmarshal(ev.Payload, &p)
			if p["user_id"] == "ww" {
				found = true
				if !strings.Contains(p["message"], "没有其他镇民") {
					t.Fatalf("expected explicit no-other-townsfolk message, got: %q", p["message"])
				}
				if !strings.Contains(p["content"], `"no_townsfolk":true`) {
					t.Fatalf("expected no_townsfolk content flag, got: %s", p["content"])
				}
			}
		}
	}
	if !found {
		t.Fatalf("expected night.info event for sole washerwoman, got %+v", events)
	}
}

// TB-07: 死亡玩家和 DM 不能发动猎手开枪。
func TestTB07_SlayerShotRejectsDeadPlayerAndDM(t *testing.T) {
	state := NewState("room-tb07")
	state.Edition = string(game.EditionTroubleBrewing)
	state.Phase = PhaseDay
	state.DayCount = 1
	state.DemonID = "imp"
	state.Players["dm"] = Player{UserID: "dm", Name: "DM", IsDM: true, Alive: true}
	state.Players["dead_slayer"] = Player{UserID: "dead_slayer", Name: "DeadSlayer", Role: "slayer", TrueRole: "slayer", Alive: false, SeatNumber: 1, Team: "good"}
	state.Players["imp"] = Player{UserID: "imp", Name: "Imp", Role: "imp", TrueRole: "imp", Alive: true, SeatNumber: 2, Team: "evil"}

	payload, _ := json.Marshal(map[string]string{"target_user_id": "imp"})

	if _, _, err := handleSlayerShot(state, types.CommandEnvelope{
		CommandID:   "cmd-dead-slayer",
		RoomID:      state.RoomID,
		ActorUserID: "dead_slayer",
		Type:        "slayer_shot",
		Payload:     payload,
	}); err == nil {
		t.Fatal("expected dead player slayer_shot to be rejected")
	}

	if _, _, err := handleSlayerShot(state, types.CommandEnvelope{
		CommandID:   "cmd-dm-slayer",
		RoomID:      state.RoomID,
		ActorUserID: "dm",
		Type:        "slayer_shot",
		Payload:     payload,
	}); err == nil {
		t.Fatal("expected DM slayer_shot to be rejected")
	}
}

// TB-08: 投毒者毒死去的间谍后，间谍失效，送葬者查验当晚被处决的间谍应看到其真实身份（间谍）而非误判。
func TestTB08_PoisonerPoisonsDeadSpyPreventsMisregistration(t *testing.T) {
	state := NewState("room-tb08")
	state.Edition = string(game.EditionTroubleBrewing)
	state.Phase = PhaseNight
	state.DayCount = 2
	state.DemonID = "imp"
	state.MinionIDs = []string{"poisoner", "spy"}
	state.ExecutedToday = "spy"
	state.SeatOrder = []string{"imp", "poisoner", "spy", "undertaker", "chef"}
	state.Players["imp"] = Player{UserID: "imp", Name: "Imp", Role: "imp", TrueRole: "imp", Alive: true, SeatNumber: 1, Team: "evil"}
	state.Players["poisoner"] = Player{UserID: "poisoner", Name: "Poisoner", Role: "poisoner", TrueRole: "poisoner", Alive: true, SeatNumber: 2, Team: "evil"}
	state.Players["spy"] = Player{UserID: "spy", Name: "Spy", Role: "spy", TrueRole: "spy", Alive: false, SeatNumber: 3, Team: "evil"}
	state.Players["undertaker"] = Player{UserID: "undertaker", Name: "Undertaker", Role: "undertaker", TrueRole: "undertaker", Alive: true, SeatNumber: 4, Team: "good"}
	state.Players["chef"] = Player{UserID: "chef", Name: "Chef", Role: "chef", TrueRole: "chef", Alive: true, SeatNumber: 5, Team: "good"}
	state.NightActions = []NightAction{
		{
			UserID:     "poisoner",
			RoleID:     "poisoner",
			Completed:  true,
			TargetIDs:  []string{"spy"},
			ActionType: "select_one",
		},
		{
			UserID:     "undertaker",
			RoleID:     "undertaker",
			Completed:  true,
			ActionType: "none",
		},
	}

	resolveEvents := resolveNight(state, types.CommandEnvelope{
		CommandID:   "cmd-tb08",
		ActorUserID: "system",
		RoomID:      state.RoomID,
	})
	if !hasTestEventType(resolveEvents, "player.poisoned") {
		t.Fatalf("expected player.poisoned on dead spy, got %+v", resolveEvents)
	}

	stateCopy := state.Copy()
	applyResolveEffects(&stateCopy, resolveEvents)
	if !stateCopy.Players["spy"].IsPoisoned {
		t.Fatal("expected dead spy to become poisoned")
	}

	// 验证送葬者查看当晚处决的被毒间谍时，不触发间谍误判，直接看到真实身份 spy
	infoEvents := distributeNightInfo(stateCopy, types.CommandEnvelope{
		CommandID:   "cmd-tb08-info",
		ActorUserID: "system",
		RoomID:      state.RoomID,
	})
	foundUndertaker := false
	for _, ev := range infoEvents {
		if ev.EventType == "night.info" {
			var p map[string]string
			_ = json.Unmarshal(ev.Payload, &p)
			if p["user_id"] == "undertaker" {
				foundUndertaker = true
				if !strings.Contains(p["content"], `"role":"spy"`) {
					t.Fatalf("expected undertaker to see poisoned dead spy's true role 'spy', got content=%s msg=%s", p["content"], p["message"])
				}
			}
		}
	}
	if !foundUndertaker {
		t.Fatalf("expected night.info for undertaker, got %+v", infoEvents)
	}
}

// P2-1: 哲学家获得跨剧本角色（如 BMR 赌徒）或食人族继承跨剧本角色时，detectPresentEditions 必须识别对应剧本。
func TestP2_1_DetectPresentEditionsIncludesPhilosopherAndCannibalRoles(t *testing.T) {
	// 场景1：SnV 剧本场上哲学家获得了 BMR 的赌徒（gambler）
	snvState := NewState("room-p2-1-philo")
	snvState.Edition = string(game.EditionSectsAndViolet)
	snvState.Phase = PhaseNight
	snvState.DayCount = 2
	snvState.DemonID = "fanggu"
	snvState.SeatOrder = []string{"fanggu", "philo", "clockmaker", "artist", "savant"}
	snvState.Players["fanggu"] = Player{UserID: "fanggu", Name: "FangGu", Role: "fanggu", TrueRole: "fanggu", Alive: true, SeatNumber: 1, Team: "evil"}
	snvState.Players["philo"] = Player{UserID: "philo", Name: "Philo", Role: "philosopher", TrueRole: "philosopher", Alive: true, SeatNumber: 2, Team: "good"}
	snvState.Players["clockmaker"] = Player{UserID: "clockmaker", Name: "CM", Role: "clockmaker", TrueRole: "clockmaker", Alive: true, SeatNumber: 3, Team: "good"}
	snvState.Players["artist"] = Player{UserID: "artist", Name: "Artist", Role: "artist", TrueRole: "artist", Alive: true, SeatNumber: 4, Team: "good"}
	snvState.Players["savant"] = Player{UserID: "savant", Name: "Savant", Role: "savant", TrueRole: "savant", Alive: true, SeatNumber: 5, Team: "good"}
	snvState.SnV = &SnVState{
		PhilosopherUsed:        true,
		PhilosopherID:          "philo",
		PhilosopherAbilityRole: "gambler",
	}

	_, hasBMR, hasSnV := detectPresentEditions(snvState)
	if !hasBMR || !hasSnV {
		t.Fatalf("expected detectPresentEditions to detect BMR + SnV for philosopher->gambler, got hasBMR=%v hasSnV=%v", hasBMR, hasSnV)
	}
	if !isMixedEditionBoard(snvState) {
		t.Fatal("expected SnV board with philosopher->gambler to be treated as mixed-edition")
	}

	// 场景2：TB 剧本场上食人族继承了 BMR 赌徒
	expState := NewState("room-p2-1-cannibal")
	expState.Edition = string(game.EditionTroubleBrewing)
	expState.Players["cannibal"] = Player{UserID: "cannibal", Name: "Cannibal", Role: "cannibal", TrueRole: "cannibal", Alive: true, SeatNumber: 1, Team: "good"}
	expState.Players["imp"] = Player{UserID: "imp", Name: "Imp", Role: "imp", TrueRole: "imp", Alive: true, SeatNumber: 2, Team: "evil"}
	expState.Exp = &ExpState{
		CannibalLastExecRole: "gambler",
	}
	hasTB, hasBMR2, _ := detectPresentEditions(expState)
	if !hasTB || !hasBMR2 {
		t.Fatalf("expected detectPresentEditions to detect TB+BMR for cannibal->gambler, got hasTB=%v hasBMR=%v", hasTB, hasBMR2)
	}
}

func reduceTestEvents(s *State, events []types.Event) {
	for _, ev := range events {
		var payload map[string]string
		_ = json.Unmarshal(ev.Payload, &payload)
		s.Reduce(EventPayload{
			Type:    ev.EventType,
			Seq:     ev.Seq,
			Payload: payload,
		})
	}
}

// P2-2: 真人说书人模式下（TB）小恶魔击杀守鸦人时，handleDMResolveNight 必须暂停发 ravenkeeper.pending 而不直接 phase.day。
func TestP2_2_HumanDMResolveNightPausesForRavenkeeperSecondPhase(t *testing.T) {
	state := NewState("room-p2-2-rk")
	state.Edition = string(game.EditionTroubleBrewing)
	state.Phase = PhaseNight
	state.SubPhase = SubPhaseNightRuling
	state.DayCount = 2
	state.DemonID = "imp"
	state.SeatOrder = []string{"imp", "rk", "chef", "empath", "monk"}
	state.Players["dm-1"] = Player{UserID: "dm-1", Name: "DM", IsDM: true, Alive: true}
	state.Players["imp"] = Player{UserID: "imp", Name: "Imp", Role: "imp", TrueRole: "imp", Alive: true, SeatNumber: 1, Team: "evil"}
	state.Players["rk"] = Player{UserID: "rk", Name: "RK", Role: "ravenkeeper", TrueRole: "ravenkeeper", Alive: true, SeatNumber: 2, Team: "good"}
	state.Players["chef"] = Player{UserID: "chef", Name: "Chef", Role: "chef", TrueRole: "chef", Alive: true, SeatNumber: 3, Team: "good"}
	state.Players["empath"] = Player{UserID: "empath", Name: "Empath", Role: "empath", TrueRole: "empath", Alive: true, SeatNumber: 4, Team: "good"}
	state.Players["monk"] = Player{UserID: "monk", Name: "Monk", Role: "monk", TrueRole: "monk", Alive: true, SeatNumber: 5, Team: "good"}
	state.NightActions = []NightAction{{
		UserID:     "imp",
		RoleID:     "imp",
		Completed:  true,
		TargetIDs:  []string{"rk"},
		ActionType: "select_one",
	}}
	state.PendingRuling = &NightRulingDraft{NightNumber: 2}

	events, res, err := handleDMResolveNight(state, types.CommandEnvelope{
		CommandID:   "cmd-dm-rk",
		RoomID:      state.RoomID,
		ActorUserID: "dm-1",
		Type:        "dm_resolve_night",
		Payload:     json.RawMessage(`{}`),
	})
	if err != nil || res == nil || res.Status != "accepted" {
		t.Fatalf("expected accepted dm_resolve_night, err=%v res=%+v", err, res)
	}
	if !hasTestEventType(events, "ravenkeeper.pending") {
		t.Fatalf("expected ravenkeeper.pending in human DM mode, got %+v", events)
	}
	if hasTestEventType(events, "phase.day") {
		t.Fatalf("did not expect phase.day while ravenkeeper second-phase wake is pending, got %+v", events)
	}

	// 验证 reduce 清理 PendingRuling 和 SubPhaseNightRuling，避免 DM 重复提交
	reduced := state.Copy()
	reduceTestEvents(&reduced, events)
	if !reduced.AwaitingRavenkeeper || reduced.RavenkeeperPendingID != "rk" {
		t.Fatalf("expected AwaitingRavenkeeper=true for rk, got %v / %s", reduced.AwaitingRavenkeeper, reduced.RavenkeeperPendingID)
	}
	if reduced.PendingRuling != nil || reduced.SubPhase == SubPhaseNightRuling {
		t.Fatalf("expected PendingRuling cleared and SubPhase left SubPhaseNightRuling, got pending=%v subphase=%s", reduced.PendingRuling, reduced.SubPhase)
	}
}

// P2-2: 真人说书人模式下（SnV）恶魔击杀理发师时，handleDMResolveNight 必须暂停发 barber_swap.pending 而不直接 phase.day。
func TestP2_2_HumanDMResolveNightPausesForBarberSwapSecondPhase(t *testing.T) {
	state := NewState("room-p2-2-barber")
	state.Edition = string(game.EditionSectsAndViolet)
	state.Phase = PhaseNight
	state.SubPhase = SubPhaseNightRuling
	state.DayCount = 2
	state.DemonID = "vortox"
	state.SeatOrder = []string{"vortox", "barber", "clockmaker", "artist", "savant"}
	state.Players["dm-1"] = Player{UserID: "dm-1", Name: "DM", IsDM: true, Alive: true}
	state.Players["vortox"] = Player{UserID: "vortox", Name: "Vortox", Role: "vortox", TrueRole: "vortox", Alive: true, SeatNumber: 1, Team: "evil"}
	state.Players["barber"] = Player{UserID: "barber", Name: "Barber", Role: "barber", TrueRole: "barber", Alive: true, SeatNumber: 2, Team: "good"}
	state.Players["clockmaker"] = Player{UserID: "clockmaker", Name: "CM", Role: "clockmaker", TrueRole: "clockmaker", Alive: true, SeatNumber: 3, Team: "good"}
	state.Players["artist"] = Player{UserID: "artist", Name: "Artist", Role: "artist", TrueRole: "artist", Alive: true, SeatNumber: 4, Team: "good"}
	state.Players["savant"] = Player{UserID: "savant", Name: "Savant", Role: "savant", TrueRole: "savant", Alive: true, SeatNumber: 5, Team: "good"}
	state.NightActions = []NightAction{{
		UserID:     "vortox",
		RoleID:     "vortox",
		Completed:  true,
		TargetIDs:  []string{"barber"},
		ActionType: "select_one",
	}}
	state.PendingRuling = &NightRulingDraft{NightNumber: 2}

	events, res, err := handleDMResolveNight(state, types.CommandEnvelope{
		CommandID:   "cmd-dm-barber",
		RoomID:      state.RoomID,
		ActorUserID: "dm-1",
		Type:        "dm_resolve_night",
		Payload:     json.RawMessage(`{}`),
	})
	if err != nil || res == nil || res.Status != "accepted" {
		t.Fatalf("expected accepted dm_resolve_night, err=%v res=%+v", err, res)
	}
	if !hasTestEventType(events, "barber_swap.pending") {
		t.Fatalf("expected barber_swap.pending in human DM mode, got %+v", events)
	}
	if hasTestEventType(events, "phase.day") {
		t.Fatalf("did not expect phase.day while barber_swap second-phase wake is pending, got %+v", events)
	}

	reduced := state.Copy()
	reduceTestEvents(&reduced, events)
	if !reduced.AwaitingBarberSwap || reduced.BarberSwapDemonID != "vortox" {
		t.Fatalf("expected AwaitingBarberSwap=true for vortox, got %v / %s", reduced.AwaitingBarberSwap, reduced.BarberSwapDemonID)
	}
	if reduced.PendingRuling != nil || reduced.SubPhase == SubPhaseNightRuling {
		t.Fatalf("expected PendingRuling cleared and SubPhase left SubPhaseNightRuling, got pending=%v subphase=%s", reduced.PendingRuling, reduced.SubPhase)
	}
}
