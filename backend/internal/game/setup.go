// Package game 游戏初始化：角色分配、夜晚顺序创建
//
// [OUT] engine（游戏开始时调用）
// [POS] 游戏启动阶段的初始化逻辑
package game

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
)

// Edition represents a game edition.
type Edition string

const (
	EditionTroubleBrewing Edition = "tb"
	EditionBadMoonRising  Edition = "bmr"
	EditionSectsAndViolet Edition = "snv"
	EditionBrokenCircles  Edition = "bc"
	EditionUncertainDeath Edition = "ud"
	EditionCatfishing     Edition = "cf"
)

func SupportedEditions() []Edition {
	return []Edition{
		EditionTroubleBrewing,
		EditionBadMoonRising,
		EditionSectsAndViolet,
		EditionBrokenCircles,
		EditionUncertainDeath,
		EditionCatfishing,
	}
}

func NormalizeEdition(raw string) (Edition, error) {
	if raw == "" {
		return EditionTroubleBrewing, nil
	}

	edition := Edition(raw)
	for _, supported := range SupportedEditions() {
		if supported == edition {
			return edition, nil
		}
	}

	return "", fmt.Errorf("unsupported edition %q", raw)
}

func IsSupportedEdition(raw string) bool {
	_, err := NormalizeEdition(raw)
	return err == nil
}

// Script represents a game script (edition) configuration.
type Script struct {
	Edition   Edition
	RolesPool []Role
}

// SetupConfig holds configuration for game setup.
type SetupConfig struct {
	Script      *Script
	Edition     string // Edition ID (tb, bmr, snv)
	PlayerCount int
	CustomRoles []string         // Override automatic role selection
	BaronActive bool             // Add +2 outsiders
	DrunkTarget string           // Role that drunk thinks they are
	Judge       StorytellerJudge // Optional AI Storyteller for opening balance
	JudgeCtx    context.Context  // Optional context for AI setup judgment
}

// SetupResult holds the result of role assignment.
type SetupResult struct {
	Assignments    map[string]Assignment // UserID -> Assignment
	BluffRoles     []string              // 3 roles not in play for demon
	NightOrder     []NightAction         // First night wake order
	DrunkRole      string                // What role the drunk thinks they are
	RedHerringID   string                // Optional AI-selected red herring for fortune teller
	GrandchildID   string                // Good player chosen as Grandmother's grandchild (BMR)
	GoodTwinID     string                // Good player paired with Evil Twin (SnV)
	MarionetteID   string                // Evil player neighboring Demon who thinks they are a Townsfolk (Exp)
	BaronModified  bool                  // Whether baron/godfather/fanggu/vigormortis modified outsider count
	JudgeReasoning string                // Optional AI Storyteller setup balance note
}

// Assignment represents a player's assigned role.
type Assignment struct {
	UserID          string   `json:"user_id"`
	SeatNumber      int      `json:"seat_number"`
	Role            string   `json:"role"`
	TrueRole        string   `json:"true_role"`      // For drunk: actual role
	PerceivedRole   string   `json:"perceived_role"` // For drunk: what they think
	Team            Team     `json:"team"`
	Teammates       []string `json:"teammates,omitempty"`         // For evil team
	DemonID         string   `json:"demon_id,omitempty"`          // For minions
	SpyApparentRole string   `json:"spy_apparent_role,omitempty"` // 间谍的假身份
}

// NightAction represents a night wake action.
type NightAction struct {
	Order    int    `json:"order"`
	RoleID   string `json:"role_id"`
	RoleName string `json:"role_name"`
	UserID   string `json:"user_id"`
	Action   string `json:"action"`
}

// SetupAgent handles game setup logic.
type SetupAgent struct {
	config SetupConfig
}

// NewSetupAgent creates a new setup agent.
func NewSetupAgent(config SetupConfig) *SetupAgent {
	return &SetupAgent{config: config}
}

