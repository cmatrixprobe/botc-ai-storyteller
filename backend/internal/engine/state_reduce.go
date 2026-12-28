// Package engine 事件归约逻辑：将事件应用到游戏状态
//
// [OUT] state.go（State 结构体定义）
// [POS] Reduce 方法处理 30+ 种事件类型，更新游戏状态
package engine

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxRecentPublicChats = 12

// Reduce applies an event to the state.
func (s *State) Reduce(event EventPayload) {
	s.LastSeq = event.Seq
	s.ChatSeq++

	switch event.Type {
	case "player.joined":
		s.reducePlayerJoined(event)
	case "player.left":
		s.reducePlayerLeft(event)
	case "owner.changed":
		if newOwner := event.Payload["new_owner"]; newOwner != "" {
			s.OwnerID = newOwner
		}
	case "bot.taken_over":
		s.reduceBotTakenOver(event)
	case "seat.rebound":
		s.reduceSeatRebound(event)
	case "player.renamed":
		uid := event.Payload["user_id"]
		if uid == "" {
			uid = event.Actor
		}
		if p, ok := s.Players[uid]; ok && event.Payload["name"] != "" {
			p.Name = event.Payload["name"]
			s.Players[uid] = p
		}
	case "dm.claimed":
		s.reduceDMClaimed(event)
	case "dm.released":
		s.reduceDMReleased(event)
	case "night.ruling.pending":
		s.reduceNightRulingPending(event)
	case "ravenkeeper.pending":
		s.AwaitingRavenkeeper = true
		s.RavenkeeperPendingID = event.Payload["user_id"]
		s.PendingRuling = nil
		if s.SubPhase == SubPhaseNightRuling {
			s.SubPhase = SubPhaseNone
		}
	case "ravenkeeper.resolved":
		s.AwaitingRavenkeeper = false
		s.RavenkeeperPendingID = ""
	case "barber_swap.pending":
		s.AwaitingBarberSwap = true
		s.BarberSwapDemonID = event.Payload["user_id"]
		s.PendingRuling = nil
		if s.SubPhase == SubPhaseNightRuling {
			s.SubPhase = SubPhaseNone
		}
	case "barber_swap.resolved":
		s.AwaitingBarberSwap = false
		s.BarberSwapDemonID = ""
	case "night.deaths.recorded":
		if raw := event.Payload["seats"]; raw != "" {
			var seats []int
			if err := json.Unmarshal([]byte(raw), &seats); err == nil {
				s.PendingNightDeathSeats = seats
			}
		}
	case "dm.player.updated":
		s.reduceDMPlayerUpdated(event)
	case "bmr.state.patch":
		if raw, ok := event.Payload["bmr"]; ok && raw != "" {
			var bmr BMRState
			if err := json.Unmarshal([]byte(raw), &bmr); err == nil {
				s.BMR = &bmr
			}
		}
	case "snv.state.patch":
		if raw, ok := event.Payload["snv"]; ok && raw != "" {
			var snv SnVState
			if err := json.Unmarshal([]byte(raw), &snv); err == nil {
				s.SnV = &snv
			}
		}
	case "exp.state.patch":
		if raw, ok := event.Payload["exp"]; ok && raw != "" {
			var ex ExpState
			if err := json.Unmarshal([]byte(raw), &ex); err == nil {
				s.Exp = &ex
			}
		}
	case "role.changed":
		uid := event.Payload["user_id"]
		if p, ok := s.Players[uid]; ok {
			if event.Payload["role"] != "" {
				p.Role = event.Payload["role"]
			}
			if event.Payload["true_role"] != "" {
				p.TrueRole = event.Payload["true_role"]
			}
			if event.Payload["team"] != "" {
				p.Team = event.Payload["team"]
			}
			s.Players[uid] = p
		}
	case "player.alignment.changed":
		if p, ok := s.Players[event.Payload["user_id"]]; ok && event.Payload["team"] != "" {
			p.Team = event.Payload["team"]
			s.Players[event.Payload["user_id"]] = p
		}
	case "seat.claimed":
		s.reduceSeatClaimed(event)
	case "seats.shuffled":
		s.reduceSeatsShuffled(event)
	case "room.reset":
		s.reduceRoomReset()
	case "room.settings.changed":
		s.reduceRoomSettings(event)
	case "game.started":
		s.Phase = PhaseFirstNight
		s.NightCount = 1
		s.PhaseStartedAt = time.Now().UnixMilli()
	case "role.assigned":
		s.reduceRoleAssigned(event)
	case "bluffs.assigned":
		s.reduceBluffsAssigned(event)
	case "red_herring.assigned":
		s.RedHerringID = event.Payload["user_id"]
	case "phase.first_night":
		s.Phase = PhaseFirstNight
		s.NightCount = 1
		s.PhaseStartedAt = time.Now().UnixMilli()
	case "phase.night":
		s.reducePhaseNight()
	case "phase.day":
		s.reducePhaseDay()
	case "phase.nomination":
		s.Phase = PhaseNomination
		s.SubPhase = SubPhaseNominationOpen
		s.PhaseStartedAt = time.Now().UnixMilli()
		s.PhaseEndsAt = time.Now().Add(time.Duration(s.Config.NominationTimeoutSec) * time.Second).UnixMilli()
	case "nomination.created":
		s.reduceNominationCreated(event)
	case "defense.progress":
		s.reduceDefenseProgress(event)
	case "defense.ended":
		s.reduceDefenseEnded()
	case "vote.cast":
		s.reduceVoteCast(event)
	case "nomination.resolved":
		s.reduceNominationResolved(event)
	case "execution.resolved":
		s.reduceExecutionResolved(event)
	case "player.died":
		s.reducePlayerDied(event.Payload["user_id"])
	case "player.revived":
		if p, ok := s.Players[event.Payload["user_id"]]; ok {
			p.Alive = true
			s.Players[event.Payload["user_id"]] = p
		}
	case "player.protected":
		s.reducePlayerFlag(event.Payload["user_id"], "protected")
	case "player.poisoned":
		s.reducePlayerFlag(event.Payload["user_id"], "poisoned")
	case "poison.cleared":
		for uid, p := range s.Players {
			p.IsPoisoned = false
			s.Players[uid] = p
		}
	case "night.action.queued":
		s.reduceNightActionQueued(event)
	case "night.action.completed":
		s.reduceNightActionCompleted(event)
	case "night.action.prompt":
		// No-op: prompt is a signal to the frontend, no state change needed
	case "ability.resolved":
		// Additional ability handling if needed
	case "night.info":
		s.reduceNightInfo(event)
	case "team.recognition":
		// No-op: informational event for frontend — no state mutation
	case "poison.rollback":
		s.reducePlayerUnpoison(event.Payload["user_id"])
	case "demon.changed":
		s.reduceDemonChanged(event)
	case "public.chat":
		s.reducePublicChat(event)
	case "whisper.sent", "evil_team.chat":
		// Just increment chat seq
	case "ai.decision":
		s.reduceAIDecision(event)
	case "reminder.added":
		s.reduceReminderAdded(event)
	case "game.ended":
		s.Phase = PhaseEnded
		s.Winner = event.Payload["winner"]
		s.WinReason = event.Payload["reason"]
	case "game.recap":
		s.GameRecap = event.Payload["summary"]
	case "player.executed":
		executedID := event.Payload["user_id"]
		s.ExecutedToday = executedID
		s.reducePlayerDied(executedID)
	case "action.requested":
		// informational, no state mutation
	case "timer.set":
		if deadlineStr, ok := event.Payload["deadline"]; ok {
			if deadline, err := json.Number(deadlineStr).Int64(); err == nil {
				s.PhaseEndsAt = deadline
			}
		}
	case "time.extended":
		s.ExtensionsUsed++
		if deadlineStr, ok := event.Payload["deadline"]; ok {
			if deadline, err := json.Number(deadlineStr).Int64(); err == nil {
				s.PhaseEndsAt = deadline
			}
		}
	case "slayer.shot":
		// informational, death handled by player.died
	}
}

