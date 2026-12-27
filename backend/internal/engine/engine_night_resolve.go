// engine_night_resolve.go — 夜晚统一结算层
//
// 所有夜晚行动收集完毕后，按官方结算顺序统一处理：
// 投毒者→僧侣→小恶魔→红唇女郎继承→投毒者死亡回滚
//
// [IN]  internal/game（角色定义）
// [IN]  internal/types（Event 类型）
// [POS] 三层架构的结算层，与 engine_night_info.go（分发层）配合
package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// resolveNight 统一结算所有已收集的夜晚行动意图。
// 返回效果事件列表（player.died / player.poisoned / player.protected / demon.changed）。
func resolveNight(state State, cmd types.CommandEnvelope) []types.Event {
	return resolveNightWithJudge(state, cmd, nil)
}

func resolveNightWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	events := []types.Event{}
	isFirstNight := state.Phase == PhaseFirstNight

	// === 第一步：投毒者结算（仅真实投毒者生效，排除被传教士封锁/失常）===
	poisonTargetID := ""
	poisonerID := ""
	if intent, ok := findFirstCompletedActionForRole(state, "poisoner"); ok && len(intent.TargetIDs) > 0 {
		if !isPlayerMalfunctioning(state, intent.UserID) {
			poisonTargetID = intent.TargetIDs[0]
			poisonerID = intent.UserID
			if target, exists := state.Players[poisonTargetID]; exists && target.Alive {
				events = append(events, newEvent(cmd, "player.poisoned", map[string]string{
					"user_id": poisonTargetID,
				}))
				slog.Info("night.resolve: poisoner applied",
					"target", poisonTargetID, "poisoner", poisonerID)
			} else {
				slog.Info("night.resolve: poisoner selected dead or missing target, no effect",
					"target", poisonTargetID, "poisoner", poisonerID)
			}
		}
	}

	// === 第二步：僧侣保护结算（非首夜，排除酒鬼/提线木偶假僧侣及中毒/醉酒）===
	protectTargetID := ""
	monkID := ""
	if !isFirstNight {
		if intent, ok := findFirstCompletedActionForRole(state, "monk"); ok && len(intent.TargetIDs) > 0 {
			monkPoisoned := intent.UserID == poisonTargetID || isPlayerMalfunctioning(state, intent.UserID)
			if !monkPoisoned {
				protectTargetID = intent.TargetIDs[0]
				monkID = intent.UserID
				events = append(events, newEvent(cmd, "player.protected", map[string]string{
					"user_id": protectTargetID,
				}))
				slog.Info("night.resolve: monk protected",
					"target", protectTargetID, "monk", monkID)
			} else {
				slog.Info("night.resolve: malfunctioning monk protection ignored", "actor", intent.UserID)
			}
		}
	}

	// === 第三步：管家选主人（排除中毒/酒鬼/提线木偶）===
	if intent, ok := findFirstCompletedActionForRole(state, "butler"); ok && len(intent.TargetIDs) > 0 {
		butlerPoisoned := intent.UserID == poisonTargetID || isPlayerMalfunctioning(state, intent.UserID)
		if !butlerPoisoned {
			events = append(events, newEvent(cmd, "reminder.added", map[string]string{
				"user_id":  intent.UserID,
				"reminder": fmt.Sprintf("master:%s", intent.TargetIDs[0]),
			}))
		}
	}

	// 首夜不执行击杀，直接返回
	if isFirstNight {
		return events
	}

	// === 第四步：小恶魔击杀结算（严格校验 state.DemonID 且 TrueRole == "imp"，绝不让疯子覆盖真小恶魔！）===
	exorcisedTonight := state.BMR != nil && state.BMR.ExorcisedDemonTonight
	if !exorcisedTonight {
		if intent, ok := findDemonCompletedAction(state, "imp"); ok && len(intent.TargetIDs) > 0 {
			killTargetID := intent.TargetIDs[0]
			demonID := intent.UserID

			// 恶魔被毒/醉酒 → 刀无效（官方规则：中毒或醉酒的恶魔无法杀人）
			demonMal := demonID == poisonTargetID || isPlayerMalfunctioning(state, demonID)
			if demonMal {
				slog.Info("night.resolve: imp poisoned/drunk, kill negated",
					"demon", demonID, "target", killTargetID)
			} else {
				slog.Info("night.resolve: imp attacks", "target", killTargetID, "demon", demonID)
				killEvents := resolveDemonKill(killTargetID, demonID, poisonTargetID,
					protectTargetID, monkID, state, cmd, judge)
				events = append(events, killEvents...)
			}
		}
	}

	// === 第五步：投毒者死亡回滚 ===
	// 如果投毒者今晚被杀，其投毒效果应被回滚
	if poisonerID != "" {
		poisonerDied := isPlayerDiedInEvents(poisonerID, events)
		if poisonerDied && poisonTargetID != "" {
			events = append(events, newEvent(cmd, "poison.rollback", map[string]string{
				"user_id": poisonTargetID,
				"reason":  "poisoner_died",
			}))
			slog.Info("night.resolve: poison rollback",
				"poisoner", poisonerID, "target", poisonTargetID)
		}
	}

	return events
}

