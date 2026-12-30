// AI 角色组合器：根据玩家人数和版本智能选配角色
//
// [IN]  internal/agent/llm（LLM 路由）
// [IN]  internal/game（角色定义与分配规则）
// [OUT] room（游戏启动时调用）
// [POS] 通过 AI 分析为每局生成平衡、有趣且多样的角色组合（含轮换锚点与近期角色去重）
package subagent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

const maxComposerHistory = 3

const composerSystemPrompt = `You are a Blood on the Clocktower Storyteller creating a balanced, varied, and fun game setup.

Your task: choose which specific roles to include in the game.

RULES:
- You must pick EXACTLY the total player count and match the role-type counts
- All role IDs must come from the available list for this edition
- No duplicate roles
- If REQUIRED ANCHOR ROLES are given in the prompt, you MUST include ALL of them in your "roles" list and build the rest of the setup around them
- If you include "baron" (minion), you MUST add +2 Outsiders and subtract -2 Townsfolk from the base counts (capped at available Outsiders)
- If you include "godfather" (minion in Bad Moon Rising), you MUST adjust Outsiders by either -1 or +1 (and adjust Townsfolk accordingly so total equals player count)
- If you include "fanggu" (demon in Sects & Violets), you MUST add +1 Outsider (-1 Townsfolk); if you include "vigormortis" (demon in Sects & Violets), you MUST subtract -1 Outsider (+1 Townsfolk, min 0 Outsiders)

DESIGN GOALS:
1. Balance: mix different kinds of Good roles (first-night info, recurring info, death/execution info, and active/protective roles) around the required anchor roles
2. Synergy: craft interesting cross-role interactions tailored to the chosen Minion/Demon and Outsiders
3. Freshness: strongly avoid repeating roles listed under "Recently played roles" when choosing the remaining slots, so every game feels distinct
4. Variety: do not fall back to the same default roles every game

Respond with ONLY a JSON object, no explanation:
{"roles": ["role_id_1", "role_id_2", ...], "reasoning": "brief explanation"}

【语言要求】reasoning 等说明性文字必须使用简体中文；roles 里的 role_id 与 JSON 字段名必须保持英文原文，禁止翻译。`

// AIComposer uses LLM to compose game roles with diversity anchors and cross-match rotation memory.
type AIComposer struct {
	router          *llm.Router
	mu              sync.Mutex
	recentByEdition map[game.Edition][][]string
}

// NewAIComposer creates a new AI-powered composer.
func NewAIComposer(router *llm.Router) *AIComposer {
	return &AIComposer{
		router:          router,
		recentByEdition: make(map[game.Edition][][]string),
	}
}

// ComposeRoles asks the LLM to compose a balanced, diverse role set for the requested edition.
func (c *AIComposer) ComposeRoles(ctx context.Context, req game.ComposeRequest) (*game.ComposeResult, error) {
	dist := game.GetDistribution(req.PlayerCount)
	if dist == nil {
		return nil, fmt.Errorf("subagent.AIComposer: no distribution for %d players", req.PlayerCount)
	}
	edition, err := game.NormalizeEdition(req.Edition)
	if err != nil {
		edition = game.EditionTroubleBrewing
	}

	recentCounts, lastGame := c.snapshotRecentHistory(edition, req.RecentRoles)
	anchors := pickComposeAnchors(edition, req.PlayerCount, dist, recentCounts, lastGame)
	avoidList := buildAvoidList(recentCounts, anchors)

	userMsg := buildComposePromptForEdition(edition, req.PlayerCount, dist, anchors, avoidList)
	response, err := c.router.SimpleChat(ctx, llm.TaskReasoning, composerSystemPrompt, userMsg)
	if err != nil {
		return nil, fmt.Errorf("subagent.AIComposer: llm call failed: %w", err)
	}

	res, err := parseComposeResponseWithAnchors(response, edition, req.PlayerCount, anchors)
	if err != nil {
		return nil, err
	}

	c.recordRecentHistory(edition, res.Roles)
	return res, nil
}

func (c *AIComposer) snapshotRecentHistory(edition game.Edition, extraRecent []string) (map[string]int, map[string]bool) {
	counts := make(map[string]int)
	lastGame := make(map[string]bool)

	c.mu.Lock()
	history := c.recentByEdition[edition]
	for idx, matchRoles := range history {
		isLast := idx == len(history)-1
		for _, rid := range matchRoles {
			counts[rid]++
			if isLast {
				lastGame[rid] = true
			}
		}
	}
	c.mu.Unlock()

	for _, rid := range extraRecent {
		if rid != "" {
			counts[rid]++
			lastGame[rid] = true
		}
	}
	return counts, lastGame
}

