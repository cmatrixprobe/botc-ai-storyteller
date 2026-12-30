// engine_bmr.go — 《黯月初升》（Bad Moon Rising）全 25 角色自动规则引擎与 AI 平衡裁决集成
//
// 完整实现：
//
//	镇民(13)：祖母、水手、侍女、驱魔人、旅店老板、赌徒、造谣者、侍臣、教授、吟游诗人、茶艺师、和平主义者、弄臣
//	外来者(4)：莽夫、疯子、修补匠、月之子
//	爪牙(4)：教父、魔鬼代言人、刺客、主谋
//	恶魔(4)：僵怖、普卡、沙巴洛斯、珀
package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func ensureBMRState(state *State) *BMRState {
	if state.BMR == nil {
		state.BMR = &BMRState{}
	}
	if state.BMR.DrunkTurns == nil {
		state.BMR.DrunkTurns = make(map[string]int)
	}
	if state.BMR.WokeTonight == nil {
		state.BMR.WokeTonight = make(map[string]bool)
	}
	return state.BMR
}

func emitBMRPatchEvent(cmd types.CommandEnvelope, bmr *BMRState) types.Event {
	raw, _ := json.Marshal(bmr)
	return newEvent(cmd, "bmr.state.patch", map[string]string{"bmr": string(raw)})
}

func isBMRMalfunctioning(state State, userID string) bool {
	if _, ok := state.Players[userID]; !ok {
		return true
	}
	return isPlayerMalfunctioning(state, userID)
}

// isTeaLadyProtected returns true if targetID is an alive neighbor of a sober & healthy Tea Lady
// whose BOTH alive neighbors are on the good team.
func isTeaLadyProtected(state State, targetID string) bool {
	for uid, p := range state.Players {
		if p.TrueRole != "tealady" || !p.Alive || p.IsDM {
			continue
		}
		if isBMRMalfunctioning(state, uid) {
			continue
		}
		left, right := state.GetAliveNeighbors(uid)
		if left == "" || right == "" || left == right {
			continue
		}
		lp, lok := state.Players[left]
		rp, rok := state.Players[right]
		if lok && rok && lp.Team == "good" && rp.Team == "good" {
			if targetID == left || targetID == right {
				return true
			}
		}
	}
	return false
}

func isProtectedFromDeathBMR(state State, targetID string, bmr *BMRState, bypass, isNight bool) (bool, string) {
	if bypass {
		return false, ""
	}
	target, ok := state.Players[targetID]
	if !ok {
		return true, "missing"
	}
	// Official BotC rule: Monk / Innkeeper IsProtected ONLY applies at night — never blocks daytime executions!
	if isNight && target.IsProtected {
		return true, "innkeeper"
	}
	if hasEffectiveAbility(state, targetID, "sailor") && !isBMRMalfunctioning(state, targetID) {
		return true, "sailor"
	}
	if isTeaLadyProtected(state, targetID) {
		return true, "tealady"
	}
	if hasEffectiveAbility(state, targetID, "fool") && !bmr.FoolUsed && !isBMRMalfunctioning(state, targetID) {
		bmr.FoolUsed = true
		return true, "fool"
	}
	return false, ""
}

// === DAYTIME COMMANDS FOR BMR ===

