// engine_snv.go — 《梦殒春宵》（Sects & Violets）全 25 角色自动规则引擎与 AI 创意裁决集成
//
// 完整实现：
//
//	镇民(13)：钟表匠、筑梦师、舞蛇人、数学家、卖花女孩、城镇公告员、神谕者、博学者、女裁缝、哲学家、艺术家、杂耍艺人、贤者
//	外来者(4)：畸形秀演员、心上人、理发师、呆瓜
//	爪牙(4)：镜像双子、女巫、洗脑师、麻脸巫婆
//	恶魔(4)：方古、亡骨魔、诺-达鲺、涡流
package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func ensureSnVState(state *State) *SnVState {
	if state.SnV == nil {
		state.SnV = &SnVState{}
	}
	if state.SnV.VigormortisKeptMinions == nil {
		state.SnV.VigormortisKeptMinions = make(map[string]bool)
	}
	if state.SnV.VigormortisPoisonedIDs == nil {
		state.SnV.VigormortisPoisonedIDs = make(map[string]bool)
	}
	return state.SnV
}

func emitSnVPatchEvent(cmd types.CommandEnvelope, snv *SnVState) types.Event {
	raw, _ := json.Marshal(snv)
	return newEvent(cmd, "snv.state.patch", map[string]string{"snv": string(raw)})
}

func isVortoxActive(state State) bool {
	demon, ok := state.Players[state.DemonID]
	if !ok || !demon.Alive || demon.TrueRole != "vortox" {
		return false
	}
	return !isSnVMalfunctioning(state, state.DemonID)
}

// noDashiiPoisonedSet returns the 2 nearest Townsfolk neighbors (clockwise & counterclockwise) of a healthy No Dashii.
func noDashiiPoisonedSet(state State) map[string]bool {
	res := map[string]bool{}
	demon, ok := state.Players[state.DemonID]
	if !ok || !demon.Alive || demon.TrueRole != "nodashii" {
		return res
	}
	if demon.IsPoisoned ||
		(state.SnV != nil && (state.SnV.SweetheartDrunkID == state.DemonID || state.SnV.PhilosopherDrunkID == state.DemonID)) ||
		(state.BMR != nil && (state.BMR.DrunkTurns[state.DemonID] > 0 || state.BMR.MinstrelDrunkActive || state.BMR.PukkaPoisonedID == state.DemonID)) ||
		(state.Exp != nil && state.Exp.WidowPoisonedID == state.DemonID && isWidowActiveRaw(state)) {
		return res
	}
	idx := -1
	for i, uid := range state.SeatOrder {
		if uid == state.DemonID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return res
	}
	n := len(state.SeatOrder)
	// Counterclockwise nearest Townsfolk
	for step := 1; step < n; step++ {
		uid := state.SeatOrder[(idx-step+n)%n]
		if p, ok := state.Players[uid]; ok {
			if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleTownsfolk {
				res[uid] = true
				break
			}
		}
	}
	// Clockwise nearest Townsfolk
	for step := 1; step < n; step++ {
		uid := state.SeatOrder[(idx+step)%n]
		if p, ok := state.Players[uid]; ok {
			if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleTownsfolk {
				res[uid] = true
				break
			}
		}
	}
	return res
}

func isSnVMalfunctioning(state State, userID string) bool {
	if _, ok := state.Players[userID]; !ok {
		return true
	}
	return isPlayerMalfunctioning(state, userID)
}

// SnVMalfunctionStatus reports whether a player is currently malfunctioning in Sects & Violets
// and of which kind, including dynamic sources (No Dashii neighbours, Vigormortis-poisoned,
// Snake-Charmed ex-Demon). Used by post-game review so poison/drunk is not only the static flag.
func SnVMalfunctionStatus(state State, userID string) (poisoned bool, drunk bool) {
	if state.SnV != nil {
		if state.SnV.SweetheartDrunkID == userID || state.SnV.PhilosopherDrunkID == userID {
			return false, true
		}
	}
	p, ok := state.Players[userID]
	if !ok {
		return false, false
	}
	if p.IsPoisoned {
		return true, false
	}
	if state.SnV != nil {
		if state.SnV.SnakeCharmedOldDemonID == userID || state.SnV.VigormortisPoisonedIDs[userID] {
			return true, false
		}
	}
	if p.TrueRole != "nodashii" && noDashiiPoisonedSet(state)[userID] {
		return true, false
	}
	return false, false
}

// === SNV DAYTIME COMMANDS ===

// handleSavantVisit lets Savant (or Philosopher-Savant) receive 2 private statements (1 true, 1 false; both false under Vortox).
func handleSavantVisit(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("savant can only visit during daytime")
	}
	if !editionAllowsRole(state, "savant") {
		return nil, nil, fmt.Errorf("savant is not available in this edition")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || !actor.Alive || actor.IsDM {
		return nil, nil, fmt.Errorf("only alive players can use savant")
	}
	snv := ensureSnVState(&state).Copy()
	isSavant := hasEffectiveAbility(state, cmd.ActorUserID, "savant")
	if !isSavant {
		return nil, nil, fmt.Errorf("only Savant can visit the Storyteller")
	}
	if snv.SavantUsedDay == state.DayCount {
		return nil, nil, fmt.Errorf("savant already visited today")
	}

	vortox := isVortoxActive(state)
	mal := isSnVMalfunctioning(state, cmd.ActorUserID)
	stmts, reasoning := generateSavantStatements(state, cmd.ActorUserID, vortox, mal, judge)
	snv.SavantUsedDay = state.DayCount
	if vortox || mal {
		snv.AbnormalCount++
	}

	// Always use the exact same header regardless of Vortox/poison/drunk so Vortox is never leaked by wording!
	msg := fmt.Sprintf("博学者信息（一条真、一条假）：\n① %s\n② %s", stmts[0], stmts[1])

	infoPayload := map[string]string{
		"user_id":   cmd.ActorUserID,
		"role_id":   "savant",
		"info_type": "savant",
		"content":   "{}",
		"message":   msg,
	}
	if vortox || mal {
		infoPayload["is_false"] = "true"
	}

	events := []types.Event{
		emitSnVPatchEvent(cmd, snv),
		newEvent(cmd, "night.info", infoPayload),
	}
	if reasoning != "" {
		events = append(events, newEvent(cmd, "ai.decision", map[string]string{
			"night":        fmt.Sprintf("%d", state.NightCount),
			"user_id":      cmd.ActorUserID,
			"player_name":  actor.Name,
			"role":         "savant",
			"true_result":  "savant_visit",
			"given_result": fmt.Sprintf("%s / %s（%s）", stmts[0], stmts[1], reasoning),
			"timestamp":    fmt.Sprintf("%d", time.Now().UnixMilli()),
		}))
	}
	return events, acceptedResult(cmd.CommandID), nil
}