func (c *AIComposer) recordRecentHistory(edition game.Edition, roles []string) {
	cp := append([]string(nil), roles...)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.recentByEdition == nil {
		c.recentByEdition = make(map[game.Edition][][]string)
	}
	h := append(c.recentByEdition[edition], cp)
	if len(h) > maxComposerHistory {
		h = h[len(h)-maxComposerHistory:]
	}
	c.recentByEdition[edition] = h
}

// pickComposeAnchors picks guaranteed-feasible spotlight roles from least-recently-used pools so the LLM
// never collapses onto the same modal board across consecutive matches.
func pickComposeAnchors(
	edition game.Edition,
	playerCount int,
	dist *game.PlayerDistribution,
	recentCounts map[string]int,
	lastGame map[string]bool,
) []string {
	townsfolk := game.GetRolesByEditionAndType(edition, game.RoleTownsfolk)
	outsiders := game.GetRolesByEditionAndType(edition, game.RoleOutsider)
	minions := game.GetRolesByEditionAndType(edition, game.RoleMinion)
	demons := game.GetRolesByEditionAndType(edition, game.RoleDemon)
	maxOutsiders := len(outsiders)

	var anchors []string
	used := make(map[string]bool)

	// 1. Demon anchor (when edition has multiple Demons)
	demonAnchor := ""
	if dist.Demons >= 1 && len(demons) > 1 {
		demonAnchor = pickLeastRecentlyUsedRole(demons, recentCounts, lastGame, used)
		if demonAnchor != "" {
			anchors = append(anchors, demonAnchor)
			used[demonAnchor] = true
		}
	}

	// 2. Minion anchor (rotates Poisoner / Baron / Spy / Scarlet Woman etc.)
	minionAnchor := ""
	if dist.Minions >= 1 && len(minions) > 1 {
		minionAnchor = pickLeastRecentlyUsedRole(minions, recentCounts, lastGame, used)
		if minionAnchor != "" {
			anchors = append(anchors, minionAnchor)
			used[minionAnchor] = true
		}
	}

	// 3. Outsider anchor (only when mathematically guaranteed >= 1 Outsider slot exists)
	minPossibleOutsiders := dist.Outsiders
	if minionAnchor == "baron" {
		minPossibleOutsiders += 2
	}
	if demonAnchor == "fanggu" {
		minPossibleOutsiders++
	}
	if minionAnchor == "godfather" {
		minPossibleOutsiders--
	}
	if demonAnchor == "vigormortis" {
		minPossibleOutsiders--
	}
	if minPossibleOutsiders > maxOutsiders {
		minPossibleOutsiders = maxOutsiders
	}
	// If multiple minions are in play and Godfather exists in the script, another minion might subtract 1 Outsider
	safeOutsiderAnchor := minPossibleOutsiders >= 1 && (dist.Minions == 1 || !rolesContainID(minions, "godfather") || minPossibleOutsiders >= 2)
	if safeOutsiderAnchor && len(outsiders) > 0 {
		outAnchor := pickLeastRecentlyUsedRole(outsiders, recentCounts, lastGame, used)
		if outAnchor != "" {
			anchors = append(anchors, outAnchor)
			used[outAnchor] = true
		}
	}

	// 4. Townsfolk anchor(s): 1 when tight (e.g. 5-6p with Baron), 2 when >= 3 Townsfolk slots are guaranteed
	maxPossibleOutsiders := dist.Outsiders
	if minionAnchor == "baron" || (dist.Minions > 1 && rolesContainID(minions, "baron")) {
		maxPossibleOutsiders += 2
	}
	if minionAnchor == "godfather" || (dist.Minions > 1 && rolesContainID(minions, "godfather")) {
		maxPossibleOutsiders++
	}
	if demonAnchor == "fanggu" {
		maxPossibleOutsiders++
	}
	if maxPossibleOutsiders > maxOutsiders {
		maxPossibleOutsiders = maxOutsiders
	}
	minTownsfolk := playerCount - dist.Demons - dist.Minions - maxPossibleOutsiders
	numTownsfolkAnchors := 0
	if minTownsfolk >= 3 {
		numTownsfolkAnchors = 2
	} else if minTownsfolk >= 1 {
		numTownsfolkAnchors = 1
	}
	for i := 0; i < numTownsfolkAnchors && len(townsfolk) > 0; i++ {
		tfAnchor := pickLeastRecentlyUsedRole(townsfolk, recentCounts, lastGame, used)
		if tfAnchor != "" {
			anchors = append(anchors, tfAnchor)
			used[tfAnchor] = true
		}
	}

	return anchors
}