// resolveDemonKill 处理恶魔击杀的完整优先级链。
func resolveDemonKill(targetID, demonID, poisonTargetID, protectTargetID, monkID string,
	state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {

	events := []types.Event{}
	target, exists := state.Players[targetID]
	if !exists {
		return events
	}

	// 自杀：触发红唇女郎继承检查
	if targetID == demonID {
		events = append(events, resolveStarpass(demonID, state, cmd)...)
		return events
	}

	if !target.Alive {
		slog.Info("night.resolve: imp selected dead target, no effect", "target", targetID, "demon", demonID)
		return events
	}

	// 优先级 1：士兵免疫（中毒/醉酒时失效，含跨剧本动态异常）
	targetPoisoned := targetID == poisonTargetID || isPlayerMalfunctioning(state, targetID)
	if hasEffectiveAbility(state, targetID, "soldier") && !targetPoisoned {
		slog.Info("night.resolve: soldier immune", "target", targetID)
		return events
	}

	// 优先级 2：僧侣/旅店老板保护（僧侣自身中毒/醉酒时保护无效）
	monkPoisoned := monkID == poisonTargetID || (monkID != "" && isPlayerMalfunctioning(state, monkID))
	if target.IsProtected || (targetID == protectTargetID && monkID != "" && !monkPoisoned) {
		slog.Info("night.resolve: protection effective", "target", targetID)
		return events
	}

	// 优先级 2.5：跨剧本 BMR 保护（水手/茶艺师/弄臣）
	if state.BMR != nil {
		if blocked, reason := isProtectedFromDeathBMR(state, targetID, state.BMR, false, true); blocked {
			slog.Info("night.resolve: bmr protection effective", "target", targetID, "by", reason)
			return events
		}
	}

	// 优先级 3：镇长转移（接入 AI 说书人动态平衡裁决）
	if hasEffectiveAbility(state, targetID, "mayor") && !targetPoisoned {
		bounceTarget, shouldBounce, aiReason := decideMayorBounceTarget(targetID, demonID, poisonTargetID, protectTargetID, monkID, state, judge)
		if aiReason != "" {
			given := "mayor_dies"
			if shouldBounce && bounceTarget != "" {
				given = fmt.Sprintf("bounce_to:%s (%s)", bounceTarget, aiReason)
			} else {
				given = fmt.Sprintf("mayor_dies (%s)", aiReason)
			}
			events = append(events, newEvent(cmd, "ai.decision", map[string]string{
				"night":        fmt.Sprintf("%d", state.NightCount),
				"user_id":      targetID,
				"player_name":  target.Name,
				"role":         "mayor",
				"targets":      bounceTarget,
				"true_result":  "imp_targeted_mayor",
				"given_result": given,
				"timestamp":    fmt.Sprintf("%d", time.Now().UnixMilli()),
			}))
		}
		if shouldBounce && bounceTarget != "" {
			slog.Info("night.resolve: mayor bounce", "from", targetID, "to", bounceTarget)
			events = append(events, newEvent(cmd, "player.died", map[string]string{
				"user_id": bounceTarget,
				"cause":   "demon_mayor_bounce",
			}))
			return events
		}
	}

	// 默认：目标死亡
	events = append(events, newEvent(cmd, "player.died", map[string]string{
		"user_id": targetID,
		"cause":   "demon",
	}))

	return events
}

// resolveStarpass 处理小恶魔主动自杀传位（官方规则：属于小恶魔自身能力，无 5 人存活门槛，任何存活爪牙皆可接任！）。
func resolveStarpass(demonID string, state State, cmd types.CommandEnvelope) []types.Event {
	events := []types.Event{}

	// 老恶魔死亡
	events = append(events, newEvent(cmd, "player.died", map[string]string{
		"user_id": demonID,
		"cause":   "starpass",
	}))

	// 收集所有存活的爪牙（优先红唇女郎；小恶魔自杀不限 5 人存活，哪怕 3/4 人残局也可传位）
	var scarletWomanID string
	var candidateMinions []string
	seen := make(map[string]bool)
	for _, minionID := range state.MinionIDs {
		if minionID == demonID || seen[minionID] {
			continue
		}
		if p, ok := state.Players[minionID]; ok && p.Alive && !p.IsDM {
			if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleMinion {
				seen[minionID] = true
				candidateMinions = append(candidateMinions, minionID)
				if p.TrueRole == "scarletwoman" && !isPlayerMalfunctioning(state, minionID) {
					scarletWomanID = minionID
				}
			}
		}
	}
	// 兜底扫描全部 Players（防止 Pit-Hag / 动态新增爪牙未在 MinionIDs 中）
	for uid, p := range state.Players {
		if uid == demonID || seen[uid] || !p.Alive || p.IsDM {
			continue
		}
		if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleMinion {
			seen[uid] = true
			candidateMinions = append(candidateMinions, uid)
			if p.TrueRole == "scarletwoman" && !isPlayerMalfunctioning(state, uid) {
				scarletWomanID = uid
			}
		}
	}

	if len(candidateMinions) == 0 {
		return events
	}

	newDemonID := scarletWomanID
	if newDemonID == "" {
		idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(candidateMinions))))
		if err != nil {
			newDemonID = candidateMinions[0]
		} else {
			newDemonID = candidateMinions[idx.Int64()]
		}
	}

	events = append(events,
		newEvent(cmd, "demon.changed", map[string]string{
			"old_demon": demonID,
			"new_demon": newDemonID,
			"new_role":  "imp",
			"reason":    "starpass",
		}),
		newEvent(cmd, "role.changed", map[string]string{
			"user_id":   newDemonID,
			"role":      "imp",
			"true_role": "imp",
			"team":      "evil",
			"reason":    "starpass",
		}),
		newEvent(cmd, "night.info", map[string]string{
			"user_id":   newDemonID,
			"role_id":   "imp",
			"info_type": "starpass",
			"content":   "{}",
			"message":   "小恶魔今晚自杀传位！你现在成为了新的【小恶魔】！",
		}),
	)

	slog.Info("night.resolve: starpass inherit",
		"old_demon", demonID, "new_demon", newDemonID)
	return events
}