// handleArtistAsk lets Artist (or Philosopher-Artist) ask 1 yes/no question privately to the AI Storyteller.
func handleArtistAsk(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("artist can only ask during daytime")
	}
	if !editionAllowsRole(state, "artist") {
		return nil, nil, fmt.Errorf("artist is not available in this edition")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || !actor.Alive || actor.IsDM {
		return nil, nil, fmt.Errorf("only alive players can ask")
	}
	snv := ensureSnVState(&state).Copy()
	isArtist := hasEffectiveAbility(state, cmd.ActorUserID, "artist")
	if !isArtist {
		return nil, nil, fmt.Errorf("only Artist can ask the Storyteller")
	}
	if snv.ArtistUsed {
		return nil, nil, fmt.Errorf("artist has already used ability")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	question := strings.TrimSpace(payload["question"])
	if question == "" {
		return nil, nil, fmt.Errorf("question required")
	}

	vortox := isVortoxActive(state)
	mal := isSnVMalfunctioning(state, cmd.ActorUserID)
	answerBool, reasoning := answerArtistQuestion(state, cmd.ActorUserID, question, vortox, mal, judge)
	snv.ArtistUsed = true
	if vortox || mal {
		snv.AbnormalCount++
	}

	ansCN := "否"
	if answerBool {
		ansCN = "是"
	}
	msg := fmt.Sprintf("艺术家提问「%s」→ 说书人回答：【%s】", question, ansCN)
	infoPayload := map[string]string{
		"user_id":   cmd.ActorUserID,
		"role_id":   "artist",
		"info_type": "artist",
		"content":   fmt.Sprintf(`{"answer":%t}`, answerBool),
		"message":   msg,
	}
	if vortox || mal {
		infoPayload["is_false"] = "true"
	}

	events := []types.Event{
		emitSnVPatchEvent(cmd, snv),
		newEvent(cmd, "night.info", infoPayload),
	}
	if reasoning != "" {
		events = append(events, newEvent(cmd, "ai.decision", map[string]string{
			"night":        fmt.Sprintf("%d", state.NightCount),
			"user_id":      cmd.ActorUserID,
			"player_name":  actor.Name,
			"role":         "artist",
			"true_result":  question,
			"given_result": fmt.Sprintf("回答：%s（%s）", ansCN, reasoning),
			"timestamp":    fmt.Sprintf("%d", time.Now().UnixMilli()),
		}))
	}
	return events, acceptedResult(cmd.CommandID), nil
}

// handleJugglerGuess lets any player publicly announce up to 5 seat-role guesses on Day 1 (scored tonight if true Juggler).
func handleJugglerGuess(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("juggler can only guess during daytime")
	}
	if !editionAllowsRole(state, "juggler") {
		return nil, nil, fmt.Errorf("juggler is not available in this edition")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || !actor.Alive || actor.IsDM {
		return nil, nil, fmt.Errorf("only alive players can guess")
	}

	var req struct {
		Guesses []JugglerGuess `json:"guesses"`
	}
	if err := json.Unmarshal(cmd.Payload, &req); err != nil || len(req.Guesses) == 0 {
		return nil, nil, fmt.Errorf("at least 1 guess required")
	}
	if len(req.Guesses) > 5 {
		req.Guesses = req.Guesses[:5]
	}

	var summaryParts []string
	for _, g := range req.Guesses {
		seat := "?"
		if p, exists := state.Players[g.UserID]; exists {
			seat = fmt.Sprintf("%d号", p.SeatNumber)
		}
		rName := g.RoleID
		if r := game.GetRoleByID(g.RoleID); r != nil && r.NameCN != "" {
			rName = r.NameCN
		}
		summaryParts = append(summaryParts, fmt.Sprintf("%s=%s", seat, rName))
	}

	events := []types.Event{
		newEvent(cmd, "public.chat", map[string]string{
			"message":     fmt.Sprintf("【杂耍艺人公开猜测】%d号(%s)：%s", actor.SeatNumber, actor.Name, strings.Join(summaryParts, "，")),
			"sender_name": actor.Name,
			"sender_seat": fmt.Sprintf("%d", actor.SeatNumber),
		}),
	}

	snv := ensureSnVState(&state).Copy()
	isJuggler := hasEffectiveAbility(state, cmd.ActorUserID, "juggler")
	if isJuggler && !snv.JugglerScored {
		snv.JugglerUserID = cmd.ActorUserID
		snv.JugglerGuesses = req.Guesses
		events = append(events, emitSnVPatchEvent(cmd, snv))
	}

	return events, acceptedResult(cmd.CommandID), nil
}

// handleKlutzChoose lets a dead player publicly pick an alive player; if true Klutz picks Evil, Good loses!
func handleKlutzChoose(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !editionAllowsRole(state, "klutz") {
		return nil, nil, fmt.Errorf("klutz is not available in this edition")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || actor.Alive || actor.IsDM {
		return nil, nil, fmt.Errorf("only a dead player can claim Klutz")
	}
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	targetID := payload["target"]
	target, exists := state.Players[targetID]
	if !exists || !target.Alive || target.IsDM {
		return nil, nil, ErrInvalidTarget
	}

	events := []types.Event{
		newEvent(cmd, "public.chat", map[string]string{
			"message":     fmt.Sprintf("【呆瓜死后指认】已死亡的 %d号(%s) 公开选择了 %d号(%s)", actor.SeatNumber, actor.Name, target.SeatNumber, target.Name),
			"sender_name": actor.Name,
			"sender_seat": fmt.Sprintf("%d", actor.SeatNumber),
		}),
	}

	snv := ensureSnVState(&state).Copy()
	if actor.TrueRole == "klutz" && !snv.KlutzUsed && !isSnVMalfunctioning(state, cmd.ActorUserID) {
		snv.KlutzUsed = true
		events = append(events, emitSnVPatchEvent(cmd, snv))
		if target.Team == "evil" {
			events = append(events, newEvent(cmd, "game.ended", map[string]string{
				"winner": "evil",
				"reason": fmt.Sprintf("呆瓜死后指认了邪恶玩家 %d号(%s)，邪恶阵营获胜", target.SeatNumber, target.Name),
			}))
		}
	}

	return events, acceptedResult(cmd.CommandID), nil
}

// === SNV DUSK & EXECUTION ===

func resolveSnVExecutionAndDusk(state State, cmd types.CommandEnvelope) ([]types.Event, bool) {
	events := []types.Event{}
	snv := ensureSnVState(&state).Copy()
	snv.BarberDied = false
	snv.SageKilledTonight = false

	// Execute on-the-block player
	executedAny := state.ExecutedToday != "" || state.ExecutionOccurredToday
	if state.OnTheBlock != nil && state.ExecutedToday == "" {
		execUID := state.OnTheBlock.UserID
		executedAny = true
		events = append(events, newEvent(cmd, "execution.resolved", map[string]string{
			"result":   "executed",
			"executed": execUID,
		}))
		events = append(events, newEvent(cmd, "player.died", map[string]string{
			"user_id": execUID,
			"cause":   "execution",
		}))
		if p, ok := state.Players[execUID]; ok {
			p.Alive = false
			state.Players[execUID] = p
			// Sweetheart death -> permanently drunk 1 alive good player
			if p.TrueRole == "sweetheart" && snv.SweetheartDrunkID == "" && !isSnVMalfunctioning(state, execUID) {
				if drunkID := pickRandomAliveGood(state, execUID); drunkID != "" {
					snv.SweetheartDrunkID = drunkID
				}
			}
			if p.TrueRole == "barber" && !isSnVMalfunctioning(state, execUID) {
				snv.BarberDied = true
			}
		}
		state.ExecutedToday = execUID
		state.ExecutionOccurredToday = true
		state.ExecutionTargetToday = execUID
		state.OnTheBlock = nil
	}

	// Vortox rule: each day, if NO ONE is executed (survival via DA/Sailor/Fool still counts as an execution!), Evil wins immediately!
	if !executedAny && isVortoxActive(state) {
		events = append(events, emitSnVPatchEvent(cmd, snv))
		events = append(events, newEvent(cmd, "game.ended", map[string]string{
			"winner": "evil",
			"reason": "涡流生效：今天白天无人被处决，邪恶阵营获胜",
		}))
		return events, true
	}

	// Check Good Twin execution / Demon death / Scarlet Woman takeover win conditions
	state.SnV = snv
	events = append(events, emitSnVPatchEvent(cmd, snv))
	winEvs := checkWinCondition(state, cmd)
	if len(winEvs) > 0 {
		events = append(events, winEvs...)
		applyEventsToState(&state, winEvs)
		if hasEventType(winEvs, "game.ended") {
			return events, true
		}
	}

	// Reset per-night SnV transient trackers at dusk
	snv.WitchCursedID = ""
	snv.CerenovusTargetID = ""
	snv.CerenovusMadRole = ""
	snv.CerenovusChosenTargetID = ""
	snv.CerenovusChallengePending = false
	snv.AbnormalCount = 0
	events = append(events, emitSnVPatchEvent(cmd, snv))
	return events, false
}

// === SNV DYNAMIC NIGHT ORDER ===

func buildSnVNightOrder(state State, firstNight bool) []NightAction {
	snv := state.SnV
	if snv == nil {
		snv = &SnVState{}
	}

	type entry struct {
		uid        string
		roleID     string
		order      int
		actionType game.ActionType
	}
	var list []entry

	for uid, p := range state.Players {
		if p.IsDM {
			continue
		}
		// Vigormortis dead Minions keep their night ability!
		aliveOrKept := p.Alive || snv.VigormortisKeptMinions[uid]
		if !aliveOrKept {
			continue
		}

		// Philosopher using gained ability after activating
		effectiveRoleID := p.TrueRole
		if p.TrueRole == "philosopher" && snv.PhilosopherUsed && snv.PhilosopherAbilityRole != "" {
			effectiveRoleID = snv.PhilosopherAbilityRole
		}

		if effectiveRoleID == "seamstress" && snv.SeamstressUsed {
			continue
		}
		if effectiveRoleID == "philosopher" && snv.PhilosopherUsed {
			continue
		}
		// Juggler only wakes on the night right after Day 1 guesses
		if effectiveRoleID == "juggler" && (firstNight || len(snv.JugglerGuesses) == 0 || snv.JugglerScored) {
			continue
		}
		// Sage is handled automatically in info distribution when killed by Demon tonight
		if effectiveRoleID == "sage" {
			continue
		}

		role := game.GetRoleByID(effectiveRoleID)
		if role == nil {
			continue
		}
		order := role.OtherNightOrder
		actType := role.NightActionType
		if firstNight {
			order = role.FirstNightOrder
			actType = role.FirstNightActionType
		}
		if order <= 0 || actType == "" || actType == game.ActionNoAction {
			continue
		}

		list = append(list, entry{
			uid:        uid,
			roleID:     effectiveRoleID,
			order:      order,
			actionType: actType,
		})
	}

	// Barber died today/tonight -> wake the Demon to optionally swap 2 players' characters (D04)
	if !firstNight && snv.BarberDied && state.DemonID != "" {
		if demon, ok := state.Players[state.DemonID]; ok && demon.Alive && !demon.IsDM {
			list = append(list, entry{
				uid:        state.DemonID,
				roleID:     "barber_swap",
				order:      45,
				actionType: game.ActionSelectTwo,
			})
		}
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].order != list[j].order {
			return list[i].order < list[j].order
		}
		return state.Players[list[i].uid].SeatNumber < state.Players[list[j].uid].SeatNumber
	})

	actions := make([]NightAction, 0, len(list))
	for i, e := range list {
		actions = append(actions, NightAction{
			UserID:     e.uid,
			RoleID:     e.roleID,
			Order:      i + 1,
			ActionType: string(e.actionType),
		})
	}
	return actions
}

