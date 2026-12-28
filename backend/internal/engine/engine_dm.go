// engine_dm.go — 真人说书人（DM）全手动裁决与实时魔典控制引擎
//
// 支持：
//   - claim_dm / leave_dm：大厅切换「真人说书人（上帝视角）」与普通玩家
//   - night.ruling.pending + dm_resolve_night：夜晚行动收集完毕后暂停，展示投毒/保护/击杀/镇长弹刀与每位信息位建议值，
//     由真人说书人全权裁决镇长弹刀目标、醉酒/中毒假信息、陌客/间谍误判后一键结算天亮
//   - dm_override_player：局中随时手动修改生死、中毒、保护、占卜天敌、幽灵票、角色/阵营及自定义标记
//   - dm_send_info：向指定玩家私发自定义夜晚信息弹窗
//   - dm_announce：向全员公屏发送说书人系统播报
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func hasHumanDM(state State) bool {
	for _, p := range state.Players {
		if p.IsDM {
			return true
		}
	}
	return false
}

func requireHumanDM(state State, actorID string) error {
	p, ok := state.Players[actorID]
	if !ok || !p.IsDM {
		return fmt.Errorf("only human Storyteller (DM) can perform this action")
	}
	return nil
}

func handleClaimDM(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("can only claim Storyteller role in lobby")
	}
	p, ok := state.Players[cmd.ActorUserID]
	if !ok {
		return nil, nil, fmt.Errorf("player not in room")
	}
	for uid, existing := range state.Players {
		if existing.IsDM && uid != cmd.ActorUserID {
			return nil, nil, fmt.Errorf("room already has a human Storyteller")
		}
	}
	if p.IsDM {
		return nil, acceptedResult(cmd.CommandID), nil
	}
	return []types.Event{newEvent(cmd, "dm.claimed", map[string]string{
		"user_id": cmd.ActorUserID,
		"name":    p.Name,
	})}, acceptedResult(cmd.CommandID), nil
}

func handleLeaveDM(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseLobby {
		return nil, nil, fmt.Errorf("can only leave Storyteller role in lobby")
	}
	p, ok := state.Players[cmd.ActorUserID]
	if !ok || !p.IsDM {
		return nil, nil, fmt.Errorf("you are not the Storyteller")
	}
	usedSeats := make(map[int]bool, len(state.Players))
	for _, pl := range state.Players {
		if !pl.IsDM && pl.SeatNumber > 0 {
			usedSeats[pl.SeatNumber] = true
		}
	}
	seatNum := 1
	for usedSeats[seatNum] {
		seatNum++
	}
	return []types.Event{newEvent(cmd, "dm.released", map[string]string{
		"user_id":     cmd.ActorUserID,
		"seat_number": fmt.Sprintf("%d", seatNum),
	})}, acceptedResult(cmd.CommandID), nil
}

// buildNightRulingPendingEvent generates the DM-only preview event once all night actions are collected.
func buildNightRulingPendingEvent(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) types.Event {
	draft := buildNightRulingDraft(state, cmd, judge)
	raw, _ := json.Marshal(draft)
	return newEvent(cmd, "night.ruling.pending", map[string]string{
		"night": fmt.Sprintf("%d", state.NightCount),
		"draft": string(raw),
	})
}

