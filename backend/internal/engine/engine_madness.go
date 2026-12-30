// Daytime madness rules shared by public-chat rulings and voluntary executions.
package engine

import (
	"context"
	"fmt"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func findMadnessViolation(judge game.SnVStorytellerJudge, board game.BoardSnapshot, actor, message string, roles []string) (string, string) {
	return findMadnessViolationCtx(context.Background(), judge, board, actor, message, roles)
}

func findMadnessViolationCtx(ctx context.Context, judge game.SnVStorytellerJudge, board game.BoardSnapshot, actor, message string, roles []string) (string, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, role := range roles {
		dec, err := judge.JudgeSnVDecision(ctx, game.SnVDecisionRequest{
			Kind: "madness_check", Board: board, ActorUserID: actor, ChatMessage: message, ExpectedRole: role,
		})
		if err == nil && dec != nil && dec.BoolResult {
			return role, dec.Reasoning
		}
	}
	return "", ""
}

func resolveMadnessExecution(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	state = state.Copy()
	var events []types.Event
	if state.Nomination != nil && !state.Nomination.Resolved {
		events = append(events, newEvent(cmd, "nomination.resolved", map[string]string{
			"result": "cancelled", "reason": "madness_execution",
		}))
	}
	target := dayExecution{targetID: cmd.ActorUserID, cause: "madness"}
	_, hasBMR, _ := detectPresentEditions(state)
	if hasBMR || state.BMR != nil || state.Edition == string(game.EditionBadMoonRising) {
		events = append(events, resolveBMRDayExecution(state, cmd, judge, target)...)
	} else {
		events = append(events, buildDayExecutionEvents(cmd, target, false)...)
	}
	applyEventsToState(&state, events)
	events = append(events, announceMadnessExecution(state, cmd))
	if state.SnV != nil {
		state.SnV.CerenovusTargetID = ""
		state.SnV.CerenovusMadRole = ""
		state.SnV.CerenovusChallengePending = false
		events = append(events, emitSnVPatchEvent(cmd, state.SnV))
	}
	return append(events, finishMadnessDay(state, cmd, judge)...)
}

func announceMadnessExecution(state State, cmd types.CommandEnvelope) types.Event {
	seat := state.Players[cmd.ActorUserID].SeatNumber
	message := fmt.Sprintf("⚡ %d号玩家因打破疯狂规则被说书人当场处决！", seat)
	if state.ExecutedToday == "" {
		message = fmt.Sprintf("⚡ %d号玩家因打破疯狂规则被说书人处决，但活了下来！", seat)
	}
	cmd.ActorUserID = "autodm"
	return newEvent(cmd, "public.chat", map[string]string{"sender_name": "说书人", "sender_seat": "-1", "message": message})
}

func finishMadnessDay(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	var events []types.Event
	var ended bool
	mixed := isMixedEditionBoard(state)
	switch {
	case mixed:
		events, ended = resolveMixedExecutionAndDusk(state, cmd, judge)
	case state.Edition == string(game.EditionBadMoonRising):
		events, ended = resolveBMRExecutionAndDusk(state, cmd, judge)
	default:
		events, ended = resolveSnVExecutionAndDusk(state, cmd)
	}

	if ended {
		return events
	}
	applyEventsToState(&state, events)
	if !mixed {
		hooks := applyCrossEditionDeathHooksDusk(state, cmd)
		events = append(events, hooks...)
		applyEventsToState(&state, hooks)
	}
	return append(events, buildNightTransitionEventsWithJudge(state, cmd, judge)...)
}

func isOutsiderOnBoard(state State, uid string) bool {
	r := game.GetRoleByID(state.Players[uid].TrueRole)
	return r != nil && r.Type == game.RoleOutsider
}
