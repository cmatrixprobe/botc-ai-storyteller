package engine

import (
	"context"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

func (snv *SnVState) hasUsedSavant(actor Player, userID string, day int) bool {
	if usedDay, ok := snv.SavantUsedDayBy[userID]; ok {
		return usedDay == day
	}
	return actor.TrueRole == "savant" && snv.SavantUsedDay > 0 && snv.SavantUsedDay == day
}

func generateSavantStatements(state State, actorID string, vortox, mal bool, judge game.StorytellerJudge) ([]string, string) {
	req := game.SnVDecisionRequest{
		Kind:          "savant_statements",
		Board:         game.BuildBoardSnapshot(buildGameContext(state)),
		ActorUserID:   actorID,
		VortoxActive:  vortox,
		IsMalfunction: mal,
	}
	if snvJudge, ok := judge.(game.SnVStorytellerJudge); ok && snvJudge != nil {
		if dec, err := snvJudge.JudgeSnVDecision(context.Background(), req); err == nil && dec != nil {
			if statements, err := game.ResolveSavantStatements(req, dec.StatementIDs); err == nil {
				return statements, dec.Reasoning
			}
		}
	}
	return game.FallbackSavantStatements(req), "规则兜底：按当前魔典核实真假"
}

func answerArtistQuestion(state State, actorID, question string, vortox, mal bool, judge game.StorytellerJudge) (bool, string, bool) {
	snvJudge, ok := judge.(game.SnVStorytellerJudge)
	if !ok || snvJudge == nil {
		return false, "未配置 AI 说书人", false
	}
	dec, err := snvJudge.JudgeSnVDecision(context.Background(), game.SnVDecisionRequest{
		Kind:          "artist_question",
		Board:         game.BuildBoardSnapshot(buildGameContext(state)),
		ActorUserID:   actorID,
		Question:      question,
		VortoxActive:  vortox,
		IsMalfunction: mal,
	})
	if err != nil || dec == nil || dec.CannotAnswer || dec.ArtistTruth == nil {
		return false, "AI 说书人未返回有效回答", false
	}
	return *dec.ArtistTruth != (vortox || mal), dec.Reasoning, true
}
