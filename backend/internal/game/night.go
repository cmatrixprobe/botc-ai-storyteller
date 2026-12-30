// Package game 夜晚能力解析引擎，处理 13 种角色能力（含中毒/醉酒/保护与 AI 说书人动态平衡裁决）
//
// [OUT] engine（夜晚行动解析）
// [POS] 夜晚阶段核心逻辑，解析每个角色的夜晚能力效果
package game

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
)

// AbilityResult represents the result of using an ability.
type AbilityResult struct {
	Success     bool            `json:"success"`
	Message     string          `json:"message"`     // Message to show the player
	TrueResult  interface{}     `json:"true_result"` // Actual result (for storyteller)
	FakeResult  interface{}     `json:"fake_result"` // Fake result if poisoned/drunk
	IsPoisoned  bool            `json:"is_poisoned"`
	IsDrunk     bool            `json:"is_drunk"`
	Effects     []AbilityEffect `json:"effects"`
	Information *AbilityInfo    `json:"information,omitempty"`
}

// AbilityEffect represents a side effect of an ability.
type AbilityEffect struct {
	Type      string `json:"type"` // "kill", "poison", "protect", "info"
	TargetID  string `json:"target_id"`
	Value     string `json:"value"`
	ExpiresAt string `json:"expires_at"` // "dawn", "dusk", "never"
}

// AbilityInfo represents information gained from an ability.
type AbilityInfo struct {
	Type    string      `json:"type"`
	Content interface{} `json:"content"`
	IsFalse bool        `json:"is_false"`
}

// AbilityRequest represents a request to use an ability.
type AbilityRequest struct {
	UserID       string   `json:"user_id"`
	RoleID       string   `json:"role_id"`
	TargetIDs    []string `json:"target_ids"`
	ActionType   string   `json:"action_type"` // e.g., "check", "protect", "kill"
	NightNumber  int      `json:"night_number"`
	IsFirstNight bool     `json:"is_first_night"`
}

// GameContext provides game state for ability resolution.
type GameContext struct {
	Edition             Edition
	Players             map[string]*PlayerState
	SeatOrder           []string // UserIDs in seat order
	PoisonedIDs         map[string]bool
	DrunkID             string
	ProtectedIDs        map[string]bool
	DeadIDs             map[string]bool
	DemonID             string
	MinionIDs           []string
	NightNumber         int
	DayNumber           int
	RedHerringID        string           // For fortune teller
	ExecutedToday       string           // UserID of player executed today (for undertaker)
	RecluseRegisterEvil bool             // Default fallback when StorytellerJudge is nil
	Judge               StorytellerJudge // Optional AI Storyteller for dynamic balancing
	JudgeCtx            context.Context  // Optional context for AI calls
	Decisions           []JudgeRecord    // Collected AI Storyteller decisions for audit/replay
}

// PlayerState represents a player's current state.
type PlayerState struct {
	UserID          string
	Name            string
	SeatNumber      int
	Role            string
	TrueRole        string
	Team            Team
	IsAlive         bool
	IsDM            bool
	IsPoisoned      bool
	IsDrunk         bool
	IsProtected     bool
	HasVoted        bool
	HasGhostVote    bool
	SpyApparentRole string // 间谍显示的假善良角色（Setup时分配）
}

// NightAgent handles night ability resolution.
type NightAgent struct {
	ctx *GameContext
}

// NewNightAgent creates a new night agent.
func NewNightAgent(ctx *GameContext) *NightAgent {
	return &NightAgent{ctx: ctx}
}

func (na *NightAgent) judgeContext() context.Context {
	if na.ctx != nil && na.ctx.JudgeCtx != nil {
		return na.ctx.JudgeCtx
	}
	return context.Background()
}

func (na *NightAgent) recordDecision(rec JudgeRecord) {
	if na.ctx != nil {
		na.ctx.Decisions = append(na.ctx.Decisions, rec)
	}
}

// ResolveAbility resolves a night ability.
func (na *NightAgent) ResolveAbility(req AbilityRequest) (*AbilityResult, error) {
	player := na.ctx.Players[req.UserID]
	if player == nil {
		return nil, fmt.Errorf("player not found: %s", req.UserID)
	}

	// Check if player is poisoned or drunk
	isPoisoned := na.ctx.PoisonedIDs[req.UserID]
	isDrunk := req.UserID == na.ctx.DrunkID
	malfunctioning := isPoisoned || isDrunk

	var (
		res *AbilityResult
		err error
	)

	switch req.RoleID {
	case "poisoner":
		res, err = na.resolvePoisoner(req, malfunctioning)
	case "spy":
		res, err = na.resolveSpy(req, malfunctioning)
	case "washerwoman":
		res, err = na.resolveWasherwoman(req, malfunctioning)
	case "librarian":
		res, err = na.resolveLibrarian(req, malfunctioning)
	case "investigator":
		res, err = na.resolveInvestigator(req, malfunctioning)
	case "chef":
		res, err = na.resolveChef(req, malfunctioning)
	case "empath":
		res, err = na.resolveEmpath(req, malfunctioning)
	case "fortuneteller":
		res, err = na.resolveFortuneTeller(req, malfunctioning)
	case "undertaker":
		res, err = na.resolveUndertaker(req, malfunctioning)
	case "monk":
		res, err = na.resolveMonk(req, malfunctioning)
	case "ravenkeeper":
		res, err = na.resolveRavenkeeper(req, malfunctioning)
	case "butler":
		res, err = na.resolveButler(req, malfunctioning)
	case "imp":
		res, err = na.resolveImp(req, malfunctioning)
	default:
		return &AbilityResult{
			Success: false,
			Message: fmt.Sprintf("未知角色能力: %s", req.RoleID),
		}, nil
	}

	if res != nil {
		res.IsPoisoned = isPoisoned
		res.IsDrunk = isDrunk
	}
	return res, err
}

// === TOWNSFOLK ABILITIES ===