func (s *State) reducePlayerJoined(event EventPayload) {
	seatNum := len(s.Players) + 1
	if sn, ok := event.Payload["seat_number"]; ok {
		if parsed, err := json.Number(sn).Int64(); err == nil {
			seatNum = int(parsed)
		}
	}
	p := Player{
		UserID:       event.Actor,
		Name:         event.Payload["name"],
		SeatNumber:   seatNum,
		Alive:        true,
		IsDM:         event.Payload["role"] == "dm",
		HasGhostVote: true,
		Reminders:    []string{},
	}
	s.Players[event.Actor] = p
	inSeatOrder := false
	for _, uid := range s.SeatOrder {
		if uid == event.Actor {
			inSeatOrder = true
			break
		}
	}
	if !inSeatOrder {
		s.SeatOrder = append(s.SeatOrder, event.Actor)
	}
	if s.OwnerID == "" && !p.IsDM {
		s.OwnerID = event.Actor
	}
}

func (s *State) reducePlayerLeft(event EventPayload) {
	uid := event.Payload["user_id"]
	if uid == "" {
		uid = event.Actor
	}
	delete(s.Players, uid)
	for i, seatUID := range s.SeatOrder {
		if seatUID == uid {
			s.SeatOrder = append(s.SeatOrder[:i], s.SeatOrder[i+1:]...)
			break
		}
	}
	if s.OwnerID == uid {
		s.OwnerID = ""
		for _, seatUID := range s.SeatOrder {
			if p, ok := s.Players[seatUID]; ok && !p.IsDM {
				s.OwnerID = seatUID
				break
			}
		}
	}
}

