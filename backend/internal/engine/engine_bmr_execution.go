// Bad Moon Rising execution protections and dusk effects shared with immediate executions.
package engine

import (
	"fmt"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type dayExecution struct {
	targetID string
	cause    string
}

func hasExecutionToday(state State) bool {
	return state.ExecutionOccurredToday || state.ExecutedToday != ""
}

func buildDayExecutionEvents(cmd types.CommandEnvelope, execution dayExecution, survived bool) []types.Event {
	result := "executed"
	if survived {
		result = "survived"
	}
	events := []types.Event{newEvent(cmd, "execution.resolved", map[string]string{
		"result": result, "executed": execution.targetID,
	})}
	if !survived {
		events = append(events, newEvent(cmd, "player.died", map[string]string{
			"user_id": execution.targetID, "cause": execution.cause,
		}))
	}
	return events
}

func resolveBMRDayExecution(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, execution dayExecution) []types.Event {
	state = state.Copy()
	bmr := ensureBMRState(&state)
	uid := execution.targetID
	survived := isBMRExecutionProtected(state, uid, bmr, judge)
	events := buildDayExecutionEvents(cmd, execution, survived)
	if !survived {
		applyEventsToState(&state, events)
		applyBMRExecutionDeathEffects(state, bmr, uid)
	}
	return append(events, emitBMRPatchEvent(cmd, bmr))
}

func isBMRExecutionProtected(state State, uid string, bmr *BMRState, judge game.StorytellerJudge) bool {
	if bmr.DAProtectedID == uid {
		return true
	}
	// No Monk/Innkeeper protection: daytime executions are not night kills.
	if protected, _ := isProtectedFromDeathBMR(state, uid, bmr, false, false); protected {
		return true
	}
	return state.Players[uid].Team == "good" && hasLivingBMRAbility(state, "pacifist") && shouldPacifistSave(state, uid, judge)
}

func hasLivingBMRAbility(state State, role string) bool {
	for uid, p := range state.Players {
		if p.Alive && hasEffectiveAbility(state, uid, role) && !isBMRMalfunctioning(state, uid) {
			return true
		}
	}
	return false
}

func applyBMRExecutionDeathEffects(state State, bmr *BMRState, uid string) {
	target := state.Players[uid]
	if target.TrueRole == "zombuul" {
		bmr.ZombuulFakeDead = !bmr.ZombuulFakeDead && !isBMRMalfunctioning(state, uid)
	}
	if role := game.GetRoleByID(target.TrueRole); role != nil && role.Type == game.RoleMinion && hasLivingBMRAbility(state, "minstrel") {
		bmr.MinstrelDrunkActive = true
		bmr.MinstrelTriggeredDay = state.DayCount
	}
	if uid == state.DemonID && !bmr.ZombuulFakeDead && !bmr.MastermindTriggered && hasLivingBMRAbility(state, "mastermind") {
		bmr.MastermindDayActive = true
		bmr.MastermindTriggered = true
		bmr.MastermindExtraDay = state.DayCount + 1
		bmr.MastermindResolving = false
	}
}

func resolveBMRExecutionAndDusk(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, bool) {
	state = state.Copy()
	bmr := ensureBMRState(&state)
	// Do not resolve the day on which Mastermind first activated.
	mastermindDusk := bmr.MastermindDayActive && (bmr.MastermindExtraDay == 0 || state.DayCount >= bmr.MastermindExtraDay)
	var events []types.Event
	if state.OnTheBlock != nil && !hasExecutionToday(state) {
		uid := state.OnTheBlock.UserID
		events = resolveBMRDayExecution(state, cmd, judge, dayExecution{targetID: uid, cause: "execution"})
		applyEventsToState(&state, events)
		if state.ExecutedToday == "" {
			target := state.Players[uid]
			events = append(events, newEvent(cmd, "public.chat", map[string]string{
				"message":     fmt.Sprintf("【黄昏处决】%d号(%s) 被送上处决台，但奇迹般地活了下来！", target.SeatNumber, target.Name),
				"sender_name": "说书人",
				"sender_seat": "-1",
			}))
		}
	}
	bmr = state.BMR
	bmr.MastermindResolving = mastermindDusk
	updateBMRDuskStatus(state, bmr)
	events = append(events, emitBMRPatchEvent(cmd, bmr))
	winEvents := checkWinCondition(state, cmd)
	return append(events, winEvents...), hasEventType(winEvents, "game.ended")
}

func updateBMRDuskStatus(state State, bmr *BMRState) {
	bmr.DiedToday = state.DaytimeDeath || state.ExecutedToday != ""
	bmr.OutsiderExecutedToday = state.DaytimeOutsiderDeath || isOutsiderOnBoard(state, state.ExecutedToday)
	for uid, turns := range bmr.DrunkTurns {
		if turns <= 1 {
			delete(bmr.DrunkTurns, uid)
		} else {
			bmr.DrunkTurns[uid] = turns - 1
		}
	}
	if bmr.MinstrelDrunkActive && bmr.MinstrelTriggeredDay < state.DayCount {
		bmr.MinstrelDrunkActive = false
	}
	bmr.DAProtectedID = ""
	bmr.ExorcisedDemonTonight = false
	bmr.ExorcistUserID = ""
	bmr.WokeTonight = make(map[string]bool)
	bmr.LunaticTargets = nil
}