func (na *NightAgent) resolveWasherwoman(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if !req.IsFirstNight {
		return &AbilityResult{Success: false, Message: "洗衣妇只在首夜行动"}, nil
	}

	others := na.getAliveOtherPlayerIDs(req.UserID)
	if len(others) < 2 {
		return &AbilityResult{Success: false, Message: "无法找到足够的玩家"}, nil
	}

	// Collect all valid townsfolk candidates (including unpoisoned Spy misregistering as Townsfolk)
	type pairCandidate struct {
		uid    string
		roleID string
	}
	var candidates []pairCandidate
	for _, uid := range others {
		p := na.ctx.Players[uid]
		role := GetRoleByID(p.TrueRole)
		if role != nil && role.Type == RoleTownsfolk {
			candidates = append(candidates, pairCandidate{uid: uid, roleID: p.TrueRole})
			continue
		}
		if p.TrueRole == "spy" && !na.ctx.PoisonedIDs[uid] {
			if apparent := na.resolveSpyRoleForObserver(uid, req.UserID, "washerwoman", RoleTownsfolk); apparent != "" {
				candidates = append(candidates, pairCandidate{uid: uid, roleID: apparent})
			}
		}
	}

	var townsfolkID, townfolkRole, wrongID string
	if len(candidates) > 0 {
		chosen := candidates[pickRandomIndex(len(candidates))]
		townsfolkID = chosen.uid
		townfolkRole = chosen.roleID
		wrongID = pickRandomOther(others, townsfolkID)
	}

	result := &AbilityResult{Success: true}

	if malfunctioning {
		trueSummary := "场上无可用镇民候选"
		if townsfolkID != "" {
			trueSummary = fmt.Sprintf("真实镇民候选例如 %s(%s)", na.getPlayerName(townsfolkID), getRoleDisplayName(townfolkRole))
		}
		allowedRoles := na.editionRoleIDsByType(RoleTownsfolk, req.RoleID)
		if dec := na.askMalfunctionJudge(req, trueSummary, others, allowedRoles, 0, 0); dec != nil {
			if na.isValidFalsePairDecision(req.UserID, dec.PlayerIDs, dec.RoleID, others, allowedRoles) {
				msg := fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
					na.getPlayerName(dec.PlayerIDs[0]), na.getPlayerName(dec.PlayerIDs[1]), getRoleDisplayName(dec.RoleID))
				result.Message = msg
				result.Information = &AbilityInfo{
					Type:    "washerwoman",
					Content: map[string]interface{}{"players": dec.PlayerIDs, "role": dec.RoleID},
					IsFalse: true,
				}
				na.recordDecision(JudgeRecord{
					Kind:        "malfunction_info",
					UserID:      req.UserID,
					Role:        req.RoleID,
					TrueResult:  trueSummary,
					GivenResult: msg,
					IsPoisoned:  na.ctx.PoisonedIDs[req.UserID],
					IsDrunk:     req.UserID == na.ctx.DrunkID,
					Reasoning:   dec.Reasoning,
				})
				return result, nil
			}
			slog.Warn("ai.judge: malfunctioning washerwoman decision matched truth or invalid, using fallback",
				"players", dec.PlayerIDs, "role", dec.RoleID)
		}

		fakePlayers, fakeRole, ok := na.buildFalsePairInfo(req.UserID, RoleTownsfolk, townfolkRole, req.RoleID)
		if !ok {
			return &AbilityResult{Success: false, Message: "无法生成合理的错误信息"}, nil
		}
		result.Message = fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
			na.getPlayerName(fakePlayers[0]), na.getPlayerName(fakePlayers[1]), getRoleDisplayName(fakeRole))
		result.Information = &AbilityInfo{
			Type:    "washerwoman",
			Content: map[string]interface{}{"players": fakePlayers, "role": fakeRole},
			IsFalse: true,
		}
		return result, nil
	}

	if townsfolkID == "" || wrongID == "" {
		// 官方规则边界：例如 5 人男爵局仅剩洗衣妇一名镇民（且无间谍伪装为镇民），应明确告知而非静默无消息
		result.Message = "你得知：场上没有其他镇民"
		result.Information = &AbilityInfo{
			Type:    "washerwoman",
			Content: map[string]interface{}{"no_townsfolk": true},
			IsFalse: false,
		}
		return result, nil
	}

	pair := shufflePair(townsfolkID, wrongID)
	result.Message = fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
		na.getPlayerName(pair[0]), na.getPlayerName(pair[1]), getRoleDisplayName(townfolkRole))
	result.Information = &AbilityInfo{
		Type:    "washerwoman",
		Content: map[string]interface{}{"players": pair, "role": townfolkRole},
		IsFalse: false,
	}
	return result, nil
}

func (na *NightAgent) resolveLibrarian(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if !req.IsFirstNight {
		return &AbilityResult{Success: false, Message: "图书管理员只在首夜行动"}, nil
	}

	others := na.getAliveOtherPlayerIDs(req.UserID)

	type pairCandidate struct {
		uid    string
		roleID string
	}
	var candidates []pairCandidate
	for _, uid := range others {
		p := na.ctx.Players[uid]
		role := GetRoleByID(p.TrueRole)
		if role != nil && role.Type == RoleOutsider {
			candidates = append(candidates, pairCandidate{uid: uid, roleID: p.TrueRole})
			continue
		}
		if p.TrueRole == "spy" && !na.ctx.PoisonedIDs[uid] {
			if apparent := na.resolveSpyRoleForObserver(uid, req.UserID, "librarian", RoleOutsider); apparent != "" {
				candidates = append(candidates, pairCandidate{uid: uid, roleID: apparent})
			}
		}
	}

	var outsiderID, outsiderRole, wrongID string
	if len(candidates) > 0 {
		chosen := candidates[pickRandomIndex(len(candidates))]
		outsiderID = chosen.uid
		outsiderRole = chosen.roleID
		wrongID = pickRandomOther(others, outsiderID)
	}

	result := &AbilityResult{Success: true}

	if malfunctioning {
		trueSummary := "场上没有外来者"
		if outsiderID != "" {
			trueSummary = fmt.Sprintf("真实外来者为 %s(%s)", na.getPlayerName(outsiderID), getRoleDisplayName(outsiderRole))
		}
		hasRealOutsider := false
		for _, uid := range others {
			if p := na.ctx.Players[uid]; p != nil {
				if r := GetRoleByID(p.TrueRole); r != nil && r.Type == RoleOutsider {
					hasRealOutsider = true
					break
				}
			}
		}
		allowedRoles := na.editionRoleIDsByType(RoleOutsider, req.RoleID)
		if dec := na.askMalfunctionJudge(req, trueSummary, others, allowedRoles, 0, 0); dec != nil {
			if dec.NoOutsiders {
				if hasRealOutsider {
					msg := "你得知：场上没有外来者"
					result.Message = msg
					result.Information = &AbilityInfo{
						Type:    "librarian",
						Content: map[string]interface{}{"no_outsiders": true},
						IsFalse: true,
					}
					na.recordDecision(JudgeRecord{
						Kind:        "malfunction_info",
						UserID:      req.UserID,
						Role:        req.RoleID,
						TrueResult:  trueSummary,
						GivenResult: msg,
						IsPoisoned:  na.ctx.PoisonedIDs[req.UserID],
						IsDrunk:     req.UserID == na.ctx.DrunkID,
						Reasoning:   dec.Reasoning,
					})
					return result, nil
				}
				slog.Warn("ai.judge: malfunctioning librarian returned no_outsiders when 0 outsiders exist, using fallback")
			} else if na.isValidFalsePairDecision(req.UserID, dec.PlayerIDs, dec.RoleID, others, allowedRoles) {
				msg := fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
					na.getPlayerName(dec.PlayerIDs[0]), na.getPlayerName(dec.PlayerIDs[1]), getRoleDisplayName(dec.RoleID))
				result.Message = msg
				result.Information = &AbilityInfo{
					Type:    "librarian",
					Content: map[string]interface{}{"players": dec.PlayerIDs, "role": dec.RoleID},
					IsFalse: true,
				}
				na.recordDecision(JudgeRecord{
					Kind:        "malfunction_info",
					UserID:      req.UserID,
					Role:        req.RoleID,
					TrueResult:  trueSummary,
					GivenResult: msg,
					IsPoisoned:  na.ctx.PoisonedIDs[req.UserID],
					IsDrunk:     req.UserID == na.ctx.DrunkID,
					Reasoning:   dec.Reasoning,
				})
				return result, nil
			} else {
				slog.Warn("ai.judge: malfunctioning librarian decision matched truth or invalid, using fallback",
					"players", dec.PlayerIDs, "role", dec.RoleID)
			}
		}

		fakePlayers, fakeRole, ok := na.buildFalsePairInfo(req.UserID, RoleOutsider, outsiderRole, req.RoleID)
		if !ok {
			return &AbilityResult{Success: false, Message: "无法生成合理的错误信息"}, nil
		}
		result.Message = fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
			na.getPlayerName(fakePlayers[0]), na.getPlayerName(fakePlayers[1]), getRoleDisplayName(fakeRole))
		result.Information = &AbilityInfo{
			Type:    "librarian",
			Content: map[string]interface{}{"players": fakePlayers, "role": fakeRole},
			IsFalse: true,
		}
		return result, nil
	}

	if outsiderID == "" {
		result.Message = "你得知：场上没有外来者"
		result.Information = &AbilityInfo{
			Type:    "librarian",
			Content: map[string]interface{}{"no_outsiders": true},
			IsFalse: false,
		}
		return result, nil
	}
	if wrongID == "" {
		return &AbilityResult{Success: false, Message: "无法找到足够的玩家"}, nil
	}

	pair := shufflePair(outsiderID, wrongID)
	result.Message = fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
		na.getPlayerName(pair[0]), na.getPlayerName(pair[1]), getRoleDisplayName(outsiderRole))
	result.Information = &AbilityInfo{
		Type:    "librarian",
		Content: map[string]interface{}{"players": pair, "role": outsiderRole},
		IsFalse: false,
	}
	return result, nil
}

