// engine_prefetch.go — 全剧本 AI 说书人裁决异步预加载规划层
//
// 在阶段切换（phase.first_night / phase.night / phase.day）与关键行动提交（night.action.completed /
// nomination.resolved）瞬间，于后台受控并发预热即将用到的 LLM 平衡裁决并写入 CachingJudge：
//   - TB & 混本：首夜/后续夜酒鬼与中毒信息位、陌客/间谍误判、投毒者选定目标后即时预热、镇长弹刀方案
//   - BMR & 混本：修补匠夜死、沙巴洛斯反刍、造谣者真假判定、水手/旅店老板醉酒二选一、和平主义者免死
//   - SnV & 混本：天亮瞬间预热博学者今日两条陈述
// 所有预加载均在只读 State 副本上运行，绝不修改房间状态，也不阻塞主事件循环。
package engine

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

const (
	prefetchTimeout        = 26 * time.Second
	prefetchMaxConcurrency = 4
)

// PrefetchJudgeDecisions inspects recently emitted events and asynchronously warms predictable
// LLM Storyteller rulings across all 6 editions (TB, BMR, SnV, BC, UD, CF) in bounded concurrency.
// Safe to run in a background goroutine; operates solely on a read-only state snapshot.
func PrefetchJudgeDecisions(ctx context.Context, state State, events []types.Event, judge game.StorytellerJudge) {
	if judge == nil || len(events) == 0 || state.Phase == PhaseLobby || state.Phase == PhaseEnded {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var tasks []func(context.Context)
	addTask := func(fn func(context.Context)) {
		tasks = append(tasks, fn)
	}

	sawFirstNight := false
	sawNight := false
	sawDay := false
	sawNomResolved := false
	var completedActions []map[string]string

	for _, ev := range events {
		switch ev.EventType {
		case "phase.first_night":
			sawFirstNight = true
		case "phase.night":
			sawNight = true
		case "phase.day":
			sawDay = true
		case "nomination.resolved":
			sawNomResolved = true
		case "night.action.completed":
			var pl map[string]string
			if err := json.Unmarshal(ev.Payload, &pl); err == nil && pl["role_id"] != "" {
				completedActions = append(completedActions, pl)
			}
		}
	}

	// 1. Entering First Night (TB / Mixed): warm Drunk/Marionette/Vortox info roles & Recluse/Spy misregistration
	if sawFirstNight && state.Phase == PhaseFirstNight {
		collectFirstNightTBPrefetch(state, judge, addTask)
	}

	// 2. Entering Night 2+ (TB / BMR / Mixed): warm Mayor bounce, Undertaker/Empath malfunction, Tinker, Shabaloth, Gossip
	if sawNight && state.Phase == PhaseNight {
		collectOtherNightTBPrefetch(state, judge, addTask)
		collectOtherNightBMRPrefetch(state, judge, addTask)
	}

	// 3. Entering Day (SnV / Mixed): warm Savant daily 2 statements so clicking "拜访说书人" is instant
	if sawDay && state.Phase == PhaseDay {
		collectDaySnVPrefetch(state, judge, addTask)
	}

	// 4. Mid-night incremental prefetch right after Poisoner / Monk / Sailor / Innkeeper submits!
	// Only run while still in night phase (if the night already resolved to day, skip).
	if (state.Phase == PhaseFirstNight || state.Phase == PhaseNight) && len(completedActions) > 0 {
		for _, pl := range completedActions {
			collectMidNightActionPrefetch(state, pl, judge, addTask)
		}
	}

	// 5. Daytime Pacifist prefetch when a Good player goes OnTheBlock (BMR / Mixed)
	if sawNomResolved && state.Phase == PhaseDay && state.OnTheBlock != nil {
		collectPacifistPrefetch(state, judge, addTask)
	}

	if len(tasks) == 0 {
		return
	}

	runCtx, cancel := context.WithTimeout(ctx, prefetchTimeout)
	defer cancel()

	sem := make(chan struct{}, prefetchMaxConcurrency)
	var wg sync.WaitGroup
	for _, task := range tasks {
		t := task
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-runCtx.Done():
				return
			}
			t(runCtx)
		}()
	}
	wg.Wait()
}

