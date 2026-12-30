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

type tbNightPreContext struct {
	poisonerID      string
	poisonTargetID  string
	monkID          string
	protectTargetID string
}

// resolveNightTBPre runs TB pre-kill night abilities (Poisoner, Monk, Butler).
func resolveNightTBPre(state State, cmd types.CommandEnvelope) ([]types.Event, tbNightPreContext) {
	events := []types.Event{}
	isFirstNight := state.Phase == PhaseFirstNight
	ctx := tbNightPreContext{}

	// === 第一步：投毒者结算（仅真实存活/留能投毒者生效，排除被传教士封锁/失常）===
	if intent, ok := findFirstCompletedActionForRole(state, "poisoner"); ok && len(intent.TargetIDs) > 0 {
		if p, okP := state.Players[intent.UserID]; okP && (p.Alive || (state.SnV != nil && state.SnV.VigormortisKeptMinions[intent.UserID])) {
			if !isPlayerMalfunctioning(state, intent.UserID) {
				ctx.poisonTargetID = intent.TargetIDs[0]
				ctx.poisonerID = intent.UserID
				if target, exists := state.Players[ctx.poisonTargetID]; exists && !target.IsDM {
					events = append(events, newEvent(cmd, "player.poisoned", map[string]string{
						"user_id": ctx.poisonTargetID,
					}))
					slog.Info("night.resolve: poisoner applied",
						"target", ctx.poisonTargetID, "poisoner", ctx.poisonerID, "target_alive", target.Alive)
				} else {
					slog.Info("night.resolve: poisoner selected missing or DM target, no effect",
						"target", ctx.poisonTargetID, "poisoner", ctx.poisonerID)
				}
			}
		}
	}

	// === 第二步：僧侣保护结算（非首夜，排除酒鬼/提线木偶假僧侣及中毒/醉酒）===
	if !isFirstNight {
		if intent, ok := findFirstCompletedActionForRole(state, "monk"); ok && len(intent.TargetIDs) > 0 {
			if intent.TargetIDs[0] == intent.UserID {
				slog.Info("night.resolve: monk self-protection ignored", "actor", intent.UserID)
			} else if p, okP := state.Players[intent.UserID]; okP && p.Alive {
				monkPoisoned := intent.UserID == ctx.poisonTargetID || isPlayerMalfunctioning(state, intent.UserID)
				if !monkPoisoned {
					ctx.protectTargetID = intent.TargetIDs[0]
					ctx.monkID = intent.UserID
					events = append(events, newEvent(cmd, "player.protected", map[string]string{
						"user_id": ctx.protectTargetID,
					}))
					slog.Info("night.resolve: monk protected",
						"target", ctx.protectTargetID, "monk", ctx.monkID)
				} else {
					slog.Info("night.resolve: malfunctioning monk protection ignored", "actor", intent.UserID)
				}
			}
		}
	}

	// === 第三步：管家选主人（排除中毒/酒鬼/提线木偶）===
	if intent, ok := findFirstCompletedActionForRole(state, "butler"); ok && len(intent.TargetIDs) > 0 {
		if intent.TargetIDs[0] == intent.UserID {
			slog.Info("night.resolve: butler self-master ignored", "actor", intent.UserID)
		} else if p, okP := state.Players[intent.UserID]; okP && p.Alive {
			butlerPoisoned := intent.UserID == ctx.poisonTargetID || isPlayerMalfunctioning(state, intent.UserID)
			if !butlerPoisoned {
				events = append(events, newEvent(cmd, "reminder.added", map[string]string{
					"user_id":  intent.UserID,
					"reminder": fmt.Sprintf("master:%s", intent.TargetIDs[0]),
				}))
			}
		}
	}

	return events, ctx
}

// resolveNightTBDemon runs the TB Imp kill/starpass (Phase 2 of night resolution).
func resolveNightTBDemon(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, pre tbNightPreContext) []types.Event {
	if state.Phase == PhaseFirstNight {
		return nil
	}
	exorcisedTonight := state.BMR != nil && state.BMR.ExorcisedDemonTonight
	if exorcisedTonight {
		return nil
	}
	if intent, ok := findDemonCompletedAction(state, "imp"); ok && len(intent.TargetIDs) > 0 {
		killTargetID := intent.TargetIDs[0]
		demonID := intent.UserID
		demonMal := demonID == pre.poisonTargetID || isPlayerMalfunctioning(state, demonID)
		if demonMal {
			slog.Info("night.resolve: imp poisoned/drunk, kill negated",
				"demon", demonID, "target", killTargetID)
			return nil
		}
		slog.Info("night.resolve: imp attacks", "target", killTargetID, "demon", demonID)
		return resolveDemonKill(killTargetID, demonID, pre.poisonTargetID, pre.protectTargetID, pre.monkID, state, cmd, judge)
	}
	return nil
}