// === SNV NIGHT RESOLUTION ===

// isSnVActorAbleToAct returns true if uid is alive OR is a dead Minion keeping their ability via Vigormortis (M-01).
func isSnVActorAbleToAct(state State, snv *SnVState, uid string) bool {
	p, ok := state.Players[uid]
	if !ok || p.IsDM {
		return false
	}
	if p.Alive {
		return true
	}
	return snv != nil && snv.VigormortisKeptMinions[uid]
}

// executeBarberSwap swaps two players' characters for Barber's death ability (shared by scheduled and two-phase wakes — M-03).
// Official rule: Demon MAY choose 2 players (including self or dead players, never another Demon), or choose none to skip.
func executeBarberSwap(state *State, snv *SnVState, cmd types.CommandEnvelope, demonID string, targetIDs []string) []types.Event {
	snv.BarberDied = false
	if len(targetIDs) != 2 || targetIDs[0] == targetIDs[1] {
		return nil
	}
	id1, id2 := targetIDs[0], targetIDs[1]
	p1, ok1 := state.Players[id1]
	p2, ok2 := state.Players[id2]
	otherDemon1 := isDemonRoleType(p1.TrueRole) && id1 != demonID
	otherDemon2 := isDemonRoleType(p2.TrueRole) && id2 != demonID
	if !ok1 || !ok2 || p1.IsDM || p2.IsDM || otherDemon1 || otherDemon2 {
		return nil
	}
	r1, true1 := p1.Role, p1.TrueRole
	r2, true2 := p2.Role, p2.TrueRole
	p1.Role, p1.TrueRole = r2, true2
	p2.Role, p2.TrueRole = r1, true1
	state.Players[id1] = p1
	state.Players[id2] = p2

	var events []types.Event
	if state.DemonID == id1 {
		state.DemonID = id2
		events = append(events, newEvent(cmd, "demon.changed", map[string]string{
			"old_demon": id1, "new_demon": id2, "reason": "barber_swap",
		}))
	} else if state.DemonID == id2 {
		state.DemonID = id1
		events = append(events, newEvent(cmd, "demon.changed", map[string]string{
			"old_demon": id2, "new_demon": id1, "reason": "barber_swap",
		}))
	}
	events = append(events,
		newEvent(cmd, "role.changed", map[string]string{
			"user_id": id1, "role": p1.Role, "true_role": p1.TrueRole, "team": p1.Team, "reason": "barber_swap",
		}),
		newEvent(cmd, "role.changed", map[string]string{
			"user_id": id2, "role": p2.Role, "true_role": p2.TrueRole, "team": p2.Team, "reason": "barber_swap",
		}),
		newEvent(cmd, "night.info", map[string]string{
			"user_id": id1, "role_id": p1.Role, "info_type": "barber_swap", "content": "{}",
			"message": fmt.Sprintf("理发师触发换角！你的角色已变更为【%s】（阵营不变）。", roleNameCN(p1.Role)),
		}),
		newEvent(cmd, "night.info", map[string]string{
			"user_id": id2, "role_id": p2.Role, "info_type": "barber_swap", "content": "{}",
			"message": fmt.Sprintf("理发师触发换角！你的角色已变更为【%s】（阵营不变）。", roleNameCN(p2.Role)),
		}),
	)
	return events
}

