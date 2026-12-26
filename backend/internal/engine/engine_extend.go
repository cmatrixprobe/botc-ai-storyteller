// Package engine 白天讨论延长时间命令
//
// 玩家在白天讨论阶段可发送 extend_time 命令延长讨论时间，
// 每天最多 MaxExtensions 次，每次延长 ExtensionDurationSec 秒。
package engine

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// handleExtendTime processes the extend_time command.
// Only valid during PhaseDay + SubPhaseDiscussion, within MaxExtensions limit.
func handleExtendTime(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseDay && state.Phase != PhaseNomination {
		return nil, nil, fmt.Errorf("engine.handleExtendTime: can only extend during day or nomination")
	}
	isPrivileged := cmd.ActorUserID == state.OwnerID || state.Players[cmd.ActorUserID].IsDM || cmd.ActorUserID == "autodm"
	if !isPrivileged && state.ExtensionsUsed >= state.Config.MaxExtensions {
		return nil, nil, fmt.Errorf("engine.handleExtendTime: max extensions reached (%d/%d)", state.ExtensionsUsed, state.Config.MaxExtensions)
	}

	extSec := state.Config.ExtensionDurationSec
	if extSec <= 0 {
		extSec = 120
	}
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	if ds, ok := payload["duration_sec"]; ok && ds != "" {
		if parsed, err := json.Number(ds).Int64(); err == nil && parsed >= 30 && parsed <= 900 {
			extSec = int(parsed)
		}
	}
	baseMs := time.Now().UnixMilli()
	if state.PhaseEndsAt > baseMs {
		baseMs = state.PhaseEndsAt
	}
	newDeadline := baseMs + int64(extSec)*1000
	remaining := state.Config.MaxExtensions - state.ExtensionsUsed - 1
	if remaining < 0 {
		remaining = 0
	}

	event := newEvent(cmd, "time.extended", map[string]string{
		"deadline":             fmt.Sprintf("%d", newDeadline),
		"extensions_remaining": fmt.Sprintf("%d", remaining),
	})

	return []types.Event{event}, acceptedResult(cmd.CommandID), nil
}