func collectFirstNightTBPrefetch(state State, judge game.StorytellerJudge, addTask func(func(context.Context))) {
	hasRecluseOrSpy := false
	for _, p := range state.Players {
		if !p.IsDM && p.Alive && (p.TrueRole == "recluse" || p.TrueRole == "spy") {
			hasRecluseOrSpy = true
			break
		}
	}
	vortox := isVortoxActiveOnBoard(state)

	for uid, p := range state.Players {
		if p.IsDM || !p.Alive {
			continue
		}
		roleID := p.Role
		if roleID == "" {
			roleID = p.TrueRole
		}
		switch roleID {
		case "washerwoman", "librarian", "investigator", "chef", "empath":
			isMal := isPlayerMalfunctioning(state, uid) || (vortox && isTownsfolkRole(p.TrueRole))
			// Only warm roles that will actually invoke Judge (malfunctioning OR sober with Recluse/Spy on board)
			if !isMal && !hasRecluseOrSpy {
				continue
			}
			actorID, rID := uid, roleID
			addTask(func(runCtx context.Context) {
				gctx := buildGameContextWithJudge(state, judge)
				gctx.JudgeCtx = runCtx
				_, _ = game.NewNightAgent(gctx).ResolveAbility(game.AbilityRequest{
					UserID:       actorID,
					RoleID:       rID,
					IsFirstNight: true,
					NightNumber:  state.NightCount,
				})
			})
		}
	}
}

func collectOtherNightTBPrefetch(state State, judge game.StorytellerJudge, addTask func(func(context.Context))) {
	hasRecluseOrSpy := false
	for _, p := range state.Players {
		if !p.IsDM && (p.TrueRole == "recluse" || p.TrueRole == "spy") {
			hasRecluseOrSpy = true
			break
		}
	}
	vortox := isVortoxActiveOnBoard(state)

	for uid, p := range state.Players {
		if p.IsDM || !p.Alive {
			continue
		}
		// Warm Mayor bounce ruling for alive sober Mayor
		if hasEffectiveAbility(state, uid, "mayor") && !isPlayerMalfunctioning(state, uid) && state.DemonID != "" {
			mayorID := uid
			addTask(func(runCtx context.Context) {
				cands := collectMayorBounceCandidates(mayorID, state.DemonID, "", "", "", state)
				if len(cands) == 0 {
					return
				}
				gctx := buildGameContextWithJudge(state, judge)
				_, _ = judge.JudgeMayorBounce(runCtx, game.MayorBounceRequest{
					Board:              game.BuildBoardSnapshot(gctx),
					MayorUserID:        mayorID,
					DemonUserID:        state.DemonID,
					CandidateTargetIDs: cands,
				})
			})
		}

		// Warm Empath / Undertaker if already malfunctioning (Drunk / Marionette / Widow / No Dashii / Vortox)
		// or sober with Recluse/Spy present
		roleID := p.Role
		if roleID == "" {
			roleID = p.TrueRole
		}
		if roleID == "empath" || (roleID == "undertaker" && state.ExecutedToday != "") {
			isMal := isPlayerMalfunctioning(state, uid) || (vortox && isTownsfolkRole(p.TrueRole))
			if !isMal && !hasRecluseOrSpy {
				continue
			}
			actorID, rID := uid, roleID
			addTask(func(runCtx context.Context) {
				gctx := buildGameContextWithJudge(state, judge)
				gctx.JudgeCtx = runCtx
				_, _ = game.NewNightAgent(gctx).ResolveAbility(game.AbilityRequest{
					UserID:       actorID,
					RoleID:       rID,
					IsFirstNight: false,
					NightNumber:  state.NightCount,
				})
			})
		}
	}
}