// resolveNightSnVPre runs SnV pre-demon abilities (Philosopher, Snake Charmer, Witch, Cerenovus, Pit-Hag, Seamstress).
// Returns emitted events and whether Pit-Hag created a new Demon (suppressing ALL Demon kills tonight — M-01!).
func resolveNightSnVPre(state State, cmd types.CommandEnvelope) ([]types.Event, bool) {
	events := []types.Event{}
	isFirstNight := state.Phase == PhaseFirstNight
	snv := ensureSnVState(&state).Copy()
	snv.SageKilledTonight = false

	// 1. Philosopher (once per game): choose a Good role -> gain ability & drunk original holder if in play
	if act, ok := findFirstCompletedActionForRole(state, "philosopher"); ok && act.TargetRole != "" && !snv.PhilosopherUsed {
		if isSnVActorAbleToAct(state, snv, act.UserID) {
			if r := game.GetRoleByID(act.TargetRole); r != nil && r.Team == game.TeamGood {
				snv.PhilosopherUsed = true
				snv.PhilosopherID = act.UserID
				snv.PhilosopherAbilityRole = act.TargetRole
				if !isSnVMalfunctioning(state, act.UserID) {
					for uid, p := range state.Players {
						if uid != act.UserID && p.TrueRole == act.TargetRole {
							snv.PhilosopherDrunkID = uid
							snv.AbnormalCount++
							break
						}
					}
					if act.TargetRole == "fortuneteller" {
						events = append(events, ensureRedHerringAssignedEvent(&state, cmd, act.UserID)...)
					}
				}
				slog.Info("snv.night: philosopher gained role", "phil", act.UserID, "role", act.TargetRole, "drunk", snv.PhilosopherDrunkID)
			}
		}
	}

	// 2. Snake Charmer: choose an alive player; if Demon -> swap roles & alignments and poison old Demon!
	if act, ok := findFirstCompletedActionForRole(state, "snakecharmer"); ok && len(act.TargetIDs) > 0 {
		state.SnV = snv
		if isSnVActorAbleToAct(state, snv, act.UserID) {
			if !isSnVMalfunctioning(state, act.UserID) {
				tid := act.TargetIDs[0]
				if tid == state.DemonID {
					scPlayer := state.Players[act.UserID]
					demonPlayer := state.Players[tid]
					demonRole := demonPlayer.TrueRole

					scPlayer.TrueRole = demonRole
					scPlayer.Role = demonRole
					scPlayer.Team = "evil"
					state.Players[act.UserID] = scPlayer

					demonPlayer.TrueRole = "snakecharmer"
					demonPlayer.Role = "snakecharmer"
					demonPlayer.Team = "good"
					demonPlayer.IsPoisoned = true
					state.Players[tid] = demonPlayer

					state.DemonID = act.UserID
					snv.SnakeCharmedOldDemonID = tid
					snv.AbnormalCount++

					events = append(events,
						newEvent(cmd, "demon.changed", map[string]string{"old_demon": tid, "new_demon": act.UserID, "reason": "snakecharmer"}),
						newEvent(cmd, "role.assigned", map[string]string{"user_id": act.UserID, "role": demonRole, "true_role": demonRole, "team": "evil", "is_demon": "true"}),
						newEvent(cmd, "role.assigned", map[string]string{"user_id": tid, "role": "snakecharmer", "true_role": "snakecharmer", "team": "good"}),
						newEvent(cmd, "player.alignment.changed", map[string]string{"user_id": act.UserID, "team": "evil"}),
						newEvent(cmd, "player.alignment.changed", map[string]string{"user_id": tid, "team": "good"}),
						newEvent(cmd, "player.poisoned", map[string]string{"user_id": tid}),
						newEvent(cmd, "night.info", map[string]string{
							"user_id": act.UserID, "role_id": demonRole, "info_type": "snakecharmer_swap", "content": "{}",
							"message": fmt.Sprintf("你选中了恶魔！你现在成为了邪恶的 %s！", roleNameCN(demonRole)),
						}),
						newEvent(cmd, "night.info", map[string]string{
							"user_id": tid, "role_id": "snakecharmer", "info_type": "snakecharmer_swap", "content": "{}",
							"message": "舞蛇人选中了你！你现在成为了善良且中毒的舞蛇人。",
						}),
					)
				}
			} else {
				snv.AbnormalCount++
			}
		}
	}

	// 3. Witch: curse 1 player for tomorrow's nominations
	if act, ok := findFirstCompletedActionForRole(state, "witch"); ok && len(act.TargetIDs) > 0 {
		state.SnV = snv
		if isSnVActorAbleToAct(state, snv, act.UserID) {
			if !isSnVMalfunctioning(state, act.UserID) {
				snv.WitchCursedID = act.TargetIDs[0]
			} else {
				snv.AbnormalCount++
			}
		}
	}

	// 4. Cerenovus: pick player + good role -> notify target of madness requirement
	if act, ok := findFirstCompletedActionForRole(state, "cerenovus"); ok && len(act.TargetIDs) > 0 && act.TargetRole != "" {
		state.SnV = snv
		if isSnVActorAbleToAct(state, snv, act.UserID) {
			snv.CerenovusActorID = act.UserID
			snv.CerenovusChosenTargetID = act.TargetIDs[0]
			snv.CerenovusChallengePending = false
			if !isSnVMalfunctioning(state, act.UserID) {
				snv.CerenovusTargetID = act.TargetIDs[0]
				snv.CerenovusMadRole = act.TargetRole
				events = append(events, newEvent(cmd, "night.info", map[string]string{
					"user_id":   snv.CerenovusTargetID,
					"role_id":   state.Players[snv.CerenovusTargetID].Role,
					"info_type": "cerenovus_madness",
					"content":   fmt.Sprintf(`{"mad_role":"%s"}`, act.TargetRole),
					"message":   fmt.Sprintf("洗脑师对你发动了能力：明天请“疯狂”地宣称自己是【%s】，否则可能会被处决！", roleNameCN(act.TargetRole)),
				}))
			} else {
				snv.AbnormalCount++
			}
		}
	}

	// 5. Pit-Hag (nights 2+): change target into an out-of-play character
	pithagCreatedDemon := false
	if !isFirstNight {
		if act, ok := findFirstCompletedActionForRole(state, "pithag"); ok && len(act.TargetIDs) > 0 && act.TargetRole != "" {
			state.SnV = snv
			if isSnVActorAbleToAct(state, snv, act.UserID) {
				if !isSnVMalfunctioning(state, act.UserID) {
					targetID := act.TargetIDs[0]
					newRole := game.GetRoleByID(act.TargetRole)
					inPlay := false
					for _, pl := range state.Players {
						if pl.TrueRole == act.TargetRole {
							inPlay = true
							break
						}
					}
					if newRole != nil && !inPlay && newRole.ID != "marionette" {
						tp := state.Players[targetID]
						wasDemon := targetID == state.DemonID
						tp.TrueRole = newRole.ID
						tp.Role = newRole.ID
						state.Players[targetID] = tp
						if newRole.Type == game.RoleDemon {
							pithagCreatedDemon = true
							oldDemon := state.DemonID
							state.DemonID = targetID
							events = append(events, newEvent(cmd, "demon.changed", map[string]string{
								"old_demon": oldDemon, "new_demon": targetID, "reason": "pithag",
							}))
						} else if wasDemon {
							otherDemon := ""
							for uid, pl := range state.Players {
								if uid != targetID && pl.Alive && isDemonRoleType(pl.TrueRole) {
									otherDemon = uid
									break
								}
							}
							state.DemonID = otherDemon
							events = append(events, newEvent(cmd, "demon.changed", map[string]string{
								"old_demon": targetID, "new_demon": otherDemon, "reason": "pithag_removed_demon",
							}))
						}
						events = append(events,
							newEvent(cmd, "role.assigned", map[string]string{
								"user_id": targetID, "role": newRole.ID, "true_role": newRole.ID, "team": tp.Team,
							}),
							newEvent(cmd, "night.info", map[string]string{
								"user_id": targetID, "role_id": newRole.ID, "info_type": "pithag_change", "content": "{}",
								"message": fmt.Sprintf("麻脸巫婆改变了你的角色：你现在是【%s】！", roleNameCN(newRole.ID)),
							}),
						)
						if newRole.ID == "fortuneteller" {
							events = append(events, ensureRedHerringAssignedEvent(&state, cmd, targetID)...)
						}
					}
				} else {
					snv.AbnormalCount++
				}
			}
		}
	}

	// Mark Seamstress used if real alive Seamstress submitted 2 targets tonight
	if act, ok := findFirstCompletedActionForRole(state, "seamstress"); ok && len(act.TargetIDs) == 2 && isSnVActorAbleToAct(state, snv, act.UserID) {
		snv.SeamstressUsed = true
	}

	events = append(events, emitSnVPatchEvent(cmd, snv))
	return events, pithagCreatedDemon
}

// resolveNightSnVDemon runs SnV Demons (Fang Gu, Vigormortis, No Dashii, Vortox) — Phase 2 of night resolution.
func resolveNightSnVDemon(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, pithagCreatedDemon bool) []types.Event {
	isFirstNight := state.Phase == PhaseFirstNight
	snv := ensureSnVState(&state).Copy()
	events := []types.Event{}

	exorcisedTonight := state.BMR != nil && state.BMR.ExorcisedDemonTonight
	if !isFirstNight && !pithagCreatedDemon && !exorcisedTonight {
		if demonAct, acted := findDemonCompletedAction(state, "fanggu", "vigormortis", "nodashii", "vortox"); acted && len(demonAct.TargetIDs) > 0 {
			demon := state.Players[state.DemonID]
			state.SnV = snv
			if !isSnVMalfunctioning(state, state.DemonID) {
				tid := demonAct.TargetIDs[0]
				if target, exists := state.Players[tid]; exists && target.Alive {
					if target.IsProtected || (hasEffectiveAbility(state, tid, "soldier") && !isSnVMalfunctioning(state, tid)) {
						tid = ""
					} else if state.BMR != nil {
						if blocked, _ := isProtectedFromDeathBMR(state, tid, state.BMR, false, true); blocked {
							tid = ""
						}
					}
					if tid != "" && hasEffectiveAbility(state, tid, "mayor") && !isSnVMalfunctioning(state, tid) {
						bounceTarget, bounced, _ := decideMayorBounceTarget(tid, state.DemonID, "", "", "", state, judge)
						if bounced && bounceTarget != "" {
							if bp, bok := state.Players[bounceTarget]; bok && bp.Alive {
								bp.Alive = false
								state.Players[bounceTarget] = bp
								events = append(events, newEvent(cmd, "player.died", map[string]string{
									"user_id": bounceTarget,
									"cause":   "demon_mayor_bounce",
								}))
								tid = ""
							}
						}
					}
				}
				if target, exists := state.Players[tid]; tid != "" && exists && target.Alive {
					targetRole := game.GetRoleByID(target.TrueRole)

					if demon.TrueRole == "fanggu" && !snv.FangGuJumped && targetRole != nil && targetRole.Type == game.RoleOutsider {
						snv.FangGuJumped = true
						demon.Alive = false
						state.Players[state.DemonID] = demon

						target.TrueRole = "fanggu"
						target.Role = "fanggu"
						target.Team = "evil"
						state.Players[tid] = target

						oldDemon := state.DemonID
						state.DemonID = tid
						events = append(events,
							newEvent(cmd, "player.died", map[string]string{"user_id": oldDemon, "cause": "fanggu_jump"}),
							newEvent(cmd, "demon.changed", map[string]string{"old_demon": oldDemon, "new_demon": tid, "reason": "fanggu_jump"}),
							newEvent(cmd, "role.assigned", map[string]string{"user_id": tid, "role": "fanggu", "true_role": "fanggu", "team": "evil", "is_demon": "true"}),
							newEvent(cmd, "player.alignment.changed", map[string]string{"user_id": tid, "team": "evil"}),
							newEvent(cmd, "night.info", map[string]string{
								"user_id": tid, "role_id": "fanggu", "info_type": "fanggu_jump", "content": "{}",
								"message": "方古选择了你！你现在成为了新的邪恶恶魔【方古】！",
							}),
						)
					} else {
						target.Alive = false
						state.Players[tid] = target
						events = append(events, newEvent(cmd, "player.died", map[string]string{"user_id": tid, "cause": "demon"}))

						if hasEffectiveAbility(state, tid, "sage") {
							snv.SageKilledTonight = true
						}
						if target.TrueRole == "sweetheart" && snv.SweetheartDrunkID == "" && !isSnVMalfunctioning(state, tid) {
							if drunkID := pickRandomAliveGood(state, tid); drunkID != "" {
								snv.SweetheartDrunkID = drunkID
								snv.AbnormalCount++
							}
						}
						if target.TrueRole == "barber" && !isSnVMalfunctioning(state, tid) {
							snv.BarberDied = true
						}
						if demon.TrueRole == "vigormortis" && targetRole != nil && targetRole.Type == game.RoleMinion {
							snv.VigormortisKeptMinions[tid] = true
							if neighbor := findNearestTownsfolkNeighbor(state, tid); neighbor != "" {
								snv.VigormortisPoisonedIDs[neighbor] = true
								snv.AbnormalCount++
							}
						}
					}
				}
			}
		}
	}

	_ = judge
	events = append(events, emitSnVPatchEvent(cmd, snv))
	return events
}