func (na *NightAgent) resolveInvestigator(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if !req.IsFirstNight {
		return &AbilityResult{Success: false, Message: "调查员只在首夜行动"}, nil
	}

	others := na.getAliveOtherPlayerIDs(req.UserID)

	type pairCandidate struct {
		uid    string
		roleID string
	}
	var candidates []pairCandidate
	var trueMinionRoles []string

	for _, uid := range others {
		p := na.ctx.Players[uid]
		role := GetRoleByID(p.TrueRole)
		if role != nil && role.Type == RoleMinion {
			// Unpoisoned Spy might register as Good instead of Minion
			if p.TrueRole == "spy" && !na.ctx.PoisonedIDs[uid] {
				if na.spyRegistersAsGood(uid, req.UserID, "investigator") {
					continue
				}
			}
			candidates = append(candidates, pairCandidate{uid: uid, roleID: p.TrueRole})
			trueMinionRoles = append(trueMinionRoles, p.TrueRole)
		}
	}

	// Unpoisoned Recluse might register as a Minion
	for _, uid := range others {
		p := na.ctx.Players[uid]
		if p.TrueRole == "recluse" && !na.ctx.PoisonedIDs[uid] {
			if apparentMinion := na.recluseMinionRole(uid, req.UserID, "investigator", trueMinionRoles); apparentMinion != "" {
				candidates = append(candidates, pairCandidate{uid: uid, roleID: apparentMinion})
			}
		}
	}

	var minionID, minionRole, wrongID string
	if len(candidates) > 0 {
		chosen := candidates[pickRandomIndex(len(candidates))]
		minionID = chosen.uid
		minionRole = chosen.roleID
		wrongID = pickRandomOther(others, minionID)
	}

	result := &AbilityResult{Success: true}

	if malfunctioning {
		trueSummary := "场上无可见爪牙"
		if minionID != "" {
			trueSummary = fmt.Sprintf("真实爪牙候选为 %s(%s)", na.getPlayerName(minionID), getRoleDisplayName(minionRole))
		}
		allowedRoles := na.editionRoleIDsByType(RoleMinion)
		if dec := na.askMalfunctionJudge(req, trueSummary, others, allowedRoles, 0, 0); dec != nil {
			if na.isValidFalsePairDecision(req.UserID, dec.PlayerIDs, dec.RoleID, others, allowedRoles) {
				msg := fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
					na.getPlayerName(dec.PlayerIDs[0]), na.getPlayerName(dec.PlayerIDs[1]), getRoleDisplayName(dec.RoleID))
				result.Message = msg
				result.Information = &AbilityInfo{
					Type:    "investigator",
					Content: map[string]interface{}{"players": dec.PlayerIDs, "role": dec.RoleID},
					IsFalse: true,
				}
				na.recordDecision(JudgeRecord{
					Kind:        "malfunction_info",
					UserID:      req.UserID,
					Role:        req.RoleID,
					TrueResult:  trueSummary,
					GivenResult: msg,
					IsPoisoned:  na.ctx.PoisonedIDs[req.UserID],
					IsDrunk:     req.UserID == na.ctx.DrunkID,
					Reasoning:   dec.Reasoning,
				})
				return result, nil
			}
			slog.Warn("ai.judge: malfunctioning investigator decision matched truth or invalid, using fallback",
				"players", dec.PlayerIDs, "role", dec.RoleID)
		}

		fakePlayers, fakeRole, ok := na.buildFalsePairInfo(req.UserID, RoleMinion, minionRole)
		if !ok {
			return &AbilityResult{Success: false, Message: "无法生成合理的错误信息"}, nil
		}
		result.Message = fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
			na.getPlayerName(fakePlayers[0]), na.getPlayerName(fakePlayers[1]), getRoleDisplayName(fakeRole))
		result.Information = &AbilityInfo{
			Type:    "investigator",
			Content: map[string]interface{}{"players": fakePlayers, "role": fakeRole},
			IsFalse: true,
		}
		return result, nil
	}

	if minionID == "" || wrongID == "" {
		// 官方规则边界：若场上唯一爪牙是间谍且被判定为善良（且无陌客误判），调查员得知场上没有检测到爪牙，仍应收到明确信息而非静默无消息
		result.Message = "你得知：场上没有检测到爪牙"
		result.Information = &AbilityInfo{
			Type:    "investigator",
			Content: map[string]interface{}{"no_minions": true},
			IsFalse: false,
		}
		return result, nil
	}

	pair := shufflePair(minionID, wrongID)
	result.Message = fmt.Sprintf("你得知：%s 或 %s 中有一人是 %s",
		na.getPlayerName(pair[0]), na.getPlayerName(pair[1]), getRoleDisplayName(minionRole))
	result.Information = &AbilityInfo{
		Type:    "investigator",
		Content: map[string]interface{}{"players": pair, "role": minionRole},
		IsFalse: false,
	}
	return result, nil
}

func (na *NightAgent) resolveChef(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if !req.IsFirstNight {
		return &AbilityResult{Success: false, Message: "厨师只在首夜行动"}, nil
	}

	// Precompute evil registration per player once for this Chef check so Recluse/Spy are consistent across both neighbors.
	isEvilReg := make(map[string]bool, len(na.ctx.SeatOrder))
	for _, uid := range na.ctx.SeatOrder {
		isEvilReg[uid] = na.registersAsEvilFor(uid, req.UserID, "chef")
	}

	evilPairs := 0
	for i := 0; i < len(na.ctx.SeatOrder); i++ {
		current := na.ctx.SeatOrder[i]
		next := na.ctx.SeatOrder[(i+1)%len(na.ctx.SeatOrder)]
		if na.ctx.Players[current] != nil && na.ctx.Players[next] != nil &&
			isEvilReg[current] && isEvilReg[next] {
			evilPairs++
		}
	}

	result := &AbilityResult{Success: true}

	if malfunctioning {
		maxPairs := len(na.ctx.SeatOrder) - 1
		if maxPairs < 1 {
			maxPairs = 1
		}
		trueSummary := fmt.Sprintf("真实相邻邪恶对数=%d", evilPairs)
		if dec := na.askMalfunctionJudge(req, trueSummary, nil, nil, 0, maxPairs); dec != nil && dec.Count != nil {
			if *dec.Count >= 0 && *dec.Count <= maxPairs && *dec.Count != evilPairs {
				fakePairs := *dec.Count
				msg := fmt.Sprintf("你得知：有 %d 对邪恶玩家彼此相邻", fakePairs)
				result.Message = msg
				result.Information = &AbilityInfo{
					Type:    "chef",
					Content: map[string]interface{}{"pairs": fakePairs},
					IsFalse: true,
				}
				na.recordDecision(JudgeRecord{
					Kind:        "malfunction_info",
					UserID:      req.UserID,
					Role:        req.RoleID,
					TrueResult:  trueSummary,
					GivenResult: msg,
					IsPoisoned:  na.ctx.PoisonedIDs[req.UserID],
					IsDrunk:     req.UserID == na.ctx.DrunkID,
					Reasoning:   dec.Reasoning,
				})
				return result, nil
			}
			slog.Warn("ai.judge: malfunctioning chef decision matched truth or out of range, using fallback",
				"true", evilPairs, "given", *dec.Count)
		}

		fakePairs := na.pickFalseChefCount(evilPairs, maxPairs)
		result.Message = fmt.Sprintf("你得知：有 %d 对邪恶玩家彼此相邻", fakePairs)
		result.Information = &AbilityInfo{
			Type:    "chef",
			Content: map[string]interface{}{"pairs": fakePairs},
			IsFalse: true,
		}
		return result, nil
	}

	result.Message = fmt.Sprintf("你得知：有 %d 对邪恶玩家彼此相邻", evilPairs)
	result.Information = &AbilityInfo{
		Type:    "chef",
		Content: map[string]interface{}{"pairs": evilPairs},
		IsFalse: false,
	}
	return result, nil
}

