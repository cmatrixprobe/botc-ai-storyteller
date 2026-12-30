// Package subagent 叙事子代理，生成氛围化游戏描述
//
// [IN]  internal/agent/llm（LLM 调用）
// [OUT] agent/core（编排器调用）
// [POS] AI 叙事者角色，为阶段转换和死亡生成沉浸式描述

package subagent

import (
	"context"
	"fmt"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
)

const narratorPrompt = `You are the Narrator for Blood on the Clocktower.
Create immersive, atmospheric narration. Keep it concise but evocative. 输出简体中文。
Current game state: %s

【强制语言要求 / Language Rule】所有玩家可见的文本必须使用**简体中文**输出（角色名用中文译名，例如「恶魔」「共情者」「杂耍艺人」「守鸦人」）。即使上面的指令是用英文写的，最终回答也必须是简体中文，禁止输出英文句子。`

// Narrator generates atmospheric game narration.
type Narrator struct {
	router *llm.Router
}

// NewNarrator creates a new Narrator agent.
func NewNarrator(router *llm.Router) *Narrator {
	return &Narrator{router: router}
}

// NarratePhaseChange creates narration for phase transitions.
func (n *Narrator) NarratePhaseChange(ctx context.Context, gs GameStateView, oldPhase, newPhase string) (string, error) {
	sys := fmt.Sprintf(narratorPrompt, FormatPublicGameState(gs))
	prompt := fmt.Sprintf("Create a brief atmospheric narration for phase change from %s to %s. Day %d, %d alive.",
		oldPhase, newPhase, gs.DayNumber, CountLiving(gs.Players))
	return n.router.SimpleChat(ctx, llm.TaskNarration, sys, prompt)
}

// NarrateDeath creates narration for a player's death.
func (n *Narrator) NarrateDeath(ctx context.Context, gs GameStateView, playerName, cause string) (string, error) {
	sys := fmt.Sprintf(narratorPrompt, FormatPublicGameState(gs))
	prompt := fmt.Sprintf("Create a brief death announcement for %s. Cause: %s. Day %d.",
		playerName, cause, gs.DayNumber)
	return n.router.SimpleChat(ctx, llm.TaskNarration, sys, prompt)
}