func (s *State) reduceSeatClaimed(event EventPayload) {
	if p, ok := s.Players[event.Actor]; ok {
		if sn, snOk := event.Payload["seat_number"]; snOk {
			if parsed, err := json.Number(sn).Int64(); err == nil && parsed > 0 {
				p.SeatNumber = int(parsed)
				s.Players[event.Actor] = p
				sort.SliceStable(s.SeatOrder, func(i, j int) bool {
					return s.Players[s.SeatOrder[i]].SeatNumber < s.Players[s.SeatOrder[j]].SeatNumber
				})
			}
		}
	}
}

func (s *State) reduceRoomSettings(event EventPayload) {
	if ed, ok := event.Payload["edition"]; ok && ed != "" {
		s.Edition = ed
	}
	if mp, ok := event.Payload["max_players"]; ok && mp != "" {
		if parsed, err := json.Number(mp).Int64(); err == nil {
			s.MaxPlayers = int(parsed)
		}
	}
	if ds, ok := event.Payload["discussion_duration_sec"]; ok && ds != "" {
		if parsed, err := json.Number(ds).Int64(); err == nil && parsed >= -1 && parsed <= 3600 {
			s.Config.DiscussionDurationSec = int(parsed)
		}
	}
}

func (s *State) reduceRoleAssigned(event EventPayload) {
	userID := event.Payload["user_id"]
	p, ok := s.Players[userID]
	if !ok {
		return
	}
	p.Role = event.Payload["role"]
	p.TrueRole = event.Payload["true_role"]
	if p.TrueRole == "" {
		p.TrueRole = p.Role
	}
	p.Team = event.Payload["team"]
	if sar, ok := event.Payload["spy_apparent_role"]; ok && sar != "" {
		p.SpyApparentRole = sar
	}
	s.Players[userID] = p
	if event.Payload["is_demon"] == "true" {
		s.DemonID = userID
	}
	if event.Payload["is_minion"] == "true" {
		s.MinionIDs = append(s.MinionIDs, userID)
	}
}

func (s *State) reduceBluffsAssigned(event EventPayload) {
	bluffs, ok := event.Payload["bluffs"]
	if !ok {
		return
	}
	var bluffList []string
	if err := json.Unmarshal([]byte(bluffs), &bluffList); err == nil {
		s.BluffRoles = bluffList
	}
}

func (s *State) reducePhaseNight() {
	s.Phase = PhaseNight
	s.NightCount++
	s.SubPhase = SubPhaseNone
	s.PhaseStartedAt = time.Now().UnixMilli()
	s.NightActions = []NightAction{}
	s.CurrentAction = 0
	s.PendingDeaths = []PendingDeath{}
	s.AwaitingRavenkeeper = false
	s.RavenkeeperPendingID = ""
	s.AwaitingBarberSwap = false
	s.BarberSwapDemonID = ""
	s.PendingNightDeathSeats = nil
	for uid, p := range s.Players {
		p.HasNominated = false
		p.WasNominated = false
		p.IsProtected = false
		p.ButlerMaster = ""
		s.Players[uid] = p
	}
}