func (na *NightAgent) resolveEmpath(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	player := na.ctx.Players[req.UserID]
	if player == nil {
		return nil, fmt.Errorf("player not found")
	}

	seatIdx := -1
	for i, uid := range na.ctx.SeatOrder {
		if uid == req.UserID {
			seatIdx = i
			break
		}
	}
	if seatIdx == -1 {
		return nil, fmt.Errorf("player not in seat order")
	}

	// Find left and right alive neighbors without double-counting if only 1 other player is alive.
	var leftUID, rightUID string
	for i := 1; i < len(na.ctx.SeatOrder); i++ {
		leftIdx := (seatIdx - i + len(na.ctx.SeatOrder)) % len(na.ctx.SeatOrder)
		uid := na.ctx.SeatOrder[leftIdx]
		if p := na.ctx.Players[uid]; p != nil && p.IsAlive {
			leftUID = uid
			break
		}
	}
	for i := 1; i < len(na.ctx.SeatOrder); i++ {
		rightIdx := (seatIdx + i) % len(na.ctx.SeatOrder)
		uid := na.ctx.SeatOrder[rightIdx]
		if p := na.ctx.Players[uid]; p != nil && p.IsAlive {
			rightUID = uid
			break
		}
	}

	evilCount := 0
	if leftUID != "" && na.registersAsEvilFor(leftUID, req.UserID, "empath") {
		evilCount++
	}
	if rightUID != "" && rightUID != leftUID && na.registersAsEvilFor(rightUID, req.UserID, "empath") {
		evilCount++
	}

	result := &AbilityResult{Success: true}

	if malfunctioning {
		trueSummary := fmt.Sprintf("存活邻居(%s,%s)中真实邪恶数=%d", na.getPlayerName(leftUID), na.getPlayerName(rightUID), evilCount)
		if dec := na.askMalfunctionJudge(req, trueSummary, nil, nil, 0, 2); dec != nil && dec.Count != nil {
			if *dec.Count >= 0 && *dec.Count <= 2 && *dec.Count != evilCount {
				fakeCount := *dec.Count
				msg := fmt.Sprintf("你得知：你存活的邻居中有 %d 个邪恶玩家", fakeCount)
				result.Message = msg
				result.Information = &AbilityInfo{
					Type:    "empath",
					Content: map[string]interface{}{"evil_neighbors": fakeCount},
					IsFalse: true,
				}
				na.recordDecision(JudgeRecord{
					Kind:        "malfunction_info",
					UserID:      req.UserID,
					Role:        req.RoleID,
					TrueResult:  trueSummary,
					GivenResult: msg,
					IsPoisoned:  na.ctx.PoisonedIDs[req.UserID],
					IsDrunk:     req.UserID == na.ctx.DrunkID,
					Reasoning:   dec.Reasoning,
				})
				return result, nil
			}
			slog.Warn("ai.judge: malfunctioning empath decision matched truth or out of range, using fallback",
				"true", evilCount, "given", *dec.Count)
		}

		fakeCount := na.pickFalseEmpathCount(evilCount, leftUID, rightUID)
		result.Message = fmt.Sprintf("你得知：你存活的邻居中有 %d 个邪恶玩家", fakeCount)
		result.Information = &AbilityInfo{
			Type:    "empath",
			Content: map[string]interface{}{"evil_neighbors": fakeCount},
			IsFalse: true,
		}
		return result, nil
	}

	result.Message = fmt.Sprintf("你得知：你存活的邻居中有 %d 个邪恶玩家", evilCount)
	result.Information = &AbilityInfo{
		Type:    "empath",
		Content: map[string]interface{}{"evil_neighbors": evilCount},
		IsFalse: false,
	}
	return result, nil
}

func (na *NightAgent) resolveFortuneTeller(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if len(req.TargetIDs) != 2 {
		return &AbilityResult{Success: false, Message: "占卜师需要选择两名玩家"}, nil
	}

	target1 := req.TargetIDs[0]
	target2 := req.TargetIDs[1]

	hasDemon := false
	for _, tid := range req.TargetIDs {
		if tid == na.ctx.DemonID || tid == na.ctx.RedHerringID {
			hasDemon = true
			break
		}
		p := na.ctx.Players[tid]
		if p != nil && p.TrueRole == "recluse" && !na.ctx.PoisonedIDs[tid] {
			if na.recluseRegistersAsDemon(tid, req.UserID) {
				hasDemon = true
				break
			}
		}
	}

	result := &AbilityResult{Success: true}

	if malfunctioning {
		// Binary info role: when poisoned/drunk/Vortox, always flip to the opposite answer directly.
		given := !hasDemon
		result.Message = fmt.Sprintf("你查验了 %s 和 %s：%s",
			na.getPlayerName(target1), na.getPlayerName(target2),
			formatBool(given, "有恶魔", "没有恶魔"))
		result.Information = &AbilityInfo{
			Type:    "fortuneteller",
			Content: map[string]interface{}{"players": req.TargetIDs, "has_demon": given},
			IsFalse: true,
		}
		return result, nil
	}

	result.Message = fmt.Sprintf("你查验了 %s 和 %s：%s",
		na.getPlayerName(target1), na.getPlayerName(target2),
		formatBool(hasDemon, "有恶魔", "没有恶魔"))
	result.Information = &AbilityInfo{
		Type:    "fortuneteller",
		Content: map[string]interface{}{"players": req.TargetIDs, "has_demon": hasDemon},
		IsFalse: false,
	}
	return result, nil
}

func (na *NightAgent) resolveUndertaker(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if req.IsFirstNight {
		return &AbilityResult{Success: false, Message: "送葬者不在首夜行动"}, nil
	}

	executedID := na.ctx.ExecutedToday
	if executedID == "" {
		return &AbilityResult{
			Success: true,
			Message: "今天没有玩家被处决",
			Information: &AbilityInfo{
				Type:    "undertaker",
				Content: map[string]interface{}{"no_execution": true},
				IsFalse: false,
			},
		}, nil
	}

	executedPlayer := na.ctx.Players[executedID]
	if executedPlayer == nil {
		return &AbilityResult{Success: true, Message: "今天没有玩家被处决"}, nil
	}

	result := &AbilityResult{Success: true}

	if malfunctioning {
		trueSummary := fmt.Sprintf("今日被处决玩家 %s 的真实角色是 %s", na.getPlayerName(executedID), getRoleDisplayName(executedPlayer.TrueRole))
		allowedRoles := na.editionRoleIDsExcluding(executedPlayer.TrueRole)
		if dec := na.askMalfunctionJudge(req, trueSummary, nil, allowedRoles, 0, 0); dec != nil && dec.RoleID != "" {
			if dec.RoleID != executedPlayer.TrueRole && containsString(allowedRoles, dec.RoleID) {
				msg := fmt.Sprintf("你得知今天被处决的玩家是 %s", getRoleDisplayName(dec.RoleID))
				result.Message = msg
				result.Information = &AbilityInfo{
					Type:    "undertaker",
					Content: map[string]interface{}{"player": executedID, "role": dec.RoleID},
					IsFalse: true,
				}
				na.recordDecision(JudgeRecord{
					Kind:        "malfunction_info",
					UserID:      req.UserID,
					Role:        req.RoleID,
					Targets:     executedID,
					TrueResult:  trueSummary,
					GivenResult: msg,
					IsPoisoned:  na.ctx.PoisonedIDs[req.UserID],
					IsDrunk:     req.UserID == na.ctx.DrunkID,
					Reasoning:   dec.Reasoning,
				})
				return result, nil
			}
			slog.Warn("ai.judge: malfunctioning undertaker decision matched truth or invalid, using fallback",
				"true", executedPlayer.TrueRole, "given", dec.RoleID)
		}

		fakeRole := na.getRandomRoleExcluding(executedPlayer.TrueRole)
		result.Message = fmt.Sprintf("你得知今天被处决的玩家是 %s", getRoleDisplayName(fakeRole))
		result.Information = &AbilityInfo{
			Type:    "undertaker",
			Content: map[string]interface{}{"player": executedID, "role": fakeRole},
			IsFalse: true,
		}
		return result, nil
	}

	registeredRole := na.resolveApparentCharacterForObserver(executedID, req.UserID, "undertaker")
	result.Message = fmt.Sprintf("你得知今天被处决的玩家是 %s", getRoleDisplayName(registeredRole))
	result.Information = &AbilityInfo{
		Type:    "undertaker",
		Content: map[string]interface{}{"player": executedID, "role": registeredRole},
		IsFalse: false,
	}
	return result, nil
}

