// engine_night_phases.go — 夜晚二段唤醒状态机（守鸦人夜死查验 / 理发师夜死恶魔换角）
//
// 负责在夜晚常规行动结算完成后，按顺序拦截天亮、保存本夜真实死亡座位（PendingNightDeathSeats），
// 依次执行守鸦人查验与理发师换角（支持跳过与房主应急跳过），全部完成后准确携带 night_deaths 推进天亮。
package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func findNightKilledRavenkeeper(beforeState, afterState State) string {
	if beforeState.Phase == PhaseFirstNight {
		return ""
	}
	for uid, beforeP := range beforeState.Players {
		if beforeP.IsDM || !beforeP.Alive {
			continue
		}
		afterP, ok := afterState.Players[uid]
		if !ok || afterP.Alive {
			continue
		}
		isRealRK := hasEffectiveAbility(beforeState, uid, "ravenkeeper")
		isFakeRK := (beforeP.TrueRole == "drunk" || beforeP.TrueRole == "marionette") && beforeP.Role == "ravenkeeper"
		if isRealRK || isFakeRK {
			return uid
		}
	}
	return ""
}

func findNightKilledBarberDemon(beforeState, afterState State) string {
	if beforeState.Phase == PhaseFirstNight {
		return ""
	}
	wasBarberDied := beforeState.SnV != nil && beforeState.SnV.BarberDied
	nowBarberDied := afterState.SnV != nil && afterState.SnV.BarberDied
	if wasBarberDied || !nowBarberDied {
		return ""
	}
	return aliveDemonForBarberSwap(afterState)
}

func aliveDemonForBarberSwap(state State) string {
	if state.DemonID == "" {
		return ""
	}
	if demon, ok := state.Players[state.DemonID]; ok && !demon.IsDM && (demon.Alive || (demon.TrueRole == "zombuul" && state.BMR != nil && state.BMR.ZombuulFakeDead)) {
		return state.DemonID
	}
	return ""
}

func buildNightDeathsRecordedEvent(state State, resolveEvents []types.Event, cmd types.CommandEnvelope) types.Event {
	seats := collectNightDeathSeatNumbers(state, resolveEvents)
	raw, _ := json.Marshal(seats)
	return newEvent(cmd, "night.deaths.recorded", map[string]string{
		"seats": string(raw),
	})
}

func buildPhaseDayPayloadFromRecordedDeaths(state State) map[string]string {
	seats := append([]int(nil), state.PendingNightDeathSeats...)
	sort.Ints(seats)
	if seats == nil {
		seats = []int{}
	}
	payload := map[string]string{"night_deaths": "[]", "day_count": strconv.Itoa(state.DayCount + 1)}
	if raw, err := json.Marshal(seats); err == nil {
		payload["night_deaths"] = string(raw)
	}
	return payload
}

func buildBarberSwapPauseEvents(state State, demonID string, cmd types.CommandEnvelope) []types.Event {
	order := len(state.NightActions) + 1
	return []types.Event{
		newEvent(cmd, "barber_swap.pending", map[string]string{"user_id": demonID}),
		newEvent(cmd, "night.action.queued", map[string]string{
			"user_id":     demonID,
			"role_id":     "barber_swap",
			"order":       fmt.Sprintf("%d", order),
			"action_type": string(game.ActionSelectTwo),
		}),
		newEvent(cmd, "night.action.prompt", map[string]string{
			"user_id":     demonID,
			"role_id":     "barber_swap",
			"order":       fmt.Sprintf("%d", order),
			"action_type": string(game.ActionSelectTwo),
		}),
	}
}

// maybePauseForSecondPhaseNightWake checks whether Ravenkeeper and/or Barber died tonight and
// emits pause + prompt events (plus night.deaths.recorded so phase.day preserves night_deaths!).
func maybePauseForSecondPhaseNightWake(beforeState, afterState State, cmd types.CommandEnvelope, resolveEvents []types.Event) []types.Event {
	rkUID := findNightKilledRavenkeeper(beforeState, afterState)
	barberDemonID := findNightKilledBarberDemon(beforeState, afterState)
	if rkUID == "" && barberDemonID == "" {
		return nil
	}

	events := []types.Event{buildNightDeathsRecordedEvent(afterState, resolveEvents, cmd)}
	if rkUID != "" {
		order := len(afterState.NightActions) + 1
		events = append(events,
			newEvent(cmd, "ravenkeeper.pending", map[string]string{"user_id": rkUID}),
			newEvent(cmd, "night.action.queued", map[string]string{
				"user_id":     rkUID,
				"role_id":     "ravenkeeper",
				"order":       fmt.Sprintf("%d", order),
				"action_type": string(game.ActionSelectOne),
			}),
			newEvent(cmd, "night.action.prompt", map[string]string{
				"user_id":     rkUID,
				"role_id":     "ravenkeeper",
				"order":       fmt.Sprintf("%d", order),
				"action_type": string(game.ActionSelectOne),
			}),
		)
		return events
	}

	events = append(events, buildBarberSwapPauseEvents(afterState, barberDemonID, cmd)...)
	return events
}