func buildNightRulingDraft(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) NightRulingDraft {
	isFirstNight := state.Phase == PhaseFirstNight
	draft := NightRulingDraft{
		NightNumber:           state.NightCount,
		IsFirstNight:          isFirstNight,
		Actions:               []RulingActionSummary{},
		MayorBounceCandidates: []RulingSeatOption{},
		InfoDrafts:            []RulingInfoDraft{},
	}

	seatLabel := func(uid string) string {
		if p, ok := state.Players[uid]; ok {
			if p.Name != "" {
				return fmt.Sprintf("%d号 %s", p.SeatNumber, p.Name)
			}
			return fmt.Sprintf("%d号", p.SeatNumber)
		}
		return uid
	}

	for _, a := range state.NightActions {
		if !a.Completed {
			continue
		}
		p := state.Players[a.UserID]
		labels := make([]string, 0, len(a.TargetIDs))
		for _, tid := range a.TargetIDs {
			labels = append(labels, seatLabel(tid))
		}
		draft.Actions = append(draft.Actions, RulingActionSummary{
			UserID:       a.UserID,
			SeatNumber:   p.SeatNumber,
			PlayerName:   p.Name,
			RoleID:       a.RoleID,
			TrueRole:     p.TrueRole,
			TargetIDs:    a.TargetIDs,
			TargetLabels: labels,
		})
	}

	// BMR, SnV & Mixed-Edition: preview resolution & night info directly via the engine so Human Storytellers
	// get full editable InfoDrafts for every info role before confirming dawn.
	if state.Edition == string(game.EditionBadMoonRising) || state.Edition == string(game.EditionSectsAndViolet) || isMixedEditionBoard(state) {
		previewResolveEvents := resolveNightAuto(state, cmd, judge)
		previewState := state.Copy()
		applyResolveEffects(&previewState, previewResolveEvents)

		previewInfos := distributeNightInfoAuto(previewState, cmd, judge)
		// Capture DreamerHistory generated during preview so dm_resolve_night commits the EXACT same pair!
		previewAfterInfos := previewState.Copy()
		applyEventsToState(&previewAfterInfos, previewInfos)
		if previewAfterInfos.SnV != nil && len(previewAfterInfos.SnV.DreamerHistory) > 0 {
			draft.PreviewDreamerHistory = make(map[string][2]string, len(previewAfterInfos.SnV.DreamerHistory))
			for k, v := range previewAfterInfos.SnV.DreamerHistory {
				draft.PreviewDreamerHistory[k] = v
			}
		}

		vortoxActive := false
		for _, pl := range previewState.Players {
			if pl.Alive && pl.TrueRole == "vortox" && !pl.IsPoisoned {
				vortoxActive = true
				break
			}
		}

		for _, ev := range previewInfos {
			if ev.EventType != "night.info" {
				continue
			}
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			uid := pl["user_id"]
			p, ok := previewState.Players[uid]
			if !ok {
				continue
			}
			isPoisoned := pl["is_poisoned"] == "true" || p.IsPoisoned
			isDrunk := pl["is_drunk"] == "true" || p.TrueRole == "drunk" || p.TrueRole == "lunatic"
			isFalse := pl["is_false"] == "true"
			var warnings []string
			if isDrunk {
				warnings = append(warnings, "醉酒/疯子（可自定义假信息）")
			}
			if isPoisoned {
				warnings = append(warnings, "中毒（可自定义假信息）")
			}
			if vortoxActive {
				warnings = append(warnings, "涡流在场（镇民信息必为假）")
			}
			roleID := pl["role"]
			if roleID == "" {
				roleID = p.Role
			}
			draft.InfoDrafts = append(draft.InfoDrafts, RulingInfoDraft{
				UserID:           uid,
				SeatNumber:       p.SeatNumber,
				PlayerName:       p.Name,
				RoleID:           roleID,
				TrueRole:         p.TrueRole,
				InfoType:         pl["info_type"],
				SuggestedMessage: pl["message"],
				SuggestedContent: pl["content"],
				IsFalse:          isFalse,
				IsPoisoned:       isPoisoned,
				IsDrunk:          isDrunk,
				Warnings:         warnings,
			})
		}
		return draft
	}

	// Check if Imp attacked an unpoisoned, unprotected Mayor (Trouble Brewing)
	intentByRole := buildIntentMap(state)
	poisonTargetID := ""
	if intent, ok := intentByRole["poisoner"]; ok && len(intent.TargetIDs) > 0 {
		if t, exists := state.Players[intent.TargetIDs[0]]; exists && t.Alive {
			poisonTargetID = intent.TargetIDs[0]
		}
	}
	protectTargetID := ""
	monkID := ""
	if !isFirstNight {
		if intent, ok := intentByRole["monk"]; ok && len(intent.TargetIDs) > 0 {
			if m, exists := state.Players[intent.UserID]; exists && m.TrueRole == "monk" {
				protectTargetID = intent.TargetIDs[0]
				monkID = intent.UserID
			}
		}
	}
	if !isFirstNight {
		if impIntent, ok := intentByRole["imp"]; ok && len(impIntent.TargetIDs) > 0 {
			demonID := impIntent.UserID
			targetID := impIntent.TargetIDs[0]
			demonPoisoned := demonID == poisonTargetID || state.Players[demonID].IsPoisoned
			if !demonPoisoned && targetID != demonID {
				target, exists := state.Players[targetID]
				targetPoisoned := targetID == poisonTargetID || target.IsPoisoned
				monkEffective := monkID != "" && monkID != poisonTargetID && !state.Players[monkID].IsPoisoned
				targetProtected := monkEffective && targetID == protectTargetID
				if exists && target.Alive && target.TrueRole == "mayor" && !targetPoisoned && !targetProtected {
					draft.MayorAttacked = true
					draft.MayorUserID = targetID
					cands := collectMayorBounceCandidates(targetID, demonID, poisonTargetID, protectTargetID, monkID, state)
					sort.Slice(cands, func(i, j int) bool {
						return state.Players[cands[i]].SeatNumber < state.Players[cands[j]].SeatNumber
					})
					for _, cid := range cands {
						cp := state.Players[cid]
						draft.MayorBounceCandidates = append(draft.MayorBounceCandidates, RulingSeatOption{
							UserID:     cid,
							SeatNumber: cp.SeatNumber,
							Name:       cp.Name,
							TrueRole:   cp.TrueRole,
						})
					}
					if len(cands) > 0 {
						draft.DefaultMayorBounceID = cands[0]
					}
				}
			}
		}
	}

	// Run preview resolution on a state copy to produce suggested info drafts for the DM.
	// When Mayor was attacked, don't kill a random bounce candidate during preview so every
	// potential survivor still gets an editable InfoDraft until the DM makes the final bounce ruling.
	var previewJudge game.StorytellerJudge = judge
	if draft.MayorAttacked {
		previewJudge = &dmMayorOverrideJudge{bounceTarget: "mayor"}
	}
	previewResolveEvents := resolveNightWithJudge(state, cmd, previewJudge)
	previewState := state.Copy()
	applyResolveEffects(&previewState, previewResolveEvents)

	hasRecluse := false
	hasSpy := false
	for _, p := range previewState.Players {
		if p.TrueRole == "recluse" && !p.IsPoisoned {
			hasRecluse = true
		}
		if p.TrueRole == "spy" && !p.IsPoisoned {
			hasSpy = true
		}
	}

	gctx := buildGameContextWithJudge(previewState, judge)
	nightAgent := game.NewNightAgent(gctx)

	for _, action := range previewState.NightActions {
		if !action.Completed || !infoRoles[action.RoleID] {
			continue
		}
		if action.RoleID != "ravenkeeper" && isPlayerDeadInState(action.UserID, previewState) {
			continue
		}
		if action.RoleID == "ravenkeeper" && !isPlayerDeadInState(action.UserID, previewState) {
			continue
		}
		p := previewState.Players[action.UserID]
		var warnings []string
		if p.TrueRole == "drunk" {
			warnings = append(warnings, "酒鬼（可自定义假信息）")
		}
		if gctx.PoisonedIDs[action.UserID] {
			warnings = append(warnings, "中毒（可自定义假信息）")
		}
		if hasRecluse && (action.RoleID == "chef" || action.RoleID == "empath" || action.RoleID == "investigator" ||
			action.RoleID == "fortuneteller" || action.RoleID == "undertaker" || action.RoleID == "ravenkeeper") {
			warnings = append(warnings, "在场有陌客（可判为邪恶/爪牙/恶魔）")
		}
		if hasSpy && (action.RoleID == "chef" || action.RoleID == "empath" || action.RoleID == "washerwoman" ||
			action.RoleID == "librarian" || action.RoleID == "investigator" || action.RoleID == "undertaker" || action.RoleID == "ravenkeeper") {
			warnings = append(warnings, "在场有间谍（可判为善良/假镇民）")
		}

		if action.RoleID == "spy" {
			msg := "你查看了魔典"
			content := ""
			isFalse := false
			if gctx.PoisonedIDs[action.UserID] {
				msg = "魔典一片模糊，你未能看清内容"
				content = `{"players":[]}`
				isFalse = true
			} else {
				grim := game.BuildGrimoireSnapshot(gctx)
				b, _ := json.Marshal(grim)
				content = string(b)
			}
			draft.InfoDrafts = append(draft.InfoDrafts, RulingInfoDraft{
				UserID:           action.UserID,
				SeatNumber:       p.SeatNumber,
				PlayerName:       p.Name,
				RoleID:           "spy",
				TrueRole:         p.TrueRole,
				InfoType:         "grimoire",
				SuggestedMessage: msg,
				SuggestedContent: content,
				IsFalse:          isFalse,
				IsPoisoned:       gctx.PoisonedIDs[action.UserID],
				Warnings:         warnings,
			})
			continue
		}

		res, err := nightAgent.ResolveAbility(game.AbilityRequest{
			UserID:       action.UserID,
			RoleID:       action.RoleID,
			TargetIDs:    action.TargetIDs,
			IsFirstNight: isFirstNight,
			NightNumber:  previewState.NightCount,
		})
		if err != nil || res == nil || res.Information == nil {
			continue
		}
		contentJSON, _ := json.Marshal(res.Information.Content)
		draft.InfoDrafts = append(draft.InfoDrafts, RulingInfoDraft{
			UserID:           action.UserID,
			SeatNumber:       p.SeatNumber,
			PlayerName:       p.Name,
			RoleID:           action.RoleID,
			TrueRole:         p.TrueRole,
			InfoType:         res.Information.Type,
			SuggestedMessage: res.Message,
			SuggestedContent: string(contentJSON),
			IsFalse:          res.Information.IsFalse,
			IsPoisoned:       res.IsPoisoned,
			IsDrunk:          res.IsDrunk,
			Warnings:         warnings,
		})
	}

	return draft
}