func pickLeastRecentlyUsedRole(roles []game.Role, recentCounts map[string]int, lastGame map[string]bool, exclude map[string]bool) string {
	var freshPool, fallbackPool []string
	minFresh := -1
	minFallback := -1

	for _, r := range roles {
		if exclude[r.ID] {
			continue
		}
		cnt := recentCounts[r.ID]
		if !lastGame[r.ID] {
			if minFresh < 0 || cnt < minFresh {
				minFresh = cnt
				freshPool = []string{r.ID}
			} else if cnt == minFresh {
				freshPool = append(freshPool, r.ID)
			}
		}
		if minFallback < 0 || cnt < minFallback {
			minFallback = cnt
			fallbackPool = []string{r.ID}
		} else if cnt == minFallback {
			fallbackPool = append(fallbackPool, r.ID)
		}
	}

	pool := freshPool
	if len(pool) == 0 {
		pool = fallbackPool
	}
	if len(pool) == 0 {
		return ""
	}
	return pool[composerRandInt(len(pool))]
}

func buildAvoidList(recentCounts map[string]int, anchors []string) []string {
	anchorSet := toSet(anchors)
	var avoid []string
	for rid, cnt := range recentCounts {
		if cnt > 0 && !anchorSet[rid] {
			avoid = append(avoid, rid)
		}
	}
	sort.Strings(avoid)
	return avoid
}

func rolesContainID(roles []game.Role, id string) bool {
	for _, r := range roles {
		if r.ID == id {
			return true
		}
	}
	return false
}

func shuffleRolesCopy(roles []game.Role) []game.Role {
	cp := append([]game.Role(nil), roles...)
	for i := len(cp) - 1; i > 0; i-- {
		j := composerRandInt(i + 1)
		cp[i], cp[j] = cp[j], cp[i]
	}
	return cp
}

