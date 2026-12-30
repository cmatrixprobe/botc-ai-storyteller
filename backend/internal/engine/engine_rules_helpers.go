// engine_rules_helpers.go — 跨剧本统一规则判定与公共辅助层
//
// 提供单一权威来源（Single Source of Truth）：
//   - isPlayerMalfunctioning：聚合 TB/BMR/SnV/Exp 全部静/动态中毒、醉酒与传教士封锁状态
//   - editionAllowsRole：按剧本角色池 / 自定义角色池 / 在场角色判断技能合法性
//   - hasEffectiveAbility / findCompletedActionsForRole / findDemonCompletedAction：按 UserID+真实身份路由夜晚行动，杜绝疯子/酒鬼/提线木偶覆盖真角色
//   - computeChefAdjacentEvilPairs / buildUnifiedGrimoireJSON：统一食人族厨师算法与间谍/寡妇魔典 JSON 契约
package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// isMinionPreached reports whether a Minion has permanently lost their ability to Preacher.
func isMinionPreached(state State, userID string) bool {
	return state.Exp != nil && state.Exp.PreachedMinions[userID]
}

// isWidowActiveRaw checks if a Widow is alive and able to maintain permanent poison
// without recursing back into isPlayerMalfunctioning.
func isWidowActiveRaw(state State) bool {
	for uid, p := range state.Players {
		if p.TrueRole != "widow" || !p.Alive || p.IsDM {
			continue
		}
		if p.IsPoisoned || isMinionPreached(state, uid) {
			continue
		}
		if state.BMR != nil && (state.BMR.DrunkTurns[uid] > 0 || state.BMR.MinstrelDrunkActive || state.BMR.PukkaPoisonedID == uid) {
			continue
		}
		if state.SnV != nil && (state.SnV.SweetheartDrunkID == uid || state.SnV.PhilosopherDrunkID == uid || state.SnV.SnakeCharmedOldDemonID == uid) {
			continue
		}
		return true
	}
	return false
}

// isSourceRoleActiveRaw checks whether a player with roleID is alive and not malfunctioning
// from basic/external sources without recursing into persistent effect checks.
func isSourceRoleActiveRaw(state State, roleID string) bool {
	for uid, p := range state.Players {
		if p.TrueRole != roleID || !p.Alive || p.IsDM {
			continue
		}
		if p.IsPoisoned || isMinionPreached(state, uid) {
			continue
		}
		if state.BMR != nil && state.BMR.DrunkTurns[uid] > 0 {
			continue
		}
		if state.SnV != nil && (state.SnV.SweetheartDrunkID == uid || state.SnV.PhilosopherDrunkID == uid || state.SnV.SnakeCharmedOldDemonID == uid) {
			continue
		}
		return true
	}
	return false
}

// isPlayerMalfunctioning is the single authoritative check for whether a player's ability
// malfunctions due to ANY poison, drunkenness, fake-role nature, or Preacher suppression
// across TB, BMR, SnV, and Experimental roles.
func isPlayerMalfunctioning(state State, userID string) bool {
	p, ok := state.Players[userID]
	if !ok {
		return false
	}
	if p.IsPoisoned || p.TrueRole == "drunk" || p.TrueRole == "lunatic" || p.TrueRole == "marionette" {
		return true
	}
	if state.BMR != nil {
		if state.BMR.DrunkTurns[userID] > 0 {
			return true
		}
		if state.BMR.MinstrelDrunkActive && p.TrueRole != "minstrel" && isSourceRoleActiveRaw(state, "minstrel") {
			return true
		}
		if state.BMR.PukkaPoisonedID == userID && isSourceRoleActiveRaw(state, "pukka") {
			return true
		}
	}
	if state.SnV != nil {
		if state.SnV.SweetheartDrunkID == userID ||
			state.SnV.PhilosopherDrunkID == userID ||
			state.SnV.SnakeCharmedOldDemonID == userID ||
			(state.SnV.VigormortisPoisonedIDs[userID] && isSourceRoleActiveRaw(state, "vigormortis")) {
			return true
		}
	}
	if noDashiiPoisonedSet(state)[userID] {
		return true
	}
	if state.Exp != nil {
		if state.Exp.PreachedMinions[userID] {
			return true
		}
		if state.Exp.WidowPoisonedID == userID && isWidowActiveRaw(state) {
			return true
		}
		if p.TrueRole == "cannibal" && state.Exp.CannibalPoisoned {
			return true
		}
	}
	return false
}

