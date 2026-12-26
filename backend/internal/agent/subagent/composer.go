// AI 角色组合器：根据玩家人数和版本智能选配角色
//
// [IN]  internal/agent/llm（LLM 路由）
// [IN]  internal/game（角色定义与分配规则）
// [OUT] room（游戏启动时调用）
// [POS] 通过 AI 分析为每局生成平衡且有趣的角色组合
package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

const composerSystemPrompt = `You are a Blood on the Clocktower Storyteller creating a balanced and fun game setup.

Your task: choose which specific roles to include in the game.

RULES:
- You must pick EXACTLY the total player count and match the role-type counts
- All role IDs must come from the available list for this edition
- No duplicate roles
- If you include "baron" (minion), you MUST add +2 Outsiders and subtract -2 Townsfolk from the base counts (capped at available Outsiders)
- If you include "godfather" (minion in Bad Moon Rising), you MUST adjust Outsiders by either -1 or +1 (and adjust Townsfolk accordingly so total equals player count)
- If you include "fanggu" (demon in Sects & Violets), you MUST add +1 Outsider (-1 Townsfolk); if you include "vigormortis" (demon in Sects & Violets), you MUST subtract -1 Outsider (+1 Townsfolk, min 0 Outsiders)

DESIGN GOALS:
1. Balance: mix information-gathering and active roles for Good team
2. Interaction: create interesting combos (e.g. Poisoner+Empath, Drunk+Washerwoman, Spy+Chef)
3. Variety: avoid always picking the same "strongest" roles
4. Fun: include at least one unusual or underused role for surprise

Respond with ONLY a JSON object, no explanation:
{"roles": ["role_id_1", "role_id_2", ...], "reasoning": "brief explanation"}

【语言要求】reasoning 等说明性文字必须使用简体中文；roles 里的 role_id 与 JSON 字段名必须保持英文原文，禁止翻译。`

// AIComposer uses LLM to compose game roles.
type AIComposer struct {
	router *llm.Router
}

// NewAIComposer creates a new AI-powered composer.
func NewAIComposer(router *llm.Router) *AIComposer {
	return &AIComposer{router: router}
}

// ComposeRoles asks the LLM to compose a balanced role set for the requested edition.
func (c *AIComposer) ComposeRoles(ctx context.Context, req game.ComposeRequest) (*game.ComposeResult, error) {
	dist := game.GetDistribution(req.PlayerCount)
	if dist == nil {
		return nil, fmt.Errorf("subagent.AIComposer: no distribution for %d players", req.PlayerCount)
	}
	edition, err := game.NormalizeEdition(req.Edition)
	if err != nil {
		edition = game.EditionTroubleBrewing
	}

	userMsg := buildComposePromptForEdition(edition, req.PlayerCount, dist)
	response, err := c.router.SimpleChat(ctx, llm.TaskReasoning, composerSystemPrompt, userMsg)
	if err != nil {
		return nil, fmt.Errorf("subagent.AIComposer: llm call failed: %w", err)
	}

	return parseComposeResponseForEdition(response, edition, req.PlayerCount)
}

func buildComposePromptForEdition(edition game.Edition, playerCount int, dist *game.PlayerDistribution) string {
	spec := game.GetEditionSpec(edition)
	var sb strings.Builder
	fmt.Fprintf(&sb, "Game: %d players (%s / %s edition)\n", playerCount, spec.Name, spec.NameCN)
	fmt.Fprintf(&sb, "Required base counts: %d Townsfolk, %d Outsiders, %d Minions, %d Demon\n\n",
		dist.Townsfolk, dist.Outsiders, dist.Minions, dist.Demons)

	sb.WriteString("Available Townsfolk: ")
	writeRoleList(&sb, game.GetRolesByEditionAndType(edition, game.RoleTownsfolk))

	sb.WriteString("\nAvailable Outsiders: ")
	writeRoleList(&sb, game.GetRolesByEditionAndType(edition, game.RoleOutsider))

	sb.WriteString("\nAvailable Minions: ")
	writeRoleList(&sb, game.GetRolesByEditionAndType(edition, game.RoleMinion))

	sb.WriteString("\nAvailable Demons: ")
	writeRoleList(&sb, game.GetRolesByEditionAndType(edition, game.RoleDemon))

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
	if dist != nil {
		maxOutsiders := len(game.GetRolesByEditionAndType(edition, game.RoleOutsider))
		minO, maxO := dist.Outsiders, dist.Outsiders
		if hasBaron {
			minO += 2
			maxO += 2
		}
		if hasGodfather {
			minO--
			maxO++
		}
		if hasFangGu {
			minO++
			maxO++
		}
		if hasVigormortis {
			minO--
			maxO--
		}
		if minO < 0 {
			minO = 0
		}
		if maxO > maxOutsiders {
			maxO = maxOutsiders
		}
		if minO > maxO {
			minO = maxO
		}
		validOutsiders := counts[game.RoleOutsider] >= minO && counts[game.RoleOutsider] <= maxO
		// For Godfather, outsiders cannot stay identical to base unless forced by bounds
		if hasGodfather && dist.Outsiders > 0 && dist.Outsiders < maxOutsiders && counts[game.RoleOutsider] == dist.Outsiders {
			validOutsiders = false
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

// extractJSON finds the first JSON object in a string.
func extractJSON(s string) string {
	start := strings.Index(s, "{")
	if start < 0 {
		return s
	}
	end := strings.LastIndex(s, "}")
	if end < start {
		return s
	}
	return s[start : end+1]
}