// GenerateAssignments creates role assignments for all players.
func (sa *SetupAgent) GenerateAssignments(userIDs []string, seatOrder []int) (*SetupResult, error) {
	playerCount := len(userIDs)
	if playerCount < 5 || playerCount > 15 {
		return nil, fmt.Errorf("player count must be between 5 and 15, got %d", playerCount)
	}

	edition, err := NormalizeEdition(sa.config.Edition)
	if err != nil {
		return nil, err
	}
	sa.config.Edition = string(edition)

	dist := GetDistribution(playerCount)
	if dist == nil {
		return nil, fmt.Errorf("no distribution for %d players", playerCount)
	}

	baronInPlay := false

	// Get available roles by type for this edition (needed for bluffs even with CustomRoles)
	availableTownsfolk := GetRolesByEditionAndType(edition, RoleTownsfolk)
	availableOutsiders := GetRolesByEditionAndType(edition, RoleOutsider)

	var selectedRoles []Role

	if len(sa.config.CustomRoles) > 0 {
		// Use AI-provided custom roles
		selectedRoles, err = resolveCustomRoles(sa.config.CustomRoles, playerCount)
		if err != nil {
			return nil, fmt.Errorf("setup.GenerateAssignments: %w", err)
		}
		for _, r := range selectedRoles {
			if r.ID == "baron" || r.ID == "godfather" {
				baronInPlay = true
				break
			}
		}
	} else {
		// Random role selection for the selected edition
		selectedRoles, baronInPlay, err = selectRolesRandomlyForEdition(edition, dist, playerCount)
		if err != nil {
			return nil, fmt.Errorf("setup.GenerateAssignments: %w", err)
		}
	}

	// Shuffle selected roles
	shuffledRoles, err := shuffleRoles(selectedRoles)
	if err != nil {
		return nil, fmt.Errorf("shuffling roles: %w", err)
	}

	// Official Marionette setup rule: Marionette MUST neighbor the Demon in seat order!
	placeMarionetteAdjacentToDemon(shuffledRoles, seatOrder)

	// Create assignments
	assignments := make(map[string]Assignment)
	var demonID string
	var minionIDs []string
	var marionetteID string

	// First pass: identify evil team & demon role ID (needed for Lunatic & Marionette)
	var demonRoleID string
	for i, userID := range userIDs {
		role := shuffledRoles[i]
		if role.Type == RoleDemon {
			demonID = userID
			demonRoleID = role.ID
		} else if role.Type == RoleMinion {
			if role.ID == "marionette" {
				marionetteID = userID
			} else {
				minionIDs = append(minionIDs, userID)
			}
		}
	}

	// Pick an out-of-play Townsfolk perceived role for Marionette (distinct from Drunk)
	inPlayIDs := make(map[string]bool, len(shuffledRoles))
	for _, role := range shuffledRoles {
		inPlayIDs[role.ID] = true
	}

	// Handle drunk role
	drunkRole := ""
	for _, role := range shuffledRoles {
		if role.ID != "drunk" {
			continue
		}

		if sa.config.DrunkTarget != "" {
			target := GetRoleByID(sa.config.DrunkTarget)
			if target != nil && target.Type == RoleTownsfolk && !inPlayIDs[target.ID] {
				drunkRole = target.ID
				break
			}
		}

		var drunkCandidates []Role
		for _, townsfolk := range availableTownsfolk {
			if !inPlayIDs[townsfolk.ID] {
				drunkCandidates = append(drunkCandidates, townsfolk)
			}
		}
		if len(drunkCandidates) == 0 {
			drunkCandidates = availableTownsfolk
		}

		if len(drunkCandidates) > 0 {
			drunkIdx, _ := randInt(len(drunkCandidates))
			drunkRole = drunkCandidates[drunkIdx].ID
		}
		break
	}

	marionettePerceived := ""
	if marionetteID != "" {
		var marCandidates []Role
		for _, tf := range availableTownsfolk {
			if !inPlayIDs[tf.ID] && tf.ID != drunkRole {
				marCandidates = append(marCandidates, tf)
			}
		}
		if len(marCandidates) == 0 {
			marCandidates = availableTownsfolk
		}
		if len(marCandidates) > 0 {
			mIdx, _ := randInt(len(marCandidates))
			marionettePerceived = marCandidates[mIdx].ID
		}
	}

	// Second pass: create assignments
	for i, userID := range userIDs {
		role := shuffledRoles[i]
		seatNum := i + 1
		if len(seatOrder) > i {
			seatNum = seatOrder[i]
		}

		assignment := Assignment{
			UserID:        userID,
			SeatNumber:    seatNum,
			Role:          role.ID,
			TrueRole:      role.ID,
			PerceivedRole: role.ID,
			Team:          role.Team,
		}

		// Handle drunk (thinks they are an out-of-play Townsfolk)
		if role.ID == "drunk" && drunkRole != "" {
			assignment.PerceivedRole = drunkRole
		}
		// Handle lunatic (BMR: thinks they are the Demon in play)
		if role.ID == "lunatic" && demonRoleID != "" {
			assignment.PerceivedRole = demonRoleID
		}
		// Handle marionette (Exp: thinks they are an out-of-play Townsfolk, sits next to Demon)
		if role.ID == "marionette" && marionettePerceived != "" {
			assignment.PerceivedRole = marionettePerceived
		}

		// Evil team info (Marionette does NOT receive evil team recognition)
		if role.Team == TeamEvil && role.ID != "marionette" {
			var teammates []string
			if role.Type == RoleDemon {
				teammates = minionIDs
			} else {
				teammates = append(teammates, demonID)
				for _, mid := range minionIDs {
					if mid != userID {
						teammates = append(teammates, mid)
					}
				}
			}
			assignment.Teammates = teammates
			assignment.DemonID = demonID
		}

		assignments[userID] = assignment
	}

	// Generate bluff roles (3 roles not in play for demon)
	bluffRoles := generateBluffs(shuffledRoles, availableTownsfolk, availableOutsiders)

	// Assign SpyApparentRole: pick a random not-in-play good role for spy
	assignSpyApparentRole(shuffledRoles, assignments, availableTownsfolk, availableOutsiders)

	// Optional AI Storyteller opening balance judgment (red herring, bluffs, spy/drunk disguises)
	redHerringID := ""
	judgeReasoning := ""
	if sa.config.Judge != nil {
		setupReq := buildSetupJudgeRequest(userIDs, seatOrder, shuffledRoles, assignments, availableTownsfolk, availableOutsiders)
		jCtx := sa.config.JudgeCtx
		if jCtx == nil {
			jCtx = context.Background()
		}
		if dec, jErr := sa.config.Judge.JudgeSetup(jCtx, setupReq); jErr == nil && dec != nil {
			judgeReasoning = dec.Reasoning
			if dec.RedHerringID != "" {
				redHerringID = dec.RedHerringID
			}
			if dec.DrunkPerceivedRole != "" {
				drunkRole = dec.DrunkPerceivedRole
				for uid, a := range assignments {
					if a.TrueRole == "drunk" {
						a.PerceivedRole = drunkRole
						assignments[uid] = a
						break
					}
				}
			}
			if len(dec.BluffRoles) == 3 {
				bluffRoles = dec.BluffRoles
			}
			if dec.SpyApparentRole != "" {
				for uid, a := range assignments {
					if a.TrueRole == "spy" {
						a.SpyApparentRole = dec.SpyApparentRole
						assignments[uid] = a
						break
					}
				}
			}
		}
	}

	// Pick Grandmother's Grandchild (any good player who isn't the Grandmother)
	grandchildID := ""
	var gmID string
	var goodOthers []string
	for uid, a := range assignments {
		if a.TrueRole == "grandmother" {
			gmID = uid
		}
	}
	if gmID != "" {
		for uid, a := range assignments {
			if uid != gmID && a.Team == TeamGood {
				goodOthers = append(goodOthers, uid)
			}
		}
		if len(goodOthers) > 0 {
			gIdx, _ := randInt(len(goodOthers))
			grandchildID = goodOthers[gIdx]
		}
	}

	// Pick Good Twin for Evil Twin (SnV: any good player)
	goodTwinID := ""
	hasEvilTwin := false
	var goodPool []string
	for uid, a := range assignments {
		if a.TrueRole == "eviltwin" {
			hasEvilTwin = true
		}
		if a.Team == TeamGood {
			goodPool = append(goodPool, uid)
		}
	}
	if hasEvilTwin && len(goodPool) > 0 {
		tIdx, _ := randInt(len(goodPool))
		goodTwinID = goodPool[tIdx]
	}

	// Generate first night order
	nightOrder := GenerateNightOrder(shuffledRoles, assignments, true)

	return &SetupResult{
		Assignments:    assignments,
		BluffRoles:     bluffRoles,
		NightOrder:     nightOrder,
		DrunkRole:      drunkRole,
		RedHerringID:   redHerringID,
		GrandchildID:   grandchildID,
		GoodTwinID:     goodTwinID,
		MarionetteID:   marionetteID,
		BaronModified:  baronInPlay,
		JudgeReasoning: judgeReasoning,
	}, nil
}