// decideMayorBounceTarget 优先请 AI 说书人裁决镇长弹刀是否触发及弹刀目标，否则回退安全随机选择。
func decideMayorBounceTarget(mayorID, demonID, poisonTargetID, protectTargetID, monkID string, state State, judge game.StorytellerJudge) (string, bool, string) {
	candidates := collectMayorBounceCandidates(mayorID, demonID, poisonTargetID, protectTargetID, monkID, state)
	if len(candidates) == 0 {
		return "", false, ""
	}
	if judge != nil {
		gctx := buildGameContextWithJudge(state, judge)
		if poisonTargetID != "" {
			gctx.PoisonedIDs[poisonTargetID] = true
		}
		if protectTargetID != "" && monkID != poisonTargetID {
			gctx.ProtectedIDs[protectTargetID] = true
		}
		dec, err := judge.JudgeMayorBounce(context.Background(), game.MayorBounceRequest{
			Board:              game.BuildBoardSnapshot(gctx),
			MayorUserID:        mayorID,
			DemonUserID:        demonID,
			CandidateTargetIDs: candidates,
		})
		if err == nil && dec != nil {
			return dec.BounceTargetID, dec.ShouldBounce, dec.Reasoning
		}
		slog.Warn("night.resolve: AI mayor bounce failed, falling back to random", "err", err)
	}
	idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(candidates))))
	return candidates[idx.Int64()], true, ""
}

func collectMayorBounceCandidates(mayorID, demonID, poisonTargetID, protectTargetID, monkID string, state State) []string {
	monkEffective := monkID != "" && monkID != poisonTargetID
	if monk, ok := state.Players[monkID]; ok && monk.IsPoisoned {
		monkEffective = false
	}

	var preferred, fallback []string
	for uid, p := range state.Players {
		if uid == mayorID || uid == demonID || !p.Alive || p.IsDM {
			continue
		}
		fallback = append(fallback, uid)
		isProtected := monkEffective && uid == protectTargetID
		isImmuneSoldier := p.TrueRole == "soldier" && uid != poisonTargetID && !p.IsPoisoned
		if !isProtected && !isImmuneSoldier {
			preferred = append(preferred, uid)
		}
	}
	if len(preferred) > 0 {
		return preferred
	}
	return fallback
}

// buildIntentMap 从 NightActions 构建 role -> action 的意图映射。
func buildIntentMap(state State) map[string]NightAction {
	m := make(map[string]NightAction)
	for _, a := range state.NightActions {
		if a.Completed {
			m[a.RoleID] = a
		}
	}
	return m
}

// isPlayerDiedInEvents 检查给定事件列表中是否包含指定玩家的死亡事件。
func isPlayerDiedInEvents(userID string, events []types.Event) bool {
	for _, e := range events {
		if e.EventType == "player.died" {
			var payload map[string]string
			_ = json.Unmarshal(e.Payload, &payload)
			if payload["user_id"] == userID {
				return true
			}
		}
	}
	return false
}

// applyResolveEffects 将结算层产生的全部事件效果（含 exp.state.patch / role.changed 等）
// 统一通过 State.Reduce 应用到 state 副本上，确保单一数据源、绝不丢失或覆盖任何状态。
func applyResolveEffects(state *State, events []types.Event) {
	applyEventsToState(state, events)
}