// EffectiveDiscussionDurationSec resolves the actual daytime discussion duration in seconds.
// -1 means dynamic mode: 1 minute per alive player (clamped to 3..15 minutes).
// 0 means unlimited (no automatic countdown).
func (s State) EffectiveDiscussionDurationSec() int {
	if s.Config.DiscussionDurationSec == -1 {
		alive := 0
		for _, p := range s.Players {
			if !p.IsDM && p.Alive {
				alive++
			}
		}
		sec := alive * 60
		if sec < 180 {
			sec = 180
		}
		if sec > 900 {
			sec = 900
		}
		return sec
	}
	if s.Config.DiscussionDurationSec > 0 {
		return s.Config.DiscussionDurationSec
	}
	return 0
}

func (s *State) reducePhaseDay() {
	s.Phase = PhaseDay
	s.DayCount++
	s.SubPhase = SubPhaseDiscussion
	s.PendingRuling = nil
	s.AwaitingRavenkeeper = false
	s.RavenkeeperPendingID = ""
	s.AwaitingBarberSwap = false
	s.BarberSwapDemonID = ""
	s.PendingNightDeathSeats = nil
	s.PhaseStartedAt = time.Now().UnixMilli()
	if durSec := s.EffectiveDiscussionDurationSec(); durSec > 0 {
		s.PhaseEndsAt = time.Now().Add(time.Duration(durSec) * time.Second).UnixMilli()
	} else {
		s.PhaseEndsAt = 0
	}
	s.Nomination = nil
	s.NominationQueue = []Nomination{}
	s.OnTheBlock = nil
	s.HighestVotesToday = 0
	s.ExecutedToday = ""
	s.ExecutionOccurredToday = false
	s.ExecutionTargetToday = ""
	s.ExtensionsUsed = 0
	// Official BotC rule: night protections (Monk / Innkeeper) expire at dawn — never carry over to daytime executions!
	for uid, p := range s.Players {
		if p.IsProtected {
			p.IsProtected = false
			s.Players[uid] = p
		}
	}
}

// buildVoteOrder produces the sequential voting list (user_ids) starting
// from the seat after nomineeSeat, clockwise, including only eligible voters.
func (s *State) buildVoteOrder(nomineeSeat int) []string {
	n := len(s.SeatOrder)
	if n == 0 {
		return []string{}
	}
	nomineeIdx := -1
	for i, uid := range s.SeatOrder {
		if s.Players[uid].SeatNumber == nomineeSeat {
			nomineeIdx = i
			break
		}
	}
	if nomineeIdx < 0 {
		return []string{}
	}
	order := make([]string, 0, n)
	for offset := 1; offset <= n; offset++ {
		idx := (nomineeIdx + offset) % n
		uid := s.SeatOrder[idx]
		p := s.Players[uid]
		if !p.IsDM && (p.Alive || p.HasGhostVote) {
			order = append(order, uid)
		}
	}
	return order
}

func (s *State) reduceNominationCreated(event EventPayload) {
	nominatorID := event.Actor
	if nuid, ok := event.Payload["nominator_user_id"]; ok && nuid != "" {
		nominatorID = nuid
	}
	nomineeID := event.Payload["nominee"]
	nominator := s.Players[nominatorID]
	nominee := s.Players[nomineeID]

	aliveCount := 0
	for _, p := range s.Players {
		if p.Alive && !p.IsDM {
			aliveCount++
		}
	}
	threshold := (aliveCount + 1) / 2
	now := time.Now().UnixMilli()
	s.Nomination = &Nomination{
		Nominator:      nominatorID,
		Nominee:        nomineeID,
		NominatorSeat:  nominator.SeatNumber,
		NomineeSeat:    nominee.SeatNumber,
		Votes:          make(map[string]bool),
		VoteOrder:      s.buildVoteOrder(nominee.SeatNumber),
		Threshold:      threshold,
		StartedAt:      now,
		DefenseEndsAt:  now + int64(s.Config.DefenseDurationSec*1000),
		NominatorEnded: false,
		NomineeEnded:   false,
	}
	s.SubPhase = SubPhaseDefense
	// FIX: Handle self-nomination — when nominator == nominee, both flags
	// must be set on the same struct copy to avoid overwrite.
	if nominatorID == nomineeID {
		nominator.HasNominated = true
		nominator.WasNominated = true
		s.Players[nominatorID] = nominator
	} else {
		nominator.HasNominated = true
		nominee.WasNominated = true
		s.Players[nominatorID] = nominator
		s.Players[nomineeID] = nominee
	}
}

