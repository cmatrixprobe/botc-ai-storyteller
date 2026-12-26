// engine_takeover.go — 晚到真人玩家一键顶替 Bot 座位（继承角色、生死、夜晚信息与投票权）
package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func handleTakeoverBot(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase == PhaseEnded {
		return nil, nil, ErrPhaseEnded
	}
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	if !isOwner && !isDM {
		return nil, nil, fmt.Errorf("只有房主或说书人可以分配真人接管机器人座位")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	botUID := strings.TrimSpace(payload["bot_user_id"])
	targetUID := strings.TrimSpace(payload["target_user_id"])
	targetName := strings.TrimSpace(payload["target_name"])

	if !strings.HasPrefix(botUID, "bot-") {
		return nil, nil, fmt.Errorf("目标座位不是机器人")
	}
	if targetUID == "" || strings.HasPrefix(targetUID, "bot-") {
		return nil, nil, fmt.Errorf("接管者必须是真人玩家")
	}
	botPlayer, ok := state.Players[botUID]
	if !ok || botPlayer.IsDM {
		return nil, nil, fmt.Errorf("该机器人不在座位上")
	}
	if existing, alreadySeated := state.Players[targetUID]; alreadySeated {
		if existing.IsDM {
			return nil, nil, fmt.Errorf("说书人无法接管机器人座位")
		}
		return nil, nil, fmt.Errorf("该玩家已经在 %d 号位入座", existing.SeatNumber)
	}
	if targetName == "" {
		targetName = fmt.Sprintf("玩家%d", botPlayer.SeatNumber)
	}
	if len([]rune(targetName)) > 20 {
		targetName = string([]rune(targetName)[:20])
	}

	ev := newEvent(cmd, "bot.taken_over", map[string]string{
		"bot_user_id":    botUID,
		"target_user_id": targetUID,
		"target_name":    targetName,
		"seat_number":    fmt.Sprintf("%d", botPlayer.SeatNumber),
	})
	return []types.Event{ev}, acceptedResult(cmd.CommandID), nil
}

func swapID(cur, oldID, newID string) string {
	if cur == oldID {
		return newID
	}
	return cur
}

func swapIDSlice(s []string, oldID, newID string) []string {
	for i := range s {
		if s[i] == oldID {
			s[i] = newID
		}
	}
	return s
}

func swapBoolMapKey(m map[string]bool, oldID, newID string) {
	if m == nil {
		return
	}
	if v, ok := m[oldID]; ok {
		delete(m, oldID)
		m[newID] = v
	}
}

func swapIntMapKey(m map[string]int, oldID, newID string) {
	if m == nil {
		return
	}
	if v, ok := m[oldID]; ok {
		delete(m, oldID)
		m[newID] = v
	}
}

func (s *State) reduceBotTakenOver(event EventPayload) {
	botUID := event.Payload["bot_user_id"]
	targetUID := event.Payload["target_user_id"]
	targetName := event.Payload["target_name"]
	if botUID == "" || targetUID == "" {
		return
	}
	p, ok := s.Players[botUID]
	if !ok {
		return
	}
	delete(s.Players, botUID)
	p.UserID = targetUID
	if targetName != "" {
		p.Name = targetName
	}
	s.Players[targetUID] = p

	// Update every player's ButlerMaster reference
	for uid, pl := range s.Players {
		if pl.ButlerMaster == botUID {
			pl.ButlerMaster = targetUID
			s.Players[uid] = pl
		}
	}

	s.SeatOrder = swapIDSlice(s.SeatOrder, botUID, targetUID)
	s.DemonID = swapID(s.DemonID, botUID, targetUID)
	s.MinionIDs = swapIDSlice(s.MinionIDs, botUID, targetUID)
	s.ExecutedToday = swapID(s.ExecutedToday, botUID, targetUID)
	s.RedHerringID = swapID(s.RedHerringID, botUID, targetUID)
	s.OwnerID = swapID(s.OwnerID, botUID, targetUID)

	if s.OnTheBlock != nil {
		s.OnTheBlock.UserID = swapID(s.OnTheBlock.UserID, botUID, targetUID)
	}
	if s.Nomination != nil {
		s.Nomination.Nominator = swapID(s.Nomination.Nominator, botUID, targetUID)
		s.Nomination.Nominee = swapID(s.Nomination.Nominee, botUID, targetUID)
		s.Nomination.VoteOrder = swapIDSlice(s.Nomination.VoteOrder, botUID, targetUID)
		swapBoolMapKey(s.Nomination.Votes, botUID, targetUID)
	}
	for i := range s.NominationQueue {
		s.NominationQueue[i].Nominator = swapID(s.NominationQueue[i].Nominator, botUID, targetUID)
		s.NominationQueue[i].Nominee = swapID(s.NominationQueue[i].Nominee, botUID, targetUID)
		s.NominationQueue[i].VoteOrder = swapIDSlice(s.NominationQueue[i].VoteOrder, botUID, targetUID)
		swapBoolMapKey(s.NominationQueue[i].Votes, botUID, targetUID)
	}
	for i := range s.NightActions {
		s.NightActions[i].UserID = swapID(s.NightActions[i].UserID, botUID, targetUID)
		s.NightActions[i].TargetIDs = swapIDSlice(s.NightActions[i].TargetIDs, botUID, targetUID)
	}
	for i := range s.PendingDeaths {
		s.PendingDeaths[i].UserID = swapID(s.PendingDeaths[i].UserID, botUID, targetUID)
	}
	if s.BMR != nil {
		s.BMR.GrandchildID = swapID(s.BMR.GrandchildID, botUID, targetUID)
		s.BMR.ExorcistLastTarget = swapID(s.BMR.ExorcistLastTarget, botUID, targetUID)
		s.BMR.ExorcistUserID = swapID(s.BMR.ExorcistUserID, botUID, targetUID)
		s.BMR.DALastTarget = swapID(s.BMR.DALastTarget, botUID, targetUID)
		s.BMR.DAProtectedID = swapID(s.BMR.DAProtectedID, botUID, targetUID)
		s.BMR.PukkaPoisonedID = swapID(s.BMR.PukkaPoisonedID, botUID, targetUID)
		s.BMR.PukkaPrevPoisonedID = swapID(s.BMR.PukkaPrevPoisonedID, botUID, targetUID)
		s.BMR.ShabalothLastKills = swapIDSlice(s.BMR.ShabalothLastKills, botUID, targetUID)
		s.BMR.GossipUserID = swapID(s.BMR.GossipUserID, botUID, targetUID)
		s.BMR.PendingMoonchildTarget = swapID(s.BMR.PendingMoonchildTarget, botUID, targetUID)
		s.BMR.LunaticID = swapID(s.BMR.LunaticID, botUID, targetUID)
		s.BMR.LunaticTargets = swapIDSlice(s.BMR.LunaticTargets, botUID, targetUID)
		swapIntMapKey(s.BMR.DrunkTurns, botUID, targetUID)
		swapBoolMapKey(s.BMR.WokeTonight, botUID, targetUID)
	}
	if s.SnV != nil {
		s.SnV.GoodTwinID = swapID(s.SnV.GoodTwinID, botUID, targetUID)
		s.SnV.EvilTwinID = swapID(s.SnV.EvilTwinID, botUID, targetUID)
		s.SnV.WitchCursedID = swapID(s.SnV.WitchCursedID, botUID, targetUID)
		s.SnV.CerenovusTargetID = swapID(s.SnV.CerenovusTargetID, botUID, targetUID)
		s.SnV.PhilosopherID = swapID(s.SnV.PhilosopherID, botUID, targetUID)
		s.SnV.PhilosopherDrunkID = swapID(s.SnV.PhilosopherDrunkID, botUID, targetUID)
		s.SnV.SweetheartDrunkID = swapID(s.SnV.SweetheartDrunkID, botUID, targetUID)
		s.SnV.JugglerUserID = swapID(s.SnV.JugglerUserID, botUID, targetUID)
		s.SnV.SnakeCharmedOldDemonID = swapID(s.SnV.SnakeCharmedOldDemonID, botUID, targetUID)
		swapBoolMapKey(s.SnV.VigormortisKeptMinions, botUID, targetUID)
		swapBoolMapKey(s.SnV.VigormortisPoisonedIDs, botUID, targetUID)
		for i := range s.SnV.JugglerGuesses {
			s.SnV.JugglerGuesses[i].UserID = swapID(s.SnV.JugglerGuesses[i].UserID, botUID, targetUID)
		}
		if s.SnV.DreamerHistory != nil {
			prefix := botUID + ":"
			for k, v := range s.SnV.DreamerHistory {
				if strings.HasPrefix(k, prefix) {
					delete(s.SnV.DreamerHistory, k)
					s.SnV.DreamerHistory[targetUID+":"+strings.TrimPrefix(k, prefix)] = v
				}
			}
		}
	}
	if s.Exp != nil {
		s.Exp.MarionetteID = swapID(s.Exp.MarionetteID, botUID, targetUID)
		s.Exp.PreachedTonightID = swapID(s.Exp.PreachedTonightID, botUID, targetUID)
		s.Exp.WidowPoisonedID = swapID(s.Exp.WidowPoisonedID, botUID, targetUID)
		s.Exp.WidowNotifiedGoodID = swapID(s.Exp.WidowNotifiedGoodID, botUID, targetUID)
		s.Exp.MezephelesPendingID = swapID(s.Exp.MezephelesPendingID, botUID, targetUID)
		s.Exp.MezephelesConvertedID = swapID(s.Exp.MezephelesConvertedID, botUID, targetUID)
		s.Exp.FarmerConvertedID = swapID(s.Exp.FarmerConvertedID, botUID, targetUID)
		s.Exp.CannibalLastExecID = swapID(s.Exp.CannibalLastExecID, botUID, targetUID)
		s.Exp.BalloonistSeenIDs = swapIDSlice(s.Exp.BalloonistSeenIDs, botUID, targetUID)
		swapBoolMapKey(s.Exp.PreachedMinions, botUID, targetUID)
	}
}
