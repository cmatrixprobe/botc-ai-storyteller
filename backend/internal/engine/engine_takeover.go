// engine_takeover.go — 晚到真人玩家一键顶替 Bot 座位 / 离线座位重绑（继承角色、生死、夜晚信息与投票权）
package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func handleNicknameReclaim(state State, cmd types.CommandEnvelope, name string) ([]types.Event, *types.CommandResult, error) {
	oldID := cmd.ReclaimSeatFrom
	old, exists := state.Players[oldID]
	if state.Phase == PhaseEnded || !exists || old.IsDM || oldID == cmd.ActorUserID || strings.HasPrefix(oldID, "bot-") {
		return nil, nil, fmt.Errorf("原座位当前不可回座")
	}
	if name == "" || !strings.EqualFold(strings.TrimSpace(old.Name), name) {
		return nil, nil, fmt.Errorf("原座位昵称已变更")
	}
	if len([]rune(name)) > 20 {
		name = string([]rune(name)[:20])
	}
	ev := newEvent(cmd, "seat.rebound", map[string]string{
		"old_user_id": oldID, "new_user_id": cmd.ActorUserID, "name": name,
		"seat_number": fmt.Sprintf("%d", old.SeatNumber), "reason": "reclaimed_same_nickname",
	})
	return []types.Event{ev}, acceptedResult(cmd.CommandID), nil
}

