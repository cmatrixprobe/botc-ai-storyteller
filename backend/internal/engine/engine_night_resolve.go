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

	// 构建行动意图映射：role -> NightAction（含 targets）
	intentByRole := buildIntentMap(state)

	// === 第一步：投毒者结算 ===
	poisonTargetID := ""
	poisonerID := ""
	if intent, ok := intentByRole["poisoner"]; ok && len(intent.TargetIDs) > 0 {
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

	// === 第二步：僧侣保护结算（非首夜，排除酒鬼假僧侣）===
	protectTargetID := ""
	monkID := ""
	if !isFirstNight {
		if intent, ok := intentByRole["monk"]; ok && len(intent.TargetIDs) > 0 {
			monkPlayer, exists := state.Players[intent.UserID]
			if exists && monkPlayer.TrueRole == "monk" {
				protectTargetID = intent.TargetIDs[0]
				monkID = intent.UserID
				events = append(events, newEvent(cmd, "player.protected", map[string]string{
					"user_id": protectTargetID,
				}))
				slog.Info("night.resolve: monk protected",
					"target", protectTargetID, "monk", monkID)
			} else {
				slog.Info("night.resolve: drunk monk protection ignored", "actor", intent.UserID)
			}
		}
	}

	// === 第三步：管家选主人（排除中毒/酒鬼）===
	if intent, ok := intentByRole["butler"]; ok && len(intent.TargetIDs) > 0 {
		butlerPlayer, exists := state.Players[intent.UserID]
		butlerPoisoned := intent.UserID == poisonTargetID || (exists && butlerPlayer.IsPoisoned)
		if exists && butlerPlayer.TrueRole == "butler" && !butlerPoisoned {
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

	// === 第四步：小恶魔击杀结算 ===
	if intent, ok := intentByRole["imp"]; ok && len(intent.TargetIDs) > 0 {
		killTargetID := intent.TargetIDs[0]
		demonID := intent.UserID

		// 恶魔被毒 → 刀无效（官方规则：中毒的恶魔无法杀人）
		demonPoisoned := demonID == poisonTargetID
		if demon, ok := state.Players[demonID]; ok && (demonPoisoned || demon.IsPoisoned) {
			slog.Info("night.resolve: imp poisoned, kill negated",
				"demon", demonID, "target", killTargetID)
		} else {
			slog.Info("night.resolve: imp attacks", "target", killTargetID, "demon", demonID)
			killEvents := resolveDemonKill(killTargetID, demonID, poisonTargetID,
				protectTargetID, monkID, state, cmd, judge)
			events = append(events, killEvents...)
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

	// 优先级 1：士兵免疫（中毒时失效）
	targetPoisoned := targetID == poisonTargetID
	if target.TrueRole == "soldier" && !targetPoisoned && !target.IsPoisoned {
		slog.Info("night.resolve: soldier immune", "target", targetID)
		return events
	}

	// 优先级 2：僧侣保护（僧侣自身中毒时保护无效）
	monkPoisoned := monkID == poisonTargetID
	if targetID == protectTargetID && monkID != "" {
		if monk, ok := state.Players[monkID]; ok && !monkPoisoned && !monk.IsPoisoned {
			slog.Info("night.resolve: monk protection effective", "target", targetID)
			return events
		}
	}

	// 优先级 3：镇长转移（接入 AI 说书人动态平衡裁决）
	if target.TrueRole == "mayor" && !targetPoisoned && !target.IsPoisoned {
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

// resolveStarpass 处理小恶魔自杀触发的红唇女郎继承。
func resolveStarpass(demonID string, state State, cmd types.CommandEnvelope) []types.Event {
	events := []types.Event{}

	// 老恶魔死亡
	events = append(events, newEvent(cmd, "player.died", map[string]string{
		"user_id": demonID,
		"cause":   "starpass",
	}))

	// 检查红唇女郎继承条件
	if state.ScarletWomanTriggered {
		return events
	}

	aliveCount := state.GetAliveCount()
	// 自杀后存活数要减 1
	aliveCount--
	if aliveCount < 5 {
		slog.Info("night.resolve: starpass but alive<5, no inherit")
		return events
	}

	// 优先找红唇女郎
	var scarletWomanID string
	var candidateMinions []string
	for _, minionID := range state.MinionIDs {
		p := state.Players[minionID]
		if p.Alive && minionID != demonID {
			candidateMinions = append(candidateMinions, minionID)
			if p.TrueRole == "scarletwoman" {
				scarletWomanID = minionID
			}
		}
	}

	if len(candidateMinions) == 0 {
		return events
	}

	newDemonID := scarletWomanID
	if newDemonID == "" {
		// 没有红唇女郎，随机选一个存活爪牙
		idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(candidateMinions))))
		if err != nil {
			newDemonID = candidateMinions[0]
		} else {
			newDemonID = candidateMinions[idx.Int64()]
		}
	}

	events = append(events, newEvent(cmd, "demon.changed", map[string]string{
		"old_demon": demonID,
		"new_demon": newDemonID,
		"reason":    "scarletwoman",
	}))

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

// applyResolveEffects 将结算层产生的事件效果应用到 state 副本上，
// 供信息分发层使用最终状态。
func applyResolveEffects(state *State, events []types.Event) {
	for _, e := range events {
		var payload map[string]string
		_ = json.Unmarshal(e.Payload, &payload)

		switch e.EventType {
		case "player.died":
			uid := payload["user_id"]
			if p, ok := state.Players[uid]; ok {
				p.Alive = false
				state.Players[uid] = p
			}
		case "player.poisoned":
			uid := payload["user_id"]
			if p, ok := state.Players[uid]; ok {
				p.IsPoisoned = true
				state.Players[uid] = p
			}
		case "poison.rollback":
			uid := payload["user_id"]
			if p, ok := state.Players[uid]; ok {
				p.IsPoisoned = false
				state.Players[uid] = p
			}
		case "player.protected":
			uid := payload["user_id"]
			if p, ok := state.Players[uid]; ok {
				p.IsProtected = true
				state.Players[uid] = p
			}
		case "demon.changed":
			newDemon := payload["new_demon"]
			state.DemonID = newDemon
			state.ScarletWomanTriggered = true
		case "player.revived":
			uid := payload["user_id"]
			if p, ok := state.Players[uid]; ok {
				p.Alive = true
				state.Players[uid] = p
			}
		case "player.alignment.changed":
			uid := payload["user_id"]
			if p, ok := state.Players[uid]; ok && payload["team"] != "" {
				p.Team = payload["team"]
				state.Players[uid] = p
			}
		case "bmr.state.patch":
			if raw, ok := payload["bmr"]; ok && raw != "" {
				var bmr BMRState
				if err := json.Unmarshal([]byte(raw), &bmr); err == nil {
					state.BMR = &bmr
				}
			}
		case "snv.state.patch":
			if raw, ok := payload["snv"]; ok && raw != "" {
				var snv SnVState
				if err := json.Unmarshal([]byte(raw), &snv); err == nil {
					state.SnV = &snv
				}
			}
		case "role.assigned":
			if uid := payload["user_id"]; uid != "" {
				if p, ok := state.Players[uid]; ok {
					if payload["role"] != "" {
						p.Role = payload["role"]
					}
					if payload["true_role"] != "" {
						p.TrueRole = payload["true_role"]
					}
					if payload["team"] != "" {
						p.Team = payload["team"]
					}
					state.Players[uid] = p
				}
			}
		}
	}
}
