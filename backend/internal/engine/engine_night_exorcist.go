// Night-order gate for an Exorcist's action before the real Demon is prompted.
package engine

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// NightActionDidNotWake distinguishes a suppressed action from a submitted one.
const NightActionDidNotWake = "did_not_wake"

func newBMRNightRunCtx(state State) *bmrNightRunCtx {
	choices := make(map[string]string)
	maps.Copy(choices, state.NightPreKillChoices)
	return &bmrNightRunCtx{preChoices: choices}
}

func (ctx *bmrNightRunCtx) choosePreTarget(state State, judge game.StorytellerJudge, kind, actorID string, candidates []string) string {
	if saved := ctx.preChoices[kind]; slices.Contains(candidates, saved) {
		return saved
	}
	choice := askBMRTargetChoice(state, judge, kind, actorID, candidates)
	if ctx.preChoices != nil {
		ctx.preChoices[kind] = choice
	}
	return choice
}

func prepareBMRBeforeDemon(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge) (State, []types.Event, *bmrNightRunCtx) {
	working := state.Copy()
	ctx := newBMRNightRunCtx(state)
	events := resolveNightBMRPre(working, cmd, judge, ctx)
	applyEventsToState(&working, events)
	exorcism := resolveNightBMRExorcist(working, cmd, ctx)
	applyEventsToState(&working, exorcism)
	return working, append(events, exorcism...), ctx
}

type mixedPreKill struct {
	tb                 tbNightPreContext
	bmr                *bmrNightRunCtx
	pithagCreatedDemon bool
}

func prepareMixedBeforeDemon(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, editions [3]bool) (State, []types.Event, mixedPreKill) {
	hasTB, hasBMR, hasSnV := editions[0], editions[1], editions[2]
	working := state.Copy()
	var all []types.Event
	var tbPre tbNightPreContext
	bmrCtx := newBMRNightRunCtx(state)
	pithagCreatedDemon := false

	// === PHASE 1: Pre-kill (Preacher/Widow -> TB Poisoner/Monk/Butler -> BMR Pre -> SnV Philosopher/SnakeCharmer/Witch/Cerenovus/PitHag -> BMR Exorcist) ===
	if hasExperimentalRoles(working) {
		evs := resolveNightExpPre(working, cmd)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasTB {
		var evs []types.Event
		evs, tbPre = resolveNightTBPre(working, cmd)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasBMR {
		evs := resolveNightBMRPre(working, cmd, judge, bmrCtx)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	if hasSnV {
		var evs []types.Event
		evs, pithagCreatedDemon = resolveNightSnVPre(working, cmd)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}
	// Official night order: Exorcist (22) runs AFTER Snake Charmer (12) & Pit-Hag (16), BEFORE all Demons (24-33)!
	if hasBMR {
		evs := resolveNightBMRExorcist(working, cmd, bmrCtx)
		all = append(all, evs...)
		applyEventsToState(&working, evs)
	}

	return working, all, mixedPreKill{tbPre, bmrCtx, pithagCreatedDemon}
}

// nextNightWake skips only a bound real-Demon action. In particular, a Lunatic's fake attack
// and a later Barber prompt must not be suppressed. Persist any random/judged drink choices so
// the same pre-kill effects apply at dawn, including after a reconnect/reload.
func nextNightWake(state *State, cmd types.CommandEnvelope, judge game.StorytellerJudge) (events []types.Event, prompted bool) {
	for _, action := range state.NightActions {
		if action.Completed {
			continue
		}
		gate, blocked := exorcistWakeGate(*state, cmd, judge, action)
		applyEventsToState(state, gate)
		events = append(events, gate...)
		if !blocked {
			return append(events, buildPromptEvent(cmd, action)), true
		}
		skipped := newEvent(cmd, "night.action.completed", map[string]string{
			"user_id": action.UserID, "role_id": action.RoleID, "targets": "[]", "result": NightActionDidNotWake,
		})
		applyEventsToState(state, []types.Event{skipped})
		events = append(events, skipped)
	}
	return events, false
}

func exorcistWakeGate(state State, cmd types.CommandEnvelope, judge game.StorytellerJudge, action NightAction) ([]types.Event, bool) {
	// A human Storyteller may change pre-kill rulings after actions are collected.
	if state.Phase != PhaseNight || hasHumanDM(state) || !game.IsDemonRole(action.RoleID) {
		return nil, false
	}
	exorcist, ok := findFirstCompletedActionForRole(state, "exorcist")
	if !ok || !slices.Contains(exorcist.TargetIDs, action.UserID) {
		return nil, false
	}
	var working State
	var ctx *bmrNightRunCtx
	if isMixedEditionBoard(state) {
		tb, bmr, snv := detectPresentEditions(state)
		var pre mixedPreKill
		working, _, pre = prepareMixedBeforeDemon(state, cmd, judge, [3]bool{tb, bmr, snv})
		ctx = pre.bmr
	} else {
		working, _, ctx = prepareBMRBeforeDemon(state, cmd, judge)
	}
	var events []types.Event
	if len(ctx.preChoices) > 0 {
		if raw, err := json.Marshal(ctx.preChoices); err == nil {
			events = append(events, newEvent(cmd, "night.pre_kill_choices", map[string]string{"choices": string(raw)}))
		}
	}
	// The queued Demon can have changed character or seat during the pre-kill preview.
	blocked := working.DemonID == action.UserID && working.Players[action.UserID].TrueRole == action.RoleID &&
		working.BMR != nil && working.BMR.ExorcisedDemonTonight
	return events, blocked
}