func handleTakeoverBot(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase == PhaseEnded {
		return nil, nil, ErrPhaseEnded
	}
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	if !isOwner && !isDM {
		return nil, nil, fmt.Errorf("只有房主或说书人可以分配真人接管座位")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	sourceUID := strings.TrimSpace(payload["bot_user_id"])
	targetUID := strings.TrimSpace(payload["target_user_id"])
	targetName := strings.TrimSpace(payload["target_name"])

	if sourceUID == "" {
		return nil, nil, fmt.Errorf("未指定目标座位")
	}
	if targetUID == "" || strings.HasPrefix(targetUID, "bot-") {
		return nil, nil, fmt.Errorf("接管者必须是真人玩家")
	}
	sourcePlayer, ok := state.Players[sourceUID]
	if !ok || sourcePlayer.IsDM {
		if strings.HasPrefix(sourceUID, "bot-") {
			return nil, nil, fmt.Errorf("该机器人不在座位上")
		}
		return nil, nil, fmt.Errorf("目标座位不存在或为说书人")
	}
	if existing, alreadySeated := state.Players[targetUID]; alreadySeated {
		if existing.IsDM {
			return nil, nil, fmt.Errorf("说书人无法接管机器人座位")
		}
		return nil, nil, fmt.Errorf("该玩家已经在 %d 号位入座", existing.SeatNumber)
	}
	if targetName == "" {
		targetName = fmt.Sprintf("玩家%d", sourcePlayer.SeatNumber)
	}
	if len([]rune(targetName)) > 20 {
		targetName = string([]rune(targetName)[:20])
	}

	if strings.HasPrefix(sourceUID, "bot-") {
		ev := newEvent(cmd, "bot.taken_over", map[string]string{
			"bot_user_id":    sourceUID,
			"target_user_id": targetUID,
			"target_name":    targetName,
			"seat_number":    fmt.Sprintf("%d", sourcePlayer.SeatNumber),
		})
		return []types.Event{ev}, acceptedResult(cmd.CommandID), nil
	}

	// Offline human seat -> rebind to the online spectator's new user_id (preserves role/seat/state).
	// The API layer enforces that the old seat owner is actually offline before dispatching.
	ev := newEvent(cmd, "seat.rebound", map[string]string{
		"old_user_id": sourceUID,
		"new_user_id": targetUID,
		"name":        targetName,
		"seat_number": fmt.Sprintf("%d", sourcePlayer.SeatNumber),
		"reason":      "host_assigned",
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

func swapDreamerHistory(m map[string][2]string, oldID, newID string) {
	if m == nil {
		return
	}
	prefix := oldID + ":"
	for k, v := range m {
		if strings.HasPrefix(k, prefix) {
			delete(m, k)
			m[newID+":"+strings.TrimPrefix(k, prefix)] = v
		}
	}
}

func (s *State) reduceBotTakenOver(event EventPayload) {
	s.rebindPlayerID(event.Payload["bot_user_id"], event.Payload["target_user_id"], event.Payload["target_name"])
}

func (s *State) reduceSeatRebound(event EventPayload) {
	newUID := event.Payload["new_user_id"]
	if newUID == "" {
		newUID = event.Actor
	}
	s.rebindPlayerID(event.Payload["old_user_id"], newUID, event.Payload["name"])
}

// rebindPlayerID moves an existing seat/role state from oldID to newID while updating
// every user_id reference across nominations, night actions, demon/minion lists and edition state.
func (s *State) rebindPlayerID(oldID, newID, newName string) {
	oldID = strings.TrimSpace(oldID)
	newID = strings.TrimSpace(newID)
	if oldID == "" || newID == "" || oldID == newID {
		return
	}
	p, ok := s.Players[oldID]
	if !ok {
		return
	}
	delete(s.Players, oldID)
	p.UserID = newID
	if newName != "" {
		p.Name = newName
	}
	s.Players[newID] = p

	// Update every player's ButlerMaster reference
	for uid, pl := range s.Players {
		if pl.ButlerMaster == oldID {
			pl.ButlerMaster = newID
			s.Players[uid] = pl
		}
	}

	s.SeatOrder = swapIDSlice(s.SeatOrder, oldID, newID)
	s.DemonID = swapID(s.DemonID, oldID, newID)
	s.MinionIDs = swapIDSlice(s.MinionIDs, oldID, newID)
	s.ExecutedToday = swapID(s.ExecutedToday, oldID, newID)
	s.ExecutionTargetToday = swapID(s.ExecutionTargetToday, oldID, newID)
	s.RedHerringID = swapID(s.RedHerringID, oldID, newID)
	s.OwnerID = swapID(s.OwnerID, oldID, newID)
	s.RavenkeeperPendingID = swapID(s.RavenkeeperPendingID, oldID, newID)
	s.BarberSwapDemonID = swapID(s.BarberSwapDemonID, oldID, newID)

	if s.OnTheBlock != nil {
		s.OnTheBlock.UserID = swapID(s.OnTheBlock.UserID, oldID, newID)
	}
	if s.Nomination != nil {
		s.Nomination.Nominator = swapID(s.Nomination.Nominator, oldID, newID)
		s.Nomination.Nominee = swapID(s.Nomination.Nominee, oldID, newID)
		s.Nomination.VoteOrder = swapIDSlice(s.Nomination.VoteOrder, oldID, newID)
		swapBoolMapKey(s.Nomination.Votes, oldID, newID)
	}
	for i := range s.NominationQueue {
		s.NominationQueue[i].Nominator = swapID(s.NominationQueue[i].Nominator, oldID, newID)
		s.NominationQueue[i].Nominee = swapID(s.NominationQueue[i].Nominee, oldID, newID)
		s.NominationQueue[i].VoteOrder = swapIDSlice(s.NominationQueue[i].VoteOrder, oldID, newID)
		swapBoolMapKey(s.NominationQueue[i].Votes, oldID, newID)
	}
	for i := range s.NightActions {
		s.NightActions[i].UserID = swapID(s.NightActions[i].UserID, oldID, newID)
		s.NightActions[i].TargetIDs = swapIDSlice(s.NightActions[i].TargetIDs, oldID, newID)
	}
	for kind, uid := range s.NightPreKillChoices {
		s.NightPreKillChoices[kind] = swapID(uid, oldID, newID)
	}
	for i := range s.PendingDeaths {
		s.PendingDeaths[i].UserID = swapID(s.PendingDeaths[i].UserID, oldID, newID)
	}
	for i := range s.AIDecisionLog {
		s.AIDecisionLog[i].UserID = swapID(s.AIDecisionLog[i].UserID, oldID, newID)
	}
	if s.PendingRuling != nil {
		pr := s.PendingRuling
		pr.MayorUserID = swapID(pr.MayorUserID, oldID, newID)
		pr.DefaultMayorBounceID = swapID(pr.DefaultMayorBounceID, oldID, newID)
		for i := range pr.Actions {
			pr.Actions[i].UserID = swapID(pr.Actions[i].UserID, oldID, newID)
			pr.Actions[i].TargetIDs = swapIDSlice(pr.Actions[i].TargetIDs, oldID, newID)
		}
		for i := range pr.MayorBounceCandidates {
			pr.MayorBounceCandidates[i].UserID = swapID(pr.MayorBounceCandidates[i].UserID, oldID, newID)
		}
		for i := range pr.InfoDrafts {
			pr.InfoDrafts[i].UserID = swapID(pr.InfoDrafts[i].UserID, oldID, newID)
		}
		swapDreamerHistory(pr.PreviewDreamerHistory, oldID, newID)
	}
	if s.BMR != nil {
		s.BMR.GrandchildID = swapID(s.BMR.GrandchildID, oldID, newID)
		s.BMR.ExorcistLastTarget = swapID(s.BMR.ExorcistLastTarget, oldID, newID)
		s.BMR.ExorcistUserID = swapID(s.BMR.ExorcistUserID, oldID, newID)
		s.BMR.DALastTarget = swapID(s.BMR.DALastTarget, oldID, newID)
		s.BMR.DAProtectedID = swapID(s.BMR.DAProtectedID, oldID, newID)
		s.BMR.PukkaPoisonedID = swapID(s.BMR.PukkaPoisonedID, oldID, newID)
		s.BMR.PukkaPrevPoisonedID = swapID(s.BMR.PukkaPrevPoisonedID, oldID, newID)
		s.BMR.ShabalothLastKills = swapIDSlice(s.BMR.ShabalothLastKills, oldID, newID)
		s.BMR.GossipUserID = swapID(s.BMR.GossipUserID, oldID, newID)
		s.BMR.PendingMoonchildTarget = swapID(s.BMR.PendingMoonchildTarget, oldID, newID)
		s.BMR.LunaticID = swapID(s.BMR.LunaticID, oldID, newID)
		s.BMR.LunaticTargets = swapIDSlice(s.BMR.LunaticTargets, oldID, newID)
		swapIntMapKey(s.BMR.DrunkTurns, oldID, newID)
		swapBoolMapKey(s.BMR.WokeTonight, oldID, newID)
	}
	if s.SnV != nil {
		s.SnV.GoodTwinID = swapID(s.SnV.GoodTwinID, oldID, newID)
		s.SnV.EvilTwinID = swapID(s.SnV.EvilTwinID, oldID, newID)
		s.SnV.WitchCursedID = swapID(s.SnV.WitchCursedID, oldID, newID)
		s.SnV.CerenovusTargetID = swapID(s.SnV.CerenovusTargetID, oldID, newID)
		s.SnV.CerenovusActorID = swapID(s.SnV.CerenovusActorID, oldID, newID)
		s.SnV.CerenovusChosenTargetID = swapID(s.SnV.CerenovusChosenTargetID, oldID, newID)
		s.SnV.PhilosopherID = swapID(s.SnV.PhilosopherID, oldID, newID)
		s.SnV.PhilosopherDrunkID = swapID(s.SnV.PhilosopherDrunkID, oldID, newID)
		s.SnV.SweetheartDrunkID = swapID(s.SnV.SweetheartDrunkID, oldID, newID)
		s.SnV.JugglerUserID = swapID(s.SnV.JugglerUserID, oldID, newID)
		s.SnV.SnakeCharmedOldDemonID = swapID(s.SnV.SnakeCharmedOldDemonID, oldID, newID)
		swapBoolMapKey(s.SnV.VigormortisKeptMinions, oldID, newID)
		swapBoolMapKey(s.SnV.VigormortisPoisonedIDs, oldID, newID)
		for i := range s.SnV.JugglerGuesses {
			s.SnV.JugglerGuesses[i].UserID = swapID(s.SnV.JugglerGuesses[i].UserID, oldID, newID)
		}
		swapDreamerHistory(s.SnV.DreamerHistory, oldID, newID)
		swapBoolMapKey(s.SnV.ArtistUsedBy, oldID, newID)
		swapIntMapKey(s.SnV.SavantUsedDayBy, oldID, newID)
	}
	if s.Exp != nil {
		s.Exp.MarionetteID = swapID(s.Exp.MarionetteID, oldID, newID)
		s.Exp.PreachedTonightID = swapID(s.Exp.PreachedTonightID, oldID, newID)
		s.Exp.WidowPoisonedID = swapID(s.Exp.WidowPoisonedID, oldID, newID)
		s.Exp.WidowNotifiedGoodID = swapID(s.Exp.WidowNotifiedGoodID, oldID, newID)
		s.Exp.MezephelesPendingID = swapID(s.Exp.MezephelesPendingID, oldID, newID)
		s.Exp.MezephelesConvertedID = swapID(s.Exp.MezephelesConvertedID, oldID, newID)
		s.Exp.FarmerConvertedID = swapID(s.Exp.FarmerConvertedID, oldID, newID)
		s.Exp.CannibalLastExecID = swapID(s.Exp.CannibalLastExecID, oldID, newID)
		s.Exp.BalloonistSeenIDs = swapIDSlice(s.Exp.BalloonistSeenIDs, oldID, newID)
		swapBoolMapKey(s.Exp.PreachedMinions, oldID, newID)
	}
}