// placeMarionetteAdjacentToDemon swaps shuffledRoles so that Marionette sits immediately next
// to the Demon in circular seat order (official BotC setup requirement).
func placeMarionetteAdjacentToDemon(shuffledRoles []Role, seatOrder []int) {
	n := len(shuffledRoles)
	if n < 3 {
		return
	}
	demonIdx, marIdx := -1, -1
	for i, r := range shuffledRoles {
		if r.Type == RoleDemon {
			demonIdx = i
		} else if r.ID == "marionette" {
			marIdx = i
		}
	}
	if demonIdx < 0 || marIdx < 0 {
		return
	}
	// Build seat-sorted index ring
	ring := make([]int, n)
	for i := 0; i < n; i++ {
		ring[i] = i
	}
	if len(seatOrder) == n {
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if seatOrder[ring[j]] < seatOrder[ring[i]] {
					ring[i], ring[j] = ring[j], ring[i]
				}
			}
		}
	}
	demonPos := -1
	for pos, idx := range ring {
		if idx == demonIdx {
			demonPos = pos
			break
		}
	}
	if demonPos < 0 {
		return
	}
	leftIdx := ring[(demonPos-1+n)%n]
	rightIdx := ring[(demonPos+1)%n]
	if marIdx == leftIdx || marIdx == rightIdx {
		return
	}
	// Prefer a non-evil neighbor slot so another Minion isn't disturbed unnecessarily
	targetIdx := rightIdx
	if shuffledRoles[rightIdx].Team == TeamEvil && shuffledRoles[leftIdx].Team != TeamEvil {
		targetIdx = leftIdx
	}
	shuffledRoles[marIdx], shuffledRoles[targetIdx] = shuffledRoles[targetIdx], shuffledRoles[marIdx]
}

