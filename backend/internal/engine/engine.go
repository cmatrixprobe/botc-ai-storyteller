// Package engine 游戏命令处理器，路由 28 种命令到具体 handler 并生成事件
//
// [IN]  internal/game（角色定义、夜晚行动解析、游戏初始化）
// [IN]  internal/types（命令与事件类型）
// [OUT] room（HandleCommand 命令分发）
// [OUT] agent（状态类型与工具调用）
// [POS] 游戏状态机核心，所有游戏逻辑的中枢
package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

var (
	ErrPhaseEnded               = errors.New("game already ended")
	ErrInvalidPhase             = errors.New("invalid phase for this action")
	ErrPlayerNotFound           = errors.New("player not found")
	ErrInvalidTarget            = errors.New("invalid target")
	ErrAlreadyNominated         = errors.New("already nominated today")
	ErrAlreadyVoted             = errors.New("already voted")
	ErrNoGhostVote              = errors.New("no ghost vote remaining")
	ErrNominationActive         = errors.New("nomination already in progress")
	ErrExecutionAlreadyOccurred = errors.New("an execution already occurred today")
)

func HandleCommand(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	return HandleCommandWithJudge(state, cmd, nil)
}

func HandleCommandWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	return HandleCommandWithJudgeCtx(context.Background(), state, cmd, judge)
}

func HandleCommandWithJudgeCtx(ctx context.Context, state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cmd.Type == "reset_room" {
		return handleResetRoom(state, cmd)
	}
	if state.Phase == PhaseEnded {
		return nil, nil, ErrPhaseEnded
	}
	switch cmd.Type {
	case "join":
		return handleJoin(state, cmd)
	case "leave":
		return handleLeave(state, cmd)
	case "claim_dm":
		return handleClaimDM(state, cmd)
	case "leave_dm":
		return handleLeaveDM(state, cmd)
	case "dm_resolve_night":
		return handleDMResolveNight(state, cmd)
	case "dm_override_player":
		return handleDMOverridePlayer(state, cmd)
	case "dm_send_info":
		return handleDMSendInfo(state, cmd)
	case "dm_announce":
		return handleDMAnnounce(state, cmd)
	case "set_name":
		return handleSetName(state, cmd)
	case "kick_player":
		return handleKickPlayer(state, cmd)
	case "transfer_owner":
		return handleTransferOwner(state, cmd)
	case "takeover_bot":
		return handleTakeoverBot(state, cmd)
	case "shuffle_seats":
		return handleShuffleSeats(state, cmd)
	case "claim_seat":
		return handleClaimSeat(state, cmd)
	case "room_settings":
		return handleRoomSettings(state, cmd)
	case "start_game":
		return handleStartGameWithJudge(state, cmd, judge)
	case "public_chat":
		return handlePublicChatWithJudgeCtx(ctx, state, cmd, judge)
	case "whisper":
		return handleWhisper(state, cmd)
	case "evil_team_chat":
		return handleEvilTeamChat(state, cmd)
	case "nominate":
		return handleNominationWithJudge(state, cmd, judge)
	case "end_defense":
		return handleEndDefense(state, cmd)
	case "vote":
		return handleVote(state, cmd)
	case "force_skip_vote":
		return handleForceSkipVote(state, cmd)
	case "resolve_nomination":
		return handleResolveNomination(state, cmd)
	case "ability.use":
		return handleAbilityWithJudge(state, cmd, judge)
	case "force_skip_night_action":
		return handleForceSkipNightAction(state, cmd, judge)
	case "advance_phase":
		return handleAdvancePhaseWithJudge(state, cmd, judge)
	case "write_event":
		return handleWriteEvent(state, cmd)
	case "slayer_shot":
		return handleSlayerShot(state, cmd)
	case "gossip_claim":
		return handleGossipClaim(state, cmd)
	case "moonchild_choose":
		return handleMoonchildChoose(state, cmd)
	case "savant_visit":
		return handleSavantVisit(state, cmd, judge)
	case "artist_ask":
		return handleArtistAsk(state, cmd, judge)
	case "juggler_guess":
		return handleJugglerGuess(state, cmd)
	case "klutz_choose":
		return handleKlutzChoose(state, cmd)
	case "break_madness":
		return handleBreakMadness(state, cmd, judge)
	case "cerenovus_challenge":
		return handleCerenovusChallenge(state, cmd)
	case "dismiss_madness_challenge":
		return handleDismissMadnessChallenge(state, cmd)
	case "amnesiac_guess":
		return handleAmnesiacGuess(state, cmd)
	case "mezepheles_confirm":
		return handleMezephelesConfirm(state, cmd)
	// FIX-12/13/14: Handle autodm-only command types
	case "close_vote":
		return handleCloseVote(state, cmd)
	case "request_action":
		return handleRequestAction(state, cmd)
	case "set_timer":
		return handleSetTimer(state, cmd)
	case "extend_time":
		return handleExtendTime(state, cmd)
	case "night_timeout":
		return handleNightTimeout(state, cmd)
	default:
		return nil, nil, fmt.Errorf("unknown command type: %s", cmd.Type)
	}
}

func handleJoin(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if _, exists := state.Players[cmd.ActorUserID]; exists {
		return nil, nil, fmt.Errorf("player already joined")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)

	// The seat candidate comes only from the server's nickname lookup.
	if cmd.ReclaimSeatFrom != "" {
		return handleNicknameReclaim(state, cmd, strings.TrimSpace(payload["name"]))
	}

	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("cannot join after game started")
	}

	// Enforce MaxPlayers seat capacity so seated count never exceeds room limit (e.g. 9/7).
	// If a real human joins a full lobby that contains bots, automatically vacate the highest-seat bot to make room!
	maxPlayers := state.MaxPlayers
	if maxPlayers <= 0 {
		maxPlayers = 15
	}
	seatedCount := 0
	highestBotID := ""
	highestBotSeat := -1
	for uid, p := range state.Players {
		if !p.IsDM {
			seatedCount++
			if strings.HasPrefix(uid, "bot-") && (p.SeatNumber > highestBotSeat || (p.SeatNumber == highestBotSeat && uid > highestBotID)) {
				highestBotID = uid
				highestBotSeat = p.SeatNumber
			}
		}
	}
	var preEvents []types.Event
	evictedBotID := ""
	isJoiningBot := strings.HasPrefix(cmd.ActorUserID, "bot-")
	if seatedCount >= maxPlayers {
		if !isJoiningBot && highestBotID != "" {
			evictedBotID = highestBotID
			ev := newEvent(cmd, "player.left", map[string]string{
				"user_id":     evictedBotID,
				"seat_number": fmt.Sprintf("%d", highestBotSeat),
				"reason":      "replaced_by_human",
			})
			ev.ActorUserID = evictedBotID
			preEvents = append(preEvents, ev)
		} else {
			return nil, nil, fmt.Errorf("房间座位已满（%d/%d），请房主调大人数上限后再加入", seatedCount, maxPlayers)
		}
	}

	// Pick lowest unoccupied seat number so kicking and rejoining never creates duplicate seats.
	usedSeats := make(map[int]bool, len(state.Players))
	for uid, p := range state.Players {
		if p.IsDM || (evictedBotID != "" && uid == evictedBotID) {
			continue
		}
		if p.SeatNumber > 0 {
			usedSeats[p.SeatNumber] = true
		}
	}
	seatNum := 1
	for usedSeats[seatNum] {
		seatNum++
	}

	name := strings.TrimSpace(payload["name"])
	if name == "" || name == "Player" {
		name = fmt.Sprintf("玩家%d", seatNum)
	}
	if !isJoiningBot && !isPlaceholderLobbyName(name) {
		for uid, p := range state.Players {
			if (evictedBotID != "" && uid == evictedBotID) || uid == cmd.ActorUserID {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(p.Name), name) {
				return nil, nil, fmt.Errorf("房间内已有玩家使用昵称「%s」，请更换昵称", name)
			}
		}
	}

	eventPayload := map[string]string{
		"role":        "player",
		"name":        name,
		"seat_number": fmt.Sprintf("%d", seatNum),
	}

	return append(preEvents, newEvent(cmd, "player.joined", eventPayload)), acceptedResult(cmd.CommandID), nil
}

func isPlaceholderLobbyName(name string) bool {
	s := strings.TrimSpace(name)
	if s == "" || strings.EqualFold(s, "player") {
		return true
	}
	return strings.HasPrefix(s, "玩家")
}

func handleSetName(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if _, exists := state.Players[cmd.ActorUserID]; !exists {
		return nil, nil, fmt.Errorf("player not in room")
	}
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	name := strings.TrimSpace(payload["name"])
	if name == "" {
		return nil, nil, fmt.Errorf("name required")
	}
	if len([]rune(name)) > 20 {
		name = string([]rune(name)[:20])
	}
	if !isPlaceholderLobbyName(name) {
		for uid, p := range state.Players {
			if uid == cmd.ActorUserID {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(p.Name), name) {
				return nil, nil, fmt.Errorf("房间内已有玩家使用昵称「%s」，请换一个昵称", name)
			}
		}
	}
	return []types.Event{newEvent(cmd, "player.renamed", map[string]string{
		"user_id": cmd.ActorUserID,
		"name":    name,
	})}, acceptedResult(cmd.CommandID), nil
}

func handleKickPlayer(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("can only kick players in lobby")
	}
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	if !isOwner && !isDM {
		return nil, nil, fmt.Errorf("only room owner or DM can kick players")
	}
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	targetID := payload["user_id"]
	if targetID == "" || targetID == cmd.ActorUserID {
		return nil, nil, fmt.Errorf("invalid kick target")
	}
	if targetID == state.OwnerID && !isOwner {
		return nil, nil, fmt.Errorf("cannot kick room owner")
	}
	if _, exists := state.Players[targetID]; !exists {
		return nil, nil, fmt.Errorf("target player not in room")
	}
	ev := newEvent(cmd, "player.left", map[string]string{"user_id": targetID, "kicked": "true"})
	ev.ActorUserID = targetID
	return []types.Event{ev}, acceptedResult(cmd.CommandID), nil
}