func composerRandInt(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

func buildComposePromptForEdition(
	edition game.Edition,
	playerCount int,
	dist *game.PlayerDistribution,
	anchors []string,
	avoidRoles []string,
) string {
	spec := game.GetEditionSpec(edition)
	var sb strings.Builder
	fmt.Fprintf(&sb, "Game: %d players (%s / %s edition)\n", playerCount, spec.Name, spec.NameCN)
	fmt.Fprintf(&sb, "Required base counts: %d Townsfolk, %d Outsiders, %d Minions, %d Demon\n",
		dist.Townsfolk, dist.Outsiders, dist.Minions, dist.Demons)
	if len(anchors) > 0 {
		fmt.Fprintf(&sb, "REQUIRED ANCHOR ROLES (you MUST include ALL of these in your roles array): %s\n", strings.Join(anchors, ", "))
	}
	if len(avoidRoles) > 0 {
		fmt.Fprintf(&sb, "Recently played roles (strongly prefer OTHER roles for the remaining slots): %s\n", strings.Join(avoidRoles, ", "))
	}
	sb.WriteString("\nAvailable Townsfolk: ")
	writeRoleList(&sb, shuffleRolesCopy(game.GetRolesByEditionAndType(edition, game.RoleTownsfolk)))

	sb.WriteString("\nAvailable Outsiders: ")
	writeRoleList(&sb, shuffleRolesCopy(game.GetRolesByEditionAndType(edition, game.RoleOutsider)))

	sb.WriteString("\nAvailable Minions: ")
	writeRoleList(&sb, shuffleRolesCopy(game.GetRolesByEditionAndType(edition, game.RoleMinion)))

	sb.WriteString("\nAvailable Demons: ")
	writeRoleList(&sb, shuffleRolesCopy(game.GetRolesByEditionAndType(edition, game.RoleDemon)))

	return sb.String()
}

// writeRoleList formats a list of roles with abilities.
func writeRoleList(sb *strings.Builder, roles []game.Role) {
	for i, r := range roles {
		if i > 0 {
			sb.WriteString(", ")
		}
		fmt.Fprintf(sb, "%s (%s)", r.ID, r.Ability)
	}
}

// parseComposeResponse validates TB role compositions (backwards-compatible helper).
func parseComposeResponse(raw string, expectedCount int) (*game.ComposeResult, error) {
	return parseComposeResponseForEdition(raw, game.EditionTroubleBrewing, expectedCount)
}

func parseComposeResponseForEdition(raw string, edition game.Edition, expectedCount int) (*game.ComposeResult, error) {
	return parseComposeResponseWithAnchors(raw, edition, expectedCount, nil)
}

func parseComposeResponseWithAnchors(raw string, edition game.Edition, expectedCount int, requiredAnchors []string) (*game.ComposeResult, error) {
	jsonStr := extractJSON(raw)

	var resp struct {
		Roles     []string `json:"roles"`
		Reasoning string   `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &resp); err != nil {
		return nil, fmt.Errorf("subagent.AIComposer: parse response: %w", err)
	}

	if len(resp.Roles) != expectedCount {
		return nil, fmt.Errorf("subagent.AIComposer: expected %d roles, got %d", expectedCount, len(resp.Roles))
	}

	allowedInEdition := make(map[string]bool)
	for _, r := range game.GetRolesByEdition(edition) {
		allowedInEdition[r.ID] = true
	}

	dist := game.GetDistribution(expectedCount)
	seen := make(map[string]bool, len(resp.Roles))
	counts := map[game.RoleType]int{}
	hasBaron := false
	hasGodfather := false
	hasFangGu := false
	hasVigormortis := false
	for _, id := range resp.Roles {
		role := game.GetRoleByID(id)
		if role == nil || !allowedInEdition[id] {
			return nil, fmt.Errorf("subagent.AIComposer: unknown or out-of-edition role: %s", id)
		}
		if seen[id] {
			return nil, fmt.Errorf("subagent.AIComposer: duplicate role: %s", id)
		}
		seen[id] = true
		counts[role.Type]++
		switch id {
		case "baron":
			hasBaron = true
		case "godfather":
			hasGodfather = true
		case "fanggu":
			hasFangGu = true
		case "vigormortis":
			hasVigormortis = true
		}
	}

	for _, anchor := range requiredAnchors {
		if anchor != "" && !seen[anchor] {
			return nil, fmt.Errorf("subagent.AIComposer: missing required anchor role %q", anchor)
		}
	}

	if dist != nil {
		maxOutsiders := len(game.GetRolesByEditionAndType(edition, game.RoleOutsider))
		clampO := func(v int) int {
			if v < 0 {
				return 0
			}
			if v > maxOutsiders {
				return maxOutsiders
			}
			return v
		}
		baseO := dist.Outsiders
		if hasBaron {
			baseO += 2
		}
		if hasFangGu {
			baseO++
		}
		if hasVigormortis {
			baseO--
		}
		var validOutsiders bool
		if hasGodfather {
			optMinus := clampO(baseO - 1)
			optPlus := clampO(baseO + 1)
			validOutsiders = counts[game.RoleOutsider] == optMinus || counts[game.RoleOutsider] == optPlus
		} else {
			validOutsiders = counts[game.RoleOutsider] == clampO(baseO)
		}
		wantTownsfolk := expectedCount - dist.Demons - dist.Minions - counts[game.RoleOutsider]
		if counts[game.RoleDemon] != dist.Demons ||
			counts[game.RoleMinion] != dist.Minions ||
			!validOutsiders ||
			counts[game.RoleTownsfolk] != wantTownsfolk {
			return nil, fmt.Errorf("subagent.AIComposer: invalid role distribution for %s (got T=%d O=%d M=%d D=%d)",
				edition, counts[game.RoleTownsfolk], counts[game.RoleOutsider], counts[game.RoleMinion], counts[game.RoleDemon])
		}
	}

	return &game.ComposeResult{
		Roles:     resp.Roles,
		Reasoning: resp.Reasoning,
	}, nil
}

// extractJSON strips reasoning <think> blocks and finds the last valid balanced JSON object.
func extractJSON(s string) string {
	// Strip <think>...</think> blocks emitted by reasoning models.
	cleaned := s
	for {
		start := strings.Index(cleaned, "<think>")
		if start < 0 {
			break
		}
		end := strings.Index(cleaned[start:], "</think>")
		if end < 0 {
			cleaned = cleaned[:start]
			break
		}
		cleaned = cleaned[:start] + cleaned[start+end+len("</think>"):]
	}
	// Prefer balanced JSON objects scanning outside quoted strings.
	var best string
	for i := 0; i < len(cleaned); i++ {
		if cleaned[i] != '{' {
			continue
		}
		depth := 0
		inStr := false
		escaped := false
		for j := i; j < len(cleaned); j++ {
			ch := cleaned[j]
			if inStr {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
				} else if ch == '"' {
					inStr = false
				}
				continue
			}
			if ch == '"' {
				inStr = true
			} else if ch == '{' {
				depth++
			} else if ch == '}' {
				depth--
				if depth == 0 {
					cand := cleaned[i : j+1]
					if json.Valid([]byte(cand)) {
						best = cand
					}
					i = j
					break
				}
			}
		}
	}
	if best != "" {
		return best
	}
	start := strings.Index(cleaned, "{")
	if start < 0 {
		return cleaned
	}
	end := strings.LastIndex(cleaned, "}")
	if end < start {
		return cleaned
	}
	return cleaned[start : end+1]
}