// selectRandomRoles selects n random roles from the available pool.
func selectRandomRoles(pool []Role, count int) ([]Role, error) {
	if count > len(pool) {
		count = len(pool)
	}
	if count == 0 {
		return nil, nil
	}

	// Create copy of pool
	poolCopy := make([]Role, len(pool))
	copy(poolCopy, pool)

	selected := make([]Role, 0, count)
	for i := 0; i < count; i++ {
		idx, err := randInt(len(poolCopy))
		if err != nil {
			return nil, err
		}
		selected = append(selected, poolCopy[idx])
		// Remove selected role
		poolCopy = append(poolCopy[:idx], poolCopy[idx+1:]...)
	}
	return selected, nil
}

// shuffleRoles shuffles the role slice randomly.
func shuffleRoles(roles []Role) ([]Role, error) {
	shuffled := make([]Role, len(roles))
	copy(shuffled, roles)

	for i := len(shuffled) - 1; i > 0; i-- {
		j, err := randInt(i + 1)
		if err != nil {
			return nil, err
		}
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	}
	return shuffled, nil
}

// randInt returns a random int in [0, n).
func randInt(n int) (int, error) {
	if n <= 0 {
		return 0, nil
	}
	nBig, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, err
	}
	return int(nBig.Int64()), nil
}

// generateBluffs generates 3 safe bluff roles for the demon.
func generateBluffs(inPlay []Role, townsfolk, outsiders []Role) []string {
	inPlayIDs := make(map[string]bool)
	for _, r := range inPlay {
		inPlayIDs[r.ID] = true
	}

	var candidates []string
	for _, r := range townsfolk {
		if !inPlayIDs[r.ID] {
			candidates = append(candidates, r.ID)
		}
	}
	for _, r := range outsiders {
		if r.ID == "drunk" {
			continue
		}
		if !inPlayIDs[r.ID] {
			candidates = append(candidates, r.ID)
		}
	}

	// Select 3 random bluffs
	var bluffs []string
	for i := 0; i < 3 && len(candidates) > 0; i++ {
		idx, _ := randInt(len(candidates))
		bluffs = append(bluffs, candidates[idx])
		candidates = append(candidates[:idx], candidates[idx+1:]...)
	}
	return bluffs
}