// isEvilTwinAbilityActive checks whether the Evil Twin's ability is currently active
// (alive OR dead-but-kept-by-Vigormortis, and not malfunctioning).
func isEvilTwinAbilityActive(state State) bool {
	if state.SnV == nil || state.SnV.EvilTwinID == "" {
		return false
	}
	etID := state.SnV.EvilTwinID
	et, ok := state.Players[etID]
	if !ok {
		return false
	}
	activeLife := et.Alive || (state.SnV.VigormortisKeptMinions[etID] && isSourceRoleActiveRaw(state, "vigormortis"))
	if !activeLife {
		return false
	}
	return !isPlayerMalfunctioning(state, etID)
}

// isEvilTwinPairActive reports whether BOTH Good Twin (alive) and Evil Twin (active ability)
// are in play, which blocks Good from winning when the Demon dies.
func isEvilTwinPairActive(state State) bool {
	if state.SnV == nil || state.SnV.GoodTwinID == "" || state.SnV.EvilTwinID == "" {
		return false
	}
	gt, gok := state.Players[state.SnV.GoodTwinID]
	if !gok || !gt.Alive {
		return false
	}
	return isEvilTwinAbilityActive(state)
}

// editionAllowsRole returns true if roleID belongs to the room's configured edition
// or is currently held (natively or via Philosopher/Cannibal) by any player on the board.
func editionAllowsRole(state State, roleID string) bool {
	for _, r := range game.GetRolesByEdition(game.Edition(state.Edition)) {
		if r.ID == roleID {
			return true
		}
	}
	for uid, p := range state.Players {
		if p.IsDM {
			continue
		}
		if p.TrueRole == roleID || p.Role == roleID || hasEffectiveAbility(state, uid, roleID) {
			return true
		}
	}
	return false
}

// hasEffectiveAbility returns true if userID legitimately possesses roleID's ability
// (natively, via Philosopher, or via Cannibal inheriting the recently executed player's role).
// Never returns true for Drunk, Lunatic, or Marionette!
func hasEffectiveAbility(state State, userID, roleID string) bool {
	p, ok := state.Players[userID]
	if !ok || p.IsDM {
		return false
	}
	if p.TrueRole == "drunk" || p.TrueRole == "lunatic" || p.TrueRole == "marionette" {
		return false
	}
	if p.TrueRole == roleID {
		return true
	}
	if p.TrueRole == "philosopher" && state.SnV != nil &&
		state.SnV.PhilosopherUsed && state.SnV.PhilosopherID == userID &&
		state.SnV.PhilosopherAbilityRole == roleID {
		return true
	}
	if p.TrueRole == "cannibal" && state.Exp != nil &&
		state.Exp.CannibalLastExecRole == roleID {
		return true
	}
	return false
}

// findCompletedActionsForRole returns all completed night actions submitted by REAL holders
// of roleID (including Philosopher/Cannibal when applicable, excluding Drunk/Lunatic/Marionette).
func findCompletedActionsForRole(state State, roleID string) []NightAction {
	var out []NightAction
	for _, a := range state.NightActions {
		if !a.Completed {
			continue
		}
		if a.RoleID == roleID && hasEffectiveAbility(state, a.UserID, roleID) {
			out = append(out, a)
		}
	}
	return out
}

// findFirstCompletedActionForRole returns the first completed night action submitted by a REAL holder of roleID.
func findFirstCompletedActionForRole(state State, roleID string) (NightAction, bool) {
	list := findCompletedActionsForRole(state, roleID)
	if len(list) == 0 {
		return NightAction{}, false
	}
	return list[0], true
}

// findCompletedActionsForFakeRole returns completed actions submitted by Drunk/Lunatic/Marionette
// acting under the perceived roleID (for fake info distribution only, never real effects).
func findCompletedActionsForFakeRole(state State, roleID string) []NightAction {
	var out []NightAction
	for _, a := range state.NightActions {
		if !a.Completed || a.RoleID != roleID {
			continue
		}
		p, ok := state.Players[a.UserID]
		if !ok || p.IsDM {
			continue
		}
		if p.TrueRole == "drunk" || p.TrueRole == "lunatic" || p.TrueRole == "marionette" {
			out = append(out, a)
		}
	}
	return out
}