func (na *NightAgent) resolveMonk(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if req.IsFirstNight {
		return &AbilityResult{Success: false, Message: "僧侣不在首夜行动"}, nil
	}

	if len(req.TargetIDs) != 1 {
		return &AbilityResult{Success: false, Message: "僧侣需要选择一名玩家"}, nil
	}

	targetID := req.TargetIDs[0]
	if targetID == req.UserID {
		return &AbilityResult{Success: false, Message: "僧侣不能保护自己"}, nil
	}

	result := &AbilityResult{
		Success: true,
		Message: fmt.Sprintf("你保护了 %s", na.getPlayerName(targetID)),
	}

	if !malfunctioning {
		result.Effects = append(result.Effects, AbilityEffect{
			Type:      "protect",
			TargetID:  targetID,
			ExpiresAt: "dawn",
		})
	}

	return result, nil
}

func (na *NightAgent) resolveRavenkeeper(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if len(req.TargetIDs) != 1 {
		return &AbilityResult{Success: false, Message: "守鸦人需要选择一名玩家"}, nil
	}

	targetID := req.TargetIDs[0]
	targetPlayer := na.ctx.Players[targetID]
	if targetPlayer == nil {
		return &AbilityResult{Success: false, Message: "目标玩家不存在"}, nil
	}

	result := &AbilityResult{Success: true}

	if malfunctioning {
		trueSummary := fmt.Sprintf("查验 %s，真实角色是 %s", na.getPlayerName(targetID), getRoleDisplayName(targetPlayer.TrueRole))
		allowedRoles := na.editionRoleIDsExcluding(targetPlayer.TrueRole)
		if dec := na.askMalfunctionJudge(req, trueSummary, nil, allowedRoles, 0, 0); dec != nil && dec.RoleID != "" {
			if dec.RoleID != targetPlayer.TrueRole && containsString(allowedRoles, dec.RoleID) {
				msg := fmt.Sprintf("你得知 %s 的角色是 %s", na.getPlayerName(targetID), getRoleDisplayName(dec.RoleID))
				result.Message = msg
				result.Information = &AbilityInfo{
					Type:    "ravenkeeper",
					Content: map[string]interface{}{"player": targetID, "role": dec.RoleID},
					IsFalse: true,
				}
				na.recordDecision(JudgeRecord{
					Kind:        "malfunction_info",
					UserID:      req.UserID,
					Role:        req.RoleID,
					Targets:     targetID,
					TrueResult:  trueSummary,
					GivenResult: msg,
					IsPoisoned:  na.ctx.PoisonedIDs[req.UserID],
					IsDrunk:     req.UserID == na.ctx.DrunkID,
					Reasoning:   dec.Reasoning,
				})
				return result, nil
			}
			slog.Warn("ai.judge: malfunctioning ravenkeeper decision matched truth or invalid, using fallback",
				"true", targetPlayer.TrueRole, "given", dec.RoleID)
		}

		fakeRole := na.getRandomRoleExcluding(targetPlayer.TrueRole)
		result.Message = fmt.Sprintf("你得知 %s 的角色是 %s", na.getPlayerName(targetID), getRoleDisplayName(fakeRole))
		result.Information = &AbilityInfo{
			Type:    "ravenkeeper",
			Content: map[string]interface{}{"player": targetID, "role": fakeRole},
			IsFalse: true,
		}
		return result, nil
	}

	registeredRole := na.resolveApparentCharacterForObserver(targetID, req.UserID, "ravenkeeper")
	result.Message = fmt.Sprintf("你得知 %s 的角色是 %s", na.getPlayerName(targetID), getRoleDisplayName(registeredRole))
	result.Information = &AbilityInfo{
		Type:    "ravenkeeper",
		Content: map[string]interface{}{"player": targetID, "role": registeredRole},
		IsFalse: false,
	}
	return result, nil
}

func (na *NightAgent) resolveButler(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if len(req.TargetIDs) != 1 {
		return &AbilityResult{Success: false, Message: "管家需要选择一名主人"}, nil
	}

	targetID := req.TargetIDs[0]
	if targetID == req.UserID {
		return &AbilityResult{Success: false, Message: "管家不能选择自己"}, nil
	}

	result := &AbilityResult{
		Success: true,
		Message: fmt.Sprintf("你选择了 %s 作为你的主人", na.getPlayerName(targetID)),
	}
	if !malfunctioning {
		result.Effects = []AbilityEffect{{
			Type:      "butler_master",
			TargetID:  targetID,
			ExpiresAt: "dusk",
		}}
	}

	return result, nil
}

// === EVIL ABILITIES ===

func (na *NightAgent) resolvePoisoner(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if len(req.TargetIDs) != 1 {
		return &AbilityResult{Success: false, Message: "投毒者需要选择一名玩家"}, nil
	}

	targetID := req.TargetIDs[0]

	result := &AbilityResult{
		Success: true,
		Message: fmt.Sprintf("你对 %s 下了毒", na.getPlayerName(targetID)),
	}

	if !malfunctioning {
		result.Effects = append(result.Effects, AbilityEffect{
			Type:      "poison",
			TargetID:  targetID,
			ExpiresAt: "dusk",
		})
	}

	return result, nil
}

func (na *NightAgent) resolveSpy(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	result := &AbilityResult{
		Success: true,
		Message: "你查看了魔典",
	}

	if !malfunctioning {
		grimoire := make(map[string]string)
		for uid, p := range na.ctx.Players {
			grimoire[uid] = p.TrueRole
		}
		result.Information = &AbilityInfo{
			Type:    "spy",
			Content: grimoire,
			IsFalse: false,
		}
	}

	return result, nil
}