// resolveNightTBPost rolls back Poisoner's poison if Poisoner died or lost the Poisoner role (e.g. Imp starpass) during the night.
func resolveNightTBPost(cmd types.CommandEnvelope, pre tbNightPreContext, allEvents []types.Event) []types.Event {
	if pre.poisonerID == "" || pre.poisonTargetID == "" {
		return nil
	}
	reason := ""
	if isPlayerDiedInEvents(pre.poisonerID, allEvents) {
		reason = "poisoner_died"
	} else if isPlayerLostRoleInEvents(pre.poisonerID, "poisoner", allEvents) {
		reason = "poisoner_role_changed"
	}
	if reason == "" {
		return nil
	}
	slog.Info("night.resolve: poison rollback",
		"poisoner", pre.poisonerID, "target", pre.poisonTargetID, "reason", reason)
	return []types.Event{newEvent(cmd, "poison.rollback", map[string]string{
		"user_id": pre.poisonTargetID,
		"reason":  reason,
	})}
}

func resolveNightWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	events, pre := resolveNightTBPre(state, cmd)
	if state.Phase == PhaseFirstNight {
		return events
	}
	working := state.Copy()
	applyEventsToState(&working, events)
	demonEvents := resolveNightTBDemon(working, cmd, judge, pre)
	events = append(events, demonEvents...)
	events = append(events, resolveNightTBPost(cmd, pre, events)...)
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

	// 优先级 1~2.5：士兵免疫 / 僧侣与旅店老板保护 / BMR 保护
	targetPoisoned := targetID == poisonTargetID || isPlayerMalfunctioning(state, targetID)
	if immune, reason := isTargetImmuneToDemonAttack(state, targetID, poisonTargetID, protectTargetID, monkID); immune {
		slog.Info("night.resolve: demon kill blocked", "target", targetID, "reason", reason)
		return events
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
			bt, btExists := state.Players[bounceTarget]
			if !btExists || !bt.Alive || bt.IsDM {
				slog.Info("night.resolve: mayor bounce target unavailable, safe night", "from", targetID, "to", bounceTarget)
				return events
			}
			if immune, reason := isTargetImmuneToDemonAttack(state, bounceTarget, poisonTargetID, protectTargetID, monkID); immune {
				slog.Info("night.resolve: mayor bounce target immune, safe night",
					"from", targetID, "to", bounceTarget, "reason", reason)
				return events
			}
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

// decideMayorBounceTarget 优先请 AI/真人说书人裁决镇长弹刀是否触发及弹刀目标，否则回退安全随机选择。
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
	// 无 Judge 随机兜底时，优先从非免疫目标中随机挑选；若全部免疫则仍允许弹给免疫目标制造平安夜
	var pool []string
	for _, uid := range candidates {
		if immune, _ := isTargetImmuneToDemonAttack(state, uid, poisonTargetID, protectTargetID, monkID); !immune {
			pool = append(pool, uid)
		}
	}
	if len(pool) == 0 {
		pool = candidates
	}
	idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(pool))))
	return pool[idx.Int64()], true, ""
}

func isTargetImmuneToDemonAttack(state State, targetID, poisonTargetID, protectTargetID, monkID string) (bool, string) {
	target, exists := state.Players[targetID]
	if !exists {
		return false, ""
	}
	targetPoisoned := targetID == poisonTargetID || isPlayerMalfunctioning(state, targetID)
	if hasEffectiveAbility(state, targetID, "soldier") && !targetPoisoned {
		return true, "soldier"
	}
	monkPoisoned := monkID == poisonTargetID || (monkID != "" && isPlayerMalfunctioning(state, monkID))
	if target.IsProtected || (targetID == protectTargetID && monkID != "" && !monkPoisoned) {
		return true, "protection"
	}
	if state.BMR != nil {
		if blocked, reason := isProtectedFromDeathBMR(state, targetID, state.BMR, false, true); blocked {
			return true, "bmr_" + reason
		}
	}
	return false, ""
}

func collectMayorBounceCandidates(mayorID, demonID, poisonTargetID, protectTargetID, monkID string, state State) []string {
	var candidates []string
	for uid, p := range state.Players {
		if uid == mayorID || uid == demonID || !p.Alive || p.IsDM {
			continue
		}
		candidates = append(candidates, uid)
	}
	return candidates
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

// isPlayerLostRoleInEvents 检查给定事件列表中指定玩家是否因传位或变身失去原角色（如投毒者接任小恶魔）。
func isPlayerLostRoleInEvents(userID, roleID string, events []types.Event) bool {
	for _, e := range events {
		if e.EventType != "role.changed" && e.EventType != "demon.changed" {
			continue
		}
		var payload map[string]string
		_ = json.Unmarshal(e.Payload, &payload)
		if e.EventType == "role.changed" && payload["user_id"] == userID {
			if newTrue := payload["true_role"]; newTrue != "" && newTrue != roleID {
				return true
			}
		}
		if e.EventType == "demon.changed" && payload["new_demon"] == userID {
			return true
		}
	}
	return false
}

// applyResolveEffects 将结算层产生的全部事件效果（含 exp.state.patch / role.changed 等）
// 统一通过 State.Reduce 应用到 state 副本上，确保单一数据源、绝不丢失或覆盖任何状态。
func applyResolveEffects(state *State, events []types.Event) {
	applyEventsToState(state, events)
}
