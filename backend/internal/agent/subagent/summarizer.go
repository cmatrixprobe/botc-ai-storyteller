// Package subagent 摘要子代理，生成游戏状态摘要
//
// [IN]  internal/agent/llm（LLM 调用）
// [OUT] agent/core（编排器调用）
// [POS] AI 摘要员角色，为玩家和 DM 提供游戏进展概览

package subagent

import (
	"context"
	"fmt"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
)

const summarizerPrompt = `You are the Summarizer for Blood on the Clocktower.
Create clear, concise summaries of game events and status. 用简体中文。

【强制语言要求】所有面向玩家的输出必须使用简体中文（角色名用中文译名）。即使指令是英文，输出也必须是简体中文。`

// Summarizer creates summaries of game state and events.
type Summarizer struct {
	router *llm.Router
}

// NewSummarizer creates a new Summarizer agent.
func NewSummarizer(router *llm.Router) *Summarizer {
	return &Summarizer{router: router}
}

// SummarizeGameState creates a summary of current game state.
func (s *Summarizer) SummarizeGameState(ctx context.Context, gs GameStateView, forDM bool) (string, error) {
	prompt := "Create a game state summary."
	stateText := FormatPublicGameState(gs)
	if forDM {
		prompt = "Create a comprehensive game state summary for the Storyteller."
		stateText = FormatGameState(gs)
	}
	systemPrompt := fmt.Sprintf("%s\n\nCurrent state:\n%s", summarizerPrompt, stateText)
	return s.router.SimpleChat(ctx, llm.TaskSummarize, systemPrompt, prompt)
}

// QuickStatus returns a one-line status.
func (s *Summarizer) QuickStatus(gs GameStateView) string {
	return fmt.Sprintf("Day %d | %s | %d alive | %d nominations",
		gs.DayNumber, gs.Phase, CountLiving(gs.Players), len(gs.Nominations))
}