type dmInfoOverride struct {
	Message string `json:"message"`
	IsFalse *bool  `json:"is_false,omitempty"`
}

// handleDMResolveNight applies the human Storyteller's manual night rulings and advances to day.
func handleDMResolveNight(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if err := requireHumanDM(state, cmd.ActorUserID); err != nil {
		return nil, nil, err
	}
	if (state.Phase != PhaseFirstNight && state.Phase != PhaseNight) || state.SubPhase != SubPhaseNightRuling {
		return nil, nil, fmt.Errorf("no pending night ruling to resolve")
	}

	var req struct {
		MayorBounceTarget string                    `json:"mayor_bounce_target"` // "" or "mayor" means mayor dies; valid uid means bounce to that player
		InfoOverrides     map[string]dmInfoOverride `json:"info_overrides"`      // userID -> custom message / is_false
	}
	_ = json.Unmarshal(cmd.Payload, &req)

	// Run night resolution with DM's explicit Mayor bounce choice (via custom single-purpose judge adapter)
	dmJudge := &dmMayorOverrideJudge{bounceTarget: req.MayorBounceTarget}
	var resolveEvents []types.Event
	if state.Edition == string(game.EditionBadMoonRising) || state.Edition == string(game.EditionSectsAndViolet) || isMixedEditionBoard(state) {
		resolveEvents = resolveNightAuto(state, cmd, dmJudge)
	} else {
		resolveEvents = resolveNightWithJudge(state, cmd, dmJudge)
	}
	events := append([]types.Event{}, resolveEvents...)

	stateCopy := state.Copy()
	applyResolveEffects(&stateCopy, resolveEvents)

	// Seed DreamerHistory from PendingRuling preview so Night 1 delivered pair and Night 2 pair always match!
	if state.PendingRuling != nil && len(state.PendingRuling.PreviewDreamerHistory) > 0 {
		snv := ensureSnVState(&stateCopy)
		if snv.DreamerHistory == nil {
			snv.DreamerHistory = make(map[string][2]string, len(state.PendingRuling.PreviewDreamerHistory))
		}
		for k, v := range state.PendingRuling.PreviewDreamerHistory {
			if _, exists := snv.DreamerHistory[k]; !exists {
				snv.DreamerHistory[k] = v
			}
		}
	}

	if stateCopy.Edition == string(game.EditionBadMoonRising) || stateCopy.Edition == string(game.EditionSectsAndViolet) || isMixedEditionBoard(stateCopy) {
		edInfos := distributeNightInfoAuto(stateCopy, cmd, nil)
		for i, ev := range edInfos {
			if ev.EventType != "night.info" {
				continue
			}
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			if ov, hasOv := req.InfoOverrides[pl["user_id"]]; hasOv {
				if ov.Message != "" {
					pl["message"] = ov.Message
				}
				if ov.IsFalse != nil {
					if *ov.IsFalse {
						pl["is_false"] = "true"
					} else {
						delete(pl, "is_false")
					}
				}
				b, _ := json.Marshal(pl)
				edInfos[i].Payload = b
			}
		}
		events = append(events, edInfos...)
		if pauseEvs := maybePauseForSecondPhaseNightWake(state, stateCopy, cmd, resolveEvents); len(pauseEvs) > 0 {
			events = append(events, pauseEvs...)
			return events, acceptedResult(cmd.CommandID), nil
		}
		events = append(events, newEvent(cmd, "phase.day", buildPhaseDayPayload(stateCopy, resolveEvents)))
		events = append(events, checkWinCondition(stateCopy, cmd)...)
		return events, acceptedResult(cmd.CommandID), nil
	}

	// Build final night.info events: start from draft/default and apply DM overrides
	draftByUser := map[string]RulingInfoDraft{}
	if state.PendingRuling != nil {
		for _, d := range state.PendingRuling.InfoDrafts {
			draftByUser[d.UserID] = d
		}
	}

	ctx := buildGameContextWithJudge(stateCopy, nil)
	agent := game.NewNightAgent(ctx)
	isFirstNight := stateCopy.Phase == PhaseFirstNight

	for _, action := range stateCopy.NightActions {
		if !action.Completed || !infoRoles[action.RoleID] {
			continue
		}
		if action.RoleID != "ravenkeeper" && isPlayerDeadInState(action.UserID, stateCopy) {
			continue
		}
		if action.RoleID == "ravenkeeper" && !isPlayerDeadInState(action.UserID, stateCopy) {
			continue
		}

		// Spy grimoire uses live post-resolution state unless DM overrode message
		if action.RoleID == "spy" {
			spyEvents := generateSpyGrimoire(ctx, action, cmd)
			events = append(events, spyEvents...)
			continue
		}

		infoType := action.RoleID
		contentStr := "{}"
		msg := ""
		isFalse := false

		if d, ok := draftByUser[action.UserID]; ok {
			infoType = d.InfoType
			contentStr = d.SuggestedContent
			msg = d.SuggestedMessage
			isFalse = d.IsFalse
		} else {
			if res, err := agent.ResolveAbility(game.AbilityRequest{
				UserID:       action.UserID,
				RoleID:       action.RoleID,
				TargetIDs:    action.TargetIDs,
				IsFirstNight: isFirstNight,
				NightNumber:  stateCopy.NightCount,
			}); err == nil && res != nil && res.Information != nil {
				infoType = res.Information.Type
				b, _ := json.Marshal(res.Information.Content)
				contentStr = string(b)
				msg = res.Message
				isFalse = res.Information.IsFalse
			}
		}

		if ov, hasOv := req.InfoOverrides[action.UserID]; hasOv {
			if ov.Message != "" {
				msg = ov.Message
			}
			if ov.IsFalse != nil {
				isFalse = *ov.IsFalse
			}
		}

		if msg == "" {
			continue
		}

		infoPayload := map[string]string{
			"user_id":   action.UserID,
			"role_id":   action.RoleID,
			"info_type": infoType,
			"content":   contentStr,
			"message":   msg,
		}
		if isFalse {
			infoPayload["is_false"] = "true"
		}
		events = append(events, newEvent(cmd, "night.info", infoPayload))
	}

	if pauseEvs := maybePauseForSecondPhaseNightWake(state, stateCopy, cmd, resolveEvents); len(pauseEvs) > 0 {
		events = append(events, pauseEvs...)
		return events, acceptedResult(cmd.CommandID), nil
	}
	events = append(events, newEvent(cmd, "phase.day", buildPhaseDayPayload(stateCopy, resolveEvents)))
	events = append(events, checkWinCondition(stateCopy, cmd)...)
	return events, acceptedResult(cmd.CommandID), nil
}