// resolveNightSnVPost resolves scheduled barber_swap actions queued at night start (e.g. from daytime Barber execution).
func resolveNightSnVPost(state State, cmd types.CommandEnvelope) []types.Event {
	snv := ensureSnVState(&state).Copy()
	var events []types.Event
	ranSwap := false
	for _, a := range state.NightActions {
		if a.Completed && a.RoleID == "barber_swap" && a.UserID == state.DemonID {
			events = append(events, executeBarberSwap(&state, snv, cmd, state.DemonID, a.TargetIDs)...)
			ranSwap = true
			break
		}
	}
	if ranSwap {
		events = append(events, emitSnVPatchEvent(cmd, snv))
	}
	return events
}

func resolveNightSnV(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	working := state.Copy()
	var all []types.Event

	preEvs, pithagCreatedDemon := resolveNightSnVPre(working, cmd)
	all = append(all, preEvs...)
	applyEventsToState(&working, preEvs)

	demEvs := resolveNightSnVDemon(working, cmd, judge, pithagCreatedDemon)
	all = append(all, demEvs...)
	applyEventsToState(&working, demEvs)

	postEvs := resolveNightSnVPost(working, cmd)
	all = append(all, postEvs...)
	return all
}

// === SNV NIGHT INFO DISTRIBUTION ===