func (na *NightAgent) resolveImp(req AbilityRequest, malfunctioning bool) (*AbilityResult, error) {
	if req.IsFirstNight {
		return &AbilityResult{Success: false, Message: "小恶魔不在首夜杀人"}, nil
	}

	if len(req.TargetIDs) != 1 {
		return &AbilityResult{Success: false, Message: "小恶魔需要选择一名玩家"}, nil
	}

	targetID := req.TargetIDs[0]
	isSelfKill := targetID == req.UserID

	// Neutral message — never leak Soldier immunity, Monk protection, or Mayor bounce to the Demon.
	result := &AbilityResult{
		Success: true,
		Message: fmt.Sprintf("你选择了攻击 %s", na.getPlayerName(targetID)),
	}

	if malfunctioning {
		return result, nil
	}

	if isSelfKill {
		result.Message = "你选择了自杀，将恶魔身份传给一名爪牙"
		result.Effects = append(result.Effects, AbilityEffect{
			Type:     "starpass",
			TargetID: req.UserID,
		})
		return result, nil
	}

	if na.ctx.ProtectedIDs[targetID] {
		return result, nil
	}
	if p := na.ctx.Players[targetID]; p != nil && p.TrueRole == "soldier" && !na.ctx.PoisonedIDs[targetID] {
		return result, nil
	}
	if p := na.ctx.Players[targetID]; p != nil && p.TrueRole == "mayor" && !na.ctx.PoisonedIDs[targetID] {
		bounceTarget, shouldBounce := na.decideMayorBounce(targetID)
		if shouldBounce && bounceTarget != "" {
			result.Effects = append(result.Effects, AbilityEffect{
				Type:     "kill",
				TargetID: bounceTarget,
			})
			return result, nil
		}
	}

	result.Effects = append(result.Effects, AbilityEffect{
		Type:     "kill",
		TargetID: targetID,
	})
	return result, nil
}

// === STORYTELLER JUDGE & MISREGISTRATION HELPERS ===

func (na *NightAgent) askMalfunctionJudge(
	req AbilityRequest,
	trueSummary string,
	candidateUserIDs []string,
	allowedRoleIDs []string,
	minCount, maxCount int,
) *MalfunctionInfoDecision {
	if na.ctx == nil || na.ctx.Judge == nil {
		return nil
	}
	actorSeat := 0
	if p := na.ctx.Players[req.UserID]; p != nil {
		actorSeat = p.SeatNumber
	}
	dec, err := na.ctx.Judge.JudgeMalfunctioningInfo(na.judgeContext(), MalfunctionInfoRequest{
		Board:            BuildBoardSnapshot(na.ctx),
		ActorUserID:      req.UserID,
		ActorSeat:        actorSeat,
		RoleID:           req.RoleID,
		IsPoisoned:       na.ctx.PoisonedIDs[req.UserID],
		IsDrunk:          req.UserID == na.ctx.DrunkID,
		TargetIDs:        req.TargetIDs,
		TrueSummary:      trueSummary,
		CandidateUserIDs: candidateUserIDs,
		AllowedRoleIDs:   allowedRoleIDs,
		MinCount:         minCount,
		MaxCount:         maxCount,
	})
	if err != nil {
		slog.Warn("ai.judge: malfunctioning info fallback to rule", "role", req.RoleID, "err", err)
		return nil
	}
	return dec
}

// registersAsEvilFor checks whether userID registers as evil to a specific observer ability.
func (na *NightAgent) registersAsEvilFor(userID, observerUserID, observerRole string) bool {
	p := na.ctx.Players[userID]
	if p == nil {
		return false
	}
	if p.TrueRole == "spy" {
		if na.ctx.PoisonedIDs[userID] {
			return true
		}
		return !na.spyRegistersAsGood(userID, observerUserID, observerRole)
	}
	if p.Team == TeamEvil {
		return true
	}
	if p.TrueRole == "recluse" && !na.ctx.PoisonedIDs[userID] {
		if na.ctx.Judge != nil {
			dec, err := na.ctx.Judge.JudgeMisregistration(na.judgeContext(), MisregistrationRequest{
				Board:            BuildBoardSnapshot(na.ctx),
				SubjectUserID:    userID,
				SubjectSeat:      p.SeatNumber,
				SubjectRole:      "recluse",
				ObserverUserID:   observerUserID,
				ObserverRole:     observerRole,
				NeedSpecificRole: false,
			})
			if err == nil && dec != nil {
				na.recordDecision(JudgeRecord{
					Kind:        "recluse_misregister",
					UserID:      observerUserID,
					Role:        observerRole,
					Targets:     userID,
					TrueResult:  "recluse(good)",
					GivenResult: formatBool(dec.ShouldMisregister, "register_evil", "register_good"),
					Reasoning:   dec.Reasoning,
				})
				return dec.ShouldMisregister
			}
		}
		return na.ctx.RecluseRegisterEvil
	}
	return false
}

func (na *NightAgent) spyRegistersAsGood(spyUserID, observerUserID, observerRole string) bool {
	p := na.ctx.Players[spyUserID]
	if p == nil || na.ctx.PoisonedIDs[spyUserID] {
		return false
	}
	if na.ctx.Judge != nil {
		dec, err := na.ctx.Judge.JudgeMisregistration(na.judgeContext(), MisregistrationRequest{
			Board:            BuildBoardSnapshot(na.ctx),
			SubjectUserID:    spyUserID,
			SubjectSeat:      p.SeatNumber,
			SubjectRole:      "spy",
			ObserverUserID:   observerUserID,
			ObserverRole:     observerRole,
			NeedSpecificRole: false,
		})
		if err == nil && dec != nil {
			na.recordDecision(JudgeRecord{
				Kind:        "spy_misregister",
				UserID:      observerUserID,
				Role:        observerRole,
				Targets:     spyUserID,
				TrueResult:  "spy(evil)",
				GivenResult: formatBool(dec.ShouldMisregister, "register_good", "register_evil"),
				Reasoning:   dec.Reasoning,
			})
			return dec.ShouldMisregister
		}
	}
	return true
}

func (na *NightAgent) resolveSpyRoleForObserver(spyUserID, observerUserID, observerRole string, desiredType RoleType) string {
	p := na.ctx.Players[spyUserID]
	if p == nil || na.ctx.PoisonedIDs[spyUserID] {
		return ""
	}
	allowed := na.editionRoleIDsByType(desiredType, observerRole)
	if na.ctx.Judge != nil && len(allowed) > 0 {
		dec, err := na.ctx.Judge.JudgeMisregistration(na.judgeContext(), MisregistrationRequest{
			Board:            BuildBoardSnapshot(na.ctx),
			SubjectUserID:    spyUserID,
			SubjectSeat:      p.SeatNumber,
			SubjectRole:      "spy",
			ObserverUserID:   observerUserID,
			ObserverRole:     observerRole,
			NeedSpecificRole: true,
			AllowedRoleIDs:   allowed,
		})
		if err == nil && dec != nil {
			na.recordDecision(JudgeRecord{
				Kind:        "spy_misregister",
				UserID:      observerUserID,
				Role:        observerRole,
				Targets:     spyUserID,
				TrueResult:  "spy",
				GivenResult: formatBool(dec.ShouldMisregister, dec.ApparentRoleID, "no_misregister"),
				Reasoning:   dec.Reasoning,
			})
			if dec.ShouldMisregister {
				return dec.ApparentRoleID
			}
			return ""
		}
	}
	if p.SpyApparentRole != "" {
		if r := GetRoleByID(p.SpyApparentRole); r != nil && r.Type == desiredType {
			return p.SpyApparentRole
		}
	}
	return ""
}

