// 角色组合器工厂：创建零延迟智能加权轮换随机组合器
//
// [IN]  internal/game（SmartRandomComposer）
// [OUT] cmd/server（main.go 初始化 Composer）
// [POS] 组合器创建入口：开局选角色采用规则+近期去重加权随机（零延迟、均匀多样），
//       将 LLM 推理能力集中留给局内动态平衡裁决（StorytellerJudge）。
package agent

import (
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

// NewComposer returns a zero-latency SmartRandomComposer for opening role composition.
// Role selection stays uniformly varied and instant without LLM mode collapse or startup latency,
// while LLM calls remain focused on subjective Storyteller rulings (StorytellerJudge).
func NewComposer(_ LLMRoutingConfig) game.Composer {
	return game.NewSmartRandomComposer()
}