func (s *State) reduceDefenseProgress(event EventPayload) {
	if s.Nomination == nil {
		return
	}
	uid := event.Payload["user_id"]
	if uid == s.Nomination.Nominator {
		s.Nomination.NominatorEnded = true
	}
	if uid == s.Nomination.Nominee {
		s.Nomination.NomineeEnded = true
	}
}

func (s *State) reduceDefenseEnded() {
	if s.Nomination == nil {
		return
	}
	s.SubPhase = SubPhaseVoting
	now := time.Now().UnixMilli()
	s.Nomination.VotingEndsAt = now + int64(s.Config.VotingDurationSec*1000*len(s.Players))
}

func (s *State) reduceVoteCast(event EventPayload) {
	if s.Nomination == nil {
		return
	}
	vote := event.Payload["vote"] == "yes"
	s.Nomination.Votes[event.Actor] = vote
	if vote {
		s.Nomination.VotesFor++
	} else {
		s.Nomination.VotesAgainst++
	}
	// Advance sequential voter index
	s.Nomination.CurrentVoterIdx++
	if p, ok := s.Players[event.Actor]; ok && !p.Alive && vote {
		p.HasGhostVote = false
		s.Players[event.Actor] = p
	}
}

func (s *State) reduceNominationResolved(event EventPayload) {
	if s.Nomination == nil {
		return
	}
	s.Nomination.Resolved = true
	result := event.Payload["result"]
	s.Nomination.Result = result
	s.NominationQueue = append(s.NominationQueue, *s.Nomination)
	s.SubPhase = SubPhaseNominationOpen
	s.PhaseEndsAt = time.Now().Add(time.Duration(s.Config.NominationPhaseDurationSec) * time.Second).UnixMilli()

	// On-the-block logic: track the nominee with the most votes and preserve today's high-water mark across ties
	votesFor := 0
	if vf, ok := event.Payload["votes_for"]; ok {
		if parsed, err := json.Number(vf).Int64(); err == nil {
			votesFor = int(parsed)
		}
	}
	switch result {
	case "on_the_block":
		if votesFor > s.HighestVotesToday {
			s.HighestVotesToday = votesFor
		}
		nominee := s.Players[s.Nomination.Nominee]
		s.OnTheBlock = &OnTheBlockInfo{
			UserID:     s.Nomination.Nominee,
			VotesFor:   votesFor,
			SeatNumber: nominee.SeatNumber,
		}
	case "tied":
		if votesFor > s.HighestVotesToday {
			s.HighestVotesToday = votesFor
		}
		s.OnTheBlock = nil // Tie clears the block, while HighestVotesToday retains the watermark!
	}
}

func (s *State) reduceExecutionResolved(event EventPayload) {
	result := event.Payload["result"]
	executedID := event.Payload["executed"]
	if result == "survived" {
		s.ExecutionOccurredToday = true
		s.ExecutionTargetToday = executedID
		s.OnTheBlock = nil
		return
	}
	if result != "executed" {
		return
	}
	s.ExecutionOccurredToday = true
	s.ExecutionTargetToday = executedID
	s.ExecutedToday = executedID
	s.OnTheBlock = nil
	s.reducePlayerDied(executedID)
}

func (s *State) reducePublicChat(event EventPayload) {
	msg := strings.TrimSpace(event.Payload["message"])
	if msg == "" {
		return
	}
	if runes := []rune(msg); len(runes) > 240 {
		msg = string(runes[:240]) + "…"
	}
	seat := 0
	if raw := event.Payload["sender_seat"]; raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			seat = n
		}
	}
	s.RecentPublicChats = append(s.RecentPublicChats, PublicChatLine{
		SenderName: strings.TrimSpace(event.Payload["sender_name"]),
		SenderSeat: seat,
		Message:    msg,
	})
	if len(s.RecentPublicChats) > maxRecentPublicChats {
		s.RecentPublicChats = append([]PublicChatLine(nil), s.RecentPublicChats[len(s.RecentPublicChats)-maxRecentPublicChats:]...)
	}
}