func handleGossipClaim(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("gossip statement can only be made during daytime")
	}
	if !editionAllowsRole(state, "gossip") {
		return nil, nil, fmt.Errorf("gossip is not available in this edition")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || !actor.Alive || actor.IsDM {
		return nil, nil, fmt.Errorf("only alive players can make a gossip statement")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	statement := strings.TrimSpace(payload["statement"])
	if statement == "" {
		return nil, nil, fmt.Errorf("statement required")
	}

	events := []types.Event{
		newEvent(cmd, "public.chat", map[string]string{
			"message":     fmt.Sprintf("【造谣者公开发言】%d号(%s) 宣称：%s", actor.SeatNumber, actor.Name, statement),
			"sender_name": actor.Name,
			"sender_seat": fmt.Sprintf("%d", actor.SeatNumber),
		}),
	}

	if hasEffectiveAbility(state, cmd.ActorUserID, "gossip") {
		bmr := ensureBMRState(&state).Copy()
		bmr.GossipStatement = statement
		bmr.GossipUserID = cmd.ActorUserID
		board := game.BuildBoardSnapshot(buildGameContext(state))
		bmr.GossipBoard = &board
		bmr.GossipSpeakerID = cmd.ActorUserID
		events = append(events, emitBMRPatchEvent(cmd, bmr))
	}

	return events, acceptedResult(cmd.CommandID), nil
}

func handleMoonchildChoose(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !editionAllowsRole(state, "moonchild") {
		return nil, nil, fmt.Errorf("moonchild is not available in this edition")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || actor.Alive || actor.IsDM {
		return nil, nil, fmt.Errorf("only a dead player can claim Moonchild")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	targetID := payload["target"]
	target, exists := state.Players[targetID]
	if !exists || !target.Alive || target.IsDM {
		return nil, nil, ErrInvalidTarget
	}

	events := []types.Event{
		newEvent(cmd, "public.chat", map[string]string{
			"message":     fmt.Sprintf("【月之子指认】已死亡的 %d号(%s) 公开选择了 %d号(%s)", actor.SeatNumber, actor.Name, target.SeatNumber, target.Name),
			"sender_name": actor.Name,
			"sender_seat": fmt.Sprintf("%d", actor.SeatNumber),
		}),
	}

	bmr := ensureBMRState(&state).Copy()
	if hasEffectiveAbility(state, cmd.ActorUserID, "moonchild") && !bmr.MoonchildUsed {
		bmr.PendingMoonchildTarget = targetID
		bmr.MoonchildUsed = true
		events = append(events, emitBMRPatchEvent(cmd, bmr))
	}

	return events, acceptedResult(cmd.CommandID), nil
}

// === BMR EXECUTION & DUSK TRANSITION ===

func resolveBMRExecutionAndDusk(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, bool) {
	events := []types.Event{}
	bmr := ensureBMRState(&state).Copy()
	bmr.DiedToday = state.DaytimeDeath || state.ExecutedToday != ""
	// Includes curse and madness deaths, not just nominations resolved at dusk.
	bmr.OutsiderExecutedToday = state.DaytimeOutsiderDeath || (state.ExecutedToday != "" && isOutsiderOnBoard(state, state.ExecutedToday))

	// Is today the actual Mastermind extra day dusk (i.e. DayCount >= MastermindExtraDay)?
	isMastermindExtraDayDusk := bmr.MastermindDayActive && (bmr.MastermindExtraDay == 0 || state.DayCount >= bmr.MastermindExtraDay)

	// Mastermind extra day ends without execution -> Good wins!
	if isMastermindExtraDayDusk && state.OnTheBlock == nil && state.ExecutedToday == "" && !state.ExecutionOccurredToday {
		events = append(events, newEvent(cmd, "game.ended", map[string]string{
			"winner": "good",
			"reason": "主谋额外白天无人被处决，善良阵营获胜",
		}))
		return events, true
	}

	if state.OnTheBlock != nil && state.ExecutedToday == "" {
		execUID := state.OnTheBlock.UserID
		target := state.Players[execUID]
		survived := false
		surviveReason := ""

		// 1. Devil's Advocate execution immunity
		if bmr.DAProtectedID == execUID {
			survived = true
			surviveReason = "魔鬼代言人保护"
		}
		// 2. Sailor / Tea Lady / Fool execution immunity (isNight=false: never grants Monk/Innkeeper night protection!)
		if !survived {
			if blocked, why := isProtectedFromDeathBMR(state, execUID, bmr, false, false); blocked {
				survived = true
				surviveReason = why
			}
		}
		// 3. Pacifist might save an executed Good player (AI Judge or 50% fallback)
		if !survived && target.Team == "good" {
			pacifistAlive := false
			for uid, p := range state.Players {
				if hasEffectiveAbility(state, uid, "pacifist") && p.Alive && !isBMRMalfunctioning(state, uid) {
					pacifistAlive = true
					break
				}
			}
			if pacifistAlive {
				if shouldPacifistSave(state, execUID, judge) {
					survived = true
					surviveReason = "和平主义者生效"
				}
			}
		}

		if survived {
			events = append(events, newEvent(cmd, "execution.resolved", map[string]string{
				"result":   "survived",
				"executed": execUID,
			}))
			events = append(events, newEvent(cmd, "public.chat", map[string]string{
				"message":     fmt.Sprintf("【黄昏处决】%d号(%s) 被送上处决台，但奇迹般地活了下来！", target.SeatNumber, target.Name),
				"sender_name": "说书人",
				"sender_seat": "-1",
			}))
			// An execution DID occur today even though the player survived (official rule: satisfies Vortox, Mayor & Mastermind!).
			state.ExecutionOccurredToday = true
			state.ExecutionTargetToday = execUID
			state.OnTheBlock = nil
			slog.Info("bmr.exec: player survived execution", "user", execUID, "reason", surviveReason)
		} else {
			events = append(events, newEvent(cmd, "execution.resolved", map[string]string{
				"result":   "executed",
				"executed": execUID,
			}))
			events = append(events, newEvent(cmd, "player.died", map[string]string{
				"user_id": execUID,
				"cause":   "execution",
			}))
			target.Alive = false
			state.Players[execUID] = target
			state.ExecutedToday = execUID
			state.ExecutionOccurredToday = true
			state.ExecutionTargetToday = execUID
			state.OnTheBlock = nil
			bmr.DiedToday = true

			role := game.GetRoleByID(target.TrueRole)
			// Zombuul 1st death -> fake dead; 2nd death -> real death (clear ZombuulFakeDead)!
			if target.TrueRole == "zombuul" {
				if !bmr.ZombuulFakeDead && !isBMRMalfunctioning(state, execUID) {
					bmr.ZombuulFakeDead = true
					slog.Info("bmr.exec: zombuul entered fake-dead state", "user", execUID)
				} else if bmr.ZombuulFakeDead {
					bmr.ZombuulFakeDead = false
					slog.Info("bmr.exec: fake-dead zombuul executed a 2nd time — real death!", "user", execUID)
				}
			}
			// Outsider executed -> wakes Godfather tonight
			if role != nil && role.Type == game.RoleOutsider {
				bmr.OutsiderExecutedToday = true
			}
			// Minion executed while Minstrel alive & healthy -> everyone else drunk until tomorrow dusk
			if role != nil && role.Type == game.RoleMinion {
				for uid, p := range state.Players {
					if hasEffectiveAbility(state, uid, "minstrel") && p.Alive && !isBMRMalfunctioning(state, uid) {
						bmr.MinstrelDrunkActive = true
						bmr.MinstrelTriggeredDay = state.DayCount
						slog.Info("bmr.exec: minstrel triggered — all other players drunk until tomorrow dusk")
						break
					}
				}
			}
			// Mastermind: if Demon died by execution (and not Zombuul fake dead, and not already resolving extra day),
			// play 1 extra day (DayCount + 1) — do NOT resolve Mastermind today!
			if execUID == state.DemonID && !bmr.ZombuulFakeDead && !bmr.MastermindTriggered {
				for uid, p := range state.Players {
					if p.TrueRole == "mastermind" && p.Alive && !isBMRMalfunctioning(state, uid) {
						bmr.MastermindDayActive = true
						bmr.MastermindTriggered = true
						bmr.MastermindExtraDay = state.DayCount + 1
						bmr.MastermindResolving = false
						slog.Info("bmr.exec: mastermind triggered extra day", "mastermind", uid, "extra_day", bmr.MastermindExtraDay)
						break
					}
				}
			}
		}
	}

	// If today IS the Mastermind extra day dusk, mark resolving so CheckWinCondition adjudicates the extra day.
	if isMastermindExtraDayDusk {
		bmr.MastermindResolving = true
	}

	// Decrement multi-turn drunk counters at dusk (Sailor/Innkeeper/Goon = 1 -> expires; Courtier = 3 -> 2 -> 1 -> expires)
	for uid, turns := range bmr.DrunkTurns {
		if turns <= 1 {
			delete(bmr.DrunkTurns, uid)
		} else {
			bmr.DrunkTurns[uid] = turns - 1
		}
	}
	// Reset Minstrel drunkenness at the dusk AFTER it was triggered (even if another non-Minion died today!)
	if bmr.MinstrelDrunkActive && bmr.MinstrelTriggeredDay < state.DayCount {
		bmr.MinstrelDrunkActive = false
	}
	bmr.DAProtectedID = ""
	bmr.ExorcisedDemonTonight = false
	bmr.ExorcistUserID = ""
	bmr.WokeTonight = make(map[string]bool)
	bmr.LunaticTargets = nil

	state.BMR = bmr
	events = append(events, emitBMRPatchEvent(cmd, bmr))

	preNightWinEvents := checkWinCondition(state, cmd)
	if len(preNightWinEvents) > 0 {
		events = append(events, preNightWinEvents...)
		applyEventsToState(&state, preNightWinEvents)
		if hasEventType(preNightWinEvents, "game.ended") {
			return events, true
		}
	}

	return events, false
}

// === BMR DYNAMIC NIGHT ORDER ===

func buildBMRNightOrder(state State, firstNight bool) []NightAction {
	bmr := state.BMR
	if bmr == nil {
		bmr = &BMRState{}
	}

	hasDeadPlayer := false
	for _, p := range state.Players {
		if !p.IsDM && !p.Alive {
			hasDeadPlayer = true
			break
		}
	}

	type entry struct {
		uid        string
		roleID     string
		order      int
		actionType game.ActionType
	}
	var list []entry

	for uid, p := range state.Players {
		if p.IsDM {
			continue
		}
		// Zombuul wakes even when fake-dead; everyone else must be alive!
		canWake := p.Alive || (p.TrueRole == "zombuul" && bmr.ZombuulFakeDead)
		if !canWake {
			continue
		}

		effectiveRoleID := p.TrueRole
		if (p.TrueRole == "lunatic" || p.TrueRole == "drunk") && p.Role != "" {
			effectiveRoleID = p.Role
		}

		// Conditional BMR skips
		if p.TrueRole == "courtier" && bmr.CourtierUsed {
			continue
		}
		if p.TrueRole == "professor" && (bmr.ProfessorUsed || !hasDeadPlayer) {
			continue
		}
		if p.TrueRole == "assassin" && bmr.AssassinUsed {
			continue
		}
		if p.TrueRole == "godfather" && !firstNight && !bmr.OutsiderExecutedToday {
			continue
		}
		if effectiveRoleID == "zombuul" && !firstNight && bmr.DiedToday {
			continue
		}

		role := game.GetRoleByID(effectiveRoleID)
		if role == nil {
			continue
		}

		order := role.OtherNightOrder
		actType := role.NightActionType
		if firstNight {
			order = role.FirstNightOrder
			actType = role.FirstNightActionType
		}
		if order <= 0 || actType == "" || actType == game.ActionNoAction {
			continue
		}

		// Dynamic Po action type: if charged last night, MUST choose 3 players tonight!
		if effectiveRoleID == "po" && !firstNight && bmr.PoCharged {
			actType = game.ActionSelectThree
		}

		// Lunatic wakes slightly earlier or right before real Demon so Demon can see Lunatic's picks
		if p.TrueRole == "lunatic" {
			order = 20
		}

		list = append(list, entry{
			uid:        uid,
			roleID:     effectiveRoleID,
			order:      order,
			actionType: actType,
		})
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].order != list[j].order {
			return list[i].order < list[j].order
		}
		return state.Players[list[i].uid].SeatNumber < state.Players[list[j].uid].SeatNumber
	})

	actions := make([]NightAction, 0, len(list))
	for i, e := range list {
		actions = append(actions, NightAction{
			UserID:     e.uid,
			RoleID:     e.roleID,
			Order:      i + 1,
			ActionType: string(e.actionType),
		})
	}
	return actions
}

// === BMR NIGHT RESOLUTION ===

type bmrNightRunCtx struct {
	goonUsedTonight bool
	preChoices      map[string]string
}

func bmrCheckGoon(state *State, bmr *BMRState, ctx *bmrNightRunCtx, cmd types.CommandEnvelope, events *[]types.Event, actorID string, targets []string) bool {
	if ctx.goonUsedTonight {
		return false
	}
	for _, tid := range targets {
		tp, ok := state.Players[tid]
		if ok && tp.TrueRole == "goon" && tp.Alive && !isBMRMalfunctioning(*state, tid) {
			ctx.goonUsedTonight = true
			bmr.DrunkTurns[actorID] = 1
			actor := state.Players[actorID]
			if actor.Team != "" && tp.Team != actor.Team {
				tp.Team = actor.Team
				state.Players[tid] = tp
				*events = append(*events, newEvent(cmd, "player.alignment.changed", map[string]string{
					"user_id": tid,
					"team":    actor.Team,
				}))
			}
			slog.Info("bmr.night: goon intercepted ability", "actor", actorID, "goon", tid, "new_team", actor.Team)
			return true
		}
	}
	return false
}

func bmrTryKill(state *State, bmr *BMRState, cmd types.CommandEnvelope, judge game.StorytellerJudge, events *[]types.Event, targetID, cause string, isDemonKill, bypassProtection bool) {
	target, ok := state.Players[targetID]
	if !ok || target.IsDM {
		return
	}
	// Zombuul fake-dead can be killed a 2nd time; ordinary dead players cannot die again
	if !target.Alive && !(target.TrueRole == "zombuul" && bmr.ZombuulFakeDead) {
		return
	}

	// Sync bmr onto state for up-to-date drunk/protection checks (isNight=true for night kills!)
	state.BMR = bmr
	if blocked, reason := isProtectedFromDeathBMR(*state, targetID, bmr, bypassProtection, true); blocked {
		slog.Info("bmr.night: kill prevented", "target", targetID, "cause", cause, "by", reason)
		return
	}
	if isDemonKill && !bypassProtection && hasEffectiveAbility(*state, targetID, "soldier") && !isBMRMalfunctioning(*state, targetID) {
		slog.Info("bmr.night: kill prevented by soldier", "target", targetID)
		return
	}
	if isDemonKill && !bypassProtection && hasEffectiveAbility(*state, targetID, "mayor") && !isBMRMalfunctioning(*state, targetID) {
		if bounceTarget, bounced, _ := decideMayorBounceTarget(targetID, state.DemonID, "", "", "", *state, judge); bounced && bounceTarget != "" {
			if bp, bok := state.Players[bounceTarget]; bok && bp.Alive {
				bp.Alive = false
				state.Players[bounceTarget] = bp
				*events = append(*events, newEvent(cmd, "player.died", map[string]string{
					"user_id": bounceTarget,
					"cause":   "demon_mayor_bounce",
				}))
				return
			}
		}
	}

	// Zombuul 1st death -> fake dead
	if target.TrueRole == "zombuul" && !bmr.ZombuulFakeDead && !isBMRMalfunctioning(*state, targetID) {
		bmr.ZombuulFakeDead = true
		target.Alive = false
		state.Players[targetID] = target
		*events = append(*events, newEvent(cmd, "player.died", map[string]string{
			"user_id": targetID,
			"cause":   cause,
		}))
		slog.Info("bmr.night: zombuul fake death triggered", "zombuul", targetID)
		return
	}

	// Zombuul 2nd death -> real death!
	if target.TrueRole == "zombuul" && bmr.ZombuulFakeDead {
		bmr.ZombuulFakeDead = false
	}

	target.Alive = false
	state.Players[targetID] = target
	*events = append(*events, newEvent(cmd, "player.died", map[string]string{
		"user_id": targetID,
		"cause":   cause,
	}))

	// Grandmother linked death: if Demon kills Grandchild, Grandmother dies too!
	if isDemonKill && targetID == bmr.GrandchildID {
		for uid, p := range state.Players {
			if p.TrueRole == "grandmother" && p.Alive && !isBMRMalfunctioning(*state, uid) {
				p.Alive = false
				state.Players[uid] = p
				*events = append(*events, newEvent(cmd, "player.died", map[string]string{
					"user_id": uid,
					"cause":   "grandmother",
				}))
				slog.Info("bmr.night: grandmother died with grandchild", "grandmother", uid, "grandchild", targetID)
			}
		}
	}
}

// resolveNightBMRPre runs BMR pre-demon abilities (Sailor, Courtier, Innkeeper, Gambler, Devil's Advocate, Lunatic).
func resolveNightBMRPre(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, ctx *bmrNightRunCtx) []types.Event {
	events := []types.Event{}
	isFirstNight := state.Phase == PhaseFirstNight
	bmr := ensureBMRState(&state).Copy()
	bmr.WokeTonight = make(map[string]bool)
	bmr.ExorcisedDemonTonight = false
	bmr.ExorcistUserID = ""
	bmr.LunaticTargets = nil

	actionByTrueRole := make(map[string]NightAction)
	for _, a := range state.NightActions {
		if !a.Completed || a.Result == NightActionDidNotWake {
			continue
		}
		bmr.WokeTonight[a.UserID] = true
		if p, ok := state.Players[a.UserID]; ok {
			actionByTrueRole[p.TrueRole] = a
		}
	}

	// 1. Sailor (every night): pick alive target; either Sailor or target is drunk until dusk
	if act, ok := findFirstCompletedActionForRole(state, "sailor"); ok && len(act.TargetIDs) > 0 {
		state.BMR = bmr
		if p, okP := state.Players[act.UserID]; okP && p.Alive && !bmrCheckGoon(&state, bmr, ctx, cmd, &events, act.UserID, act.TargetIDs) && !isBMRMalfunctioning(state, act.UserID) {
			targetID := act.TargetIDs[0]
			target, exists := state.Players[targetID]
			if exists && target.Alive {
				drunkVictim := act.UserID
				if target.Team == "good" {
					drunkVictim = ctx.choosePreTarget(state, judge, "sailor_drunk", act.UserID, []string{act.UserID, targetID})
				}
				bmr.DrunkTurns[drunkVictim] = 1
				slog.Info("bmr.night: sailor drank", "sailor", act.UserID, "target", targetID, "drunk", drunkVictim)
			}
		}
	}

	// 2. Courtier (once per game): pick a character -> if in play, drunk for 3 nights & 3 days
	if act, ok := findFirstCompletedActionForRole(state, "courtier"); ok && act.TargetRole != "" && !bmr.CourtierUsed {
		state.BMR = bmr
		if p, okP := state.Players[act.UserID]; okP && p.Alive {
			bmr.CourtierUsed = true
			if !isBMRMalfunctioning(state, act.UserID) {
				for uid, pl := range state.Players {
					if pl.TrueRole == act.TargetRole && !pl.IsDM {
						bmr.DrunkTurns[uid] = 3
						slog.Info("bmr.night: courtier drunked role for 3 turns", "role", act.TargetRole, "target", uid)
						break
					}
				}
			}
		}
	}

	// 3. Innkeeper (nights 2+): protect 2 players, make 1 drunk until dusk
	if !isFirstNight {
		if act, ok := findFirstCompletedActionForRole(state, "innkeeper"); ok && len(act.TargetIDs) > 0 {
			state.BMR = bmr
			if p, okP := state.Players[act.UserID]; okP && p.Alive && !bmrCheckGoon(&state, bmr, ctx, cmd, &events, act.UserID, act.TargetIDs) && !isBMRMalfunctioning(state, act.UserID) {
				var valid []string
				for _, tid := range act.TargetIDs {
					if tp, exists := state.Players[tid]; exists && tp.Alive {
						tp.IsProtected = true
						state.Players[tid] = tp
						events = append(events, newEvent(cmd, "player.protected", map[string]string{"user_id": tid}))
						valid = append(valid, tid)
					}
				}
				if len(valid) > 0 {
					drunkVictim := ctx.choosePreTarget(state, judge, "innkeeper_drunk", act.UserID, valid)
					bmr.DrunkTurns[drunkVictim] = 1
					slog.Info("bmr.night: innkeeper protected & drunked", "targets", valid, "drunk", drunkVictim)
				}
			}
		}
	}

	// 4. Gambler (nights 2+): guess target's character; if wrong, Gambler dies!
	if !isFirstNight {
		if act, ok := findFirstCompletedActionForRole(state, "gambler"); ok && len(act.TargetIDs) > 0 && act.TargetRole != "" {
			state.BMR = bmr
			if p, okP := state.Players[act.UserID]; okP && p.Alive && !bmrCheckGoon(&state, bmr, ctx, cmd, &events, act.UserID, act.TargetIDs) && !isBMRMalfunctioning(state, act.UserID) {
				target, exists := state.Players[act.TargetIDs[0]]
				if exists && target.TrueRole != act.TargetRole {
					bmrTryKill(&state, bmr, cmd, judge, &events, act.UserID, "gambler", false, false)
				}
			}
		}
	}

	// 5. Devil's Advocate (every night): choose alive player (different from last night) -> survives execution tomorrow
	if act, ok := findFirstCompletedActionForRole(state, "devilsadvocate"); ok && len(act.TargetIDs) > 0 {
		state.BMR = bmr
		p, okP := state.Players[act.UserID]
		canAct := okP && (p.Alive || (state.SnV != nil && state.SnV.VigormortisKeptMinions[act.UserID]))
		if canAct && !bmrCheckGoon(&state, bmr, ctx, cmd, &events, act.UserID, act.TargetIDs) && !isBMRMalfunctioning(state, act.UserID) {
			tid := act.TargetIDs[0]
			if tid != bmr.DALastTarget {
				bmr.DAProtectedID = tid
				bmr.DALastTarget = tid
			}
		}
	}

	// 6. Lunatic: record chosen targets to report to the real Demon
	if act, ok := actionByTrueRole["lunatic"]; ok && len(act.TargetIDs) > 0 {
		bmr.LunaticTargets = append([]string(nil), act.TargetIDs...)
	}

	events = append(events, emitBMRPatchEvent(cmd, bmr))
	return events
}

// resolveNightBMRExorcist runs Exorcist (Order 22 — AFTER Snake Charmer / Pit-Hag, BEFORE all Demons).
func resolveNightBMRExorcist(state State, cmd types.CommandEnvelope, ctx *bmrNightRunCtx) []types.Event {
	if state.Phase == PhaseFirstNight {
		return nil
	}
	bmr := ensureBMRState(&state).Copy()
	events := []types.Event{}
	if act, ok := findFirstCompletedActionForRole(state, "exorcist"); ok && len(act.TargetIDs) > 0 {
		state.BMR = bmr
		if p, okP := state.Players[act.UserID]; okP && p.Alive && !bmrCheckGoon(&state, bmr, ctx, cmd, &events, act.UserID, act.TargetIDs) && !isBMRMalfunctioning(state, act.UserID) {
			tid := act.TargetIDs[0]
			if tid != bmr.ExorcistLastTarget {
				bmr.ExorcistLastTarget = tid
				if tid == state.DemonID {
					bmr.ExorcisedDemonTonight = true
					bmr.ExorcistUserID = act.UserID
					slog.Info("bmr.night: exorcist blocked demon!", "exorcist", act.UserID, "demon", tid)
				}
			}
		}
	}
	events = append(events, emitBMRPatchEvent(cmd, bmr))
	return events
}

// resolveNightBMRDemon runs BMR Demons (Pukka / Zombuul / Shabaloth / Po) — Phase 2 of night resolution.
func resolveNightBMRDemon(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, ctx *bmrNightRunCtx) []types.Event {
	isFirstNight := state.Phase == PhaseFirstNight
	bmr := ensureBMRState(&state).Copy()
	events := []types.Event{}

	if demon, hasDemon := state.Players[state.DemonID]; hasDemon && isBMRDemonRole(demon.TrueRole) {
		state.BMR = bmr
		demonAct, acted := findDemonCompletedAction(state, "pukka", "zombuul", "shabaloth", "po")
		demonBlocked := bmr.ExorcisedDemonTonight || isBMRMalfunctioning(state, state.DemonID)

		switch demon.TrueRole {
		case "pukka":
			if !demonBlocked {
				if bmr.PukkaPoisonedID != "" && !isFirstNight {
					prevVictim := bmr.PukkaPoisonedID
					bmr.PukkaPrevPoisonedID = prevVictim
					bmrTryKill(&state, bmr, cmd, judge, &events, prevVictim, "demon", true, false)
					bmr.PukkaPoisonedID = ""
				}
				if acted && len(demonAct.TargetIDs) > 0 {
					if !bmrCheckGoon(&state, bmr, ctx, cmd, &events, state.DemonID, demonAct.TargetIDs) {
						newPoison := demonAct.TargetIDs[0]
						bmr.PukkaPoisonedID = newPoison
						events = append(events, newEvent(cmd, "player.poisoned", map[string]string{"user_id": newPoison}))
					}
				}
			}

		case "zombuul":
			if !isFirstNight && !demonBlocked && !bmr.DiedToday && acted && len(demonAct.TargetIDs) > 0 {
				if !bmrCheckGoon(&state, bmr, ctx, cmd, &events, state.DemonID, demonAct.TargetIDs) {
					bmrTryKill(&state, bmr, cmd, judge, &events, demonAct.TargetIDs[0], "demon", true, false)
				}
			}

		case "shabaloth":
			if !isFirstNight && !demonBlocked {
				var deadLastKills []string
				for _, kid := range bmr.ShabalothLastKills {
					if p, ok := state.Players[kid]; ok && !p.Alive {
						deadLastKills = append(deadLastKills, kid)
					}
				}
				if len(deadLastKills) > 0 {
					if regID := askBMRRegurgitate(state, judge, deadLastKills); regID != "" {
						p := state.Players[regID]
						p.Alive = true
						state.Players[regID] = p
						events = append(events, newEvent(cmd, "player.revived", map[string]string{"user_id": regID}))
						slog.Info("bmr.night: shabaloth regurgitated player", "player", regID)
					}
				}
				bmr.ShabalothLastKills = nil
				if acted && len(demonAct.TargetIDs) > 0 {
					if !bmrCheckGoon(&state, bmr, ctx, cmd, &events, state.DemonID, demonAct.TargetIDs) {
						for _, tid := range demonAct.TargetIDs {
							bmrTryKill(&state, bmr, cmd, judge, &events, tid, "demon", true, false)
							bmr.ShabalothLastKills = append(bmr.ShabalothLastKills, tid)
						}
					}
				}
			}

		case "po":
			if !isFirstNight && !demonBlocked && acted {
				if len(demonAct.TargetIDs) == 0 {
					bmr.PoCharged = true
					slog.Info("bmr.night: po charged for 3 kills next night")
				} else {
					bmr.PoCharged = false
					if !bmrCheckGoon(&state, bmr, ctx, cmd, &events, state.DemonID, demonAct.TargetIDs) {
						for _, tid := range demonAct.TargetIDs {
							bmrTryKill(&state, bmr, cmd, judge, &events, tid, "demon", true, false)
						}
					}
				}
			}
		}
	}

	events = append(events, emitBMRPatchEvent(cmd, bmr))
	return events
}

// resolveNightBMRPost runs BMR post-demon abilities (Assassin, Godfather, Gossip, Professor, Moonchild, Tinker).
func resolveNightBMRPost(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, ctx *bmrNightRunCtx) []types.Event {
	isFirstNight := state.Phase == PhaseFirstNight
	bmr := ensureBMRState(&state).Copy()
	events := []types.Event{}

	// 9. Assassin (nights 2+, once per game): unstoppable kill bypassing ALL protections!
	if !isFirstNight {
		if act, ok := findFirstCompletedActionForRole(state, "assassin"); ok && len(act.TargetIDs) > 0 && !bmr.AssassinUsed {
			state.BMR = bmr
			p, okP := state.Players[act.UserID]
			canAct := okP && (p.Alive || (state.SnV != nil && state.SnV.VigormortisKeptMinions[act.UserID]))
			if canAct {
				bmr.AssassinUsed = true
				if !bmrCheckGoon(&state, bmr, ctx, cmd, &events, act.UserID, act.TargetIDs) && !isBMRMalfunctioning(state, act.UserID) {
					bmrTryKill(&state, bmr, cmd, judge, &events, act.TargetIDs[0], "assassin", false, true)
				}
			}
		}
	}

	// 10. Godfather (nights 2+, only if an Outsider died today): kill 1 target
	if !isFirstNight && bmr.OutsiderExecutedToday {
		if act, ok := findFirstCompletedActionForRole(state, "godfather"); ok && len(act.TargetIDs) > 0 {
			state.BMR = bmr
			p, okP := state.Players[act.UserID]
			canAct := okP && (p.Alive || (state.SnV != nil && state.SnV.VigormortisKeptMinions[act.UserID]))
			if canAct && !bmrCheckGoon(&state, bmr, ctx, cmd, &events, act.UserID, act.TargetIDs) && !isBMRMalfunctioning(state, act.UserID) {
				bmrTryKill(&state, bmr, cmd, judge, &events, act.TargetIDs[0], "godfather", false, false)
			}
		}
	}

	// 11. Gossip (nights 2+): if Gossip made a true public statement today, a player dies tonight!
	if !isFirstNight && bmr.GossipStatement != "" && bmr.GossipUserID != "" {
		state.BMR = bmr
		if gp, ok := state.Players[bmr.GossipUserID]; ok && gp.Alive && !isBMRMalfunctioning(state, bmr.GossipUserID) {
			if victimID, reason := evaluateGossipNightKill(state, bmr, judge); victimID != "" {
				bmrTryKill(&state, bmr, cmd, judge, &events, victimID, "gossip", false, false)
				if reason != "" {
					events = append(events, newEvent(cmd, "ai.decision", map[string]string{
						"night":        fmt.Sprintf("%d", state.NightCount),
						"user_id":      bmr.GossipUserID,
						"role":         "gossip",
						"targets":      victimID,
						"true_result":  bmr.GossipStatement,
						"given_result": fmt.Sprintf("造谣为真，击杀目标 %s（%s）", victimID, reason),
						"timestamp":    fmt.Sprintf("%d", time.Now().UnixMilli()),
					}))
				}
			}
		}
		bmr.GossipStatement = ""
		bmr.GossipUserID = ""
		bmr.GossipBoard = nil
		bmr.GossipSpeakerID = ""
	}

	// 12. Professor (nights 2+, once per game): resurrect a dead Townsfolk
	if !isFirstNight {
		if act, ok := findFirstCompletedActionForRole(state, "professor"); ok && len(act.TargetIDs) > 0 && !bmr.ProfessorUsed {
			state.BMR = bmr
			if p, okP := state.Players[act.UserID]; okP && p.Alive {
				bmr.ProfessorUsed = true
				if !isBMRMalfunctioning(state, act.UserID) {
					tid := act.TargetIDs[0]
					if tp, exists := state.Players[tid]; exists && !tp.Alive {
						if r := game.GetRoleByID(tp.TrueRole); r != nil && r.Type == game.RoleTownsfolk {
							tp.Alive = true
							state.Players[tid] = tp
							events = append(events, newEvent(cmd, "player.revived", map[string]string{"user_id": tid}))
							slog.Info("bmr.night: professor resurrected townsfolk", "target", tid)
						}
					}
				}
			}
		}
	}

	// 13. Moonchild (nights 2+): if dead Moonchild chose a Good player, that player dies tonight!
	if !isFirstNight && bmr.PendingMoonchildTarget != "" {
		tid := bmr.PendingMoonchildTarget
		bmr.PendingMoonchildTarget = ""
		if tp, exists := state.Players[tid]; exists && tp.Alive && tp.Team == "good" {
			bmrTryKill(&state, bmr, cmd, judge, &events, tid, "moonchild", false, false)
		}
	}

	// 14. Tinker (nights 2+): might die at any time for balance/suspense
	if !isFirstNight {
		for uid, p := range state.Players {
			if p.TrueRole == "tinker" && p.Alive && !isBMRMalfunctioning(state, uid) {
				if shouldTinkerDieTonight(state, uid, judge) {
					bmrTryKill(&state, bmr, cmd, judge, &events, uid, "tinker", false, false)
				}
				break
			}
		}
	}

	events = append(events, emitBMRPatchEvent(cmd, bmr))
	return events
}

func resolveNightBMR(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	working, all, ctx := prepareBMRBeforeDemon(state, cmd, judge)

	demEvs := resolveNightBMRDemon(working, cmd, judge, ctx)
	all = append(all, demEvs...)
	applyEventsToState(&working, demEvs)

	postEvs := resolveNightBMRPost(working, cmd, judge, ctx)
	all = append(all, postEvs...)
	return all
}

// === BMR NIGHT INFO DISTRIBUTION ===

func distributeNightInfoBMR(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	events := []types.Event{}
	isFirstNight := state.Phase == PhaseFirstNight
	bmr := ensureBMRState(&state)

	roleCN := func(id string) string {
		if r := game.GetRoleByID(id); r != nil && r.NameCN != "" {
			return r.NameCN
		}
		return id
	}
	seatCN := func(uid string) string {
		if p, ok := state.Players[uid]; ok {
			return fmt.Sprintf("玩家%d", p.SeatNumber)
		}
		return "未知玩家"
	}

	// 1. Grandmother (first night): learns Grandchild & their character
	if isFirstNight {
		vortox := isVortoxActiveOnBoard(state)
		for uid, p := range state.Players {
			if p.TrueRole == "grandmother" && p.Alive {
				gcID := bmr.GrandchildID
				if gc, ok := state.Players[gcID]; ok {
					isFalse := isBMRMalfunctioning(state, uid) || vortox
					shownRole := gc.TrueRole
					if isFalse {
						if fake := pickRandomEditionRoleByType(state.Edition, game.EditionBadMoonRising, game.RoleTownsfolk, gc.TrueRole, "grandmother"); fake != "" {
							shownRole = fake
						}
					}
					msg := fmt.Sprintf("你得知你的孙子是 %s，他的角色是 %s", seatCN(gcID), roleCN(shownRole))
					payload := map[string]string{
						"user_id":   uid,
						"role_id":   "grandmother",
						"info_type": "grandmother",
						"content":   fmt.Sprintf(`{"grandchild":"%s","role":"%s"}`, gcID, shownRole),
						"message":   msg,
					}
					if isFalse {
						payload["is_false"] = "true"
					}
					events = append(events, newEvent(cmd, "night.info", payload))
				}
			}
		}
	}

	// 2. Godfather (first night): learns all Outsiders in play (false list if poisoned/drunk/preached; Minion is unaffected by Vortox)
	if isFirstNight {
		for uid, p := range state.Players {
			if p.TrueRole == "godfather" && p.Alive {
				var realOutsiderIDs []string
				realSet := map[string]bool{}
				for _, pl := range state.Players {
					if pl.IsDM {
						continue
					}
					if r := game.GetRoleByID(pl.TrueRole); r != nil && r.Type == game.RoleOutsider {
						realOutsiderIDs = append(realOutsiderIDs, pl.TrueRole)
						realSet[pl.TrueRole] = true
					}
				}
				sort.Strings(realOutsiderIDs)

				mal := isBMRMalfunctioning(state, uid)
				shownIDs := realOutsiderIDs
				if mal {
					scriptOutsiders := game.GetRolesByEditionAndType(game.Edition(state.Edition), game.RoleOutsider)
					if len(scriptOutsiders) == 0 {
						scriptOutsiders = game.GetRolesByEditionAndType(game.EditionBadMoonRising, game.RoleOutsider)
					}
					var notInPlay []string
					for _, r := range scriptOutsiders {
						if !realSet[r.ID] {
							notInPlay = append(notInPlay, r.ID)
						}
					}
					if len(realOutsiderIDs) == 0 {
						if len(notInPlay) > 0 {
							shownIDs = []string{notInPlay[expRandInt(len(notInPlay))]}
						}
					} else if expRandInt(3) == 0 || (len(notInPlay) == 0 && len(realOutsiderIDs) == 1) {
						shownIDs = nil // falsely claim no outsiders
					} else if len(notInPlay) > 0 {
						fakePick := notInPlay[expRandInt(len(notInPlay))]
						cp := append([]string(nil), realOutsiderIDs...)
						cp[expRandInt(len(cp))] = fakePick
						sort.Strings(cp)
						shownIDs = cp
					} else {
						// All script outsiders are in play (>1): drop one so fake list strictly differs
						dropIdx := expRandInt(len(realOutsiderIDs))
						shownIDs = append(append([]string(nil), realOutsiderIDs[:dropIdx]...), realOutsiderIDs[dropIdx+1:]...)
					}
				}

				var outsiders []string
				for _, rid := range shownIDs {
					outsiders = append(outsiders, roleCN(rid))
				}
				sort.Strings(outsiders)
				msg := "你得知：场上没有外来者"
				if len(outsiders) > 0 {
					msg = fmt.Sprintf("你得知在场的外来者有：%s", strings.Join(outsiders, "、"))
				}
				payload := map[string]string{
					"user_id":   uid,
					"role_id":   "godfather",
					"info_type": "godfather",
					"content":   "{}",
					"message":   msg,
				}
				if mal {
					payload["is_false"] = "true"
				}
				events = append(events, newEvent(cmd, "night.info", payload))
			}
		}
	}

	// 3. Exorcist notice to Demon
	if bmr.ExorcisedDemonTonight && bmr.ExorcistUserID != "" && state.DemonID != "" {
		events = append(events, newEvent(cmd, "night.info", map[string]string{
			"user_id":   state.DemonID,
			"role_id":   state.Players[state.DemonID].TrueRole,
			"info_type": "exorcist_notice",
			"content":   fmt.Sprintf(`{"exorcist":"%s"}`, bmr.ExorcistUserID),
			"message":   fmt.Sprintf("你今晚被 %s（驱魔人）驱魔，未能发动攻击！", seatCN(bmr.ExorcistUserID)),
		}))
	}

	// 4. Lunatic notice to real Demon
	if bmr.LunaticID != "" && state.DemonID != "" {
		if isFirstNight {
			msg := fmt.Sprintf("你得知 %s 是疯子（他以为自己是恶魔）", seatCN(bmr.LunaticID))
			if len(bmr.LunaticTargets) > 0 {
				var picks []string
				for _, tid := range bmr.LunaticTargets {
					picks = append(picks, seatCN(tid))
				}
				msg += fmt.Sprintf("，今晚他选择了：%s", strings.Join(picks, "、"))
			}
			events = append(events, newEvent(cmd, "night.info", map[string]string{
				"user_id":   state.DemonID,
				"role_id":   state.Players[state.DemonID].TrueRole,
				"info_type": "lunatic_notice",
				"content":   "{}",
				"message":   msg,
			}))
		} else if len(bmr.LunaticTargets) > 0 {
			var picks []string
			for _, tid := range bmr.LunaticTargets {
				picks = append(picks, seatCN(tid))
			}
			events = append(events, newEvent(cmd, "night.info", map[string]string{
				"user_id":   state.DemonID,
				"role_id":   state.Players[state.DemonID].TrueRole,
				"info_type": "lunatic_notice",
				"content":   "{}",
				"message":   fmt.Sprintf("疯子（%s）今晚选择了：%s", seatCN(bmr.LunaticID), strings.Join(picks, "、")),
			}))
		}
	}

	// 5. Chambermaid (every night): counts how many of the 2 chosen alive players woke tonight
	vortoxActive := isVortoxActiveOnBoard(state)
	for _, act := range state.NightActions {
		if !act.Completed || act.RoleID != "chambermaid" || len(act.TargetIDs) != 2 {
			continue
		}
		if p, ok := state.Players[act.UserID]; !ok || !p.Alive {
			continue
		}
		wokeCount := 0
		for _, tid := range act.TargetIDs {
			if bmr.WokeTonight[tid] {
				wokeCount++
			}
		}
		isFalse := isBMRMalfunctioning(state, act.UserID) || vortoxActive
		shown := wokeCount
		if isFalse {
			shown = pickFalseIntInRange(wokeCount, 0, 2)
		}
		msg := fmt.Sprintf("你查验了 %s 和 %s：今晚共有 %d 人因自身能力醒来",
			seatCN(act.TargetIDs[0]), seatCN(act.TargetIDs[1]), shown)
		payload := map[string]string{
			"user_id":   act.UserID,
			"role_id":   "chambermaid",
			"info_type": "chambermaid",
			"content":   fmt.Sprintf(`{"woke_count":%d}`, shown),
			"message":   msg,
		}
		if isFalse {
			payload["is_false"] = "true"
		}
		events = append(events, newEvent(cmd, "night.info", payload))
	}

	_ = judge
	return events
}

// === BMR AI JUDGE HELPERS (with rule-safe fallbacks) ===

func askBMRTargetChoice(state State, judge game.StorytellerJudge, kind, actorID string, candidates []string) string {
	if len(candidates) == 0 {
		return ""
	}
	if bmrJudge, ok := judge.(game.BMRStorytellerJudge); ok && bmrJudge != nil {
		gctx := buildGameContextWithJudge(state, judge)
		if dec, err := bmrJudge.JudgeBMRDecision(context.Background(), game.BMRDecisionRequest{
			Kind:             kind,
			Board:            game.BuildBoardSnapshot(gctx),
			ActorUserID:      actorID,
			CandidateUserIDs: candidates,
		}); err == nil && dec != nil && dec.ChosenUserID != "" {
			return dec.ChosenUserID
		}
	}
	idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(candidates))))
	return candidates[idx.Int64()]
}

