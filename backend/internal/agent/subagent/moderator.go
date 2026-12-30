// Package subagent 主持子代理，管理游戏流程与提名验证
//
// [IN]  internal/agent/llm（LLM 调用）
// [OUT] agent/core（编排器调用）
// [POS] AI 主持人角色，决定游戏流程推进与提名合法性

package subagent

import (
	"context"
	"fmt"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
)

const moderatorPrompt = `You are the Moderator Agent for Blood on the Clocktower.
Manage game flow, phases, nominations, and voting. Be impartial and follow rules precisely. 输出简体中文。
Current game state: %s

【强制语言要求 / Language Rule】所有玩家可见的文本必须使用**简体中文**输出（角色名用中文译名，例如「恶魔」「共情者」「杂耍艺人」「守鸦人」）。即使上面的指令是用英文写的，最终回答也必须是简体中文，禁止输出英文句子。`

// Moderator manages game flow and player interactions.
type Moderator struct {
	router *llm.Router
}

// NewModerator creates a new Moderator agent.
func NewModerator(router *llm.Router) *Moderator {
	return &Moderator{router: router}
}

// Process handles moderator requests.
func (m *Moderator) Process(ctx context.Context, gs GameStateView, query string) (string, error) {
	systemPrompt := fmt.Sprintf(moderatorPrompt, FormatPublicGameState(gs))
	return m.router.SimpleChat(ctx, llm.TaskReasoning, systemPrompt, query)
}

// ValidateNomination checks if a nomination is valid.
func (m *Moderator) ValidateNomination(ctx context.Context, gs GameStateView, nominator, nominee string) (bool, string, error) {
	// Simple validation
	for _, p := range gs.Players {
		if p.ID == nominator && !p.IsAlive {
			return false, "Nominator is dead", nil
		}
		if p.ID == nominee && !p.IsAlive {
			return false, "Nominee is dead", nil
		}
	}
	return true, "Nomination is valid", nil
}