func handleResetRoom(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase == PhaseLobby {
		return nil, acceptedResult(cmd.CommandID), nil
	}
	if state.Phase != PhaseEnded {
		return nil, nil, fmt.Errorf("can only reset room after game ended")
	}
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	if !isOwner && !isDM {
		return nil, nil, fmt.Errorf("only room owner or DM can start a rematch")
	}
	return []types.Event{newEvent(cmd, "room.reset", map[string]string{
		"reset_by": cmd.ActorUserID,
	})}, acceptedResult(cmd.CommandID), nil
}

func handleShuffleSeats(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("can only shuffle seats in lobby")
	}
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	if !isOwner && !isDM {
		return nil, nil, fmt.Errorf("only room owner or DM can shuffle seats")
	}
	seatedIDs := make([]string, 0, len(state.Players))
	for _, uid := range state.SeatOrder {
		if p, ok := state.Players[uid]; ok && !p.IsDM {
			seatedIDs = append(seatedIDs, uid)
		}
	}
	for uid, p := range state.Players {
		if p.IsDM {
			continue
		}
		found := false
		for _, id := range seatedIDs {
			if id == uid {
				found = true
				break
			}
		}
		if !found {
			seatedIDs = append(seatedIDs, uid)
		}
	}
	if len(seatedIDs) < 2 {
		return nil, acceptedResult(cmd.CommandID), nil
	}
	// Fisher-Yates shuffle with crypto/rand
	for i := len(seatedIDs) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			continue
		}
		j := int(n.Int64())
		seatedIDs[i], seatedIDs[j] = seatedIDs[j], seatedIDs[i]
	}
	seatMap := make(map[string]int, len(seatedIDs))
	for i, uid := range seatedIDs {
		seatMap[uid] = i + 1
	}
	raw, _ := json.Marshal(seatMap)
	return []types.Event{newEvent(cmd, "seats.shuffled", map[string]string{
		"seats": string(raw),
	})}, acceptedResult(cmd.CommandID), nil
}

func handleLeave(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if _, exists := state.Players[cmd.ActorUserID]; !exists {
		return nil, nil, fmt.Errorf("player not in room")
	}
	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("cannot leave after game started")
	}
	return []types.Event{newEvent(cmd, "player.left", nil)}, acceptedResult(cmd.CommandID), nil
}

func handleClaimSeat(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("cannot claim seat after game started")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)

	seatNum := payload["seat_number"]
	if seatNum == "" {
		return nil, nil, fmt.Errorf("seat_number required")
	}
	parsed, err := json.Number(seatNum).Int64()
	if err != nil || parsed < 1 {
		return nil, nil, fmt.Errorf("invalid seat_number")
	}
	maxSeats := state.MaxPlayers
	if maxSeats < 5 {
		maxSeats = 15
	}
	if int(parsed) > maxSeats {
		return nil, nil, fmt.Errorf("seat_number exceeds room capacity (%d)", maxSeats)
	}
	for uid, other := range state.Players {
		if !other.IsDM && other.SeatNumber == int(parsed) && uid != cmd.ActorUserID {
			return nil, nil, fmt.Errorf("seat %d is already occupied", parsed)
		}
	}

	// If player is not yet seated in state.Players (e.g. left seat earlier, joined while room was full,
	// or initial WS join frame was dropped), allow clicking an empty seat to directly join at that seat!
	p, exists := state.Players[cmd.ActorUserID]
	if !exists {
		seatedCount := 0
		for _, pl := range state.Players {
			if !pl.IsDM {
				seatedCount++
			}
		}
		if seatedCount >= maxSeats {
			return nil, nil, fmt.Errorf("房间座位已满（%d/%d），请房主调大人数上限后再入座", seatedCount, maxSeats)
		}
		name := strings.TrimSpace(payload["name"])
		if name == "" || name == "Player" {
			name = fmt.Sprintf("玩家%d", parsed)
		}
		return []types.Event{newEvent(cmd, "player.joined", map[string]string{
			"role":        "player",
			"name":        name,
			"seat_number": seatNum,
		})}, acceptedResult(cmd.CommandID), nil
	}

	if p.IsDM {
		return nil, nil, fmt.Errorf("Storyteller cannot sit in a player seat")
	}

	return []types.Event{newEvent(cmd, "seat.claimed", map[string]string{"seat_number": seatNum})}, acceptedResult(cmd.CommandID), nil
}

func isPrivilegedActor(state State, userID string) bool {
	return userID == state.OwnerID || state.Players[userID].IsDM || userID == "autodm"
}

func hasAnyEffectiveAbility(state State, roleID string) bool {
	for uid, p := range state.Players {
		if p.Alive && !p.IsDM && hasEffectiveAbility(state, uid, roleID) {
			return true
		}
	}
	return false
}

func validateNightActionTargets(state State, actorID, roleID string, targetIDs []string, targetRole string) error {
	if len(targetIDs) == 0 {
		return nil
	}
	switch roleID {
	case "monk":
		if targetIDs[0] == actorID {
			return fmt.Errorf("僧侣不能保护自己")
		}
	case "butler":
		if targetIDs[0] == actorID {
			return fmt.Errorf("管家不能选择自己作为主人")
		}
	case "dreamer", "seamstress", "chambermaid":
		for _, tid := range targetIDs {
			if tid == actorID {
				return fmt.Errorf("该角色不能选择自己")
			}
		}
	case "sailor":
		if tp, ok := state.Players[targetIDs[0]]; !ok || !tp.Alive {
			return fmt.Errorf("水手只能选择存活玩家")
		}
	case "devilsadvocate":
		if tp, ok := state.Players[targetIDs[0]]; !ok || !tp.Alive {
			return fmt.Errorf("魔鬼代言人只能选择存活玩家")
		}
		if state.BMR != nil && state.BMR.DALastTarget != "" && targetIDs[0] == state.BMR.DALastTarget {
			return fmt.Errorf("魔鬼代言人不能连续两晚选择同一名玩家")
		}
	case "exorcist":
		if state.BMR != nil && state.BMR.ExorcistLastTarget != "" && targetIDs[0] == state.BMR.ExorcistLastTarget {
			return fmt.Errorf("驱魔人不能连续两晚选择同一名玩家")
		}
	}
	_ = targetRole
	return nil
}

func handleRoomSettings(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("cannot change settings after game started")
	}
	if state.OwnerID != "" && !isPrivilegedActor(state, cmd.ActorUserID) {
		return nil, nil, fmt.Errorf("只有房主或说书人可以修改房间设置")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)

	eventPayload := map[string]string{}
	var extraEvents []types.Event
	if ed, ok := payload["edition"]; ok {
		edition, err := game.NormalizeEdition(ed)
		if err != nil {
			return nil, nil, err
		}
		eventPayload["edition"] = string(edition)
	}
	if mp, ok := payload["max_players"]; ok {
		if parsed, err := json.Number(mp).Int64(); err == nil {
			newMax := int(parsed)
			seatedCount := 0
			usedSeats := make(map[int]bool, len(state.Players))
			var overflowUIDs []string
			for uid, p := range state.Players {
				if !p.IsDM {
					seatedCount++
					if p.SeatNumber > 0 && p.SeatNumber <= newMax {
						usedSeats[p.SeatNumber] = true
					} else if p.SeatNumber > newMax {
						overflowUIDs = append(overflowUIDs, uid)
					}
				}
			}
			if newMax < 5 || newMax > 15 {
				return nil, nil, fmt.Errorf("人数上限需在 5~15 之间")
			}
			if newMax < seatedCount {
				return nil, nil, fmt.Errorf("当前已有 %d 人入座，请先踢出多余玩家再调小人数上限", seatedCount)
			}
			// Compact any player sitting on a seat index > newMax into the lowest free seat <= newMax
			// so reducing from 7 -> 6/5 cleanly collapses the lobby grid to 6/5 seats!
			for _, uid := range overflowUIDs {
				targetSeat := 1
				for usedSeats[targetSeat] && targetSeat <= newMax {
					targetSeat++
				}
				if targetSeat <= newMax {
					usedSeats[targetSeat] = true
					ev := newEvent(cmd, "seat.claimed", map[string]string{"seat_number": fmt.Sprintf("%d", targetSeat)})
					ev.ActorUserID = uid
					extraEvents = append(extraEvents, ev)
				}
			}
		}
		eventPayload["max_players"] = mp
	}
	if ds, ok := payload["discussion_duration_sec"]; ok {
		eventPayload["discussion_duration_sec"] = ds
	}

	events := append([]types.Event{newEvent(cmd, "room.settings.changed", eventPayload)}, extraEvents...)
	return events, acceptedResult(cmd.CommandID), nil
}

func handleStartGame(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	return handleStartGameWithJudge(state, cmd, nil)
}

func handleStartGameWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("cannot start game outside lobby")
	}
	if state.OwnerID != "" && !isPrivilegedActor(state, cmd.ActorUserID) {
		return nil, nil, fmt.Errorf("只有房主或说书人可以开始游戏")
	}

	// Count non-DM players
	playerCount := 0
	var userIDs []string
	var seatOrder []int

	for uid, p := range state.Players {
		if !p.IsDM {
			playerCount++
			userIDs = append(userIDs, uid)
			seatOrder = append(seatOrder, p.SeatNumber)
		}
	}

	if playerCount < 5 {
		return nil, nil, fmt.Errorf("need at least 5 players, have %d", playerCount)
	}
	if playerCount > 15 {
		return nil, nil, fmt.Errorf("too many players, max 15, have %d", playerCount)
	}

	// Parse optional custom_roles from payload (injected by AI Composer)
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	edition, err := game.NormalizeEdition(state.Edition)
	if err != nil {
		return nil, nil, err
	}
	var customRoles []string
	if isPrivilegedActor(state, cmd.ActorUserID) || state.OwnerID == "" {
		if cr, ok := payload["custom_roles"]; ok && cr != "" {
			_ = json.Unmarshal([]byte(cr), &customRoles)
		}
	}

	// Use SetupAgent to assign roles (with optional AI Storyteller opening balance)
	setupConfig := game.SetupConfig{
		PlayerCount: playerCount,
		Edition:     string(edition),
		CustomRoles: customRoles,
		Judge:       judge,
	}
	setupAgent := game.NewSetupAgent(setupConfig)
	result, err := setupAgent.GenerateAssignments(userIDs, seatOrder)
	if err != nil {
		return nil, nil, fmt.Errorf("role assignment failed: %w", err)
	}

	events := []types.Event{newEvent(cmd, "game.started", nil)}

	// Create role assignment events
	for userID, assignment := range result.Assignments {
		role := game.GetRoleByID(assignment.Role)
		teamStr := "good"
		if role != nil && role.Team == game.TeamEvil {
			teamStr = "evil"
		}

		payload := map[string]string{
			"user_id":   userID,
			"role":      assignment.PerceivedRole,
			"true_role": assignment.TrueRole,
			"team":      teamStr,
		}

		if game.IsDemonRole(assignment.TrueRole) {
			payload["is_demon"] = "true"
		}
		if role != nil && role.Type == game.RoleMinion && assignment.TrueRole != "marionette" {
			payload["is_minion"] = "true"
		}

		// Spy: emit apparent role for info resolution
		if assignment.SpyApparentRole != "" {
			payload["spy_apparent_role"] = assignment.SpyApparentRole
		}

		events = append(events, newEvent(cmd, "role.assigned", payload))
	}

	// Assign bluffs to demon
	if len(result.BluffRoles) > 0 {
		bluffsJSON, _ := json.Marshal(result.BluffRoles)
		events = append(events, newEvent(cmd, "bluffs.assigned", map[string]string{
			"bluffs": string(bluffsJSON),
		}))
	}

	// Assign red herring for fortune teller (prefer AI Storyteller balanced choice, fallback to random)
	var fortuneTellerID string
	var goodPlayerIDs []string
	goodPlayerSet := make(map[string]bool)
	for userID, assignment := range result.Assignments {
		if assignment.TrueRole == "fortuneteller" {
			fortuneTellerID = userID
		}
		if assignment.Team == game.TeamGood && assignment.TrueRole != "fortuneteller" {
			goodPlayerIDs = append(goodPlayerIDs, userID)
			goodPlayerSet[userID] = true
		}
	}
	if fortuneTellerID != "" && len(goodPlayerIDs) > 0 {
		chosenRedHerring := result.RedHerringID
		if !goodPlayerSet[chosenRedHerring] {
			rhIdx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(goodPlayerIDs))))
			chosenRedHerring = goodPlayerIDs[rhIdx.Int64()]
		}
		events = append(events, newEvent(cmd, "red_herring.assigned", map[string]string{
			"user_id": chosenRedHerring,
		}))
	}

	if result.JudgeReasoning != "" {
		events = append(events, newEvent(cmd, "ai.decision", map[string]string{
			"night":        "0",
			"role":         "storyteller_setup",
			"true_result":  "opening_balance",
			"given_result": result.JudgeReasoning,
			"timestamp":    fmt.Sprintf("%d", time.Now().UnixMilli()),
		}))
	}

	// Initialize BMR state for BMR or curated/mixed editions containing BMR roles (Grandmother, Lunatic, etc.)
	lunaticID := ""
	hasBMRSetup := edition == game.EditionBadMoonRising || edition == game.EditionBrokenCircles || edition == game.EditionUncertainDeath || edition == game.EditionCatfishing || result.GrandchildID != ""
	for uid, a := range result.Assignments {
		if a.TrueRole == "lunatic" {
			lunaticID = uid
			hasBMRSetup = true
			break
		}
	}
	if hasBMRSetup {
		bmrInit := &BMRState{
			GrandchildID: result.GrandchildID,
			LunaticID:    lunaticID,
			DrunkTurns:   make(map[string]int),
			WokeTonight:  make(map[string]bool),
		}
		events = append(events, emitBMRPatchEvent(cmd, bmrInit))
	}

	// Initialize SnV state for SnV or curated/mixed editions containing SnV roles
	evilTwinID := ""
	hasSnVSetup := edition == game.EditionSectsAndViolet || edition == game.EditionBrokenCircles || edition == game.EditionUncertainDeath || edition == game.EditionCatfishing
	for uid, a := range result.Assignments {
		if a.TrueRole == "eviltwin" {
			evilTwinID = uid
			hasSnVSetup = true
			break
		}
	}
	if hasSnVSetup {
		snvInit := &SnVState{
			EvilTwinID:             evilTwinID,
			GoodTwinID:             result.GoodTwinID,
			VigormortisKeptMinions: make(map[string]bool),
			VigormortisPoisonedIDs: make(map[string]bool),
		}
		events = append(events, emitSnVPatchEvent(cmd, snvInit))
	}

	// Initialize Experimental state when any of the 8 experimental roles is in play
	events = append(events, buildExpInitEvents(cmd, result)...)

	// Queue first night actions
	for _, action := range result.NightOrder {
		actionType := ""
		if r := game.GetRoleByID(action.RoleID); r != nil {
			actionType = string(r.FirstNightActionType)
		}
		events = append(events, newEvent(cmd, "night.action.queued", map[string]string{
			"user_id":     action.UserID,
			"role_id":     action.RoleID,
			"order":       fmt.Sprintf("%d", action.Order),
			"action_type": actionType,
		}))
	}
	// Auto-complete no_action roles (e.g. Imp first night)
	events = append(events, buildNoActionCompletions(cmd, result.NightOrder)...)

	// Transition to first night
	events = append(events, newEvent(cmd, "phase.first_night", map[string]string{}))

	// 首夜开始时：邪恶阵营互认（爪牙认恶魔、恶魔认爪牙+伪装角色）
	events = append(events, buildTeamRecognitionFromSetup(cmd, result)...)

	// 寡妇官方规则（G03）：首夜在选下毒目标前先查看完整魔典
	workingForWidow := state.Copy()
	applyEventsToState(&workingForWidow, events)
	events = append(events, buildWidowFirstNightGrimoireEvents(workingForWidow, cmd)...)

	// Prompt the first actionable player (sequential night actions)
	queuedActions := buildEngineNightActions(result.NightOrder, true)
	autoCompleted := buildNoActionSet(result.NightOrder)
	for i := range queuedActions {
		if autoCompleted[queuedActions[i].UserID] {
			queuedActions[i].Completed = true
		}
	}
	prompts := buildFirstPrompt(cmd, queuedActions)
	if len(prompts) > 0 {
		events = append(events, prompts...)
	} else {
		// All First Night roles are passive info roles (e.g. Clockmaker/Balloonist/Amnesiac/Mezepheles):
		// immediately resolve & distribute First Night info and dawn to Day 1!
		working := state.Copy()
		applyEventsToState(&working, events)
		if hasHumanDM(working) {
			events = append(events, buildNightRulingPendingEvent(working, cmd, judge))
		} else {
			resEvs := resolveNightAuto(working, cmd, judge)
			events = append(events, resEvs...)
			resolved := working.Copy()
			applyResolveEffects(&resolved, resEvs)
			infoEvs := distributeNightInfoAuto(resolved, cmd, judge)
			events = append(events, infoEvs...)
			events = append(events, newEvent(cmd, "phase.day", buildPhaseDayPayload(resolved, resEvs)))
			events = append(events, checkWinCondition(resolved, cmd)...)
		}
	}

	return events, acceptedResult(cmd.CommandID), nil
}

func handlePublicChat(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	return handlePublicChatWithJudge(state, cmd, nil)
}

func handlePublicChatWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	return handlePublicChatWithJudgeCtx(context.Background(), state, cmd, judge)
}

func handlePublicChatWithJudgeCtx(ctx context.Context, state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	if payload == nil {
		payload = map[string]string{}
	}
	if payload["message"] == "" {
		return nil, nil, fmt.Errorf("message required")
	}

	player := state.Players[cmd.ActorUserID]
	if player.Name != "" {
		payload["sender_name"] = player.Name
		payload["sender_seat"] = fmt.Sprintf("%d", player.SeatNumber)
	} else {
		payload["sender_name"] = cmd.ActorUserID
		payload["sender_seat"] = "0"
	}

	events := []types.Event{newEvent(cmd, "public.chat", payload)}
	// Mezepheles secret-word listener: silently arms evil conversion when first good player says the secret word
	if mezEvents := checkMezephelesPublicChat(state, cmd, payload["message"]); len(mezEvents) > 0 {
		events = append(events, mezEvents...)
		// A madness execution in the same command may immediately settle the night.
		state = state.Copy()
		applyEventsToState(&state, mezEvents)
	}
	// SnV Cerenovus / Mutant madness listener: only invokes LLM for the active mad target / sober alive Mutant!
	events = append(events, checkSnVMadnessPublicChatCtx(ctx, state, cmd, payload["message"], judge)...)
	return events, acceptedResult(cmd.CommandID), nil
}