func (na *NightAgent) recluseMinionRole(recluseID, observerUserID, observerRole string, inPlayMinions []string) string {
	p := na.ctx.Players[recluseID]
	if p == nil || na.ctx.PoisonedIDs[recluseID] {
		return ""
	}
	allowed := na.editionRoleIDsByType(RoleMinion)
	if na.ctx.Judge != nil && len(allowed) > 0 {
		dec, err := na.ctx.Judge.JudgeMisregistration(na.judgeContext(), MisregistrationRequest{
			Board:            BuildBoardSnapshot(na.ctx),
			SubjectUserID:    recluseID,
			SubjectSeat:      p.SeatNumber,
			SubjectRole:      "recluse",
			ObserverUserID:   observerUserID,
			ObserverRole:     observerRole,
			NeedSpecificRole: true,
			AllowedRoleIDs:   allowed,
		})
		if err == nil && dec != nil {
			na.recordDecision(JudgeRecord{
				Kind:        "recluse_misregister",
				UserID:      observerUserID,
				Role:        observerRole,
				Targets:     recluseID,
				TrueResult:  "recluse",
				GivenResult: formatBool(dec.ShouldMisregister, dec.ApparentRoleID, "no_misregister"),
				Reasoning:   dec.Reasoning,
			})
			if dec.ShouldMisregister {
				return dec.ApparentRoleID
			}
			return ""
		}
	}
	if !na.ctx.RecluseRegisterEvil {
		return ""
	}
	if len(inPlayMinions) > 0 {
		return inPlayMinions[pickRandomIndex(len(inPlayMinions))]
	}
	if len(allowed) > 0 {
		return allowed[pickRandomIndex(len(allowed))]
	}
	return ""
}

func (na *NightAgent) recluseRegistersAsDemon(recluseID, observerUserID string) bool {
	p := na.ctx.Players[recluseID]
	if p == nil || na.ctx.PoisonedIDs[recluseID] {
		return false
	}
	if na.ctx.Judge != nil {
		dec, err := na.ctx.Judge.JudgeMisregistration(na.judgeContext(), MisregistrationRequest{
			Board:            BuildBoardSnapshot(na.ctx),
			SubjectUserID:    recluseID,
			SubjectSeat:      p.SeatNumber,
			SubjectRole:      "recluse",
			ObserverUserID:   observerUserID,
			ObserverRole:     "fortuneteller",
			NeedSpecificRole: false,
		})
		if err == nil && dec != nil {
			na.recordDecision(JudgeRecord{
				Kind:        "recluse_misregister",
				UserID:      observerUserID,
				Role:        "fortuneteller",
				Targets:     recluseID,
				TrueResult:  "recluse",
				GivenResult: formatBool(dec.ShouldMisregister, "register_demon", "register_good"),
				Reasoning:   dec.Reasoning,
			})
			return dec.ShouldMisregister
		}
	}
	return na.ctx.RecluseRegisterEvil
}

// resolveApparentCharacterForObserver resolves what exact character role Undertaker/Ravenkeeper sees,
// handling unpoisoned Recluse (evil roles) and unpoisoned Spy (good roles).
func (na *NightAgent) resolveApparentCharacterForObserver(subjectID, observerUserID, observerRole string) string {
	p := na.ctx.Players[subjectID]
	if p == nil {
		return ""
	}

	if p.TrueRole == "recluse" && !na.ctx.PoisonedIDs[subjectID] {
		evilRoles := append(na.editionRoleIDsByType(RoleMinion), na.editionRoleIDsByType(RoleDemon)...)
		if na.ctx.Judge != nil {
			dec, err := na.ctx.Judge.JudgeMisregistration(na.judgeContext(), MisregistrationRequest{
				Board:            BuildBoardSnapshot(na.ctx),
				SubjectUserID:    subjectID,
				SubjectSeat:      p.SeatNumber,
				SubjectRole:      "recluse",
				ObserverUserID:   observerUserID,
				ObserverRole:     observerRole,
				NeedSpecificRole: true,
				AllowedRoleIDs:   evilRoles,
			})
			if err == nil && dec != nil {
				na.recordDecision(JudgeRecord{
					Kind:        "recluse_misregister",
					UserID:      observerUserID,
					Role:        observerRole,
					Targets:     subjectID,
					TrueResult:  "recluse",
					GivenResult: formatBool(dec.ShouldMisregister, dec.ApparentRoleID, "recluse"),
					Reasoning:   dec.Reasoning,
				})
				if dec.ShouldMisregister && dec.ApparentRoleID != "" {
					return dec.ApparentRoleID
				}
				return "recluse"
			}
		}
		if na.ctx.RecluseRegisterEvil && len(evilRoles) > 0 {
			return evilRoles[pickRandomIndex(len(evilRoles))]
		}
		return "recluse"
	}

	if p.TrueRole == "spy" && !na.ctx.PoisonedIDs[subjectID] {
		goodRoles := append(na.editionRoleIDsByType(RoleTownsfolk), na.editionRoleIDsByType(RoleOutsider)...)
		if na.ctx.Judge != nil {
			dec, err := na.ctx.Judge.JudgeMisregistration(na.judgeContext(), MisregistrationRequest{
				Board:            BuildBoardSnapshot(na.ctx),
				SubjectUserID:    subjectID,
				SubjectSeat:      p.SeatNumber,
				SubjectRole:      "spy",
				ObserverUserID:   observerUserID,
				ObserverRole:     observerRole,
				NeedSpecificRole: true,
				AllowedRoleIDs:   goodRoles,
			})
			if err == nil && dec != nil {
				na.recordDecision(JudgeRecord{
					Kind:        "spy_misregister",
					UserID:      observerUserID,
					Role:        observerRole,
					Targets:     subjectID,
					TrueResult:  "spy",
					GivenResult: formatBool(dec.ShouldMisregister, dec.ApparentRoleID, "spy"),
					Reasoning:   dec.Reasoning,
				})
				if dec.ShouldMisregister && dec.ApparentRoleID != "" {
					return dec.ApparentRoleID
				}
				return "spy"
			}
		}
		if p.SpyApparentRole != "" {
			return p.SpyApparentRole
		}
	}

	return p.TrueRole
}

func (na *NightAgent) decideMayorBounce(mayorID string) (string, bool) {
	candidates := na.findMayorBounceCandidates(mayorID)
	if len(candidates) == 0 {
		return "", false
	}
	if na.ctx.Judge != nil {
		dec, err := na.ctx.Judge.JudgeMayorBounce(na.judgeContext(), MayorBounceRequest{
			Board:              BuildBoardSnapshot(na.ctx),
			MayorUserID:        mayorID,
			DemonUserID:        na.ctx.DemonID,
			CandidateTargetIDs: candidates,
		})
		if err == nil && dec != nil {
			na.recordDecision(JudgeRecord{
				Kind:        "mayor_bounce",
				UserID:      mayorID,
				Role:        "mayor",
				Targets:     dec.BounceTargetID,
				TrueResult:  "imp_targeted_mayor",
				GivenResult: formatBool(dec.ShouldBounce, "bounce:"+dec.BounceTargetID, "mayor_dies"),
				Reasoning:   dec.Reasoning,
			})
			return dec.BounceTargetID, dec.ShouldBounce
		}
	}
	return candidates[pickRandomIndex(len(candidates))], true
}

// findMayorBounceCandidates returns alive non-demon, non-mayor candidates (preferring unprotected non-soldiers).
func (na *NightAgent) findMayorBounceCandidates(mayorID string) []string {
	var preferred, fallback []string
	for _, uid := range na.getAliveOtherPlayerIDs(mayorID) {
		if uid == na.ctx.DemonID {
			continue
		}
		p := na.ctx.Players[uid]
		if p == nil || !p.IsAlive {
			continue
		}
		fallback = append(fallback, uid)
		isProtected := na.ctx.ProtectedIDs[uid]
		isImmuneSoldier := p.TrueRole == "soldier" && !na.ctx.PoisonedIDs[uid]
		if !isProtected && !isImmuneSoldier {
			preferred = append(preferred, uid)
		}
	}
	if len(preferred) > 0 {
		return preferred
	}
	return fallback
}

// === HELPER FUNCTIONS ===

func (na *NightAgent) getPlayerName(userID string) string {
	if p := na.ctx.Players[userID]; p != nil {
		return fmt.Sprintf("玩家%d", p.SeatNumber)
	}
	return "未知玩家"
}