func distributeNightInfoSnV(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	events := []types.Event{}
	isFirstNight := state.Phase == PhaseFirstNight
	snv := ensureSnVState(&state).Copy()
	vortox := isVortoxActive(state)

	seatCN := func(uid string) string {
		if p, ok := state.Players[uid]; ok {
			return fmt.Sprintf("玩家%d", p.SeatNumber)
		}
		return "未知玩家"
	}

	actionsByRole := make(map[string][]NightAction)
	for _, a := range state.NightActions {
		if a.Completed {
			actionsByRole[a.RoleID] = append(actionsByRole[a.RoleID], a)
		}
	}

	// 1. Evil Twin & Good Twin mutual recognition on First Night
	if isFirstNight && snv.EvilTwinID != "" && snv.GoodTwinID != "" {
		gt := state.Players[snv.GoodTwinID]
		et := state.Players[snv.EvilTwinID]
		events = append(events,
			newEvent(cmd, "night.info", map[string]string{
				"user_id": snv.EvilTwinID, "role_id": "eviltwin", "info_type": "eviltwin", "content": "{}",
				"message": fmt.Sprintf("你的善良双子是 %s，他的角色是【%s】", seatCN(snv.GoodTwinID), roleNameCN(gt.TrueRole)),
			}),
			newEvent(cmd, "night.info", map[string]string{
				"user_id": snv.GoodTwinID, "role_id": gt.Role, "info_type": "eviltwin", "content": "{}",
				"message": fmt.Sprintf("镜像双子在场！%s 是邪恶的【%s】（镜像双子），与你互为双子", seatCN(snv.EvilTwinID), roleNameCN(et.TrueRole)),
			}),
		)
	}

	// 2. Clockmaker (First night): shortest distance between Demon and nearest Minion
	if isFirstNight {
		for _, act := range actionsByRole["clockmaker"] {
			if p, exists := state.Players[act.UserID]; exists && p.Alive {
				trueDist := computeDemonToMinionDistance(state)
				mal := isSnVMalfunctioning(state, act.UserID)
				isFalse := vortox || mal
				shown := trueDist
				if isFalse {
					snv.AbnormalCount++
					maxD := len(state.SeatOrder) / 2
					if maxD < 2 {
						maxD = 2
					}
					shown = pickFalseIntInRange(trueDist, 1, maxD)
				}
				payload := map[string]string{
					"user_id": act.UserID, "role_id": "clockmaker", "info_type": "clockmaker",
					"content": fmt.Sprintf(`{"distance":%d}`, shown),
					"message": fmt.Sprintf("你得知：恶魔与最近的爪牙之间的距离为 %d 步", shown),
				}
				if isFalse {
					payload["is_false"] = "true"
				}
				events = append(events, newEvent(cmd, "night.info", payload))
			}
		}
	}

	// 3. Dreamer: 1 good role + 1 evil role, 1 is target's true role (both wrong if Vortox/malfunctioning).
	for _, act := range actionsByRole["dreamer"] {
		if len(act.TargetIDs) != 1 {
			continue
		}
		if p, exists := state.Players[act.UserID]; exists && p.Alive {
			tid := act.TargetIDs[0]
			tp := state.Players[tid]
			mal := isSnVMalfunctioning(state, act.UserID)
			isFalse := vortox || mal
			if snv.DreamerHistory == nil {
				snv.DreamerHistory = make(map[string][2]string)
			}
			var goodRole, evilRole string
			if !isFalse {
				cacheKey := tid + ":" + tp.TrueRole
				if prev, hasPrev := snv.DreamerHistory[cacheKey]; hasPrev && prev[0] != "" && prev[1] != "" {
					goodRole, evilRole = prev[0], prev[1]
				} else {
					if tp.Team == "good" {
						goodRole = tp.TrueRole
						evilRole = pickRandomRoleByEditionAndTeam(state.Edition, game.TeamEvil, "")
					} else {
						evilRole = tp.TrueRole
						if len(state.BluffRoles) > 0 {
							var validBluffs []string
							for _, br := range state.BluffRoles {
								if r := game.GetRoleByID(br); r != nil && r.Team == game.TeamGood {
									validBluffs = append(validBluffs, br)
								}
							}
							if len(validBluffs) > 0 {
								idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(validBluffs))))
								goodRole = validBluffs[idx.Int64()]
							}
						}
						if goodRole == "" {
							goodRole = pickRandomRoleByEditionAndTeam(state.Edition, game.TeamGood, "")
						}
					}
					snv.DreamerHistory[cacheKey] = [2]string{goodRole, evilRole}
				}
			} else {
				snv.AbnormalCount++
				cacheKey := tid + ":false"
				if prev, hasPrev := snv.DreamerHistory[cacheKey]; hasPrev && prev[0] != "" && prev[1] != "" && prev[0] != tp.TrueRole && prev[1] != tp.TrueRole {
					goodRole, evilRole = prev[0], prev[1]
				} else {
					goodRole = pickRandomRoleByEditionAndTeam(state.Edition, game.TeamGood, tp.TrueRole)
					evilRole = pickRandomRoleByEditionAndTeam(state.Edition, game.TeamEvil, tp.TrueRole)
					snv.DreamerHistory[cacheKey] = [2]string{goodRole, evilRole}
				}
			}
			payload := map[string]string{
				"user_id": act.UserID, "role_id": "dreamer", "info_type": "dreamer",
				"content": fmt.Sprintf(`{"target":"%s","good":"%s","evil":"%s"}`, tid, goodRole, evilRole),
				"message": fmt.Sprintf("你梦见 %s 是【%s】或【%s】", seatCN(tid), roleNameCN(goodRole), roleNameCN(evilRole)),
			}
			if isFalse {
				payload["is_false"] = "true"
			}
			events = append(events, newEvent(cmd, "night.info", payload))
		}
	}

	// 4. Seamstress: whether 2 chosen players share alignment
	for _, act := range actionsByRole["seamstress"] {
		if len(act.TargetIDs) != 2 {
			continue
		}
		if p, exists := state.Players[act.UserID]; exists && p.Alive {
			p1, p2 := state.Players[act.TargetIDs[0]], state.Players[act.TargetIDs[1]]
			same := p1.Team == p2.Team
			mal := isSnVMalfunctioning(state, act.UserID)
			isFalse := vortox || mal
			shown := same
			if isFalse {
				snv.AbnormalCount++
				shown = !same
			}
			ans := "不同阵营"
			if shown {
				ans = "同一阵营"
			}
			payload := map[string]string{
				"user_id": act.UserID, "role_id": "seamstress", "info_type": "seamstress",
				"content": fmt.Sprintf(`{"same_team":%t}`, shown),
				"message": fmt.Sprintf("你得知 %s 和 %s 属于【%s】", seatCN(act.TargetIDs[0]), seatCN(act.TargetIDs[1]), ans),
			}
			if isFalse {
				payload["is_false"] = "true"
			}
			events = append(events, newEvent(cmd, "night.info", payload))
		}
	}

	// 5. Flowergirl (nights 2+): whether Demon voted today
	if !isFirstNight {
		for _, act := range actionsByRole["flowergirl"] {
			if p, exists := state.Players[act.UserID]; exists && p.Alive {
				mal := isSnVMalfunctioning(state, act.UserID)
				isFalse := vortox || mal
				shown := snv.DemonVotedToday
				if isFalse {
					snv.AbnormalCount++
					shown = !shown
				}
				ans := "没有投过赞成票"
				if shown {
					ans = "投过赞成票"
				}
				payload := map[string]string{
					"user_id": act.UserID, "role_id": "flowergirl", "info_type": "flowergirl",
					"content": fmt.Sprintf(`{"demon_voted":%t}`, shown),
					"message": fmt.Sprintf("你得知今天白天恶魔【%s】", ans),
				}
				if isFalse {
					payload["is_false"] = "true"
				}
				events = append(events, newEvent(cmd, "night.info", payload))
			}
		}
	}

	// 6. Town Crier (nights 2+): whether a Minion nominated today
	if !isFirstNight {
		for _, act := range actionsByRole["towncrier"] {
			if p, exists := state.Players[act.UserID]; exists && p.Alive {
				mal := isSnVMalfunctioning(state, act.UserID)
				isFalse := vortox || mal
				shown := snv.MinionNominatedToday
				if isFalse {
					snv.AbnormalCount++
					shown = !shown
				}
				ans := "没有爪牙发起过提名"
				if shown {
					ans = "有爪牙发起过提名"
				}
				payload := map[string]string{
					"user_id": act.UserID, "role_id": "towncrier", "info_type": "towncrier",
					"content": fmt.Sprintf(`{"minion_nominated":%t}`, shown),
					"message": fmt.Sprintf("你得知今天白天【%s】", ans),
				}
				if isFalse {
					payload["is_false"] = "true"
				}
				events = append(events, newEvent(cmd, "night.info", payload))
			}
		}
	}

	// 7. Oracle (nights 2+): count of dead evil players
	if !isFirstNight {
		for _, act := range actionsByRole["oracle"] {
			if p, exists := state.Players[act.UserID]; exists && p.Alive {
				deadEvil := 0
				totalDead := 0
				for _, pl := range state.Players {
					if !pl.IsDM && !pl.Alive {
						totalDead++
						if pl.Team == "evil" {
							deadEvil++
						}
					}
				}
				mal := isSnVMalfunctioning(state, act.UserID)
				isFalse := vortox || mal
				shown := deadEvil
				if isFalse {
					snv.AbnormalCount++
					lo := deadEvil - 1
					if lo < 0 {
						lo = 0
					}
					hi := deadEvil + 1
					if totalDead > 0 && hi > totalDead && deadEvil > 0 {
						hi = totalDead
					}
					shown = pickFalseIntInRange(deadEvil, lo, hi)
				}
				payload := map[string]string{
					"user_id": act.UserID, "role_id": "oracle", "info_type": "oracle",
					"content": fmt.Sprintf(`{"dead_evil":%d}`, shown),
					"message": fmt.Sprintf("你得知当前已死亡的玩家中有 %d 名邪恶玩家", shown),
				}
				if isFalse {
					payload["is_false"] = "true"
				}
				events = append(events, newEvent(cmd, "night.info", payload))
			}
		}
	}

	// 8. Juggler (night 2): count how many Day 1 guesses were correct
	if !isFirstNight && snv.JugglerUserID != "" && len(snv.JugglerGuesses) > 0 && !snv.JugglerScored {
		snv.JugglerScored = true
		// BOTC rule: a dead Juggler still learns how many Day 1 guesses were correct,
		// so do not gate this info on the Juggler being alive.
		if _, exists := state.Players[snv.JugglerUserID]; exists {
			correct := 0
			for _, g := range snv.JugglerGuesses {
				if tp, ok := state.Players[g.UserID]; ok && tp.TrueRole == g.RoleID {
					correct++
				}
			}
			mal := isSnVMalfunctioning(state, snv.JugglerUserID)
			isFalse := vortox || mal
			shown := correct
			if isFalse {
				snv.AbnormalCount++
				shown = pickFalseIntInRange(correct, 0, len(snv.JugglerGuesses))
			}
			payload := map[string]string{
				"user_id": snv.JugglerUserID, "role_id": "juggler", "info_type": "juggler",
				"content": fmt.Sprintf(`{"correct":%d}`, shown),
				"message": fmt.Sprintf("你得知今天的杂耍猜测中共有 %d 个完全正确", shown),
			}
			if isFalse {
				payload["is_false"] = "true"
			}
			events = append(events, newEvent(cmd, "night.info", payload))
		}
	}

	// 9. Sage: woken automatically when killed by Demon tonight!
	if snv.SageKilledTonight {
		for uid, p := range state.Players {
			isSage := p.TrueRole == "sage" || (snv.PhilosopherID == uid && snv.PhilosopherAbilityRole == "sage")
			if isSage && !p.Alive {
				mal := isSnVMalfunctioning(state, uid)
				isFalse := vortox || mal
				var others []string
				for oid, op := range state.Players {
					if !op.IsDM && oid != uid {
						others = append(others, oid)
					}
				}
				shuffleStringSlice(others)
				var pA, pB string
				if !isFalse && state.DemonID != "" {
					pA = state.DemonID
					for _, oid := range others {
						if oid != state.DemonID {
							pB = oid
							break
						}
					}
				} else {
					snv.AbnormalCount++
					for _, oid := range others {
						if oid != state.DemonID {
							if pA == "" {
								pA = oid
							} else if pB == "" {
								pB = oid
								break
							}
						}
					}
				}
				if pA != "" && pB != "" {
					if n, _ := rand.Int(rand.Reader, big.NewInt(2)); n.Int64() == 1 {
						pA, pB = pB, pA
					}
					payload := map[string]string{
						"user_id": uid, "role_id": "sage", "info_type": "sage",
						"content": fmt.Sprintf(`{"players":["%s","%s"]}`, pA, pB),
						"message": fmt.Sprintf("恶魔杀死了你！你临终得知 %s 或 %s 中有一人是恶魔", seatCN(pA), seatCN(pB)),
					}
					if isFalse {
						payload["is_false"] = "true"
					}
					events = append(events, newEvent(cmd, "night.info", payload))
				}
			}
		}
	}

	// 10. Mathematician (wakes LAST): counts how many players' abilities worked abnormally since dawn
	for _, act := range actionsByRole["mathematician"] {
		if p, exists := state.Players[act.UserID]; exists && p.Alive {
			mal := isSnVMalfunctioning(state, act.UserID)
			isFalse := vortox || mal
			shown := snv.AbnormalCount
			if isFalse {
				lo := shown - 1
				if lo < 0 {
					lo = 0
				}
				hi := shown + 1
				if shown == 0 {
					hi = 2
				}
				shown = pickFalseIntInRange(shown, lo, hi)
			}
			payload := map[string]string{
				"user_id": act.UserID, "role_id": "mathematician", "info_type": "mathematician",
				"content": fmt.Sprintf(`{"abnormal":%d}`, shown),
				"message": fmt.Sprintf("你得知自黎明以来共有 %d 名玩家的能力未正常生效", shown),
			}
			if isFalse {
				payload["is_false"] = "true"
			}
			events = append(events, newEvent(cmd, "night.info", payload))
		}
	}

	// Reset daytime trackers for the new day
	snv.DemonVotedToday = false
	snv.MinionNominatedToday = false
	events = append(events, emitSnVPatchEvent(cmd, snv))
	_ = judge
	return events
}

