// engine_mixed.go — 跨剧本自由混搭（TB + BMR + SnV 72 角色混合板子）的夜晚统一路由
package engine

import (
	"encoding/json"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

var roleEditionIndex = func() map[string]game.Edition {
	idx := make(map[string]game.Edition, 80)
	for _, ed := range game.SupportedEditions() {
		for _, rt := range []game.RoleType{game.RoleTownsfolk, game.RoleOutsider, game.RoleMinion, game.RoleDemon} {
			for _, r := range game.GetRolesByEditionAndType(ed, rt) {
				idx[r.ID] = ed
			}
		}
	}
	return idx
}()

func detectPresentEditions(state State) (hasTB, hasBMR, hasSnV bool) {
	check := func(roleID string) {
		if roleID == "" {
			return
		}
		ed, ok := roleEditionIndex[roleID]
		if !ok {
			return
		}
		switch ed {
		case game.EditionBadMoonRising:
			hasBMR = true
		case game.EditionSectsAndViolet:
			hasSnV = true
		case game.EditionTroubleBrewing:
			hasTB = true
		}
	}
	for _, p := range state.Players {
		if p.IsDM {
			continue
		}
		check(p.TrueRole)
		check(p.Role)
	}
	return
}

func isMixedEditionBoard(state State) bool {
	hasTB, hasBMR, hasSnV := detectPresentEditions(state)
	count := 0
	if hasTB {
		count++
	}
	if hasBMR {
		count++
	}
	if hasSnV {
		count++
	}
	return count > 1
}

// resolveNightAuto routes night resolution cleanly:
// - Single-edition games run their exact native resolver (zero behavioral drift).
// - Mixed-edition custom boards run every active edition's resolver sequentially so
//   all 72 implemented roles work together seamlessly.
func resolveNightAuto(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	if !isMixedEditionBoard(state) {
		switch state.Edition {
		case string(game.EditionBadMoonRising):
			return resolveNightBMR(state, cmd, judge)
		case string(game.EditionSectsAndViolet):
			return resolveNightSnV(state, cmd, judge)
		default:
			return resolveNightWithJudge(state, cmd, judge)
		}
	}

	hasTB, hasBMR, hasSnV := detectPresentEditions(state)
	working := state.Copy()
	var all []types.Event

	if hasTB {
		evs := resolveNightWithJudge(working, cmd, judge)
		all = append(all, evs...)
		applyResolveEffects(&working, evs)
	}
	if hasBMR {
		evs := resolveNightBMR(working, cmd, judge)
		all = append(all, evs...)
		applyResolveEffects(&working, evs)
	}
	if hasSnV {
		evs := resolveNightSnV(working, cmd, judge)
		all = append(all, evs...)
		applyResolveEffects(&working, evs)
	}
	return all
}

// distributeNightInfoAuto routes night info distribution cleanly for single or mixed editions,
// deduplicating first-night team.recognition events when multiple resolvers run.
func distributeNightInfoAuto(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) []types.Event {
	if !isMixedEditionBoard(state) {
		switch state.Edition {
		case string(game.EditionBadMoonRising):
			return distributeNightInfoBMR(state, cmd, judge)
		case string(game.EditionSectsAndViolet):
			return distributeNightInfoSnV(state, cmd, judge)
		default:
			return distributeNightInfoWithJudge(state, cmd, judge)
		}
	}

	hasTB, hasBMR, hasSnV := detectPresentEditions(state)
	var raw []types.Event
	if hasTB {
		raw = append(raw, distributeNightInfoWithJudge(state, cmd, judge)...)
	}
	if hasBMR {
		raw = append(raw, distributeNightInfoBMR(state, cmd, judge)...)
	}
	if hasSnV {
		raw = append(raw, distributeNightInfoSnV(state, cmd, judge)...)
	}

	// Deduplicate team.recognition per user_id across chained edition distributors.
	seenRecog := make(map[string]bool)
	out := make([]types.Event, 0, len(raw))
	for _, ev := range raw {
		if ev.EventType == "team.recognition" {
			var pl map[string]string
			_ = json.Unmarshal(ev.Payload, &pl)
			uid := pl["user_id"]
			if uid != "" {
				if seenRecog[uid] {
					continue
				}
				seenRecog[uid] = true
			}
		}
		out = append(out, ev)
	}
	return out
}