func handleEvilTeamChat(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	player, ok := state.Players[cmd.ActorUserID]
	if !ok {
		return nil, nil, fmt.Errorf("player not found")
	}
	if player.Team != "evil" || player.TrueRole == "marionette" {
		return nil, nil, fmt.Errorf("only evil players can use evil team chat")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	if payload == nil || payload["message"] == "" {
		return nil, nil, fmt.Errorf("message required")
	}

	payload["sender_name"] = player.Name
	payload["sender_seat"] = fmt.Sprintf("%d", player.SeatNumber)

	return []types.Event{newEvent(cmd, "evil_team.chat", payload)}, acceptedResult(cmd.CommandID), nil
}

func handleWhisper(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	if payload == nil || payload["to_user_id"] == "" || payload["message"] == "" {
		return nil, nil, fmt.Errorf("invalid whisper payload")
	}
	if _, ok := state.Players[payload["to_user_id"]]; !ok {
		return nil, nil, fmt.Errorf("recipient not in room")
	}

	sender := state.Players[cmd.ActorUserID]
	payload["sender_name"] = sender.Name
	payload["sender_seat"] = fmt.Sprintf("%d", sender.SeatNumber)

	return []types.Event{newEvent(cmd, "whisper.sent", payload)}, acceptedResult(cmd.CommandID), nil
}

func handleNominationWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseDay && state.Phase != PhaseNomination {
		return nil, nil, ErrInvalidPhase
	}
	if hasExecutionToday(state) {
		return nil, nil, ErrExecutionAlreadyOccurred
	}
	if state.Nomination != nil && !state.Nomination.Resolved {
		return nil, nil, ErrNominationActive
	}

	// FIX-17: Allow autodm to proxy nominations. When autodm sends this command,
	// the actual nominator comes from the payload "nominator" field. If absent,
	// pick the first alive player who hasn't nominated yet.
	actorID := cmd.ActorUserID
	if actorID == "autodm" {
		var payload map[string]string
		_ = json.Unmarshal(cmd.Payload, &payload)
		if nominatorID, ok := payload["nominator"]; ok && nominatorID != "" {
			actorID = nominatorID
		} else {
			// Find any alive player who hasn't nominated as proxy
			for _, uid := range state.SeatOrder {
				p := state.Players[uid]
				if p.Alive && !p.HasNominated {
					actorID = uid
					break
				}
			}
		}
	}

	nominator := state.Players[actorID]
	if !nominator.Alive {
		return nil, nil, fmt.Errorf("dead players cannot nominate")
	}
	if nominator.HasNominated {
		return nil, nil, ErrAlreadyNominated
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	nomineeID := payload["nominee"]
	if nomineeID == "" {
		return nil, nil, fmt.Errorf("nominee required")
	}

	nominee, ok := state.Players[nomineeID]
	if !ok {
		return nil, nil, ErrPlayerNotFound
	}
	if nominee.WasNominated {
		return nil, nil, fmt.Errorf("player already nominated today")
	}

	events := []types.Event{
		newEvent(cmd, "nomination.created", map[string]string{
			"nominee":           nomineeID,
			"nominee_seat":      fmt.Sprintf("%d", nominee.SeatNumber),
			"nominator_seat":    fmt.Sprintf("%d", nominator.SeatNumber),
			"nominator_user_id": actorID,
			"vote_order":        buildVoteOrderJSON(state, nominee.SeatNumber),
		}),
	}

	// Emit timer for defense phase countdown
	defenseDeadline := time.Now().Add(time.Duration(state.Config.DefenseDurationSec) * time.Second).UnixMilli()
	events = append(events, newEvent(cmd, "timer.set", map[string]string{
		"timer_type": "defense",
		"deadline":   fmt.Sprintf("%d", defenseDeadline),
	}))

	// Check for Virgin ability — official BotC rules (B04 & B05):
	// 1. The 1st time Virgin is nominated by ANY player (even Outsider/Minion/Demon or while poisoned/drunk),
	//    Virgin's one-time "1st time" condition is permanently consumed (reminder: no_ability).
	// 2. If Virgin is sober & healthy AND nominator is a Townsfolk, the nominator is IMMEDIATELY EXECUTED,
	//    consuming today's execution, clearing OnTheBlock, and ending the day (entering night)!
	virginTriggered := false
	if nominee.Alive && hasEffectiveAbility(state, nomineeID, "virgin") {
		virginUsed := false
		for _, r := range nominee.Reminders {
			if r == "no_ability" {
				virginUsed = true
				break
			}
		}
		if !virginUsed {
			// Always consume Virgin's 1st nomination regardless of nominator type or Virgin's health (B05)
			events = append(events, newEvent(cmd, "reminder.added", map[string]string{
				"user_id":  nomineeID,
				"reminder": "no_ability",
			}))
			if !isPlayerMalfunctioning(state, nomineeID) && registersAsVirginTownsfolk(state, nominator, nomineeID, judge) {
				virginTriggered = true
				events = append(events,
					newEvent(cmd, "execution.resolved", map[string]string{
						"result":   "executed",
						"executed": actorID,
					}),
					newEvent(cmd, "player.died", map[string]string{
						"user_id": actorID,
						"cause":   "execution",
					}),
					newEvent(cmd, "nomination.resolved", map[string]string{
						"result": "cancelled",
						"reason": "virgin_triggered",
					}),
				)
			}
		}
	}

	// SnV hooks on nomination (works across ALL editions containing Witch / Town Crier, not only snv — E02!)
	if state.SnV != nil || hasAnyEffectiveAbility(state, "towncrier") {
		snv := ensureSnVState(&state).Copy()
		snvDirty := false
		if r := game.GetRoleByID(nominator.TrueRole); r != nil && r.Type == game.RoleMinion {
			snv.MinionNominatedToday = true
			snvDirty = true
		}
		if !virginTriggered && snv.WitchCursedID == actorID && state.GetAliveCount() > 3 {
			// Verify Witch is still alive & not malfunctioning/preached
			witchActive := false
			for uid, wp := range state.Players {
				if wp.TrueRole == "witch" && (wp.Alive || snv.VigormortisKeptMinions[uid]) && !isPlayerMalfunctioning(state, uid) {
					witchActive = true
					break
				}
			}
			if witchActive {
				events = append(events, newEvent(cmd, "player.died", map[string]string{
					"user_id": actorID,
					"cause":   "witch_curse",
				}))
			}
			snv.WitchCursedID = ""
			snvDirty = true
		}
		if snvDirty {
			events = append(events, emitSnVPatchEvent(cmd, snv))
		}
	}

	// If Virgin executed the nominator, check win conditions and immediately end the day (transition to night — B04)!
	if virginTriggered {
		resolvedState := state.Copy()
		applyEventsToState(&resolvedState, events)
		events = append(events, applyExpDuskTracking(resolvedState, cmd)...)
		winEvents := checkWinCondition(resolvedState, cmd)
		if len(winEvents) > 0 {
			events = append(events, winEvents...)
			applyEventsToState(&resolvedState, winEvents)
			if hasEventType(winEvents, "game.ended") {
				return events, acceptedResult(cmd.CommandID), nil
			}
		}
		events = append(events, buildNightTransitionEventsWithJudge(resolvedState, cmd, judge)...)
	}

	return events, acceptedResult(cmd.CommandID), nil
}

// buildVoteOrderJSON generates the clockwise voting sequence starting from
// the seat after the nominee. Only includes eligible voters (alive or has ghost vote).
// Returns a JSON-serialized array of seat numbers for frontend consumption.
// The backend stores user_ids in Nomination.VoteOrder (built by reducer).
func buildVoteOrderJSON(state State, nomineeSeat int) string {
	n := len(state.SeatOrder)
	if n == 0 {
		return "[]"
	}
	// Find nominee index in SeatOrder
	nomineeIdx := -1
	for i, uid := range state.SeatOrder {
		if state.Players[uid].SeatNumber == nomineeSeat {
			nomineeIdx = i
			break
		}
	}
	if nomineeIdx < 0 {
		return "[]"
	}
	// Build ordered seats starting from nominee+1, wrapping around (nominee last)
	seats := []int{}
	for offset := 1; offset <= n; offset++ {
		idx := (nomineeIdx + offset) % n
		uid := state.SeatOrder[idx]
		p := state.Players[uid]
		if !p.IsDM && (p.Alive || p.HasGhostVote) {
			seats = append(seats, p.SeatNumber)
		}
	}
	data, _ := json.Marshal(seats)
	return string(data)
}

func handleEndDefense(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Nomination == nil || state.SubPhase != SubPhaseDefense {
		return nil, nil, fmt.Errorf("no defense phase active")
	}

	// Only nominator, nominee, room owner, DM, or autodm can end defense
	isNominator := cmd.ActorUserID == state.Nomination.Nominator
	isNominee := cmd.ActorUserID == state.Nomination.Nominee
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	isAutoDM := cmd.ActorUserID == "autodm" || cmd.ActorUserID == "auto-dm"

	if !isNominator && !isNominee && !isOwner && !isDM && !isAutoDM {
		return nil, nil, fmt.Errorf("only nominator, nominee, owner, DM, or autodm can end defense")
	}

	if !isDM && !isAutoDM && !isOwner {
		if isNominator && state.Nomination.NominatorEnded {
			return nil, nil, fmt.Errorf("nominator has already ended defense")
		}
		if isNominee && state.Nomination.NomineeEnded {
			return nil, nil, fmt.Errorf("nominee has already ended defense")
		}
	}

	// Owner acts as emergency override only when not the active nominator/nominee or when forcing skip
	var endPayload map[string]string
	_ = json.Unmarshal(cmd.Payload, &endPayload)
	forceOverride := endPayload["force"] == "true"

	if isDM || isAutoDM || (isOwner && (forceOverride || (!isNominator && !isNominee))) {
		votingDeadline := time.Now().Add(time.Duration(state.Config.VotingDurationSec) * time.Duration(len(state.Players)) * time.Second).UnixMilli()
		events := []types.Event{
			newEvent(cmd, "defense.progress", map[string]string{
				"user_id": state.Nomination.Nominator,
			}),
			newEvent(cmd, "defense.progress", map[string]string{
				"user_id": state.Nomination.Nominee,
			}),
			newEvent(cmd, "defense.ended", nil),
			newEvent(cmd, "timer.set", map[string]string{
				"timer_type": "voting",
				"deadline":   fmt.Sprintf("%d", votingDeadline),
			}),
		}
		return events, acceptedResult(cmd.CommandID), nil
	}

	if state.Nomination.Nominator != state.Nomination.Nominee {
		if !state.Nomination.NominatorEnded && !isNominator {
			return nil, nil, fmt.Errorf("nominator must end defense first")
		}
		if state.Nomination.NominatorEnded && !state.Nomination.NomineeEnded && !isNominee {
			return nil, nil, fmt.Errorf("nominee must end defense next")
		}
	}

	progressUserID := state.Nomination.Nominator
	if isNominee {
		progressUserID = state.Nomination.Nominee
	}

	events := []types.Event{newEvent(cmd, "defense.progress", map[string]string{
		"user_id": progressUserID,
	})}

	nominatorEnded := state.Nomination.NominatorEnded || isNominator
	nomineeEnded := state.Nomination.NomineeEnded || isNominee
	if !nominatorEnded || !nomineeEnded {
		return events, acceptedResult(cmd.CommandID), nil
	}

	// Emit timer for voting phase countdown
	votingDeadline := time.Now().Add(time.Duration(state.Config.VotingDurationSec) * time.Duration(len(state.Players)) * time.Second).UnixMilli()
	events = append(events,
		newEvent(cmd, "defense.ended", nil),
		newEvent(cmd, "timer.set", map[string]string{
			"timer_type": "voting",
			"deadline":   fmt.Sprintf("%d", votingDeadline),
		}),
	)

	return events, acceptedResult(cmd.CommandID), nil
}

func handleVote(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Nomination == nil || state.Nomination.Resolved {
		return nil, nil, fmt.Errorf("no active nomination")
	}
	if state.SubPhase != SubPhaseVoting {
		return nil, nil, fmt.Errorf("not in voting phase")
	}

	voter := state.Players[cmd.ActorUserID]

	// Check if already voted
	if _, voted := state.Nomination.Votes[cmd.ActorUserID]; voted {
		return nil, nil, ErrAlreadyVoted
	}

	// Dead players can only vote if they have ghost vote
	if !voter.Alive && !voter.HasGhostVote {
		return nil, nil, ErrNoGhostVote
	}

	// Sequential voting: only the current voter may vote
	if err := validateSequentialVoter(state, cmd.ActorUserID); err != nil {
		return nil, nil, err
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	vote := payload["vote"]
	if vote != "yes" && vote != "no" {
		return nil, nil, fmt.Errorf("vote must be yes or no")
	}

	// Butler check (official BotC rules adapted for clockwise sequential voting):
	// - Dead or poisoned/drunk Butler has NO restriction.
	// - If Master already voted NO (or has no vote left in this nomination), block YES with clear Chinese error.
	// - If Master sits AFTER Butler in VoteOrder (has not voted yet), ALLOW Butler to cast YES;
	//   resolveNomination will exclude Butler's YES vote if Master ultimately does not vote YES!
	if vote == "yes" && voter.Alive && hasEffectiveAbility(state, cmd.ActorUserID, "butler") &&
		voter.ButlerMaster != "" && !isPlayerMalfunctioning(state, cmd.ActorUserID) {
		masterVote, masterVoted := state.Nomination.Votes[voter.ButlerMaster]
		if masterVoted {
			if !masterVote {
				return nil, nil, fmt.Errorf("你是管家，你的主人本轮未投赞成票，无法投赞成票")
			}
		} else {
			masterCanVoteLater := false
			if len(state.Nomination.VoteOrder) > 0 {
				for i := state.Nomination.CurrentVoterIdx + 1; i < len(state.Nomination.VoteOrder); i++ {
					if state.Nomination.VoteOrder[i] == voter.ButlerMaster {
						masterCanVoteLater = true
						break
					}
				}
			} else if mp, ok := state.Players[voter.ButlerMaster]; ok && (mp.Alive || mp.HasGhostVote) {
				masterCanVoteLater = true
			}
			if !masterCanVoteLater {
				return nil, nil, fmt.Errorf("你是管家，你的主人本轮已无投票权，无法投赞成票")
			}
		}
	}

	events := []types.Event{newEvent(cmd, "vote.cast", map[string]string{
		"vote":       vote,
		"voter_seat": fmt.Sprintf("%d", voter.SeatNumber),
	})}

	// Flowergirl hook: record if Demon voted "yes" today across ALL editions (not only snv — F02!)
	if vote == "yes" && cmd.ActorUserID == state.DemonID && (state.SnV != nil || editionAllowsRole(state, "flowergirl")) {
		snv := ensureSnVState(&state).Copy()
		if !snv.DemonVotedToday {
			snv.DemonVotedToday = true
			events = append(events, emitSnVPatchEvent(cmd, snv))
		}
	}

	// Record vote locally for auto-resolve check
	state.Nomination.Votes[cmd.ActorUserID] = vote == "yes"
	nextIdx := state.Nomination.CurrentVoterIdx + 1

	// Check if this was the last voter
	if nextIdx >= len(state.Nomination.VoteOrder) {
		_, resolveEvents := resolveVoteAndCheckWin(state, cmd)
		events = append(events, resolveEvents...)
	}

	return events, acceptedResult(cmd.CommandID), nil
}

// validateSequentialVoter checks that the actor is the current voter in order.
func validateSequentialVoter(state State, actorID string) error {
	nom := state.Nomination
	if len(nom.VoteOrder) == 0 {
		return nil // No order set (legacy), allow any voter
	}
	if nom.CurrentVoterIdx >= len(nom.VoteOrder) {
		return fmt.Errorf("all voters have already voted")
	}
	currentVoter := nom.VoteOrder[nom.CurrentVoterIdx]
	if actorID != currentVoter {
		return fmt.Errorf("not your turn to vote, waiting for seat to vote first")
	}
	return nil
}

// handleForceSkipVote lets the room owner / DM cast "no" on behalf of the currently
// blocking voter in sequential voting (anti-stall safeguard for disconnected phones).
func handleForceSkipVote(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	isAutoDM := cmd.ActorUserID == "autodm" || cmd.ActorUserID == "auto-dm"
	if !isOwner && !isDM && !isAutoDM {
		return nil, nil, fmt.Errorf("only room owner or DM can force skip vote")
	}
	if state.Nomination == nil || state.Nomination.Resolved || state.SubPhase != SubPhaseVoting {
		return nil, nil, fmt.Errorf("not in voting phase")
	}
	if state.Nomination.CurrentVoterIdx >= len(state.Nomination.VoteOrder) {
		return nil, nil, fmt.Errorf("all voters have already voted")
	}
	stuckVoterID := state.Nomination.VoteOrder[state.Nomination.CurrentVoterIdx]
	stuckVoter := state.Players[stuckVoterID]

	voteEv := newEvent(cmd, "vote.cast", map[string]string{
		"vote":           "no",
		"voter_seat":     fmt.Sprintf("%d", stuckVoter.SeatNumber),
		"forced_by_host": "true",
	})
	voteEv.ActorUserID = stuckVoterID

	events := []types.Event{voteEv}
	state.Nomination.Votes[stuckVoterID] = false
	nextIdx := state.Nomination.CurrentVoterIdx + 1
	if nextIdx >= len(state.Nomination.VoteOrder) {
		_, resolveEvents := resolveVoteAndCheckWin(state, cmd)
		events = append(events, resolveEvents...)
	}
	return events, acceptedResult(cmd.CommandID), nil
}

// handleForceSkipNightAction lets the room owner / DM skip the currently blocking
// night action (anti-stall safeguard if a player's phone disconnects at night).
func handleForceSkipNightAction(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	isAutoDM := cmd.ActorUserID == "autodm" || cmd.ActorUserID == "auto-dm"
	if !isOwner && !isDM && !isAutoDM {
		return nil, nil, fmt.Errorf("only room owner or DM can force skip night action")
	}
	if state.Phase != PhaseNight && state.Phase != PhaseFirstNight {
		return nil, nil, fmt.Errorf("not in night phase")
	}

	// Host anti-stall skip for second-phase wakes (Ravenkeeper / Barber swap)
	if state.AwaitingRavenkeeper && state.RavenkeeperPendingID != "" {
		events := resolveRavenkeeperWakeAndChain(state, cmd, nil, true, judge)
		return events, acceptedResult(cmd.CommandID), nil
	}
	if state.AwaitingBarberSwap && state.BarberSwapDemonID != "" {
		events := resolveBarberSwapWake(state, cmd, nil, true)
		return events, acceptedResult(cmd.CommandID), nil
	}

	var blocking *NightAction
	for i := range state.NightActions {
		if !state.NightActions[i].Completed {
			blocking = &state.NightActions[i]
			break
		}
	}

	var events []types.Event
	workingState := state.Copy()
	if blocking != nil {
		completionEvent := newEvent(cmd, "night.action.completed", map[string]string{
			"user_id": blocking.UserID,
			"role_id": blocking.RoleID,
			"targets": "[]",
			"result":  "skipped_by_host",
		})
		events = append(events, completionEvent)

		applyEventsToState(&workingState, []types.Event{completionEvent})
		wakeEvents, prompted := nextNightWake(&workingState, cmd, judge)
		events = append(events, wakeEvents...)
		if prompted {
			return events, acceptedResult(cmd.CommandID), nil
		}
	} else if hasHumanDM(workingState) && workingState.PendingRuling != nil {
		return nil, nil, fmt.Errorf("夜晚行动已收集完毕，等待说书人确认裁决后天亮")
	}

	if hasHumanDM(workingState) {
		events = append(events, buildNightRulingPendingEvent(workingState, cmd, judge))
		return events, acceptedResult(cmd.CommandID), nil
	}

	resolveEvents := resolveNightAuto(workingState, cmd, judge)
	events = append(events, resolveEvents...)

	stateCopy := workingState.Copy()
	applyResolveEffects(&stateCopy, resolveEvents)

	infoEvents := distributeNightInfoAuto(stateCopy, cmd, judge)
	events = append(events, infoEvents...)

	if phase2Events := maybePauseForSecondPhaseNightWake(workingState, stateCopy, cmd, resolveEvents); len(phase2Events) > 0 {
		events = append(events, phase2Events...)
		return events, acceptedResult(cmd.CommandID), nil
	}

	events = append(events, newEvent(cmd, "phase.day", buildPhaseDayPayload(stateCopy, resolveEvents)))
	events = append(events, checkWinCondition(stateCopy, cmd)...)

	return events, acceptedResult(cmd.CommandID), nil
}

func handleResolveNomination(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Nomination == nil {
		return nil, nil, fmt.Errorf("no active nomination")
	}
	if state.Nomination.Resolved {
		return nil, nil, fmt.Errorf("nomination already resolved")
	}
	if state.SubPhase != SubPhaseVoting {
		return nil, nil, fmt.Errorf("cannot resolve nomination outside voting phase")
	}
	if state.OwnerID != "" && !isPrivilegedActor(state, cmd.ActorUserID) {
		return nil, nil, fmt.Errorf("只有房主或说书人可以结算提名投票")
	}

	_, events := resolveVoteAndCheckWin(state, cmd)
	return events, acceptedResult(cmd.CommandID), nil
}

func handleAbility(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	return handleAbilityWithJudge(state, cmd, nil)
}

func handleAbilityWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseNight && state.Phase != PhaseFirstNight {
		return nil, nil, fmt.Errorf("abilities only at night")
	}

	player := state.Players[cmd.ActorUserID]

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)

	var targetIDs []string
	if targets := payload["targets"]; targets != "" {
		_ = json.Unmarshal([]byte(targets), &targetIDs)
	}
	if target := payload["target"]; target != "" {
		targetIDs = []string{target}
	}

	// Two-phase wakes after night resolution: Ravenkeeper (G04) and Barber swap (M-03)
	if state.AwaitingRavenkeeper && state.RavenkeeperPendingID != "" {
		if cmd.ActorUserID != state.RavenkeeperPendingID {
			return nil, nil, fmt.Errorf("waiting for Ravenkeeper to choose a target")
		}
		events := resolveRavenkeeperWakeAndChain(state, cmd, targetIDs, false, judge)
		return events, acceptedResult(cmd.CommandID), nil
	}
	if state.AwaitingBarberSwap && state.BarberSwapDemonID != "" {
		if cmd.ActorUserID != state.BarberSwapDemonID {
			return nil, nil, fmt.Errorf("waiting for Demon to complete Barber swap")
		}
		events := resolveBarberSwapWake(state, cmd, targetIDs, false)
		return events, acceptedResult(cmd.CommandID), nil
	}

	// Strict sequential enforcement: only the current action's player may act
	if err := validateCurrentNightAction(state, cmd.ActorUserID); err != nil {
		return nil, nil, err
	}

	// Locate exact uncompleted action index so a player with 2 queued turns (e.g. Demon + Barber swap) works seamlessly
	curIdx := -1
	for i, a := range state.NightActions {
		if !a.Completed {
			curIdx = i
			break
		}
	}

	// Prefer the exact queued RoleID (handles Marionette/Drunk/Lunatic/Philosopher/Cannibal/Barber swap accurately!)
	effectiveRoleID := player.TrueRole
	if curIdx >= 0 && state.NightActions[curIdx].RoleID != "" {
		effectiveRoleID = state.NightActions[curIdx].RoleID
	} else if (player.TrueRole == "drunk" || player.TrueRole == "lunatic" || player.TrueRole == "marionette") && player.Role != "" {
		effectiveRoleID = player.Role
	}

	if err := validateNightActionTargets(state, cmd.ActorUserID, effectiveRoleID, targetIDs, payload["target_role"]); err != nil {
		return nil, nil, err
	}

	events := []types.Event{}
	targetsJSON, _ := json.Marshal(targetIDs)
	completionPayload := map[string]string{
		"user_id": cmd.ActorUserID,
		"role_id": effectiveRoleID,
		"targets": string(targetsJSON),
	}
	if tr := payload["target_role"]; tr != "" {
		completionPayload["target_role"] = tr
	}
	completionEvent := newEvent(cmd, "night.action.completed", completionPayload)

	// 收集层：仅记录意图，不调用 ResolveAbility，不生成效果事件
	events = append(events, completionEvent)

	if len(state.NightActions) > 0 {
		workingState := state.Copy()
		applyEventsToState(&workingState, []types.Event{completionEvent})

		// Philosopher same-night wake: apply chosen Good role immediately and enqueue its night action if applicable.
		if effectiveRoleID == "philosopher" && payload["target_role"] != "" {
			tr := payload["target_role"]
			snv := ensureSnVState(&workingState).Copy()
			if !snv.PhilosopherUsed {
				if r := game.GetRoleByID(tr); r != nil && r.Team == game.TeamGood {
					snv.PhilosopherUsed = true
					snv.PhilosopherID = cmd.ActorUserID
					snv.PhilosopherAbilityRole = tr
					if !isPlayerMalfunctioning(workingState, cmd.ActorUserID) {
						for uid, p := range workingState.Players {
							if uid != cmd.ActorUserID && p.TrueRole == tr {
								snv.PhilosopherDrunkID = uid
								snv.AbnormalCount++
								break
							}
						}
						if tr == "fortuneteller" {
							rhEvs := ensureRedHerringAssignedEvent(&workingState, cmd, cmd.ActorUserID)
							events = append(events, rhEvs...)
							applyEventsToState(&workingState, rhEvs)
						}
					}
					patchEv := emitSnVPatchEvent(cmd, snv)
					events = append(events, patchEv)
					applyEventsToState(&workingState, []types.Event{patchEv})

					isFirst := workingState.Phase == PhaseFirstNight
					order := r.OtherNightOrder
					actType := string(r.NightActionType)
					if isFirst {
						order = r.FirstNightOrder
						actType = string(r.FirstNightActionType)
					}
					if order > 0 && actType != "" && actType != string(game.ActionNoAction) {
						qEv := newEvent(cmd, "night.action.queued", map[string]string{
							"user_id":     cmd.ActorUserID,
							"role_id":     tr,
							"order":       fmt.Sprintf("%d", order),
							"action_type": actType,
						})
						events = append(events, qEv)
						applyEventsToState(&workingState, []types.Event{qEv})
					}
				}
			}
		}

		wakeEvents, prompted := nextNightWake(&workingState, cmd, judge)
		events = append(events, wakeEvents...)
		if prompted {
			return events, acceptedResult(cmd.CommandID), nil
		}

		// 若本局有真人说书人：暂停在夜晚裁决阶段，等待说书人确认弹刀与真假信息后天亮
		if hasHumanDM(workingState) {
			events = append(events, buildNightRulingPendingEvent(workingState, cmd, judge))
			return events, acceptedResult(cmd.CommandID), nil
		}

		// AI 自动说书人模式：所有行动收集完毕 → 统一结算 → 信息分发 →（若守鸦人夜死则插队唤醒）→ 天亮
		resolveEvents := resolveNightAuto(workingState, cmd, judge)
		events = append(events, resolveEvents...)

		// 应用结算效果到 state 副本，用于信息分发（全量走 State.Reduce，包含 exp.state.patch / role.changed）
		stateCopy := workingState.Copy()
		applyResolveEffects(&stateCopy, resolveEvents)

		infoEvents := distributeNightInfoAuto(stateCopy, cmd, judge)
		events = append(events, infoEvents...)

		// 守鸦人 / 理发师夜死二段唤醒（G04 / M-03）：记录本夜死亡座位，暂停天亮并唤醒对应玩家
		if phase2Events := maybePauseForSecondPhaseNightWake(workingState, stateCopy, cmd, resolveEvents); len(phase2Events) > 0 {
			events = append(events, phase2Events...)
			return events, acceptedResult(cmd.CommandID), nil
		}

		events = append(events, newEvent(cmd, "phase.day", buildPhaseDayPayload(stateCopy, resolveEvents)))

		// 胜负检查
		winEvents := checkWinCondition(stateCopy, cmd)
		events = append(events, winEvents...)
	}

	return events, acceptedResult(cmd.CommandID), nil
}