func (na *NightAgent) getAliveOtherPlayerIDs(excludeUserID string) []string {
	ids := make([]string, 0, len(na.ctx.Players))
	for uid, p := range na.ctx.Players {
		if uid == excludeUserID || !p.IsAlive {
			continue
		}
		ids = append(ids, uid)
	}
	sort.Slice(ids, func(i, j int) bool {
		return na.ctx.Players[ids[i]].SeatNumber < na.ctx.Players[ids[j]].SeatNumber
	})
	return ids
}

func (na *NightAgent) buildFalsePairInfo(excludeUserID string, roleType RoleType, excludedRoles ...string) ([]string, string, bool) {
	players := na.getAliveOtherPlayerIDs(excludeUserID)
	if len(players) < 2 {
		return nil, "", false
	}

	fakeRole := na.getPlausibleRoleByType(roleType, excludedRoles...)
	if fakeRole == "" {
		return nil, "", false
	}

	pool := make([]string, 0, len(players))
	for _, uid := range players {
		if na.ctx.Players[uid].TrueRole == fakeRole {
			continue
		}
		pool = append(pool, uid)
	}
	if len(pool) < 2 {
		pool = append([]string{}, players...)
	}

	// Shuffle candidate pool so fake pairs don't always pick the lowest two seats
	for i := len(pool) - 1; i > 0; i-- {
		j := pickRandomIndex(i + 1)
		pool[i], pool[j] = pool[j], pool[i]
	}
	return []string{pool[0], pool[1]}, fakeRole, true
}

func (na *NightAgent) getPlausibleRoleByType(roleType RoleType, excludedRoles ...string) string {
	excluded := make(map[string]struct{}, len(excludedRoles))
	for _, roleID := range excludedRoles {
		if roleID != "" {
			excluded[roleID] = struct{}{}
		}
	}

	poolRoles := GetRolesByEditionAndType(na.ctx.Edition, roleType)
	if len(poolRoles) == 0 {
		poolRoles = GetRolesByType(roleType)
	}

	var outOfPlay, fallback []string
	for _, role := range poolRoles {
		if _, skip := excluded[role.ID]; skip {
			continue
		}
		fallback = append(fallback, role.ID)
		if !na.isRoleInPlay(role.ID) {
			outOfPlay = append(outOfPlay, role.ID)
		}
	}
	if len(outOfPlay) > 0 {
		return outOfPlay[pickRandomIndex(len(outOfPlay))]
	}
	if len(fallback) > 0 {
		return fallback[pickRandomIndex(len(fallback))]
	}
	return ""
}

func (na *NightAgent) isRoleInPlay(roleID string) bool {
	for _, p := range na.ctx.Players {
		if p.TrueRole == roleID {
			return true
		}
	}
	return false
}

func (na *NightAgent) getRandomRoleExcluding(excludeRoleID string) string {
	var candidates []string
	for _, r := range GetRolesByEdition(na.ctx.Edition) {
		if r.ID != excludeRoleID {
			candidates = append(candidates, r.ID)
		}
	}
	if len(candidates) > 0 {
		return candidates[pickRandomIndex(len(candidates))]
	}
	return "washerwoman"
}

// isValidFalsePairDecision verifies that an AI Judge pair decision (Washerwoman/Librarian/Investigator)
// selects 2 distinct valid candidate players (excluding actor), an allowed role, and NEVER collides with truth.
func (na *NightAgent) isValidFalsePairDecision(actorID string, playerIDs []string, roleID string, candidates, allowedRoles []string) bool {
	if len(playerIDs) != 2 || playerIDs[0] == playerIDs[1] || roleID == "" {
		return false
	}
	if playerIDs[0] == actorID || playerIDs[1] == actorID {
		return false
	}
	if !containsString(candidates, playerIDs[0]) || !containsString(candidates, playerIDs[1]) {
		return false
	}
	if !containsString(allowedRoles, roleID) {
		return false
	}
	for _, uid := range playerIDs {
		if p := na.ctx.Players[uid]; p == nil || p.TrueRole == roleID {
			return false
		}
	}
	return true
}

// pickFalseEmpathCount chooses a plausible non-equal evil neighbor count in [0,2] without deterministic +1%3 bias.
// When evilCount == 1 and an alive neighbor is the Demon, biases toward 0 (75%) so poisoning can clear the Demon.
func (na *NightAgent) pickFalseEmpathCount(evilCount int, leftUID, rightUID string) int {
	switch evilCount {
	case 0:
		if pickRandomIndex(10) < 7 {
			return 1
		}
		return 2
	case 1:
		adjacentToDemon := na.ctx.DemonID != "" && (leftUID == na.ctx.DemonID || rightUID == na.ctx.DemonID)
		if adjacentToDemon {
			if pickRandomIndex(4) < 3 {
				return 0
			}
			return 2
		}
		if pickRandomIndex(2) == 0 {
			return 0
		}
		return 2
	default: // 2
		if pickRandomIndex(2) == 0 {
			return 0
		}
		return 1
	}
}

// pickFalseChefCount chooses a plausible non-equal adjacent evil pair count in [0, maxPairs].
func (na *NightAgent) pickFalseChefCount(evilPairs, maxPairs int) int {
	if evilPairs <= 0 {
		if maxPairs >= 2 && pickRandomIndex(5) == 0 {
			return 2
		}
		return 1
	}
	cands := []int{evilPairs - 1}
	if evilPairs+1 <= maxPairs && (evilPairs+1 <= 2 || evilPairs >= 2) {
		cands = append(cands, evilPairs+1)
	}
	return cands[pickRandomIndex(len(cands))]
}

func (na *NightAgent) editionRoleIDsByType(roleType RoleType, exclude ...string) []string {
	skip := make(map[string]bool, len(exclude))
	for _, id := range exclude {
		if id != "" {
			skip[id] = true
		}
	}
	roles := GetRolesByEditionAndType(na.ctx.Edition, roleType)
	if len(roles) == 0 {
		roles = GetRolesByType(roleType)
	}
	var ids []string
	for _, r := range roles {
		if !skip[r.ID] {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

func (na *NightAgent) editionRoleIDsExcluding(exclude ...string) []string {
	skip := make(map[string]bool, len(exclude))
	for _, id := range exclude {
		if id != "" {
			skip[id] = true
		}
	}
	roles := GetRolesByEdition(na.ctx.Edition)
	ids := make([]string, 0, len(roles))
	for _, r := range roles {
		if !skip[r.ID] {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

func containsString(items []string, target string) bool {
	for _, s := range items {
		if s == target {
			return true
		}
	}
	return false
}

func roleIDsByType(roleType RoleType, exclude ...string) []string {
	skip := make(map[string]bool, len(exclude))
	for _, id := range exclude {
		if id != "" {
			skip[id] = true
		}
	}
	var ids []string
	for _, r := range GetRolesByType(roleType) {
		if !skip[r.ID] {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

func pickRandomIndex(n int) int {
	if n <= 1 {
		return 0
	}
	idx, err := randInt(n)
	if err != nil {
		return 0
	}
	return idx
}

func pickRandomOther(ids []string, exclude string) string {
	var pool []string
	for _, id := range ids {
		if id != exclude {
			pool = append(pool, id)
		}
	}
	if len(pool) == 0 {
		return ""
	}
	return pool[pickRandomIndex(len(pool))]
}

func shufflePair(a, b string) []string {
	if pickRandomIndex(2) == 1 {
		return []string{b, a}
	}
	return []string{a, b}
}

func getRoleDisplayName(roleID string) string {
	role := GetRoleByID(roleID)
	if role != nil {
		if role.NameCN != "" {
			return role.NameCN
		}
		if role.Name != "" {
			return role.Name
		}
	}
	return roleID
}

func formatBool(b bool, trueStr, falseStr string) string {
	if b {
		return trueStr
	}
	return falseStr
}
