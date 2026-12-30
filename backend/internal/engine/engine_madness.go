// Daytime madness rules shared by public-chat rulings and voluntary executions.
package engine

import (
	"context"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func findMadnessViolation(judge game.SnVStorytellerJudge, board game.BoardSnapshot, actor, message string, roles []string) (string, string) {
	for _, role := range roles {
		dec, err := judge.JudgeSnVDecision(context.Background(), game.SnVDecisionRequest{
			Kind: "madness_check", Board: board, ActorUserID: actor, ChatMessage: message, ExpectedRole: role,
		})
		if err == nil && dec != nil && dec.BoolResult {
			return role, dec.Reasoning
		}
	}
	return "", ""
}

func madnessExecutionEvent(cmd types.CommandEnvelope) types.Event {
	return newEvent(cmd, "execution.resolved", map[string]string{"result": "executed", "executed": cmd.ActorUserID})
}

func isOutsiderOnBoard(state State, uid string) bool {
	r := game.GetRoleByID(state.Players[uid].TrueRole)
	return r != nil && r.Type == game.RoleOutsider
}