// findDemonCompletedAction returns the REAL current Demon's completed attack action ONLY if
// the current Demon's TrueRole is in allowedDemonRoles AND the action was submitted by state.DemonID
// under their current Demon TrueRole (prevents Lunatic override, Snake Charmer self-kill, and cross-edition double-kill).
func findDemonCompletedAction(state State, allowedDemonRoles ...string) (NightAction, bool) {
	isAllowed := func(roleID string) bool {
		for _, r := range allowedDemonRoles {
			if roleID == r {
				return true
			}
		}
		return false
	}

	demonID := state.DemonID
	if demonID == "" {
		// Fallback only when a unit-test fixture didn't populate DemonID, matching solely a real living Demon role
		// (never Lunatic, never a Pit-Hag non-Demon!).
		for uid, p := range state.Players {
			if p.IsDM {
				continue
			}
			zombuulFakeDead := p.TrueRole == "zombuul" && state.BMR != nil && state.BMR.ZombuulFakeDead
			if (p.Alive || zombuulFakeDead) && isAllowed(p.TrueRole) {
				demonID = uid
				break
			}
		}
	}
	if demonID == "" {
		return NightAction{}, false
	}
	demon, ok := state.Players[demonID]
	if !ok || demon.IsDM {
		return NightAction{}, false
	}
	zombuulFakeDead := demon.TrueRole == "zombuul" && state.BMR != nil && state.BMR.ZombuulFakeDead
	if !demon.Alive && !zombuulFakeDead {
		return NightAction{}, false
	}
	if !isAllowed(demon.TrueRole) {
		return NightAction{}, false
	}
	for _, a := range state.NightActions {
		if !a.Completed {
			continue
		}
		if a.UserID == demonID && a.RoleID == demon.TrueRole {
			return a, true
		}
	}
	return NightAction{}, false
}

func isSnVDemonRole(roleID string) bool {
	switch roleID {
	case "fanggu", "vigormortis", "nodashii", "vortox":
		return true
	}
	return false
}

func isBMRDemonRole(roleID string) bool {
	switch roleID {
	case "zombuul", "pukka", "shabaloth", "po":
		return true
	}
	return false
}

// isDemonRoleType returns true if roleID is a real Demon role.
func isDemonRoleType(roleID string) bool {
	r := game.GetRoleByID(roleID)
	return r != nil && r.Type == game.RoleDemon
}

// computeChefAdjacentEvilPairs counts adjacent evil player pairs around the seating circle (official Chef rule).
func computeChefAdjacentEvilPairs(state State) int {
	var seats []Player
	for _, uid := range state.SeatOrder {
		if p, ok := state.Players[uid]; ok && !p.IsDM {
			seats = append(seats, p)
		}
	}
	n := len(seats)
	if n < 2 {
		return 0
	}
	pairs := 0
	for i := 0; i < n; i++ {
		next := (i + 1) % n
		if seats[i].Team == "evil" && seats[next].Team == "evil" {
			pairs++
		}
	}
	return pairs
}

// buildUnifiedGrimoireJSON produces the canonical Grimoire payload compatible with NightInfoLog.vue
// (shared by Spy and Widow): { "players": [ { user_id, seat_index, name, role, true_role, team, is_alive, poisoned, is_drunk, protected } ] }.
func buildUnifiedGrimoireJSON(state State) string {
	type grimoirePlayer struct {
		UserID    string `json:"user_id"`
		SeatIndex int    `json:"seat_index"`
		Name      string `json:"name"`
		Role      string `json:"role"`
		TrueRole  string `json:"true_role"`
		Team      string `json:"team"`
		IsAlive   bool   `json:"is_alive"`
		Poisoned  bool   `json:"poisoned"`
		IsDrunk   bool   `json:"is_drunk"`
		Protected bool   `json:"protected"`
	}
	players := make([]grimoirePlayer, 0, len(state.Players))
	for uid, p := range state.Players {
		if p.IsDM {
			continue
		}
		isDrunk := p.TrueRole == "drunk" || p.TrueRole == "lunatic" ||
			(state.BMR != nil && (state.BMR.DrunkTurns[uid] > 0 || (state.BMR.MinstrelDrunkActive && p.TrueRole != "minstrel"))) ||
			(state.SnV != nil && (state.SnV.SweetheartDrunkID == uid || state.SnV.PhilosopherDrunkID == uid))
		isPoisoned := p.IsPoisoned ||
			(state.BMR != nil && state.BMR.PukkaPoisonedID == uid) ||
			(state.SnV != nil && (state.SnV.VigormortisPoisonedIDs[uid] || state.SnV.SnakeCharmedOldDemonID == uid)) ||
			noDashiiPoisonedSet(state)[uid] ||
			(state.Exp != nil && state.Exp.WidowPoisonedID == uid && isWidowActiveRaw(state))
		players = append(players, grimoirePlayer{
			UserID:    uid,
			SeatIndex: p.SeatNumber,
			Name:      p.Name,
			Role:      p.TrueRole,
			TrueRole:  p.TrueRole,
			Team:      p.Team,
			IsAlive:   p.Alive,
			Poisoned:  isPoisoned,
			IsDrunk:   isDrunk,
			Protected: p.IsProtected,
		})
	}
	sort.Slice(players, func(i, j int) bool {
		return players[i].SeatIndex < players[j].SeatIndex
	})
	raw, _ := json.Marshal(map[string]interface{}{"players": players})
	return string(raw)
}

