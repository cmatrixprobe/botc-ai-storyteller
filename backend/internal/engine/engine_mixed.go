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
	if state.SnV != nil {
		check(state.SnV.PhilosopherAbilityRole)
	}
	if state.Exp != nil {
		check(state.Exp.CannibalLastExecRole)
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
// - Mixed-edition / curated scripts (bc/ud/cf) run in official 3-phase ability order (M-01):
//     Phase 1: Pre-kill suppression, poison, drunk, protection, role swaps & Exorcist
//     Phase 2: Single real Demon attack (TB Imp / BMR / SnV)
//     Phase 3: Post-kill abilities, Poisoner rollback, cross-edition death hooks (M-02) & ExpPost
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
	var tbPre tbNightPreContext
	bmrCtx := &bmrNightRunCtx{}
	pithagCreatedDemon := false

	// === PHASE 1: Pre-kill (Preacher/Widow -> TB Poisoner/Monk/Butler -> BMR Pre -> SnV Philosopher/SnakeCharmer/Witch/Cerenovus/PitHag -> BMR Exorcist) ===
	if hasExperimentalRoles(working) {
		evs := resolveNightExpPre(working, cmd)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasTB {
		var evs []types.Event
		evs, tbPre = resolveNightTBPre(working, cmd)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasBMR {
		evs := resolveNightBMRPre(working, cmd, judge, bmrCtx)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasSnV {
		var evs []types.Event
		evs, pithagCreatedDemon = resolveNightSnVPre(working, cmd)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	// Official night order: Exorcist (22) runs AFTER Snake Charmer (12) & Pit-Hag (16), BEFORE all Demons (24-33)!
	if hasBMR {
		evs := resolveNightBMRExorcist(working, cmd, bmrCtx)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}

	// Capture pre-kill state snapshot for death-hook checks (malfunctioning at moment of death, effective abilities)
	preKillState := working.Copy()

	// === PHASE 2: Single Real Demon Resolution (only the current state.DemonID, skipped if Pit-Hag created a Demon or Exorcist blocked!) ===
	exorcisedTonight := working.BMR != nil && working.BMR.ExorcisedDemonTonight
	if !pithagCreatedDemon && !exorcisedTonight {
		if demon, ok := working.Players[working.DemonID]; ok && !demon.IsDM {
			var demonEvs []types.Event
			switch {
			case demon.TrueRole == "imp" && hasTB:
				demonEvs = resolveNightTBDemon(working, cmd, judge, tbPre)
			case isBMRDemonRole(demon.TrueRole) && hasBMR:
				demonEvs = resolveNightBMRDemon(working, cmd, judge, bmrCtx)
			case isSnVDemonRole(demon.TrueRole) && hasSnV:
				demonEvs = resolveNightSnVDemon(working, cmd, judge, pithagCreatedDemon)
			}
			if len(demonEvs) > 0 {
				all = append(all, demonEvs...)
				applyEventsToState(&working, demonEvs)
			}
		}
	}

	// === PHASE 3: Post-kill abilities, Poisoner rollback, Cross-Edition Death Hooks (M-02) & ExpPost ===
	if hasBMR {
		evs := resolveNightBMRPost(working, cmd, judge, bmrCtx)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasSnV {
		evs := resolveNightSnVPost(working, cmd)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasTB {
		evs := resolveNightTBPost(cmd, tbPre, all)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	// Cross-edition night death hooks: Sweetheart / Barber killed by any Demon/ability, Grandmother linked death to any Demon, Sage killed by any Demon (M-02)
	if hookEvs := applyCrossEditionDeathHooksNight(preKillState, working, cmd, preNightAlive, all); len(hookEvs) > 0 {
		all = append(all, hookEvs...)
		applyEventsToState(&working, hookEvs)
	}
	// Post-resolution experimental pass: Mezepheles conversion & Farmer death-replacement after ALL night deaths!
	if hasExperimentalRoles(working) {
		evs := resolveNightExpPost(working, cmd, preNightAlive)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	return all
}

// applyCrossEditionDeathHooksNight ensures Sweetheart, Barber, Sage, and Grandmother death triggers
// fire reliably on mixed boards regardless of WHICH edition's Demon or ability caused the death (M-02).
func applyCrossEditionDeathHooksNight(preKillState, working State, cmd types.CommandEnvelope, preNightAlive map[string]bool, nightEvents []types.Event) []types.Event {
	demonKilled := make(map[string]bool)
	for _, ev := range nightEvents {
		if ev.EventType != "player.died" {
			continue
		}
		var pl map[string]string
		if err := json.Unmarshal(ev.Payload, &pl); err != nil {
			continue
		}
		if pl["cause"] == "demon" || pl["cause"] == "demon_mayor_bounce" {
			demonKilled[pl["user_id"]] = true
		}
	}

	var events []types.Event
	var snv *SnVState
	snvDirty := false
	getSnV := func() *SnVState {
		if snv == nil {
			snv = ensureSnVState(&working).Copy()
		}
		return snv
	}

	for uid, p := range working.Players {
		if p.IsDM || !preNightAlive[uid] || p.Alive {
			continue
		}
		// 1. Sweetheart night death (by ANY edition's Demon/ability) -> permanently drunk 1 alive Good player
		if p.TrueRole == "sweetheart" && !isPlayerMalfunctioning(preKillState, uid) {
			if working.SnV == nil || working.SnV.SweetheartDrunkID == "" {
				s := getSnV()
				if s.SweetheartDrunkID == "" {
					if drunkID := pickRandomAliveGood(working, uid); drunkID != "" {
						s.SweetheartDrunkID = drunkID
						s.AbnormalCount++
						snvDirty = true
					}
				}
			}
		}
		// 2. Barber night death (by ANY edition's Demon/ability) -> mark BarberDied=true for two-phase Demon swap
		if p.TrueRole == "barber" && !isPlayerMalfunctioning(preKillState, uid) {
			if working.SnV == nil || !working.SnV.BarberDied {
				s := getSnV()
				s.BarberDied = true
				snvDirty = true
			}
		}
		// 3. Sage killed by ANY edition's Demon -> mark SageKilledTonight=true
		if demonKilled[uid] && hasEffectiveAbility(preKillState, uid, "sage") {
			if working.SnV == nil || !working.SnV.SageKilledTonight {
				s := getSnV()
				s.SageKilledTonight = true
				snvDirty = true
			}
		}
		// 4. Grandmother linked death when Grandchild is killed by ANY edition's Demon (e.g. No Dashii / Vortox / Imp / Fang Gu)
		if demonKilled[uid] && working.BMR != nil && working.BMR.GrandchildID == uid {
			for gUID, gp := range working.Players {
				if gp.TrueRole == "grandmother" && gp.Alive && !isPlayerMalfunctioning(working, gUID) {
					gp.Alive = false
					working.Players[gUID] = gp
					events = append(events, newEvent(cmd, "player.died", map[string]string{
						"user_id": gUID,
						"cause":   "grandmother",
					}))
				}
			}
		}
	}

	if snvDirty && snv != nil {
		events = append(events, emitSnVPatchEvent(cmd, snv))
	}
	return events
}

// applyCrossEditionDeathHooksDusk ensures daytime execution of Sweetheart or Barber triggers reliably
// on mixed boards even when BMR dusk handled OnTheBlock execution (M-02).
func applyCrossEditionDeathHooksDusk(state State, cmd types.CommandEnvelope) []types.Event {
	if state.ExecutedToday == "" {
		return nil
	}
	execP, ok := state.Players[state.ExecutedToday]
	if !ok || execP.IsDM {
		return nil
	}
	var snv *SnVState
	snvDirty := false
	getSnV := func() *SnVState {
		if snv == nil {
			snv = ensureSnVState(&state).Copy()
		}
		return snv
	}

	if execP.TrueRole == "sweetheart" && !isPlayerMalfunctioning(state, execP.UserID) {
		if state.SnV == nil || state.SnV.SweetheartDrunkID == "" {
			s := getSnV()
			if s.SweetheartDrunkID == "" {
				if drunkID := pickRandomAliveGood(state, execP.UserID); drunkID != "" {
					s.SweetheartDrunkID = drunkID
					snvDirty = true
				}
			}
		}
	}
	if execP.TrueRole == "barber" && !isPlayerMalfunctioning(state, execP.UserID) {
		if state.SnV == nil || !state.SnV.BarberDied {
			s := getSnV()
			s.BarberDied = true
			snvDirty = true
		}
	}

	if snvDirty && snv != nil {
		return []types.Event{emitSnVPatchEvent(cmd, snv)}
	}
	return nil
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
			// Apply SnV-specific dusk rules (Vortox no-exec Evil win, EvilTwin)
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
		// Ensure Sweetheart / Barber daytime execution triggers even though BMR handled OnTheBlock (M-02)
		if hookEvs := applyCrossEditionDeathHooksDusk(state, cmd); len(hookEvs) > 0 {
			events = append(events, hookEvs...)
			applyEventsToState(&state, hookEvs)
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
		if hookEvs := applyCrossEditionDeathHooksDusk(state, cmd); len(hookEvs) > 0 {
			events = append(events, hookEvs...)
			applyEventsToState(&state, hookEvs)
		}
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
		state.ExecutionTargetToday = state.OnTheBlock.UserID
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
	if hookEvs := applyCrossEditionDeathHooksDusk(state, cmd); len(hookEvs) > 0 {
		events = append(events, hookEvs...)
		applyEventsToState(&state, hookEvs)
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