// dmMayorOverrideJudge feeds the human DM's explicit Mayor bounce choice into resolveDemonKill.
type dmMayorOverrideJudge struct {
	bounceTarget string
}

func (d *dmMayorOverrideJudge) JudgeSetup(_ context.Context, _ game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	return nil, fmt.Errorf("manual dm")
}
func (d *dmMayorOverrideJudge) JudgeMalfunctioningInfo(_ context.Context, _ game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	return nil, fmt.Errorf("manual dm")
}
func (d *dmMayorOverrideJudge) JudgeMisregistration(_ context.Context, _ game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	return nil, fmt.Errorf("manual dm")
}
func (d *dmMayorOverrideJudge) JudgeMayorBounce(_ context.Context, req game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	if d.bounceTarget == "" || d.bounceTarget == "mayor" || d.bounceTarget == req.MayorUserID {
		return &game.MayorBounceDecision{ShouldBounce: false, Reasoning: "真人说书人裁决镇长死亡"}, nil
	}
	for _, cid := range req.CandidateTargetIDs {
		if cid == d.bounceTarget {
			return &game.MayorBounceDecision{ShouldBounce: true, BounceTargetID: cid, Reasoning: "真人说书人手动指定弹刀目标"}, nil
		}
	}
	return &game.MayorBounceDecision{ShouldBounce: false, Reasoning: "真人说书人裁决镇长死亡"}, nil
}