// resolveRavenkeeperWakeAndChain completes Ravenkeeper's second-phase wake, chains into Barber swap if
// Barber also died tonight, and otherwise advances to dawn preserving tonight's night_deaths.
func resolveRavenkeeperWakeAndChain(state State, cmd types.CommandEnvelope, targetIDs []string, skippedByHost bool, judge game.StorytellerJudge) []types.Event {
	rkUID := state.RavenkeeperPendingID
	targetsJSON, _ := json.Marshal(targetIDs)
	compPayload := map[string]string{
		"user_id": rkUID,
		"role_id": "ravenkeeper",
		"targets": string(targetsJSON),
	}
	if skippedByHost {
		compPayload["result"] = "skipped_by_host"
	}
	events := []types.Event{
		newEvent(cmd, "night.action.completed", compPayload),
		newEvent(cmd, "ravenkeeper.resolved", map[string]string{"user_id": rkUID}),
	}

	if !skippedByHost && len(targetIDs) > 0 {
		tid := targetIDs[0]
		if target, ok := state.Players[tid]; ok && !target.IsDM {
			ctx := buildGameContextWithJudge(state, judge)
			agent := game.NewNightAgent(ctx)
			res, err := agent.ResolveAbility(game.AbilityRequest{
				UserID:       rkUID,
				RoleID:       "ravenkeeper",
				TargetIDs:    []string{tid},
				IsFirstNight: false,
				NightNumber:  state.NightCount,
			})
			shownRole := target.TrueRole
			isFalse := false
			if err == nil && res != nil && res.Information != nil {
				isFalse = res.Information.IsFalse
				if m, ok := res.Information.Content.(map[string]interface{}); ok {
					if r, ok := m["role"].(string); ok && r != "" {
						shownRole = r
					}
				}
			} else {
				isFalse = isPlayerMalfunctioning(state, rkUID) || isVortoxActiveOnBoard(state)
				if isFalse {
					shownRole = pickRandomEditionRoleExcluding(state.Edition, target.TrueRole)
				}
			}
			roleCN := roleNameCN(shownRole)
			infoPayload := map[string]string{
				"user_id":   rkUID,
				"role_id":   "ravenkeeper",
				"info_type": "ravenkeeper",
				"content":   fmt.Sprintf(`{"target":"%s","role":"%s"}`, tid, shownRole),
				"message":   fmt.Sprintf("你临终查验了 %d号(%s)，得知其角色为【%s】", target.SeatNumber, target.Name, roleCN),
			}
			if isFalse {
				infoPayload["is_false"] = "true"
			}
			events = append(events, newEvent(cmd, "night.info", infoPayload))

			nowMs := fmt.Sprintf("%d", time.Now().UnixMilli())
			for _, rec := range ctx.Decisions {
				playerName := ""
				if p, ok := state.Players[rec.UserID]; ok {
					playerName = p.Name
				}
				given := rec.GivenResult
				if rec.Reasoning != "" {
					given = fmt.Sprintf("%s（AI平衡理由：%s）", rec.GivenResult, rec.Reasoning)
				}
				events = append(events, newEvent(cmd, "ai.decision", map[string]string{
					"night":        fmt.Sprintf("%d", state.NightCount),
					"user_id":      rec.UserID,
					"player_name":  playerName,
					"role":         rec.Role,
					"targets":      rec.Targets,
					"true_result":  rec.TrueResult,
					"given_result": given,
					"is_poisoned":  fmt.Sprintf("%t", rec.IsPoisoned),
					"is_drunk":     fmt.Sprintf("%t", rec.IsDrunk),
					"timestamp":    nowMs,
				}))
			}
		}
	}

	stateCopy := state.Copy()
	applyEventsToState(&stateCopy, events)

	// Chain into Barber swap if Barber ALSO died tonight!
	if stateCopy.SnV != nil && stateCopy.SnV.BarberDied {
		if demonID := aliveDemonForBarberSwap(stateCopy); demonID != "" {
			events = append(events, buildBarberSwapPauseEvents(stateCopy, demonID, cmd)...)
			return events
		}
	}

	events = append(events, newEvent(cmd, "phase.day", buildPhaseDayPayloadFromRecordedDeaths(stateCopy)))
	events = append(events, checkWinCondition(stateCopy, cmd)...)
	return events
}

// resolveBarberSwapWake completes Barber's second-phase Demon swap (or skip) and advances to dawn preserving night_deaths (M-03).
func resolveBarberSwapWake(state State, cmd types.CommandEnvelope, targetIDs []string, skippedByHost bool) []types.Event {
	demonID := state.BarberSwapDemonID
	targetsJSON, _ := json.Marshal(targetIDs)
	compPayload := map[string]string{
		"user_id": demonID,
		"role_id": "barber_swap",
		"targets": string(targetsJSON),
	}
	if skippedByHost {
		compPayload["result"] = "skipped_by_host"
	}
	events := []types.Event{
		newEvent(cmd, "night.action.completed", compPayload),
		newEvent(cmd, "barber_swap.resolved", map[string]string{"user_id": demonID}),
	}

	stateCopy := state.Copy()
	applyEventsToState(&stateCopy, events)

	snv := ensureSnVState(&stateCopy).Copy()
	if !skippedByHost {
		swapEvs := executeBarberSwap(&stateCopy, snv, cmd, demonID, targetIDs)
		events = append(events, swapEvs...)
		applyEventsToState(&stateCopy, swapEvs)
	} else {
		snv.BarberDied = false
	}
	patchEv := emitSnVPatchEvent(cmd, snv)
	events = append(events, patchEv)
	applyEventsToState(&stateCopy, []types.Event{patchEv})

	events = append(events, newEvent(cmd, "phase.day", buildPhaseDayPayloadFromRecordedDeaths(stateCopy)))
	events = append(events, checkWinCondition(stateCopy, cmd)...)
	return events
}