// GenerateNightOrder generates the night wake order. (Exported for engine use)
// FIX-2: Export so engine can generate night actions for nights 2+
func GenerateNightOrder(roles []Role, assignments map[string]Assignment, firstNight bool) []NightAction {
	type orderedRole struct {
		role   Role
		userID string
		order  int
	}

	var ordered []orderedRole
	for userID, assignment := range assignments {
		// 酒鬼、疯子与提线木偶按其自以为的角色（PerceivedRole）顺序入夜唤醒，否则玩家会立刻识破伪装。
		effectiveRoleID := assignment.TrueRole
		if (assignment.TrueRole == "drunk" || assignment.TrueRole == "lunatic" || assignment.TrueRole == "marionette") && assignment.PerceivedRole != "" {
			effectiveRoleID = assignment.PerceivedRole
		}
		// 守鸦人 / 贤者属于「夜死触发」角色，绝不能在恶魔结算前被静态队列唤醒，统一由结算层二段唤醒触发。
		if effectiveRoleID == "ravenkeeper" || effectiveRoleID == "sage" {
			continue
		}
		role := GetRoleByID(effectiveRoleID)
		if role == nil {
			continue
		}

		var order int
		var actType ActionType
		if firstNight {
			order = role.FirstNightOrder
			actType = role.FirstNightActionType
		} else {
			order = role.OtherNightOrder
			actType = role.NightActionType
		}

		if order > 0 && actType != "" && actType != ActionNoAction {
			ordered = append(ordered, orderedRole{
				role:   *role,
				userID: userID,
				order:  order,
			})
		}
	}

	// Sort by order
	for i := 0; i < len(ordered)-1; i++ {
		for j := i + 1; j < len(ordered); j++ {
			if ordered[i].order > ordered[j].order {
				ordered[i], ordered[j] = ordered[j], ordered[i]
			}
		}
	}

	var actions []NightAction
	for i, or := range ordered {
		actions = append(actions, NightAction{
			Order:    i + 1,
			RoleID:   or.role.ID,
			RoleName: or.role.Name,
			UserID:   or.userID,
			Action:   describeNightAction(or.role, firstNight),
		})
	}
	return actions
}

// resolveCustomRoles converts role ID strings to Role objects and validates count.
func resolveCustomRoles(roleIDs []string, playerCount int) ([]Role, error) {
	if len(roleIDs) != playerCount {
		return nil, fmt.Errorf("custom roles count %d != player count %d", len(roleIDs), playerCount)
	}
	roles := make([]Role, 0, playerCount)
	for _, id := range roleIDs {
		role := GetRoleByID(id)
		if role == nil {
			return nil, fmt.Errorf("unknown role ID: %s", id)
		}
		roles = append(roles, *role)
	}
	return roles, nil
}

// selectRolesRandomly picks TB roles randomly (kept for backwards compatibility).
func selectRolesRandomly(dist *PlayerDistribution, playerCount int) ([]Role, bool, error) {
	return selectRolesRandomlyForEdition(EditionTroubleBrewing, dist, playerCount)
}

// selectRolesRandomlyForEdition picks roles randomly for any registered edition,
// honoring outsider modifiers, including Balloonist (0 or +1 outsider).
func selectRolesRandomlyForEdition(edition Edition, dist *PlayerDistribution, playerCount int) ([]Role, bool, error) {
	availableDemons := GetRolesByEditionAndType(edition, RoleDemon)
	availableMinions := GetRolesByEditionAndType(edition, RoleMinion)
	availableOutsiders := GetRolesByEditionAndType(edition, RoleOutsider)
	availableTownsfolk := GetRolesByEditionAndType(edition, RoleTownsfolk)

	selected := make([]Role, 0, playerCount)
	modified := false

	demons, err := selectRandomRoles(availableDemons, dist.Demons)
	if err != nil {
		return nil, false, fmt.Errorf("selecting demons: %w", err)
	}
	selected = append(selected, demons...)

	minions, err := selectRandomRoles(availableMinions, dist.Minions)
	if err != nil {
		return nil, false, fmt.Errorf("selecting minions: %w", err)
	}
	selected = append(selected, minions...)

	outsiderCount := dist.Outsiders
	for _, d := range demons {
		if d.ID == "fanggu" {
			modified = true
			outsiderCount++
		} else if d.ID == "vigormortis" {
			modified = true
			outsiderCount--
		}
	}
	for _, m := range minions {
		if m.ID == "baron" {
			modified = true
			outsiderCount += 2
		} else if m.ID == "godfather" {
			modified = true
			// Godfather: -1 or +1 Outsider (prefer +1 if base is 0, else random -1/+1)
			delta := 1
			if outsiderCount > 0 {
				if n, _ := randInt(2); n == 0 {
					delta = -1
				}
			}
			outsiderCount += delta
		}
	}
	if outsiderCount < 0 {
		outsiderCount = 0
	}
	if outsiderCount > len(availableOutsiders) {
		outsiderCount = len(availableOutsiders)
	}
	// Ensure we leave enough room for townsfolk and total matches playerCount
	maxOutsidersByCount := playerCount - len(selected)
	if outsiderCount > maxOutsidersByCount {
		outsiderCount = maxOutsidersByCount
	}

	outsiders, err := selectRandomRoles(availableOutsiders, outsiderCount)
	if err != nil {
		return nil, false, fmt.Errorf("selecting outsiders: %w", err)
	}
	selected = append(selected, outsiders...)

	remaining := playerCount - len(selected)
	townsfolk, err := selectRandomRoles(availableTownsfolk, remaining)
	if err != nil {
		return nil, false, fmt.Errorf("selecting townsfolk: %w", err)
	}
	selected = append(selected, townsfolk...)

	added, err := maybeAddBalloonistOutsider(selected, availableOutsiders)
	if err != nil {
		return nil, false, fmt.Errorf("balloonist setup: %w", err)
	}
	return selected, modified || added, nil
}

