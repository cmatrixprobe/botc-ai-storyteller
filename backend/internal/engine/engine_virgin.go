package engine

import (
	"context"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func handleNomination(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	return handleNominationWithJudge(state, cmd, nil)
}

func registersAsVirginTownsfolk(state State, nominator Player, virginID string, judge game.StorytellerJudge) bool {
	role := game.GetRoleByID(nominator.TrueRole)
	if role != nil && role.Type == game.RoleTownsfolk {
		return true // character type, independent of changes to alignment
	}
	if nominator.TrueRole != "spy" || isPlayerMalfunctioning(state, nominator.UserID) {
		return false
	}
	if judge != nil {
		allowed := []string{}
		for _, r := range game.GetRolesByEditionAndType(game.Edition(state.Edition), game.RoleTownsfolk) {
			allowed = append(allowed, r.ID)
		}
		dec, err := judge.JudgeMisregistration(context.Background(), game.MisregistrationRequest{
			Board:         game.BuildBoardSnapshot(buildGameContextWithJudge(state, judge)),
			SubjectUserID: nominator.UserID, SubjectSeat: nominator.SeatNumber, SubjectRole: "spy",
			ObserverUserID: virginID, ObserverRole: "virgin", NeedSpecificRole: true, AllowedRoleIDs: allowed,
		})
		if err == nil && dec != nil {
			apparent := game.GetRoleByID(dec.ApparentRoleID)
			return dec.ShouldMisregister && (dec.ApparentRoleID == "" || (apparent != nil && apparent.Type == game.RoleTownsfolk))
		}
	}
	apparent := game.GetRoleByID(nominator.SpyApparentRole)
	return apparent != nil && apparent.Type == game.RoleTownsfolk
}