func (s *State) reducePlayerDied(userID string) {
	if p, ok := s.Players[userID]; ok {
		p.Alive = false
		s.Players[userID] = p
	}
	if s.SnV == nil {
		return
	}
	if s.SnV.CerenovusTargetID != userID && s.SnV.CerenovusChosenTargetID != userID {
		return
	}
	snv := s.SnV.Copy()
	if snv.CerenovusTargetID == userID {
		snv.CerenovusTargetID = ""
		snv.CerenovusMadRole = ""
		snv.CerenovusChallengePending = false
	}
	if snv.CerenovusChosenTargetID == userID {
		snv.CerenovusChosenTargetID = ""
		snv.CerenovusChallengePending = false
	}
	s.SnV = snv
}

func (s *State) reducePlayerFlag(userID string, flag string) {
	p, ok := s.Players[userID]
	if !ok {
		return
	}
	switch flag {
	case "protected":
		p.IsProtected = true
	case "poisoned":
		p.IsPoisoned = true
	}
	s.Players[userID] = p
}

func (s *State) reduceNightActionQueued(event EventPayload) {
	action := NightAction{
		UserID:     event.Payload["user_id"],
		RoleID:     event.Payload["role_id"],
		ActionType: event.Payload["action_type"],
	}
	if orderStr, ok := event.Payload["order"]; ok {
		if parsed, err := json.Number(orderStr).Int64(); err == nil {
			action.Order = int(parsed)
		}
	}
	s.NightActions = append(s.NightActions, action)
}

func (s *State) reduceNightActionCompleted(event EventPayload) {
	actionUserID := event.Payload["user_id"]
	for i, a := range s.NightActions {
		if a.UserID == actionUserID && !a.Completed {
			s.NightActions[i].Completed = true
			if targets, ok := event.Payload["targets"]; ok {
				var targetList []string
				if err := json.Unmarshal([]byte(targets), &targetList); err == nil {
					s.NightActions[i].TargetIDs = targetList
				}
			}
			if tr, ok := event.Payload["target_role"]; ok && tr != "" {
				s.NightActions[i].TargetRole = tr
			}
			s.NightActions[i].Result = event.Payload["result"]
			break
		}
	}
	// Recalculate CurrentAction: index of first uncompleted action
	s.CurrentAction = len(s.NightActions)
	for i, a := range s.NightActions {
		if !a.Completed {
			s.CurrentAction = i
			break
		}
	}
}

func (s *State) reduceDemonChanged(event EventPayload) {
	newDemonID := event.Payload["new_demon"]
	oldDemonID := event.Payload["old_demon"]
	reason := event.Payload["reason"]
	s.DemonID = newDemonID

	// Only overwrite role for Scarlet Woman takeover / Imp starpass (Fang Gu jump, Snake Charmer,
	// and Pit-Hag emit explicit role.assigned / role.changed events with the exact Demon ID).
	if reason == "" || reason == "scarletwoman" || reason == "starpass" {
		inheritedRole := event.Payload["new_role"]
		if inheritedRole == "" {
			if oldDemon, ok := s.Players[oldDemonID]; ok && oldDemon.TrueRole != "" {
				inheritedRole = oldDemon.TrueRole
			} else {
				inheritedRole = "imp"
			}
		}
		if newDemon, ok := s.Players[newDemonID]; ok {
			newDemon.TrueRole = inheritedRole
			newDemon.Role = inheritedRole
			s.Players[newDemonID] = newDemon
		}
	}
	for i, mid := range s.MinionIDs {
		if mid == newDemonID {
			s.MinionIDs = append(s.MinionIDs[:i], s.MinionIDs[i+1:]...)
			break
		}
	}
	if oldDemonID != "" && oldDemonID != newDemonID && newDemonID != "" && (reason == "" || reason == "scarletwoman" || reason == "starpass") {
		s.MinionIDs = append(s.MinionIDs, oldDemonID)
	}
}