func collectOtherNightBMRPrefetch(state State, judge game.StorytellerJudge, addTask func(func(context.Context))) {
	bmrJudge, ok := judge.(game.BMRStorytellerJudge)
	if !ok || bmrJudge == nil || state.BMR == nil {
		return
	}
	bmr := state.BMR

	// 1. Tinker unexpected death ruling (Nights 2+)
	for uid, p := range state.Players {
		if !p.IsDM && p.Alive && p.TrueRole == "tinker" && !isBMRMalfunctioning(state, uid) {
			tinkerID := uid
			addTask(func(runCtx context.Context) {
				gctx := buildGameContextWithJudge(state, judge)
				_, _ = bmrJudge.JudgeBMRDecision(runCtx, game.BMRDecisionRequest{
					Kind:        "tinker_death",
					Board:       game.BuildBoardSnapshot(gctx),
					ActorUserID: tinkerID,
				})
			})
			break
		}
	}

	// 2. Shabaloth regurgitate ruling when last night's kills are still dead
	if len(bmr.ShabalothLastKills) > 0 {
		var deadLastKills []string
		for _, kid := range bmr.ShabalothLastKills {
			if p, exists := state.Players[kid]; exists && !p.Alive {
				deadLastKills = append(deadLastKills, kid)
			}
		}
		if len(deadLastKills) > 0 {
			cands := append([]string(nil), deadLastKills...)
			addTask(func(runCtx context.Context) {
				gctx := buildGameContextWithJudge(state, judge)
				_, _ = bmrJudge.JudgeBMRDecision(runCtx, game.BMRDecisionRequest{
					Kind:             "shabaloth_regurgitate",
					Board:            game.BuildBoardSnapshot(gctx),
					CandidateUserIDs: cands,
				})
			})
		}
	}

	// 3. Gossip truth evaluation if Gossip made a public statement today
	if bmr.GossipStatement != "" && bmr.GossipUserID != "" {
		if gp, exists := state.Players[bmr.GossipUserID]; exists && gp.Alive && !isBMRMalfunctioning(state, bmr.GossipUserID) {
			stmt := bmr.GossipStatement
			var aliveCands []string
			for uid, p := range state.Players {
				if !p.IsDM && p.Alive {
					aliveCands = append(aliveCands, uid)
				}
			}
			if len(aliveCands) > 0 {
				addTask(func(runCtx context.Context) {
					gctx := buildGameContextWithJudge(state, judge)
					_, _ = bmrJudge.JudgeBMRDecision(runCtx, game.BMRDecisionRequest{
						Kind:             "gossip_truth",
						Board:            game.BuildBoardSnapshot(gctx),
						Statement:        stmt,
						CandidateUserIDs: aliveCands,
					})
				})
			}
		}
	}
}

func collectDaySnVPrefetch(state State, judge game.StorytellerJudge, addTask func(func(context.Context))) {
	snvJudge, ok := judge.(game.SnVStorytellerJudge)
	if !ok || snvJudge == nil {
		return
	}
	vortox := isVortoxActive(state)
	for uid, p := range state.Players {
		if p.IsDM || !p.Alive {
			continue
		}
		if hasEffectiveAbility(state, uid, "savant") {
			actorID := uid
			mal := isSnVMalfunctioning(state, uid)
			addTask(func(runCtx context.Context) {
				gctx := buildGameContextWithJudge(state, judge)
				_, _ = snvJudge.JudgeSnVDecision(runCtx, game.SnVDecisionRequest{
					Kind:          "savant_statements",
					Board:         game.BuildBoardSnapshot(gctx),
					ActorUserID:   actorID,
					VortoxActive:  vortox,
					IsMalfunction: mal,
				})
			})
		}
	}
}

