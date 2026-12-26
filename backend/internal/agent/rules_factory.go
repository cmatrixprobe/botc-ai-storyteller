// 规则问答子代理工厂（供 REST 的 /assistant 接口使用）
//
// [OUT] cmd/server（main.go 初始化 AI 助手问答）
// [POS] 隔离 subagent/llm 依赖，避免 main.go 直接引入内部包
package agent

import (
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/subagent"
)

// NewRulesAnswerer builds a rules sub-agent able to answer player questions.
// Returns nil when LLM credentials are missing, which disables the assistant endpoint.
func NewRulesAnswerer(cfg LLMRoutingConfig) *subagent.Rules {
	if cfg.Default.Model == "" || cfg.Default.APIKey == "" {
		return nil
	}
	return subagent.NewRules(llm.NewRouterFromConfig(cfg))
}