// === SNV HELPERS & AI JUDGE FALLBACKS ===

func roleNameCN(id string) string {
	if r := game.GetRoleByID(id); r != nil && r.NameCN != "" {
		return r.NameCN
	}
	return id
}

func computeDemonToMinionDistance(state State) int {
	n := len(state.SeatOrder)
	if n == 0 {
		return 1
	}
	demonIdx := -1
	var minionIdxs []int
	for i, uid := range state.SeatOrder {
		if uid == state.DemonID {
			demonIdx = i
		}
		if p, ok := state.Players[uid]; ok {
			if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleMinion {
				minionIdxs = append(minionIdxs, i)
			}
		}
	}
	if demonIdx < 0 || len(minionIdxs) == 0 {
		return 1
	}
	best := n
	for _, mi := range minionIdxs {
		diff := mi - demonIdx
		if diff < 0 {
			diff = -diff
		}
		if n-diff < diff {
			diff = n - diff
		}
		if diff < best {
			best = diff
		}
	}
	return best
}

func pickRandomAliveGood(state State, exclude string) string {
	var pool []string
	for uid, p := range state.Players {
		if !p.IsDM && p.Alive && p.Team == "good" && uid != exclude {
			pool = append(pool, uid)
		}
	}
	if len(pool) == 0 {
		return ""
	}
	idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(pool))))
	return pool[idx.Int64()]
}

func findNearestTownsfolkNeighbor(state State, centerUID string) string {
	idx := -1
	for i, uid := range state.SeatOrder {
		if uid == centerUID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ""
	}
	n := len(state.SeatOrder)
	for step := 1; step < n; step++ {
		uid := state.SeatOrder[(idx+step)%n]
		if p, ok := state.Players[uid]; ok {
			if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleTownsfolk {
				return uid
			}
		}
	}
	return ""
}

func pickRandomRoleByEditionAndTeam(edition string, team game.Team, exclude string) string {
	var pool []string
	for _, r := range game.GetRolesByEdition(game.Edition(edition)) {
		if r.Team == team && r.ID != exclude {
			pool = append(pool, r.ID)
		}
	}
	if len(pool) == 0 {
		for _, r := range game.SectsAndVioletsRoles {
			if r.Team == team && r.ID != exclude {
				pool = append(pool, r.ID)
			}
		}
	}
	if len(pool) == 0 {
		return "clockmaker"
	}
	idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(pool))))
	return pool[idx.Int64()]
}

func generateSavantStatements(state State, actorID string, vortox, mal bool, judge game.StorytellerJudge) ([]string, string) {
	if snvJudge, ok := judge.(game.SnVStorytellerJudge); ok && snvJudge != nil {
		gctx := buildGameContextWithJudge(state, judge)
		if dec, err := snvJudge.JudgeSnVDecision(context.Background(), game.SnVDecisionRequest{
			Kind:          "savant_statements",
			Board:         game.BuildBoardSnapshot(gctx),
			ActorUserID:   actorID,
			VortoxActive:  vortox,
			IsMalfunction: mal,
		}); err == nil && dec != nil && len(dec.Statements) == 2 {
			return dec.Statements, dec.Reasoning
		}
	}

	// Rule-based fallback: 1 true + 1 false normally; strictly BOTH false under Vortox;
	// BOTH false or BOTH true (never 1T1F) when drunk/poisoned!
	outsiders := 0
	deadEvil := 0
	for _, p := range state.Players {
		if p.IsDM {
			continue
		}
		if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleOutsider {
			outsiders++
		}
		if !p.Alive && p.Team == "evil" {
			deadEvil++
		}
	}
	trueStmt1 := fmt.Sprintf("本局初始配置中在场的外来者数量为 %d 名", outsiders)
	trueStmt2 := fmt.Sprintf("目前已经死亡的玩家中恰好有 %d 名邪恶玩家", deadEvil)
	falseStmt1 := fmt.Sprintf("本局初始配置中在场的外来者数量为 %d 名", outsiders+1)
	falseStmt2 := fmt.Sprintf("目前已经死亡的玩家中恰好有 %d 名邪恶玩家", deadEvil+1)

	if vortox {
		return []string{falseStmt1, falseStmt2}, "规则兜底（涡流全假）"
	}
	if mal {
		if n, _ := rand.Int(rand.Reader, big.NewInt(2)); n.Int64() == 1 {
			return []string{trueStmt1, trueStmt2}, "规则兜底（中毒/醉酒双真）"
		}
		return []string{falseStmt1, falseStmt2}, "规则兜底（中毒/醉酒双假）"
	}
	if n, _ := rand.Int(rand.Reader, big.NewInt(2)); n.Int64() == 1 {
		return []string{falseStmt2, trueStmt1}, "规则兜底（一真一假）"
	}
	return []string{trueStmt1, falseStmt2}, "规则兜底（一真一假）"
}

func answerArtistQuestion(state State, actorID, question string, vortox, mal bool, judge game.StorytellerJudge) (bool, string) {
	if snvJudge, ok := judge.(game.SnVStorytellerJudge); ok && snvJudge != nil {
		gctx := buildGameContextWithJudge(state, judge)
		if dec, err := snvJudge.JudgeSnVDecision(context.Background(), game.SnVDecisionRequest{
			Kind:          "artist_question",
			Board:         game.BuildBoardSnapshot(gctx),
			ActorUserID:   actorID,
			Question:      question,
			VortoxActive:  vortox,
			IsMalfunction: mal,
		}); err == nil && dec != nil {
			return dec.BoolResult, dec.Reasoning
		}
	}
	// Rule fallback if no LLM configured: deterministic hash-free random with Vortox note
	n, _ := rand.Int(rand.Reader, big.NewInt(2))
	ans := n.Int64() == 1
	return ans, "未配置大模型，返回兜底回答"
}

// checkSnVMadnessPublicChat evaluates public chat messages from the active Cerenovus target or a
// living sober Mutant via SnVStorytellerJudge("madness_check"). Only runs for those exact players
// (zero LLM calls for ordinary players) and executes the player if they blatantly broke madness.
func checkSnVMadnessPublicChat(state State, cmd types.CommandEnvelope, message string, judge game.StorytellerJudge) []types.Event {
	if !isDaytimePhase(state.Phase) || judge == nil {
		return nil
	}
	snvJudge, ok := judge.(game.SnVStorytellerJudge)
	if !ok || snvJudge == nil {
		return nil
	}
	actor, exists := state.Players[cmd.ActorUserID]
	if !exists || !actor.Alive || actor.IsDM {
		return nil
	}
	msg := strings.TrimSpace(message)
	if len([]rune(msg)) < 4 {
		return nil
	}

	expectedRole := ""
	isCerenovus := false
	if state.SnV != nil && state.SnV.CerenovusTargetID == cmd.ActorUserID && state.SnV.CerenovusMadRole != "" {
		expectedRole = state.SnV.CerenovusMadRole
		isCerenovus = true
	} else if actor.TrueRole == "mutant" && !isPlayerMalfunctioning(state, cmd.ActorUserID) {
		expectedRole = "outsider"
	} else {
		return nil
	}

	gctx := buildGameContextWithJudge(state, judge)
	dec, err := snvJudge.JudgeSnVDecision(context.Background(), game.SnVDecisionRequest{
		Kind:           "madness_check",
		Board:          game.BuildBoardSnapshot(gctx),
		ActorUserID:    cmd.ActorUserID,
		ChatMessage:    msg,
		RecentMessages: recentChatContext(state, 8),
		ExpectedRole:   expectedRole,
	})
	if err != nil || dec == nil || !dec.BoolResult {
		return nil
	}

	events := []types.Event{
		newEvent(cmd, "player.died", map[string]string{
			"user_id": cmd.ActorUserID,
			"cause":   "madness",
		}),
		newEvent(cmd, "public.chat", map[string]string{
			"sender_name": "说书人",
			"sender_seat": "0",
			"message":     fmt.Sprintf("⚡ %d号玩家因打破疯狂规则被说书人当场处决！", actor.SeatNumber),
		}),
	}
	if dec.Reasoning != "" {
		events = append(events, newEvent(cmd, "ai.decision", map[string]string{
			"night":        fmt.Sprintf("%d", state.NightCount),
			"user_id":      cmd.ActorUserID,
			"player_name":  actor.Name,
			"role":         "madness_check",
			"true_result":  expectedRole,
			"given_result": fmt.Sprintf("打破疯狂处决（%s）", dec.Reasoning),
			"timestamp":    fmt.Sprintf("%d", time.Now().UnixMilli()),
		}))
	}

	stateCopy := state.Copy()
	applyEventsToState(&stateCopy, events)
	if isCerenovus && stateCopy.SnV != nil {
		snvCopy := stateCopy.SnV.Copy()
		snvCopy.CerenovusTargetID = ""
		snvCopy.CerenovusMadRole = ""
		snvCopy.CerenovusChosenTargetID = ""
		snvCopy.CerenovusChallengePending = false
		patchEv := emitSnVPatchEvent(cmd, snvCopy)
		events = append(events, patchEv)
		applyEventsToState(&stateCopy, []types.Event{patchEv})
	}
	stateCopy.ExecutedToday = cmd.ActorUserID
	hookEvs := applyCrossEditionDeathHooksDusk(stateCopy, cmd)
	events = append(events, hookEvs...)
	applyEventsToState(&stateCopy, hookEvs)
	events = append(events, checkWinCondition(stateCopy, cmd)...)
	return events
}