func (s *State) reduceAIDecision(event EventPayload) {
	night := 0
	if n, ok := event.Payload["night"]; ok {
		if parsed, err := json.Number(n).Int64(); err == nil {
			night = int(parsed)
		}
	}
	var ts int64
	if t, ok := event.Payload["timestamp"]; ok {
		if parsed, err := json.Number(t).Int64(); err == nil {
			ts = parsed
		}
	}
	entry := AIDecisionEntry{
		Night:       night,
		UserID:      event.Payload["user_id"],
		PlayerName:  event.Payload["player_name"],
		Role:        event.Payload["role"],
		Targets:     event.Payload["targets"],
		TrueResult:  event.Payload["true_result"],
		GivenResult: event.Payload["given_result"],
		IsPoisoned:  event.Payload["is_poisoned"] == "true",
		IsDrunk:     event.Payload["is_drunk"] == "true",
		Timestamp:   ts,
	}
	s.AIDecisionLog = append(s.AIDecisionLog, entry)
}

func (s *State) reduceReminderAdded(event EventPayload) {
	uid, ok := event.Payload["user_id"]
	if !ok {
		return
	}
	p, pOk := s.Players[uid]
	if !pOk {
		return
	}
	if reminder, rOk := event.Payload["reminder"]; rOk {
		p.Reminders = append(p.Reminders, reminder)
		if strings.HasPrefix(reminder, "master:") {
			p.ButlerMaster = strings.TrimPrefix(reminder, "master:")
		}
		s.Players[uid] = p
	}
}

func (s *State) reduceNightInfo(event EventPayload) {
	uid, ok := event.Payload["user_id"]
	if !ok {
		return
	}
	p, pOk := s.Players[uid]
	if !pOk {
		return
	}
	if p.NightInfo == nil {
		p.NightInfo = make(map[string]string)
	}
	p.NightInfo["info_type"] = event.Payload["info_type"]
	p.NightInfo["content"] = event.Payload["content"]
	p.NightInfo["message"] = event.Payload["message"]
	if isFalse, ok := event.Payload["is_false"]; ok {
		p.NightInfo["is_false"] = isFalse
	}
	s.Players[uid] = p
}

func (s *State) reducePlayerUnpoison(userID string) {
	if p, ok := s.Players[userID]; ok {
		p.IsPoisoned = false
		s.Players[userID] = p
	}
}

func (s *State) reduceDMClaimed(event EventPayload) {
	uid := event.Payload["user_id"]
	if uid == "" {
		uid = event.Actor
	}
	p, ok := s.Players[uid]
	if !ok {
		return
	}
	p.IsDM = true
	p.SeatNumber = 0
	s.Players[uid] = p
	// Remove DM from player SeatOrder
	for i, seatUID := range s.SeatOrder {
		if seatUID == uid {
			s.SeatOrder = append(s.SeatOrder[:i], s.SeatOrder[i+1:]...)
			break
		}
	}
}

func (s *State) reduceDMReleased(event EventPayload) {
	uid := event.Payload["user_id"]
	if uid == "" {
		uid = event.Actor
	}
	p, ok := s.Players[uid]
	if !ok {
		return
	}
	p.IsDM = false
	if sn, err := json.Number(event.Payload["seat_number"]).Int64(); err == nil && sn > 0 {
		p.SeatNumber = int(sn)
	}
	s.Players[uid] = p
	found := false
	for _, seatUID := range s.SeatOrder {
		if seatUID == uid {
			found = true
			break
		}
	}
	if !found {
		s.SeatOrder = append(s.SeatOrder, uid)
	}
}

func (s *State) reduceNightRulingPending(event EventPayload) {
	s.SubPhase = SubPhaseNightRuling
	if raw, ok := event.Payload["draft"]; ok && raw != "" {
		var draft NightRulingDraft
		if err := json.Unmarshal([]byte(raw), &draft); err == nil {
			s.PendingRuling = &draft
		}
	}
}

