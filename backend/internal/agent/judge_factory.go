// AI 说书人平衡裁决器工厂：根据 LLM 配置创建 StorytellerJudge
//
// [OUT] cmd/server（main.go 初始化 StorytellerJudge）
// [POS] 裁决器创建入口，隔离 subagent/llm 内部依赖
package agent

import (
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/subagent"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

// NewStorytellerJudge creates an LLM-backed game.StorytellerJudge when LLM is configured.
// Returns nil when APIKey or Model is empty (engine will use safe randomized rule fallbacks).
func NewStorytellerJudge(cfg LLMRoutingConfig) game.StorytellerJudge {
	if cfg.Default.Model == "" || cfg.Default.APIKey == "" {
		return nil
	}
	router := llm.NewRouterFromConfig(cfg)
	return subagent.NewAIStorytellerJudge(router)
}