// recentChatContext converts the tail of State.RecentPublicChats into judge context lines.
func recentChatContext(state State, limit int) []game.ChatContextLine {
	if len(state.RecentPublicChats) == 0 || limit <= 0 {
		return nil
	}
	start := len(state.RecentPublicChats) - limit
	if start < 0 {
		start = 0
	}
	out := make([]game.ChatContextLine, 0, len(state.RecentPublicChats)-start)
	for _, line := range state.RecentPublicChats[start:] {
		out = append(out, game.ChatContextLine{
			SenderName: line.SenderName,
			SenderSeat: line.SenderSeat,
			Message:    line.Message,
		})
	}
	return out
}

// handleBreakMadness lets a player who intentionally broke Cerenovus or Mutant madness during
// an in-person / voice game voluntarily request Storyteller madness execution (preserving advanced
// self-confirmation plays without requiring full-time ASR).
func handleBreakMadness(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("只能在白天触发打破疯狂处决")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || !actor.Alive || actor.IsDM {
		return nil, nil, fmt.Errorf("只有存活玩家可以触发疯狂处决")
	}

	isCerenovusTarget := state.SnV != nil && state.SnV.CerenovusTargetID == cmd.ActorUserID && state.SnV.CerenovusMadRole != ""
	isMutant := actor.TrueRole == "mutant"
	if !isCerenovusTarget && !isMutant {
		return nil, nil, fmt.Errorf("你当前未处于疯狂约束中")
	}

	// Poisoned/drunk Mutant without Cerenovus effect cannot be executed by Mutant's own ability;
	// reply neutrally without leaking poisoning.
	if !isCerenovusTarget && isMutant && isPlayerMalfunctioning(state, cmd.ActorUserID) {
		return []types.Event{
			newEvent(cmd, "night.info", map[string]string{
				"user_id":   cmd.ActorUserID,
				"role_id":   actor.Role,
				"info_type": "madness_notice",
				"message":   "你声明打破了疯狂，但说书人决定暂不处决你。",
			}),
		}, acceptedResult(cmd.CommandID), nil
	}

	events := []types.Event{
		newEvent(cmd, "player.died", map[string]string{
			"user_id": cmd.ActorUserID,
			"cause":   "madness",
		}),
		newEvent(cmd, "public.chat", map[string]string{
			"sender_name": "说书人",
			"sender_seat": "0",
			"message":     fmt.Sprintf("⚡ %d号玩家打破了疯狂规则，被说书人当场处决！", actor.SeatNumber),
		}),
	}
	stateCopy := state.Copy()
	applyEventsToState(&stateCopy, events)
	if isCerenovusTarget && stateCopy.SnV != nil {
		snvCopy := stateCopy.SnV.Copy()
		snvCopy.CerenovusTargetID = ""
		snvCopy.CerenovusMadRole = ""
		snvCopy.CerenovusChosenTargetID = ""
		snvCopy.CerenovusChallengePending = false
		patchEv := emitSnVPatchEvent(cmd, snvCopy)
		events = append(events, patchEv)
		applyEventsToState(&stateCopy, []types.Event{patchEv})
	}
	stateCopy.ExecutedToday = cmd.ActorUserID
	hookEvs := applyCrossEditionDeathHooksDusk(stateCopy, cmd)
	events = append(events, hookEvs...)
	applyEventsToState(&stateCopy, hookEvs)
	events = append(events, checkWinCondition(stateCopy, cmd)...)
	return events, acceptedResult(cmd.CommandID), nil
}

// handleCerenovusChallenge lets Cerenovus anonymously nudge their chosen madness target during
// daytime (once per day) to double-confirm whether they broke madness. Never leaks Cerenovus's
// identity to the target, and never leaks poisoning to Cerenovus.
func handleCerenovusChallenge(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("只能在白天发起疯狂二次确认")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || actor.IsDM || actor.TrueRole != "cerenovus" {
		return nil, nil, fmt.Errorf("只有洗脑师可以发起疯狂确认提醒")
	}
	if !isSnVActorAbleToAct(state, state.SnV, cmd.ActorUserID) {
		return nil, nil, fmt.Errorf("洗脑师当前无法使用该提醒")
	}
	if state.SnV == nil || state.SnV.CerenovusChosenTargetID == "" {
		return nil, nil, fmt.Errorf("昨晚未指定洗脑目标")
	}
	if state.SnV.CerenovusChallengeDay == state.DayCount {
		return nil, nil, fmt.Errorf("今天已经发起过一次疯狂确认提醒了")
	}

	snvCopy := state.SnV.Copy()
	snvCopy.CerenovusChallengeDay = state.DayCount

	var events []types.Event
	// Only actually notify target when Cerenovus was sober & target is still alive
	if snvCopy.CerenovusTargetID != "" && snvCopy.CerenovusMadRole != "" {
		if target, exists := state.Players[snvCopy.CerenovusTargetID]; exists && target.Alive && !target.IsDM {
			snvCopy.CerenovusChallengePending = true
			events = append(events, newEvent(cmd, "night.info", map[string]string{
				"user_id":   snvCopy.CerenovusTargetID,
				"role_id":   target.Role,
				"info_type": "cerenovus_challenge",
				"content":   fmt.Sprintf(`{"mad_role":"%s"}`, snvCopy.CerenovusMadRole),
				"message":   fmt.Sprintf("⚡ 疯狂核对提醒：请确认你刚刚是否打破了【%s】的疯狂要求？（可在弹窗或技能页选择承认破疯或继续游戏）", roleNameCN(snvCopy.CerenovusMadRole)),
			}))
		}
	}

	events = append(events,
		emitSnVPatchEvent(cmd, snvCopy),
		newEvent(cmd, "night.info", map[string]string{
			"user_id":   cmd.ActorUserID,
			"role_id":   "cerenovus",
			"info_type": "cerenovus_challenge_sent",
			"message":   "已匿名向洗脑目标发送破疯二次确认提醒。",
		}),
	)
	return events, acceptedResult(cmd.CommandID), nil
}

// handleDismissMadnessChallenge lets a challenged Cerenovus victim confirm they did NOT break madness.
func handleDismissMadnessChallenge(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.SnV == nil || state.SnV.CerenovusTargetID != cmd.ActorUserID || !state.SnV.CerenovusChallengePending {
		return nil, nil, fmt.Errorf("当前没有待确认的疯狂核对")
	}
	snvCopy := state.SnV.Copy()
	snvCopy.CerenovusChallengePending = false
	events := []types.Event{emitSnVPatchEvent(cmd, snvCopy)}
	if snvCopy.CerenovusActorID != "" {
		events = append(events, newEvent(cmd, "night.info", map[string]string{
			"user_id":   snvCopy.CerenovusActorID,
			"role_id":   "cerenovus",
			"info_type": "cerenovus_challenge_reply",
			"message":   "洗脑目标已二次确认未打破疯狂，游戏继续（局后复盘可核对）。",
		}))
	}
	return events, acceptedResult(cmd.CommandID), nil
}