func handleAdvancePhase(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	return handleAdvancePhaseWithJudge(state, cmd, nil)
}

func handleAdvancePhaseWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	// Permission: only autodm, room owner, or DM may advance phase
	isAutoDM := cmd.ActorUserID == "autodm" || cmd.ActorUserID == "auto-dm"
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := false
	if p, ok := state.Players[cmd.ActorUserID]; ok {
		isDM = p.IsDM
	}
	if !isAutoDM && !isOwner && !isDM {
		return nil, nil, fmt.Errorf("only room owner, DM, or autodm can advance phase")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)

	targetPhase := payload["phase"]
	events := []types.Event{}

	if targetPhase == "day" && (state.Phase == PhaseFirstNight || state.Phase == PhaseNight) {
		return nil, nil, fmt.Errorf("night cannot be forced to day; complete all night actions instead")
	}

	switch targetPhase {
	case "day":
		// Auto-complete any remaining night actions as timed_out
		timeoutEvents, _ := CompleteRemainingNightActions(state, cmd)
		events = append(events, timeoutEvents...)
		events = append(events, finalizeNightFromCompletionsWithJudge(state, cmd, timeoutEvents, judge)...)

	case "night":
		if state.Phase != PhaseDay && state.Phase != PhaseNomination {
			return nil, nil, fmt.Errorf("can only advance to night from day phase (current: %s)", state.Phase)
		}

		if isMixedEditionBoard(state) {
			duskEvents, ended := resolveMixedExecutionAndDusk(state, cmd, judge)
			events = append(events, duskEvents...)
			if ended {
				return events, acceptedResult(cmd.CommandID), nil
			}
			applyEventsToState(&state, duskEvents)

			nightStart := []types.Event{
				newEvent(cmd, "poison.cleared", nil),
				newEvent(cmd, "phase.night", nil),
			}
			events = append(events, nightStart...)
			applyEventsToState(&state, nightStart)

			queuedOtherNight := buildMixedNightOrder(state, false)
			events = append(events, emitQueuedNightOrAutoDawn(state, cmd, judge, queuedOtherNight)...)
			break
		}

		if state.Edition == string(game.EditionBadMoonRising) {
			duskEvents, ended := resolveBMRExecutionAndDusk(state, cmd, judge)
			events = append(events, duskEvents...)
			if ended {
				return events, acceptedResult(cmd.CommandID), nil
			}
			applyEventsToState(&state, duskEvents)

			nightStart := []types.Event{
				newEvent(cmd, "poison.cleared", nil),
				newEvent(cmd, "phase.night", nil),
			}
			events = append(events, nightStart...)
			applyEventsToState(&state, nightStart)

			queuedOtherNight := buildBMRNightOrder(state, false)
			events = append(events, emitQueuedNightOrAutoDawn(state, cmd, judge, queuedOtherNight)...)
			break
		}

		if state.Edition == string(game.EditionSectsAndViolet) {
			duskEvents, ended := resolveSnVExecutionAndDusk(state, cmd)
			events = append(events, duskEvents...)
			if ended {
				return events, acceptedResult(cmd.CommandID), nil
			}
			applyEventsToState(&state, duskEvents)

			nightStart := []types.Event{
				newEvent(cmd, "poison.cleared", nil),
				newEvent(cmd, "phase.night", nil),
			}
			events = append(events, nightStart...)
			applyEventsToState(&state, nightStart)

			queuedOtherNight := buildSnVNightOrder(state, false)
			events = append(events, emitQueuedNightOrAutoDawn(state, cmd, judge, queuedOtherNight)...)
			break
		}

		// Execute on-the-block player before entering night (only if no execution yet)
		if state.OnTheBlock != nil && state.ExecutedToday == "" {
			events = append(events, newEvent(cmd, "execution.resolved", map[string]string{
				"result":   "executed",
				"executed": state.OnTheBlock.UserID,
			}))
			events = append(events, newEvent(cmd, "player.died", map[string]string{
				"user_id": state.OnTheBlock.UserID,
				"cause":   "execution",
			}))
			if p, ok := state.Players[state.OnTheBlock.UserID]; ok {
				p.Alive = false
				state.Players[state.OnTheBlock.UserID] = p
			}
			state.ExecutedToday = state.OnTheBlock.UserID
			state.ExecutionOccurredToday = true
			state.OnTheBlock = nil
		}

		preNightWinEvents := checkWinConditionAtDusk(state, cmd)
		if len(preNightWinEvents) > 0 {
			events = append(events, preNightWinEvents...)
			applyEventsToState(&state, preNightWinEvents)
			if hasEventType(preNightWinEvents, "game.ended") {
				return events, acceptedResult(cmd.CommandID), nil
			}
		}

		// Clear poison at dusk (official rule: poisoned "tonight and tomorrow day")
		nightStart := []types.Event{
			newEvent(cmd, "poison.cleared", nil),
			newEvent(cmd, "phase.night", nil),
		}
		events = append(events, nightStart...)
		applyEventsToState(&state, nightStart)

		// FIX-4: Generate night.action.queued events for nights 2+
		assignments := make(map[string]game.Assignment)
		for uid, p := range state.Players {
			if p.Alive && !p.IsDM {
				assignments[uid] = game.Assignment{
					UserID:        uid,
					TrueRole:      p.TrueRole,
					PerceivedRole: p.Role,
					Team:          game.Team(p.Team),
				}
			}
		}
		allRoles := game.GetAllRoles()
		nightActions := game.GenerateNightOrder(allRoles, assignments, false)
		queuedOtherNight := buildEngineNightActions(nightActions, false)
		events = append(events, emitQueuedNightOrAutoDawn(state, cmd, judge, queuedOtherNight)...)

	case "nomination":

	default:
		return nil, nil, fmt.Errorf("invalid target phase: %s", targetPhase)
	}

	if targetPhase == "day" || targetPhase == "night" {
		return events, acceptedResult(cmd.CommandID), nil
	}

	// Check win condition
	winEvents := checkWinCondition(state, cmd)
	events = append(events, winEvents...)

	return events, acceptedResult(cmd.CommandID), nil
}