// handleTransferOwner lets the current room owner transfer host privileges to another human player in the room.
func handleTransferOwner(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if cmd.ActorUserID != state.OwnerID {
		return nil, nil, fmt.Errorf("只有当前房主可以转让房主权限")
	}
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	targetID := strings.TrimSpace(payload["target_user_id"])
	if targetID == "" || targetID == cmd.ActorUserID {
		return nil, nil, fmt.Errorf("请选择另一名玩家作为新房主")
	}
	if strings.HasPrefix(targetID, "bot-") {
		return nil, nil, fmt.Errorf("不能将房主转让给机器人")
	}
	target, ok := state.Players[targetID]
	if !ok {
		return nil, nil, fmt.Errorf("目标玩家不在房间内")
	}
	targetName := target.Name
	if targetName == "" {
		targetName = fmt.Sprintf("%d号玩家", target.SeatNumber)
	}
	return []types.Event{newEvent(cmd, "owner.changed", map[string]string{
		"old_owner":      state.OwnerID,
		"new_owner":      targetID,
		"new_owner_name": targetName,
	})}, acceptedResult(cmd.CommandID), nil
}

// pickFalseIntInRange picks a uniformly random integer in [minVal, maxVal] guaranteed != trueVal.
// Eliminates deterministic +1%3 bias (e.g. 1 always becoming 2 and never 0) while guaranteeing false info.
func pickFalseIntInRange(trueVal, minVal, maxVal int) int {
	if maxVal < minVal {
		maxVal = minVal
	}
	cands := make([]int, 0, maxVal-minVal+1)
	for v := minVal; v <= maxVal; v++ {
		if v != trueVal {
			cands = append(cands, v)
		}
	}
	if len(cands) == 0 {
		if trueVal > minVal {
			return trueVal - 1
		}
		return trueVal + 1
	}
	return cands[expRandInt(len(cands))]
}

// pickRandomEditionRoleByType picks a random role ID of roleType from the given edition (falling back to
// fallbackEdition then global roles of that type), excluding any IDs in exclude.
func pickRandomEditionRoleByType(edition string, fallbackEdition game.Edition, roleType game.RoleType, exclude ...string) string {
	skip := make(map[string]bool, len(exclude))
	for _, id := range exclude {
		if id != "" {
			skip[id] = true
		}
	}
	collect := func(roles []game.Role) []string {
		var out []string
		for _, r := range roles {
			if r.Type == roleType && !skip[r.ID] {
				out = append(out, r.ID)
			}
		}
		return out
	}
	pool := collect(game.GetRolesByEditionAndType(game.Edition(edition), roleType))
	if len(pool) == 0 && fallbackEdition != "" {
		pool = collect(game.GetRolesByEditionAndType(fallbackEdition, roleType))
	}
	if len(pool) == 0 {
		pool = collect(game.GetRolesByType(roleType))
	}
	if len(pool) == 0 {
		return ""
	}
	return pool[expRandInt(len(pool))]
}

// pickRandomEditionRoleExcluding picks a random role ID from the given edition excluding any listed IDs.
func pickRandomEditionRoleExcluding(edition string, exclude ...string) string {
	skip := make(map[string]bool, len(exclude))
	for _, id := range exclude {
		if id != "" {
			skip[id] = true
		}
	}
	var pool []string
	for _, r := range game.GetRolesByEdition(game.Edition(edition)) {
		if !skip[r.ID] {
			pool = append(pool, r.ID)
		}
	}
	if len(pool) == 0 {
		return "washerwoman"
	}
	return pool[expRandInt(len(pool))]
}

func shuffleStringSlice(items []string) {
	for i := len(items) - 1; i > 0; i-- {
		j := expRandInt(i + 1)
		items[i], items[j] = items[j], items[i]
	}
}

// ensureRedHerringAssignedEvent assigns a permanent Good Red Herring if a Fortune Teller enters play
// mid-game (e.g., via Philosopher or Pit-Hag on mixed editions) when none was assigned at setup.
func ensureRedHerringAssignedEvent(state *State, cmd types.CommandEnvelope, fortuneTellerUID string) []types.Event {
	if state.RedHerringID != "" {
		return nil
	}
	var pool, fallback []string
	for uid, p := range state.Players {
		if p.IsDM || p.Team != "good" {
			continue
		}
		if uid != fortuneTellerUID {
			pool = append(pool, uid)
		} else {
			fallback = append(fallback, uid)
		}
	}
	if len(pool) == 0 {
		pool = fallback
	}
	if len(pool) == 0 {
		return nil
	}
	chosen := pool[expRandInt(len(pool))]
	state.RedHerringID = chosen
	return []types.Event{newEvent(cmd, "red_herring.assigned", map[string]string{
		"user_id": chosen,
	})}
}