// assignSpyApparentRole picks a random not-in-play good role for spy.
// If spy is present, assigns SpyApparentRole from out-of-play townsfolk/outsider roles.
func assignSpyApparentRole(inPlay []Role, assignments map[string]Assignment, townsfolk, outsiders []Role) {
	inPlayIDs := make(map[string]bool, len(inPlay))
	for _, r := range inPlay {
		inPlayIDs[r.ID] = true
	}

	var candidates []string
	for _, r := range townsfolk {
		if !inPlayIDs[r.ID] {
			candidates = append(candidates, r.ID)
		}
	}
	for _, r := range outsiders {
		if !inPlayIDs[r.ID] {
			candidates = append(candidates, r.ID)
		}
	}

	if len(candidates) == 0 {
		return
	}

	for uid, a := range assignments {
		if a.TrueRole == "spy" {
			idx, _ := randInt(len(candidates))
			a.SpyApparentRole = candidates[idx]
			assignments[uid] = a
			break
		}
	}
}

// buildSetupJudgeRequest assembles the candidate pools for AI Storyteller opening setup balance.
func buildSetupJudgeRequest(
	userIDs []string,
	seatOrder []int,
	inPlay []Role,
	assignments map[string]Assignment,
	townsfolk, outsiders []Role,
) SetupJudgeRequest {
	inPlayIDs := make(map[string]bool, len(inPlay))
	for _, r := range inPlay {
		inPlayIDs[r.ID] = true
	}

	req := SetupJudgeRequest{
		Players: make([]BoardPlayer, 0, len(userIDs)),
	}
	for i, uid := range userIDs {
		a := assignments[uid]
		seat := i + 1
		if len(seatOrder) > i {
			seat = seatOrder[i]
		}
		team := "good"
		if a.Team == TeamEvil {
			team = "evil"
		}
		req.Players = append(req.Players, BoardPlayer{
			UserID:        uid,
			SeatNumber:    seat,
			TrueRole:      a.TrueRole,
			PerceivedRole: a.PerceivedRole,
			Team:          team,
			Alive:         true,
			IsDrunk:       a.TrueRole == "drunk",
		})
		if a.TrueRole == "fortuneteller" {
			req.HasFortuneTeller = true
		}
		if a.TrueRole == "spy" {
			req.HasSpy = true
		}
		if a.TrueRole == "drunk" {
			req.HasDrunk = true
		}
		if a.Team == TeamGood && a.TrueRole != "fortuneteller" {
			req.GoodRedHerringPool = append(req.GoodRedHerringPool, uid)
		}
	}

	for _, r := range townsfolk {
		if !inPlayIDs[r.ID] {
			req.OutOfPlayTownsfolk = append(req.OutOfPlayTownsfolk, r.ID)
		}
	}
	for _, r := range outsiders {
		if !inPlayIDs[r.ID] {
			req.OutOfPlayOutsiders = append(req.OutOfPlayOutsiders, r.ID)
		}
	}
	return req
}