// emitQueuedNightOrAutoDawn emits night.action.queued events and wakes the first actionable player.
// If NO uncompleted night actions exist (e.g. SnV Evil Twin endgame after Demon execution, or BMR
// Mastermind extra night with no waking roles), immediately resolves the empty night and dawns to Day
// so the room never stalls in PhaseNight.
func emitQueuedNightOrAutoDawn(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, queued []NightAction) []types.Event {
	events := make([]types.Event, 0, len(queued)*2+4)
	for _, action := range queued {
		events = append(events, newEvent(cmd, "night.action.queued", map[string]string{
			"user_id":     action.UserID,
			"role_id":     action.RoleID,
			"order":       fmt.Sprintf("%d", action.Order),
			"action_type": action.ActionType,
		}))
		// Persist auto-completed info actions (e.g. Mezepheles/Balloonist/Cannibal/Amnesiac/Oracle)
		// so state.NightActions.Completed stays in sync with buildFirstPrompt and never stalls allDone!
		if action.Completed {
			events = append(events, newEvent(cmd, "night.action.completed", map[string]string{
				"user_id": action.UserID,
				"role_id": action.RoleID,
				"targets": "[]",
			}))
		}
	}
	prompts := buildFirstPrompt(cmd, queued)
	if len(prompts) > 0 {
		events = append(events, prompts...)
		return events
	}

	working := state.Copy()
	applyEventsToState(&working, events)
	if hasHumanDM(working) {
		events = append(events, buildNightRulingPendingEvent(working, cmd, judge))
		return events
	}

	resolveEvents := resolveNightAuto(working, cmd, judge)
	events = append(events, resolveEvents...)

	resolvedState := working.Copy()
	applyResolveEffects(&resolvedState, resolveEvents)

	infoEvents := distributeNightInfoAuto(resolvedState, cmd, judge)
	events = append(events, infoEvents...)

	events = append(events, newEvent(cmd, "phase.day", buildPhaseDayPayload(resolvedState, resolveEvents)))
	events = append(events, checkWinCondition(resolvedState, cmd)...)
	return events
}

