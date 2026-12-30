// Mezepheles separates a private acknowledgement from actual conversion eligibility.
package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func hasMezephelesRegistration(ex *ExpState) bool {
	return ex.MezephelesRegistered || ex.MezephelesPendingID != "" || ex.MezephelesConvertedID != ""
}

func livingMezepheles(state State) string {
	for uid, p := range state.Players {
		if p.TrueRole == "mezepheles" && p.Alive && !p.IsDM {
			return uid
		}
	}
	return ""
}

func checkMezephelesPublicChat(state State, cmd types.CommandEnvelope, message string) []types.Event {
	if !isDaytimePhase(state.Phase) || state.Exp == nil || state.Exp.MezephelesWord == "" || hasMezephelesRegistration(state.Exp) {
		return nil
	}
	mez := livingMezepheles(state)
	p := state.Players[cmd.ActorUserID]
	if mez == "" || p.IsDM || !p.Alive || p.Team != "good" || !strings.Contains(message, state.Exp.MezephelesWord) {
		return nil
	}
	return registerMezephelesWord(state, cmd, mez, cmd.ActorUserID, "已登记密语触发。")
}

func registerMezephelesWord(state State, cmd types.CommandEnvelope, mez, target, message string) []types.Event {
	ex := state.Exp.Copy()
	ex.MezephelesRegistered = true
	if !isExpPlayerMalfunctioning(state, mez) && state.Players[target].Team == "good" {
		ex.MezephelesPendingID = target
	}
	return []types.Event{emitExpPatchEvent(cmd, ex), newEvent(cmd, "night.info", map[string]string{
		"user_id": mez, "role_id": "mezepheles", "info_type": "mezepheles_confirm", "message": message,
	})}
}

// resolveMezephelesRegistration consumes the registration even when it cannot resolve.
// The caller shares the updated player map for subsequent Farmer target selection.
func resolveMezephelesRegistration(state State, cmd types.CommandEnvelope, ex *ExpState) []types.Event {
	targetID := ex.MezephelesPendingID
	registered := ex.MezephelesRegistered || targetID != ""
	ex.MezephelesRegistered = false
	ex.MezephelesPendingID = ""
	if !registered || ex.MezephelesConvertedID != "" {
		return nil
	}
	mez := livingMezepheles(state)
	target, ok := state.Players[targetID]
	if mez != "" && !isExpPlayerMalfunctioning(state, mez) && ok && target.Team == "good" {
		ex.MezephelesConvertedID = targetID
		target.Team = "evil"
		state.Players[targetID] = target
		return []types.Event{newEvent(cmd, "player.alignment.changed", map[string]string{
			"user_id": targetID, "team": "evil", "reason": "mezepheles_word",
		})}
	}
	var events []types.Event
	for uid, p := range state.Players {
		if p.TrueRole == "mezepheles" && !p.IsDM {
			events = append(events, newEvent(cmd, "night.info", map[string]string{
				"user_id": uid, "role_id": "mezepheles", "info_type": "mezepheles_registration_expired",
			}))
		}
	}
	return events
}

// handleMezephelesConfirm lets Mezepheles confirm during an in-person / voice game which living player
// verbally spoke the secret word, arming night-time conversion cleanly without needing ASR.
func handleMezephelesConfirm(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("灵言师只能在白天确认密语触发")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || !actor.Alive || actor.IsDM || actor.TrueRole != "mezepheles" {
		return nil, nil, fmt.Errorf("只有存活的灵言师可以使用此功能")
	}
	if state.Exp == nil || state.Exp.MezephelesWord == "" {
		return nil, nil, fmt.Errorf("当前局未配置灵言密语")
	}
	if hasMezephelesRegistration(state.Exp) {
		return nil, nil, fmt.Errorf("灵言密语转化已经登记或生效")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	targetID := strings.TrimSpace(payload["target"])
	if targetID == "" || targetID == cmd.ActorUserID {
		return nil, nil, fmt.Errorf("请选择另一名说出密语的存活玩家")
	}
	target, exists := state.Players[targetID]
	if !exists || target.IsDM || !target.Alive {
		return nil, nil, fmt.Errorf("目标玩家必须存活")
	}

	message := fmt.Sprintf("已登记 %d号玩家 说出密语【%s】（若对方为善良玩家且能力生效，将于今晚转为邪恶阵营）。", target.SeatNumber, state.Exp.MezephelesWord)
	return registerMezephelesWord(state, cmd, cmd.ActorUserID, targetID, message), acceptedResult(cmd.CommandID), nil
}