func collectMidNightActionPrefetch(state State, actionPayload map[string]string, judge game.StorytellerJudge, addTask func(func(context.Context))) {
	roleID := actionPayload["role_id"]
	actorID := actionPayload["user_id"]
	var targetIDs []string
	if raw := actionPayload["targets"]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &targetIDs)
	}
	isFirstNight := state.Phase == PhaseFirstNight

	switch roleID {
	case "poisoner":
		if len(targetIDs) != 1 || isPlayerMalfunctioning(state, actorID) {
			return
		}
		targetID := targetIDs[0]
		tp, ok := state.Players[targetID]
		if !ok || tp.IsDM || !tp.Alive {
			return
		}
		tRole := tp.Role
		if tRole == "" {
			tRole = tp.TrueRole
		}
		canWarm := (isFirstNight && (tRole == "washerwoman" || tRole == "librarian" || tRole == "investigator" || tRole == "chef" || tRole == "empath")) ||
			(!isFirstNight && (tRole == "empath" || (tRole == "undertaker" && state.ExecutedToday != "")))
		if !canWarm {
			return
		}
		addTask(func(runCtx context.Context) {
			sim := state.Copy()
			simP := sim.Players[targetID]
			simP.IsPoisoned = true
			sim.Players[targetID] = simP
			gctx := buildGameContextWithJudge(sim, judge)
			gctx.JudgeCtx = runCtx
			_, _ = game.NewNightAgent(gctx).ResolveAbility(game.AbilityRequest{
				UserID:       targetID,
				RoleID:       tRole,
				IsFirstNight: isFirstNight,
				NightNumber:  sim.NightCount,
			})
		})

	case "monk":
		if isFirstNight || len(targetIDs) != 1 || state.DemonID == "" {
			return
		}
		protectID := targetIDs[0]
		for uid, p := range state.Players {
			if !p.IsDM && p.Alive && hasEffectiveAbility(state, uid, "mayor") && !isPlayerMalfunctioning(state, uid) {
				mayorID := uid
				monkID := actorID
				addTask(func(runCtx context.Context) {
					cands := collectMayorBounceCandidates(mayorID, state.DemonID, "", protectID, monkID, state)
					if len(cands) == 0 {
						return
					}
					gctx := buildGameContextWithJudge(state, judge)
					gctx.ProtectedIDs[protectID] = true
					_, _ = judge.JudgeMayorBounce(runCtx, game.MayorBounceRequest{
						Board:              game.BuildBoardSnapshot(gctx),
						MayorUserID:        mayorID,
						DemonUserID:        state.DemonID,
						CandidateTargetIDs: cands,
					})
				})
				break
			}
		}

	case "sailor":
		bmrJudge, ok := judge.(game.BMRStorytellerJudge)
		if !ok || bmrJudge == nil || len(targetIDs) != 1 || isBMRMalfunctioning(state, actorID) {
			return
		}
		targetID := targetIDs[0]
		if tp, exists := state.Players[targetID]; exists && tp.Alive && tp.Team == "good" {
			cands := []string{actorID, targetID}
			addTask(func(runCtx context.Context) {
				gctx := buildGameContextWithJudge(state, judge)
				_, _ = bmrJudge.JudgeBMRDecision(runCtx, game.BMRDecisionRequest{
					Kind:             "sailor_drunk",
					Board:            game.BuildBoardSnapshot(gctx),
					ActorUserID:      actorID,
					CandidateUserIDs: cands,
				})
			})
		}

	case "innkeeper":
		bmrJudge, ok := judge.(game.BMRStorytellerJudge)
		if !ok || bmrJudge == nil || isFirstNight || len(targetIDs) != 2 || isBMRMalfunctioning(state, actorID) {
			return
		}
		var valid []string
		for _, tid := range targetIDs {
			if tp, exists := state.Players[tid]; exists && tp.Alive {
				valid = append(valid, tid)
			}
		}
		if len(valid) > 0 {
			addTask(func(runCtx context.Context) {
				gctx := buildGameContextWithJudge(state, judge)
				_, _ = bmrJudge.JudgeBMRDecision(runCtx, game.BMRDecisionRequest{
					Kind:             "innkeeper_drunk",
					Board:            game.BuildBoardSnapshot(gctx),
					ActorUserID:      actorID,
					CandidateUserIDs: valid,
				})
			})
		}
	}
}

func collectPacifistPrefetch(state State, judge game.StorytellerJudge, addTask func(func(context.Context))) {
	bmrJudge, ok := judge.(game.BMRStorytellerJudge)
	if !ok || bmrJudge == nil || state.OnTheBlock == nil {
		return
	}
	execUID := state.OnTheBlock.UserID
	execP, exists := state.Players[execUID]
	if !exists || execP.Team != "good" {
		return
	}
	pacifistAlive := false
	for uid, p := range state.Players {
		if !p.IsDM && p.Alive && p.TrueRole == "pacifist" && !isBMRMalfunctioning(state, uid) {
			pacifistAlive = true
			break
		}
	}
	if !pacifistAlive {
		return
	}
	addTask(func(runCtx context.Context) {
		gctx := buildGameContextWithJudge(state, judge)
		_, _ = bmrJudge.JudgeBMRDecision(runCtx, game.BMRDecisionRequest{
			Kind:        "pacifist_save",
			Board:       game.BuildBoardSnapshot(gctx),
			ActorUserID: execUID,
		})
	})
}

func isTownsfolkRole(roleID string) bool {
	r := game.GetRoleByID(roleID)
	return r != nil && r.Type == game.RoleTownsfolk
}
