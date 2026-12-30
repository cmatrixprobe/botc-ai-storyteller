// Package subagent 规则子代理，回答游戏规则问题与角色查询
//
// [IN]  internal/agent/llm（LLM 调用）
// [OUT] agent/core（编排器调用）
// [POS] AI 规则裁判角色，解答玩家的规则疑问

package subagent

import (
	"context"
	"fmt"
	"strings"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

const rulesPrompt = `You are the Rules Agent for Blood on the Clocktower.
Provide accurate answers about game rules and mechanics. 回答用简体中文。
Only refer to the public game state provided; never fabricate hidden roles or secret information.

【强制语言要求】所有面向玩家的输出必须使用简体中文（角色名用中文译名）。即使指令是英文，输出也必须是简体中文。`

// Rules answers questions about game rules.
type Rules struct {
	router   *llm.Router
	roleData map[string]RoleInfo
}

// RoleInfo contains information about a role.
type RoleInfo struct {
	Name        string
	NameCN      string
	Team        string
	Ability     string
	FirstNight  int
	OtherNights int
}

// NewRules creates a new Rules agent.
func NewRules(router *llm.Router) *Rules {
	return &Rules{
		router:   router,
		roleData: defaultRoleData(),
	}
}

// Process handles rules questions using public game state and matching CN/EN role entries.
func (r *Rules) Process(ctx context.Context, gs GameStateView, query string) (string, error) {
	var b strings.Builder
	b.WriteString(query)
	if len(gs.Players) > 0 || gs.Phase != "" {
		b.WriteString("\n\n当前房间公开状态（不含隐藏角色）：\n")
		b.WriteString(FormatPublicGameState(gs))
	}
	if roleContext := r.getRoleContext(query); roleContext != "" {
		b.WriteString("\n\n相关角色官方能力参考：\n")
		b.WriteString(roleContext)
	}
	return r.router.SimpleChat(ctx, llm.TaskRules, rulesPrompt, b.String())
}

// GetRoleInfo returns information about a specific role.
func (r *Rules) GetRoleInfo(roleName string) (RoleInfo, bool) {
	info, ok := r.roleData[strings.ToLower(roleName)]
	return info, ok
}

func (r *Rules) getRoleContext(query string) string {
	queryLower := strings.ToLower(query)
	seen := make(map[string]bool)
	var found []string
	for id, info := range r.roleData {
		if seen[info.Name] {
			continue
		}
		if strings.Contains(queryLower, id) ||
			(info.Name != "" && strings.Contains(queryLower, strings.ToLower(info.Name))) ||
			(info.NameCN != "" && strings.Contains(query, info.NameCN)) {
			seen[info.Name] = true
			label := info.Name
			if info.NameCN != "" {
				label = info.NameCN + "/" + info.Name
			}
			found = append(found, fmt.Sprintf("%s (%s): %s", label, info.Team, info.Ability))
			if len(found) >= 8 {
				break
			}
		}
	}
	return strings.Join(found, "\n")
}

func defaultRoleData() map[string]RoleInfo {
	m := make(map[string]RoleInfo)
	for _, r := range game.GetAllRoles() {
		ability := r.AbilityCN
		if ability == "" {
			ability = r.Ability
		}
		m[strings.ToLower(r.ID)] = RoleInfo{
			Name:        r.Name,
			NameCN:      r.NameCN,
			Team:        string(r.Type),
			Ability:     ability,
			FirstNight:  r.FirstNightOrder,
			OtherNights: r.OtherNightOrder,
		}
	}
	return m
}