func (s *State) reduceDMPlayerUpdated(event EventPayload) {
	uid := event.Payload["user_id"]
	p, ok := s.Players[uid]
	if !ok {
		return
	}
	if v, has := event.Payload["alive"]; has {
		p.Alive = v == "true"
	}
	if v, has := event.Payload["is_poisoned"]; has {
		p.IsPoisoned = v == "true"
	}
	if v, has := event.Payload["is_protected"]; has {
		p.IsProtected = v == "true"
	}
	if v, has := event.Payload["has_ghost_vote"]; has {
		p.HasGhostVote = v == "true"
	}
	if v, has := event.Payload["true_role"]; has && v != "" {
		p.TrueRole = v
		if event.Payload["perceived_role"] != "" {
			p.Role = event.Payload["perceived_role"]
		} else if v != "drunk" {
			p.Role = v
		}
	} else if v, has := event.Payload["perceived_role"]; has && v != "" {
		p.Role = v
	}
	if v, has := event.Payload["team"]; has && v != "" {
		p.Team = v
	}
	if v, has := event.Payload["red_herring"]; has {
		if v == "true" {
			s.RedHerringID = uid
		} else if s.RedHerringID == uid {
			s.RedHerringID = ""
		}
	}
	if v, has := event.Payload["add_reminder"]; has && v != "" {
		p.Reminders = append(p.Reminders, v)
	}
	if v, has := event.Payload["remove_reminder"]; has && v != "" {
		filtered := make([]string, 0, len(p.Reminders))
		removed := false
		for _, r := range p.Reminders {
			if !removed && r == v {
				removed = true
				continue
			}
			filtered = append(filtered, r)
		}
		p.Reminders = filtered
	}
	s.Players[uid] = p
}

func (s *State) reduceRoomReset() {
	s.Phase = PhaseLobby
	s.SubPhase = SubPhaseNone
	s.DayCount = 0
	s.NightCount = 0
	s.Nomination = nil
	s.NominationQueue = []Nomination{}
	s.OnTheBlock = nil
	s.HighestVotesToday = 0
	s.NightActions = []NightAction{}
	s.CurrentAction = 0
	s.PendingDeaths = []PendingDeath{}
	s.DemonID = ""
	s.MinionIDs = []string{}
	s.BluffRoles = []string{}
	s.ExecutedToday = ""
	s.ExecutionOccurredToday = false
	s.ExecutionTargetToday = ""
	s.RedHerringID = ""
	s.ScarletWomanTriggered = false
	s.AwaitingRavenkeeper = false
	s.RavenkeeperPendingID = ""
	s.AwaitingBarberSwap = false
	s.BarberSwapDemonID = ""
	s.PendingNightDeathSeats = nil
	s.Winner = ""
	s.WinReason = ""
	s.GameRecap = ""
	s.RecentPublicChats = []PublicChatLine{}
	s.PhaseStartedAt = 0
	s.PhaseEndsAt = 0
	s.ExtensionsUsed = 0
	s.AIDecisionLog = []AIDecisionEntry{}
	s.PendingRuling = nil
	s.BMR = nil
	s.SnV = nil
	s.Exp = nil

	for uid, p := range s.Players {
		p.Role = ""
		p.TrueRole = ""
		p.Team = ""
		p.Alive = true
		p.HasGhostVote = true
		p.HasNominated = false
		p.WasNominated = false
		p.IsPoisoned = false
		p.IsProtected = false
		p.ButlerMaster = ""
		p.SpyApparentRole = ""
		p.Reminders = []string{}
		p.NightInfo = nil
		s.Players[uid] = p
	}
}

func (s *State) reduceSeatsShuffled(event EventPayload) {
	raw := event.Payload["seats"]
	if raw == "" {
		return
	}
	var seatMap map[string]int
	if err := json.Unmarshal([]byte(raw), &seatMap); err != nil {
		return
	}
	for uid, seatNum := range seatMap {
		if p, ok := s.Players[uid]; ok && !p.IsDM && seatNum > 0 {
			p.SeatNumber = seatNum
			s.Players[uid] = p
		}
	}
	order := make([]string, 0, len(s.Players))
	for uid, p := range s.Players {
		if p.IsDM {
			continue
		}
		order = append(order, uid)
	}
	sort.Slice(order, func(i, j int) bool {
		pi, pj := s.Players[order[i]], s.Players[order[j]]
		if pi.SeatNumber != pj.SeatNumber {
			return pi.SeatNumber < pj.SeatNumber
		}
		return pi.UserID < pj.UserID
	})
	s.SeatOrder = order
}