func handleWriteEvent(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if cmd.ActorUserID != "autodm" && cmd.ActorUserID != "auto-dm" {
		player, ok := state.Players[cmd.ActorUserID]
		if !ok || !player.IsDM {
			return nil, nil, fmt.Errorf("only DM or AutoDM can write custom events")
		}
	}

	var payload struct {
		EventType string                 `json:"event_type"`
		Data      map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(cmd.Payload, &payload); err != nil {
		return nil, nil, fmt.Errorf("invalid write_event payload: %w", err)
	}
	if payload.EventType == "" {
		return nil, nil, fmt.Errorf("event_type required")
	}

	data := make(map[string]string, len(payload.Data))
	for k, v := range payload.Data {
		switch vv := v.(type) {
		case string:
			data[k] = vv
		default:
			b, err := json.Marshal(v)
			if err != nil {
				data[k] = fmt.Sprint(v)
				continue
			}
			data[k] = string(b)
		}
	}

	return []types.Event{newEvent(cmd, payload.EventType, data)}, acceptedResult(cmd.CommandID), nil
}

func handleSlayerShot(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("slayer can only shoot during day")
	}

	shooter, ok := state.Players[cmd.ActorUserID]
	if !ok {
		return nil, nil, ErrPlayerNotFound
	}
	if shooter.IsDM {
		return nil, nil, fmt.Errorf("DM cannot use slayer shot")
	}
	if !shooter.Alive {
		return nil, nil, fmt.Errorf("dead player cannot use slayer shot")
	}
	isTrueSlayer := hasEffectiveAbility(state, cmd.ActorUserID, "slayer")
	for _, reminder := range shooter.Reminders {
		if reminder == "slayer_claim_used" {
			return nil, nil, fmt.Errorf("player has already claimed a slayer shot")
		}
	}

	if isTrueSlayer {
		for _, reminder := range shooter.Reminders {
			if reminder == "no_ability" || reminder == "无能力" {
				return nil, nil, fmt.Errorf("slayer has already used ability")
			}
		}
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	targetID := payload["target"]
	if targetID == "" {
		return nil, nil, fmt.Errorf("target required")
	}

	target, ok := state.Players[targetID]
	if !ok {
		return nil, nil, ErrPlayerNotFound
	}

	shotResult := "no_effect"
	postShotEvents := make([]types.Event, 0, 4)
	postShotEvents = append(postShotEvents, newEvent(cmd, "reminder.added", map[string]string{
		"user_id":  cmd.ActorUserID,
		"reminder": "slayer_claim_used",
	}))
	if isTrueSlayer {
		postShotEvents = append(postShotEvents, newEvent(cmd, "reminder.added", map[string]string{
			"user_id":  cmd.ActorUserID,
			"reminder": "no_ability",
		}))
	}

	slayerTargetMatches := isDemonRoleType(target.TrueRole)
	if !slayerTargetMatches && hasEffectiveAbility(state, targetID, "recluse") && !isPlayerMalfunctioning(state, targetID) {
		// Official TB rule: a sober Recluse may register as a Demon and be killed by the Slayer.
		slayerTargetMatches = true
	}
	if isTrueSlayer && slayerTargetMatches && target.Alive && !isPlayerMalfunctioning(state, cmd.ActorUserID) {
		protected := false
		if state.BMR != nil {
			if blocked, _ := isProtectedFromDeathBMR(state, targetID, state.BMR, false, false); blocked {
				protected = true
			}
		}
		if !protected {
			playerDiedEvent := newEvent(cmd, "player.died", map[string]string{
				"user_id": targetID,
				"cause":   "slayer",
			})
			postShotEvents = append(postShotEvents, playerDiedEvent)

			if target.TrueRole == "zombuul" && (state.BMR == nil || !state.BMR.ZombuulFakeDead) && !isPlayerMalfunctioning(state, targetID) {
				bmrCopy := ensureBMRState(&state).Copy()
				bmrCopy.ZombuulFakeDead = true
				postShotEvents = append(postShotEvents, emitBMRPatchEvent(cmd, bmrCopy))
			}

			resolvedState := state.Copy()
			applyEventsToState(&resolvedState, postShotEvents)
			winEvents := checkWinCondition(resolvedState, cmd)
			postShotEvents = append(postShotEvents, winEvents...)

			// Official BotC rule (F04): Slayer shot is NOT an execution — if Scarlet Woman inherits,
			// the game stays in the SAME daytime phase (do NOT force phase.night!).
			shotResult = "killed"
		}
	}

	events := []types.Event{newEvent(cmd, "slayer.shot", map[string]string{
		"target":       targetID,
		"target_seat":  fmt.Sprintf("%d", target.SeatNumber),
		"shooter_seat": fmt.Sprintf("%d", shooter.SeatNumber),
		"result":       shotResult,
	})}
	events = append(events, postShotEvents...)

	return events, acceptedResult(cmd.CommandID), nil
}

// handleCloseVote resolves an active nomination via the unified vote settlement path.
// Only autodm may call this (timeout-driven force close).
func handleCloseVote(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if cmd.ActorUserID != "autodm" {
		return nil, nil, fmt.Errorf("only autodm can close votes")
	}
	if state.Nomination == nil || state.Nomination.Resolved {
		return nil, nil, fmt.Errorf("no active nomination to close")
	}

	_, events := resolveVoteAndCheckWin(state, cmd)
	return events, acceptedResult(cmd.CommandID), nil
}

// FIX-13: handleRequestAction emits an event prompting a player to act.
func handleRequestAction(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if cmd.ActorUserID != "autodm" {
		return nil, nil, fmt.Errorf("only autodm can request actions")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)

	userID := payload["user_id"]
	if _, ok := state.Players[userID]; !ok {
		return nil, nil, fmt.Errorf("target player not found: %s", userID)
	}

	events := []types.Event{
		newEvent(cmd, "action.requested", map[string]string{
			"user_id":     userID,
			"action_type": payload["action_type"],
			"deadline":    payload["deadline"],
			"prompt":      payload["prompt"],
		}),
	}

	return events, acceptedResult(cmd.CommandID), nil
}

// FIX-14: handleSetTimer emits a timer event for phase deadlines.
func handleSetTimer(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	isAutoDM := cmd.ActorUserID == "autodm" || cmd.ActorUserID == "auto-dm"
	isOwner := cmd.ActorUserID == state.OwnerID
	isDM := state.Players[cmd.ActorUserID].IsDM
	if !isAutoDM && !isOwner && !isDM {
		return nil, nil, fmt.Errorf("only room owner, DM, or autodm can set timers")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)

	deadline := payload["deadline"]
	if durStr, ok := payload["duration_sec"]; ok && durStr != "" {
		if secs, err := json.Number(durStr).Int64(); err == nil {
			if secs <= 0 {
				deadline = "0"
			} else {
				deadline = fmt.Sprintf("%d", time.Now().Add(time.Duration(secs)*time.Second).UnixMilli())
			}
		}
	}
	timerType := payload["timer_type"]
	if timerType == "" {
		timerType = "discussion"
	}

	events := []types.Event{
		newEvent(cmd, "timer.set", map[string]string{
			"timer_type": timerType,
			"deadline":   deadline,
		}),
	}

	return events, acceptedResult(cmd.CommandID), nil
}

func checkWinCondition(state State, cmd types.CommandEnvelope) []types.Event {
	return checkWinConditionOpts(state, cmd, false)
}

func checkWinConditionAtDusk(state State, cmd types.CommandEnvelope) []types.Event {
	return checkWinConditionOpts(state, cmd, true)
}

func checkWinConditionOpts(state State, cmd types.CommandEnvelope, atDusk bool) []types.Event {
	// Create a copy and apply pending changes
	stateCopy := state.Copy()

	var ended bool
	var winner, reason string
	if atDusk {
		ended, winner, reason = stateCopy.CheckWinConditionAtDusk()
	} else {
		ended, winner, reason = stateCopy.CheckWinCondition()
	}
	if ended {
		return []types.Event{newEvent(cmd, "game.ended", map[string]string{
			"winner": winner,
			"reason": reason,
		})}
	}

	// Check if demon died (not Zombuul fake-dead, not Mastermind extra day) and Scarlet Woman takes over (B01 & B02)
	if stateCopy.BMR != nil && stateCopy.BMR.MastermindDayActive {
		return nil
	}
	if demon, ok := stateCopy.Players[stateCopy.DemonID]; ok && !demon.Alive && isDemonRoleType(demon.TrueRole) {
		zombuulFakeDead := demon.TrueRole == "zombuul" && stateCopy.BMR != nil && stateCopy.BMR.ZombuulFakeDead
		if !zombuulFakeDead && !isEvilTwinPairActive(stateCopy) {
			// Official BotC rule: 5+ alive BEFORE the Demon died (demon is already !Alive here, so aliveCount + 1 >= 5)
			aliveBeforeDemonDeath := stateCopy.GetAliveCount() + 1
			if aliveBeforeDemonDeath >= 5 {
				for uid, p := range stateCopy.Players {
					if p.TrueRole == "scarletwoman" && p.Alive && !isPlayerMalfunctioning(stateCopy, uid) {
						inherited := demon.TrueRole
						if inherited == "" {
							inherited = "imp"
						}
						return []types.Event{
							newEvent(cmd, "demon.changed", map[string]string{
								"old_demon": stateCopy.DemonID,
								"new_demon": uid,
								"new_role":  inherited,
								"reason":    "scarletwoman",
							}),
							newEvent(cmd, "role.changed", map[string]string{
								"user_id":   uid,
								"role":      inherited,
								"true_role": inherited,
								"team":      "evil",
								"reason":    "scarletwoman",
							}),
							newEvent(cmd, "night.info", map[string]string{
								"user_id":   uid,
								"role_id":   inherited,
								"info_type": "scarletwoman_takeover",
								"content":   "{}",
								"message":   fmt.Sprintf("恶魔已死亡！红唇女郎能力生效，你现在成为了新的恶魔【%s】！", roleNameCN(inherited)),
							}),
						}
					}
				}
			}
		}
	}

	return nil
}

func buildGameContext(state State) *game.GameContext {
	return buildGameContextWithJudge(state, nil)
}

func buildGameContextWithJudge(state State, judge game.StorytellerJudge) *game.GameContext {
	// Decide if Recluse registers as evil this night (~50% fallback when judge is nil)
	recluseEvil := false
	if n, err := rand.Int(rand.Reader, big.NewInt(2)); err == nil {
		recluseEvil = n.Int64() == 1
	}

	ctx := &game.GameContext{
		Edition:             game.Edition(state.Edition),
		Players:             make(map[string]*game.PlayerState),
		SeatOrder:           state.SeatOrder,
		PoisonedIDs:         make(map[string]bool),
		ProtectedIDs:        make(map[string]bool),
		DeadIDs:             make(map[string]bool),
		DemonID:             state.DemonID,
		MinionIDs:           state.MinionIDs,
		NightNumber:         state.NightCount,
		DayNumber:           state.DayCount,
		RedHerringID:        state.RedHerringID,
		ExecutedToday:       state.ExecutedToday,
		RecluseRegisterEvil: recluseEvil,
		Judge:               judge,
	}

	noDashiiPoison := noDashiiPoisonedSet(state)
	vortoxActive := isVortoxActiveOnBoard(state)
	for uid, p := range state.Players {
		isPoisoned, isDrunk := boardMalfunctionStatus(state, uid, p, noDashiiPoison[uid])
		team := game.TeamGood
		if p.Team == "evil" {
			team = game.TeamEvil
		}
		ctx.Players[uid] = &game.PlayerState{
			UserID:          uid,
			Name:            p.Name,
			SeatNumber:      p.SeatNumber,
			Role:            p.Role,
			TrueRole:        p.TrueRole,
			Team:            team,
			IsAlive:         p.Alive,
			IsDM:            p.IsDM,
			IsPoisoned:      isPoisoned,
			IsDrunk:         isDrunk,
			IsProtected:     p.IsProtected,
			SpyApparentRole: p.SpyApparentRole,
		}

		if p.IsPoisoned || isPlayerMalfunctioning(state, uid) {
			if p.TrueRole != "drunk" {
				ctx.PoisonedIDs[uid] = true
			}
		}
		// Vortox forces all Townsfolk info abilities (including TB Townsfolk on mixed boards) to yield false info
		if vortoxActive {
			if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleTownsfolk {
				ctx.PoisonedIDs[uid] = true
			}
		}
		if p.IsProtected {
			ctx.ProtectedIDs[uid] = true
		}
		if !p.Alive {
			ctx.DeadIDs[uid] = true
		}
		if p.TrueRole == "drunk" {
			ctx.DrunkID = uid
		}
	}

	return ctx
}

func newEvent(cmd types.CommandEnvelope, eventType string, payload map[string]string) types.Event {
	b, _ := json.Marshal(payload)
	return types.Event{
		RoomID:            cmd.RoomID,
		Seq:               0,
		EventID:           uuid.NewString(),
		EventType:         eventType,
		ActorUserID:       cmd.ActorUserID,
		CausationCommand:  cmd.CommandID,
		Payload:           b,
		ServerTimestampMs: time.Now().UnixMilli(),
	}
}

func acceptedResult(commandID string) *types.CommandResult {
	return &types.CommandResult{CommandID: commandID, Status: "accepted"}
}