func shouldPacifistSave(state State, execUID string, judge game.StorytellerJudge) bool {
	if bmrJudge, ok := judge.(game.BMRStorytellerJudge); ok && bmrJudge != nil {
		gctx := buildGameContextWithJudge(state, judge)
		if dec, err := bmrJudge.JudgeBMRDecision(context.Background(), game.BMRDecisionRequest{
			Kind:        "pacifist_save",
			Board:       game.BuildBoardSnapshot(gctx),
			ActorUserID: execUID,
		}); err == nil && dec != nil {
			return dec.BoolResult
		}
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(2))
	return n.Int64() == 1
}

func askBMRRegurgitate(state State, judge game.StorytellerJudge, candidates []string) string {
	if len(candidates) == 0 {
		return ""
	}
	if bmrJudge, ok := judge.(game.BMRStorytellerJudge); ok && bmrJudge != nil {
		gctx := buildGameContextWithJudge(state, judge)
		if dec, err := bmrJudge.JudgeBMRDecision(context.Background(), game.BMRDecisionRequest{
			Kind:             "shabaloth_regurgitate",
			Board:            game.BuildBoardSnapshot(gctx),
			CandidateUserIDs: candidates,
		}); err == nil && dec != nil {
			if dec.BoolResult {
				return dec.ChosenUserID
			}
			return ""
		}
	}
	// Default ~30% regurgitation chance
	n, _ := rand.Int(rand.Reader, big.NewInt(10))
	if n.Int64() < 3 {
		idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(candidates))))
		return candidates[idx.Int64()]
	}
	return ""
}