// handleDMOverridePlayer lets the human Storyteller manually edit any player's Grimoire state
// (kill/revive, poison/unpoison, protect, red herring, ghost vote, role, reminders).
func handleDMOverridePlayer(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if err := requireHumanDM(state, cmd.ActorUserID); err != nil {
		return nil, nil, err
	}
	var payload map[string]string
	if err := json.Unmarshal(cmd.Payload, &payload); err != nil {
		return nil, nil, fmt.Errorf("invalid payload")
	}
	targetID := payload["user_id"]
	target, ok := state.Players[targetID]
	if !ok || target.IsDM {
		return nil, nil, ErrPlayerNotFound
	}

	// Auto-populate team if true_role changed without explicit team
	if newRole := payload["true_role"]; newRole != "" {
		if r := game.GetRoleByID(newRole); r != nil {
			if payload["team"] == "" {
				payload["team"] = string(r.Team)
			}
		} else {
			return nil, nil, fmt.Errorf("unknown role: %s", newRole)
		}
	}

	events := []types.Event{newEvent(cmd, "dm.player.updated", payload)}

	// Emit player-visible sync events when public/personal facts change
	if v, has := payload["alive"]; has {
		if v == "false" && target.Alive {
			dieEv := newEvent(cmd, "player.died", map[string]string{
				"user_id": targetID,
				"cause":   "storyteller",
			})
			events = append(events, dieEv)
			stCopy := state.Copy()
			applyEventsToState(&stCopy, events)
			events = append(events, checkWinCondition(stCopy, cmd)...)
		} else if v == "true" && !target.Alive {
			events = append(events, newEvent(cmd, "player.revived", map[string]string{
				"user_id": targetID,
			}))
		}
	}

	if newRole := payload["true_role"]; newRole != "" {
		perceived := payload["perceived_role"]
		if perceived == "" {
			if newRole == "drunk" && target.Role != "" && target.Role != "drunk" {
				perceived = target.Role
			} else {
				perceived = newRole
			}
		}
		events = append(events, newEvent(cmd, "role.assigned", map[string]string{
			"user_id":   targetID,
			"role":      perceived,
			"true_role": newRole,
			"team":      payload["team"],
		}))
	}

	return events, acceptedResult(cmd.CommandID), nil
}

