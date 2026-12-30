// engine_day_flow.go — 白天阶段辅助逻辑
//
// 提供白天阶段通用判断，以及少数白天能力直接触发入夜时的
// 夜晚过渡事件构造（如猎手命中恶魔后红唇女郎接任）。
//
// [IN]  internal/game（NightAction 生成）
// [IN]  internal/types（Event 类型）
// [POS] 白天到夜晚的过渡辅助层，避免把阶段跳转细节堆回 engine.go
package engine

import (
	"encoding/json"
	"sort"
	"strconv"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func isDaytimePhase(phase Phase) bool {
	return phase == PhaseDay || phase == PhaseNomination || phase == PhaseVoting
}

func buildNightTransitionEvents(state State, cmd types.CommandEnvelope) []types.Event {
	return buildNightTransitionEventsWithJudge(state, cmd, nil)
}

func buildNightTransitionEventsWithJudge(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	events := []types.Event{
		newEvent(cmd, "poison.cleared", nil),
		newEvent(cmd, "phase.night", nil),
	}
	applyEventsToState(&state, events)

	var queuedOtherNight []NightAction
	switch {
	case isMixedEditionBoard(state):
		queuedOtherNight = buildMixedNightOrder(state, false)
	case state.Edition == string(game.EditionBadMoonRising):
		queuedOtherNight = buildBMRNightOrder(state, false)
	case state.Edition == string(game.EditionSectsAndViolet):
		queuedOtherNight = buildSnVNightOrder(state, false)
	default:
		assignments := make(map[string]game.Assignment)
		for uid, player := range state.Players {
			if player.Alive && !player.IsDM {
				assignments[uid] = game.Assignment{
					UserID:        uid,
					TrueRole:      player.TrueRole,
					PerceivedRole: player.Role,
					Team:          game.Team(player.Team),
				}
			}
		}
		allRoles := game.GetAllRoles()
		nightActions := game.GenerateNightOrder(allRoles, assignments, false)
		queuedOtherNight = buildEngineNightActions(nightActions, false)
	}

	events = append(events, emitQueuedNightOrAutoDawn(state, cmd, judge, queuedOtherNight)...)
	return events
}

func hasEventType(events []types.Event, eventType string) bool {
	for _, event := range events {
		if event.EventType == eventType {
			return true
		}
	}
	return false
}

func buildPhaseDayPayload(state State, events []types.Event) map[string]string {
	seatNumbers := collectNightDeathSeatNumbers(state, events)
	payload := map[string]string{
		"night_deaths": "[]",
		"day_count":    strconv.Itoa(state.DayCount + 1),
	}

	encoded, err := json.Marshal(seatNumbers)
	if err == nil {
		payload["night_deaths"] = string(encoded)
	}

	return payload
}

func collectNightDeathSeatNumbers(state State, events []types.Event) []int {
	seen := make(map[int]struct{})
	seatNumbers := make([]int, 0)

	for _, event := range events {
		if event.EventType != "player.died" {
			continue
		}

		var payload map[string]string
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			continue
		}

		player, ok := state.Players[payload["user_id"]]
		if !ok || player.SeatNumber <= 0 {
			continue
		}
		if _, exists := seen[player.SeatNumber]; exists {
			continue
		}

		seen[player.SeatNumber] = struct{}{}
		seatNumbers = append(seatNumbers, player.SeatNumber)
	}

	sort.Ints(seatNumbers)
	return seatNumbers
}