func shouldTinkerDieTonight(state State, tinkerID string, judge game.StorytellerJudge) bool {
	if state.NightCount <= 1 {
		return false
	}
	if bmrJudge, ok := judge.(game.BMRStorytellerJudge); ok && bmrJudge != nil {
		gctx := buildGameContextWithJudge(state, judge)
		if dec, err := bmrJudge.JudgeBMRDecision(context.Background(), game.BMRDecisionRequest{
			Kind:        "tinker_death",
			Board:       game.BuildBoardSnapshot(gctx),
			ActorUserID: tinkerID,
		}); err == nil && dec != nil {
			return dec.BoolResult
		}
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(4))
	return n.Int64() == 0
}

func buildGossipRequest(state State, bmr *BMRState) (game.BMRDecisionRequest, bool) {
	// Older games may have recorded the statement without a snapshot. Never judge
	// those claims against a later board; a human Storyteller can adjudicate them.
	if bmr.GossipBoard == nil {
		return game.BMRDecisionRequest{}, false
	}
	var candidates []string
	for uid, p := range state.Players {
		if !p.IsDM && p.Alive {
			candidates = append(candidates, uid)
		}
	}
	sort.Strings(candidates)
	return game.BMRDecisionRequest{
		Kind:             "gossip_truth",
		Board:            *bmr.GossipBoard,
		ActorUserID:      bmr.GossipSpeakerID,
		Statement:        bmr.GossipStatement,
		CandidateUserIDs: candidates,
	}, len(candidates) != 0
}

func evaluateGossipNightKill(state State, bmr *BMRState, judge game.StorytellerJudge) (string, string) {
	bmrJudge, ok := judge.(game.BMRStorytellerJudge)
	if !ok || bmrJudge == nil {
		return "", ""
	}
	req, isReady := buildGossipRequest(state, bmr)
	if !isReady {
		return "", ""
	}
	dec, err := bmrJudge.JudgeBMRDecision(context.Background(), req)
	if err == nil && dec != nil && dec.BoolResult {
		for _, candidate := range req.CandidateUserIDs {
			if candidate == dec.ChosenUserID {
				return dec.ChosenUserID, dec.Reasoning
			}
		}
	}
	return "", ""
}