// handleDMSendInfo sends a custom private night/storyteller info card to a player.
func handleDMSendInfo(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if err := requireHumanDM(state, cmd.ActorUserID); err != nil {
		return nil, nil, err
	}
	var payload map[string]string
	if err := json.Unmarshal(cmd.Payload, &payload); err != nil {
		return nil, nil, fmt.Errorf("invalid payload")
	}
	targetID := payload["user_id"]
	message := payload["message"]
	if targetID == "" || message == "" {
		return nil, nil, fmt.Errorf("user_id and message required")
	}
	target, ok := state.Players[targetID]
	if !ok || target.IsDM {
		return nil, nil, ErrPlayerNotFound
	}
	infoPayload := map[string]string{
		"user_id":   targetID,
		"role_id":   target.Role,
		"info_type": "storyteller_custom",
		"content":   `{"custom":true}`,
		"message":   message,
	}
	if payload["is_false"] == "true" {
		infoPayload["is_false"] = "true"
	}
	return []types.Event{newEvent(cmd, "night.info", infoPayload)}, acceptedResult(cmd.CommandID), nil
}

// handleDMAnnounce posts an official Storyteller announcement to public chat.
func handleDMAnnounce(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if err := requireHumanDM(state, cmd.ActorUserID); err != nil {
		return nil, nil, err
	}
	var payload map[string]string
	if err := json.Unmarshal(cmd.Payload, &payload); err != nil {
		return nil, nil, fmt.Errorf("invalid payload")
	}
	msg := payload["message"]
	if msg == "" {
		return nil, nil, fmt.Errorf("message required")
	}
	return []types.Event{newEvent(cmd, "public.chat", map[string]string{
		"message":     "【说书人播报】" + msg,
		"sender_name": "说书人",
		"sender_seat": "-1",
	})}, acceptedResult(cmd.CommandID), nil
}
