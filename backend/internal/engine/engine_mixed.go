// engine_mixed.go — 跨剧本自由混搭（TB + BMR + SnV 72 角色混合板子）的夜晚统一路由
package engine

import (
	"encoding/json"
	"sort"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

var roleEditionIndex = func() map[string]game.Edition {
	idx := make(map[string]game.Edition, 90)
	for _, ed := range []game.Edition{game.EditionTroubleBrewing, game.EditionBadMoonRising, game.EditionSectsAndViolet} {
		for _, rt := range []game.RoleType{game.RoleTownsfolk, game.RoleOutsider, game.RoleMinion, game.RoleDemon} {
			for _, r := range game.GetRolesByEditionAndType(ed, rt) {
				idx[r.ID] = ed
			}
		}
	}
	return idx
}()

func detectPresentEditions(state State) (hasTB, hasBMR, hasSnV bool) {
	check := func(roleID string) {
		if roleID == "" {
			return
		}
		ed, ok := roleEditionIndex[roleID]
		if !ok {
			return
		}
		switch ed {
		case game.EditionBadMoonRising:
			hasBMR = true
		case game.EditionSectsAndViolet:
			hasSnV = true
		case game.EditionTroubleBrewing:
			hasTB = true
		}
	}
	for _, p := range state.Players {
		if p.IsDM {
			continue
		}
		check(p.TrueRole)
		check(p.Role)
	}
	return
}

func isMixedEditionBoard(state State) bool {
	// Curated cross-edition scripts (Broken Circles, Uncertain Death, Catfishing) and any board
	// containing experimental roles always use the unified mixed-edition pipeline.
	switch state.Edition {
	case string(game.EditionBrokenCircles), string(game.EditionUncertainDeath), string(game.EditionCatfishing):
		return true
	}
	if hasExperimentalRoles(state) {
		return true
	}
	hasTB, hasBMR, hasSnV := detectPresentEditions(state)
	count := 0
	if hasTB {
		count++
	}
	if hasBMR {
		count++
	}
	if hasSnV {
		count++
	}
	return count > 1
}

// resolveNightAuto routes night resolution cleanly:
// - Single-edition TB/BMR/SnV games run their exact native resolver (zero behavioral drift).
// - Mixed-edition / curated scripts (bc/ud/cf) run every active edition's resolver + experimental roles sequentially.
func resolveNightAuto(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	if !isMixedEditionBoard(state) {
		switch state.Edition {
		case string(game.EditionBadMoonRising):
			return resolveNightBMR(state, cmd, judge)
		case string(game.EditionSectsAndViolet):
			return resolveNightSnV(state, cmd, judge)
		default:
			return resolveNightWithJudge(state, cmd, judge)
		}
	}

	preNightAlive := make(map[string]bool, len(state.Players))
	for uid, p := range state.Players {
		if !p.IsDM {
			preNightAlive[uid] = p.Alive
		}
	}

	hasTB, hasBMR, hasSnV := detectPresentEditions(state)
	working := state.Copy()
	var all []types.Event

	// Pre-resolution experimental pass: Preacher disable & Widow permanent poison apply BEFORE TB/BMR/SnV!
	if hasExperimentalRoles(working) {
		evs := resolveNightExpPre(working, cmd)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasTB {
		evs := resolveNightWithJudge(working, cmd, judge)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasBMR {
		evs := resolveNightBMR(working, cmd, judge)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasSnV {
		evs := resolveNightSnV(working, cmd, judge)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	// Post-resolution experimental pass: Mezepheles conversion & Farmer death-replacement after demon kills!
	if hasExperimentalRoles(working) {
		evs := resolveNightExpPost(working, cmd, preNightAlive)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	return all
}

// distributeNightInfoAuto routes night info distribution cleanly for single or mixed editions,
// deduplicating first-night team.recognition events when multiple resolvers run.
func distributeNightInfoAuto(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	if !isMixedEditionBoard(state) {
		switch state.Edition {
		case string(game.EditionBadMoonRising):
			return distributeNightInfoBMR(state, cmd, judge)
		case string(game.EditionSectsAndViolet):
			return distributeNightInfoSnV(state, cmd, judge)
		default:
			return distributeNightInfoWithJudge(state, cmd, judge)
		}
	}

	hasTB, hasBMR, hasSnV := detectPresentEditions(state)
	var raw []types.Event
	if hasTB {
		raw = append(raw, distributeNightInfoWithJudge(state, cmd, judge)...)
	}
	if hasBMR {
		raw = append(raw, distributeNightInfoBMR(state, cmd, judge)...)
	}
	if hasSnV {
		raw = append(raw, distributeNightInfoSnV(state, cmd, judge)...)
	}
	if hasExperimentalRoles(state) {
		raw = append(raw, distributeNightInfoExp(state, cmd)...)
	}

	// Deduplicate team.recognition per user_id across chained edition distributors.
	seenRecog := make(map[string]bool)
	out := make([]types.Event, 0, len(raw))
	for _, ev := range raw {
		if ev.EventType == "team.recognition" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			uid := pl["user_id"]
			if uid != "" {
				if seenRecog[uid] {
					continue
				}
				seenRecog[uid] = true
			}
		}
		out = append(out, ev)
	}
	return out
}

// resolveMixedExecutionAndDusk handles dusk execution & win checks for cross-edition mixed boards
// combining TB + BMR + SnV roles cleanly regardless of room.Edition.
func resolveMixedExecutionAndDusk(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) ([]types.Event, bool) {
	_, hasBMR, hasSnV := detectPresentEditions(state)
	var events []types.Event

	if hasBMR {
		bmrEvs, ended := resolveBMRExecutionAndDusk(state, cmd, judge)
		events = append(events, bmrEvs...)
		if ended {
			return events, true
		}
		applyEventsToState(&state, bmrEvs)
		if hasSnV {
			// Apply SnV-specific dusk rules (Vortox no-exec Evil win, EvilTwin, Sweetheart, Barber)
			// without re-executing OnTheBlock (already resolved by BMR above).
			snvCopy := state.Copy()
			snvCopy.OnTheBlock = nil
			snvEvs, snvEnded := resolveSnVExecutionAndDusk(snvCopy, cmd)
			events = append(events, snvEvs...)
			if snvEnded {
				return events, true
			}
			applyEventsToState(&state, snvEvs)
		}
		events = append(events, applyExpDuskTracking(state, cmd)...)
		return events, false
	}

	if hasSnV {
		snvEvs, ended := resolveSnVExecutionAndDusk(state, cmd)
		events = append(events, snvEvs...)
		if ended {
			return events, true
		}
		applyEventsToState(&state, snvEvs)
		events = append(events, applyExpDuskTracking(state, cmd)...)
		return events, false
	}

	// Pure TB + Experimental board: execute OnTheBlock normally and track Cannibal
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
	preNightWinEvents := checkWinCondition(state, cmd)
	if len(preNightWinEvents) > 0 {
		events = append(events, preNightWinEvents...)
		applyEventsToState(&state, preNightWinEvents)
		if hasEventType(preNightWinEvents, "game.ended") {
			return events, true
		}
	}
	events = append(events, applyExpDuskTracking(state, cmd)...)
	return events, false
}

// buildMixedNightOrder builds the unified night wake queue across all 72 TB/BMR/SnV roles,
// honoring BMR (Zombuul fake-dead, Po 3-kill charge, Godfather/Professor/Courtier/Assassin)
// and SnV (Vigormortis dead-kept Minions, Philosopher gained ability, Seamstress/Juggler/Sage).
func buildMixedNightOrder(state State, firstNight bool) []NightAction {
	bmr := state.BMR
	if bmr == nil {
		bmr = &BMRState{}
	}
	snv := state.SnV
	if snv == nil {
		snv = &SnVState{}
	}

	hasDeadPlayer := false
	for _, p := range state.Players {
		if !p.IsDM && !p.Alive {
			hasDeadPlayer = true
			break
		}
	}

	type entry struct {
		uid        string
		roleID     string
		order      int
		seat       int
		actionType game.ActionType
	}
	var list []entry

	for uid, p := range state.Players {
		if p.IsDM {
			continue
		}
		canWake := p.Alive ||
			(p.TrueRole == "zombuul" && bmr.ZombuulFakeDead) ||
			snv.VigormortisKeptMinions[uid]
		if !canWake {
			continue
		}

		effectiveRoleID := p.TrueRole
		if (p.TrueRole == "drunk" || p.TrueRole == "lunatic" || p.TrueRole == "marionette") && p.Role != "" {
			effectiveRoleID = p.Role
		}
		if p.TrueRole == "philosopher" && snv.PhilosopherUsed && snv.PhilosopherAbilityRole != "" {
			effectiveRoleID = snv.PhilosopherAbilityRole
		}
		// Cannibal inherits the recently executed player's active night ability on Nights 2+ (G07)
		if p.TrueRole == "cannibal" && !firstNight && state.Exp != nil && state.Exp.CannibalLastExecRole != "" {
			absorbed := game.GetRoleByID(state.Exp.CannibalLastExecRole)
			if absorbed != nil && absorbed.Team == game.TeamGood && absorbed.OtherNightOrder > 0 &&
				absorbed.NightActionType != "" && absorbed.NightActionType != game.ActionNoAction &&
				absorbed.ID != "sage" && absorbed.ID != "ravenkeeper" {
				effectiveRoleID = absorbed.ID
			}
		}

		// Per-role skip guards matching BMR & SnV native builders
		if effectiveRoleID == "courtier" && bmr.CourtierUsed {
			continue
		}
		if effectiveRoleID == "professor" && (bmr.ProfessorUsed || firstNight || !hasDeadPlayer) {
			continue
		}
		if effectiveRoleID == "assassin" && (bmr.AssassinUsed || firstNight) {
			continue
		}
		if effectiveRoleID == "godfather" && !firstNight && !bmr.OutsiderExecutedToday {
			continue
		}
		if effectiveRoleID == "zombuul" && !firstNight && bmr.DiedToday {
			continue
		}
		if effectiveRoleID == "seamstress" && snv.SeamstressUsed {
			continue
		}
		if effectiveRoleID == "philosopher" && snv.PhilosopherUsed {
			continue
		}
		if effectiveRoleID == "juggler" && (firstNight || len(snv.JugglerGuesses) == 0 || snv.JugglerScored) {
			continue
		}
		if effectiveRoleID == "sage" || effectiveRoleID == "ravenkeeper" {
			continue
		}
		// Skip Preacher-disabled Minions so they can no longer take active night turns
		if state.Exp != nil && state.Exp.PreachedMinions[uid] {
			continue
		}
		// Cannibal only wakes on Nights 2+ when someone was executed
		if effectiveRoleID == "cannibal" && (firstNight || state.Exp == nil || state.Exp.CannibalLastExecRole == "") {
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
		if effectiveRoleID == "po" && !firstNight && bmr.PoCharged {
			actType = game.ActionSelectThree
		}
		if order <= 0 || actType == "" || actType == game.ActionNoAction {
			continue
		}

		list = append(list, entry{
			uid:        uid,
			roleID:     effectiveRoleID,
			order:      order,
			seat:       p.SeatNumber,
			actionType: actType,
		})
	}

	// Barber died -> wake alive Demon to optionally swap 2 players' characters (D04)
	if !firstNight && snv.BarberDied && state.DemonID != "" {
		if demon, ok := state.Players[state.DemonID]; ok && demon.Alive && !demon.IsDM {
			list = append(list, entry{
				uid:        state.DemonID,
				roleID:     "barber_swap",
				order:      45,
				seat:       demon.SeatNumber,
				actionType: game.ActionSelectTwo,
			})
		}
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].order != list[j].order {
			return list[i].order < list[j].order
		}
		if list[i].seat != list[j].seat {
			return list[i].seat < list[j].seat
		}
		return list[i].uid < list[j].uid
	})

	out := make([]NightAction, 0, len(list))
	for _, e := range list {
		out = append(out, NightAction{
			UserID:     e.uid,
			RoleID:     e.roleID,
			Order:      e.order,
			ActionType: string(e.actionType),
			Completed:  e.actionType == game.ActionInfo,
		})
	}
	return out
}