// describeNightAction returns a description of the night action.
func describeNightAction(role Role, firstNight bool) string {
	switch role.ID {
	case "poisoner":
		return "选择一名玩家进行投毒"
	case "spy":
		return "查看魔典"
	case "washerwoman":
		return "得知两名玩家中谁是特定镇民"
	case "librarian":
		return "得知两名玩家中谁是特定外来者"
	case "investigator":
		return "得知两名玩家中谁是特定爪牙"
	case "chef":
		return "得知有多少对邪恶玩家相邻"
	case "empath":
		return "得知存活邻居中有多少邪恶玩家"
	case "fortuneteller":
		return "选择两名玩家，得知是否有恶魔"
	case "undertaker":
		return "得知今天被处决玩家的角色"
	case "monk":
		return "选择一名玩家保护其免受恶魔杀害"
	case "ravenkeeper":
		return "如果死亡，选择一名玩家得知其角色"
	case "butler":
		return "选择你的主人"
	case "imp":
		return "选择一名玩家杀死"
	case "grandmother":
		return "得知一名善良玩家（孙子）及其角色"
	case "sailor":
		return "选择一名存活玩家共饮（你或他之一醉酒）"
	case "chambermaid":
		return "选择两名除你以外的存活玩家，得知有几人今晚被唤醒"
	case "exorcist":
		return "选择一名玩家（与昨晚不同），若为恶魔则阻止其今晚行动"
	case "innkeeper":
		return "选择两名玩家保护，但其中一人会醉酒"
	case "gambler":
		return "选择一名玩家并猜测其角色（猜错则你死亡）"
	case "courtier":
		return "（每局一次，可跳过）选择一个角色使其醉酒三天三夜"
	case "professor":
		return "（每局一次，可跳过）选择一名死亡玩家，若是镇民则复活"
	case "godfather":
		if firstNight {
			return "得知哪些外来者在场"
		}
		return "若今天有外来者死于处决，选择一名玩家杀死"
	case "devilsadvocate":
		return "选择一名存活玩家（与昨晚不同），明天被处决时免死"
	case "assassin":
		return "（每局一次，可跳过）选择一名玩家必杀（无视任何保护）"
	case "zombuul":
		return "若今天白天无人死亡，选择一名玩家杀死"
	case "pukka":
		return "选择一名玩家下毒（昨晚被你毒的玩家将死亡）"
	case "shabaloth":
		return "选择两名玩家杀死"
	case "po":
		return "选择一名玩家杀死，或跳过蓄力（下夜选三人）"
	case "clockmaker":
		return "得知恶魔与最近爪牙之间的距离"
	case "dreamer":
		return "选择一名玩家，得知 1 个善良角色和 1 个邪恶角色（其中之一为真）"
	case "snakecharmer":
		return "选择一名存活玩家，若为恶魔则互换角色与阵营"
	case "mathematician":
		return "得知自黎明以来有多少名玩家的能力未正常生效"
	case "flowergirl":
		return "得知今天白天恶魔是否投过赞成票"
	case "towncrier":
		return "得知今天白天是否有爪牙发起过提名"
	case "oracle":
		return "得知当前有多少名死亡玩家是邪恶的"
	case "seamstress":
		return "（每局一次，可跳过）选择两名其他玩家，得知他们是否同阵营"
	case "philosopher":
		return "（每局一次，可跳过）选择一个善良角色获得其能力"
	case "juggler":
		return "得知首日公开猜测中你猜对了几个角色"
	case "sage":
		return "恶魔杀死了你：得知两名玩家中有一人是恶魔"
	case "eviltwin":
		return "与你的善良双子互相得知身份"
	case "witch":
		return "选择一名玩家诅咒：明天他若发起提名则立即死亡"
	case "cerenovus":
		return "选择一名玩家和一个善良角色：明天他必须疯狂宣称自己是该角色"
	case "pithag":
		return "选择一名玩家和一个不在场角色，使其变成该角色"
	case "fanggu":
		return "选择一名玩家杀死（首次杀死外来者时转生）"
	case "vigormortis":
		return "选择一名玩家杀死（杀死爪牙则其保留能力并毒死邻近镇民）"
	case "nodashii":
		return "选择一名玩家杀死"
	case "vortox":
		return "选择一名玩家杀死（所有镇民信息为假，白天无人处决则邪恶胜）"
	default:
		return "执行夜间能力"
	}
}
