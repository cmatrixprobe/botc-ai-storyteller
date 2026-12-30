// Package projection 事件可见性过滤与状态投影
//
// [IN]  internal/engine（State 结构体）
// [IN]  internal/types（Event、Viewer、ProjectedEvent 类型）
// [OUT] api（状态脱敏返回前端）
// [OUT] realtime（WebSocket 事件过滤）
// [OUT] room（广播前事件过滤）
// [POS] 安全层，确保每个玩家只能看到自己权限内的信息
package projection

import (
	"encoding/json"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// ViewerForState derives viewer privileges from the projected engine state.
// Room membership only controls room access; visibility privileges come from
// the actual in-game player state.
func ViewerForState(state engine.State, userID string) types.Viewer {
	viewer := types.Viewer{UserID: userID}
	if player, ok := state.Players[userID]; ok && player.IsDM {
		viewer.IsDM = true
	}
	return viewer
}

// ProjectEventStream projects an ordered event stream while advancing state
// incrementally, so historical events are filtered against the state that
// existed when each event occurred.
func ProjectEventStream(baseState engine.State, events []types.Event, userID string) []types.ProjectedEvent {
	replay := NewEventReplay(baseState, userID, events)
	projected := make([]types.ProjectedEvent, 0, len(events))
	for _, event := range events {
		if pe := replay.Project(event); pe != nil {
			projected = append(projected, *pe)
		}
	}
	return projected
}

func Project(event types.Event, state engine.State, viewer types.Viewer) *types.ProjectedEvent {
	if !allowed(event, state, viewer) {
		return nil
	}
	return &types.ProjectedEvent{
		RoomID:      event.RoomID,
		Seq:         event.Seq,
		EventType:   event.EventType,
		ActorUserID: event.ActorUserID,
		Data:        sanitizePayload(event, viewer),
		ServerTS:    event.ServerTimestampMs,
	}
}

func allowed(event types.Event, state engine.State, viewer types.Viewer) bool {
	if viewer.IsDM {
		return true
	}
	switch event.EventType {
	case "player.poisoned", "player.protected", "demon.changed", "red_herring.assigned", "poison.cleared":
		return false
	case "reminder.added":
		// Only deliver player-known UI state reminders strictly to that player; never broadcast Butler master/secret reminders!
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		if viewer.UserID != payload["user_id"] {
			return false
		}
		r := payload["reminder"]
		return r == "slayer_claim_used" || (len(r) > 7 && r[:7] == "master:")
	case "action.reminder":
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		return viewer.UserID == payload["user_id"]
	case "poison.rollback":
		// Internal resolution event; never shown to players
		return false
	// FIX-6: Filter evil_team.chat so only evil players (excluding Marionette!) can see it
	case "evil_team.chat":
		player, ok := state.Players[viewer.UserID]
		if !ok {
			return false
		}
		return player.Team == "evil" && player.TrueRole != "marionette"
	case "night.info":
		// Only the target player sees their own night info
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		return viewer.UserID == payload["user_id"]
	case "team.recognition":
		// Only the target evil player sees their team recognition
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		return viewer.UserID == payload["user_id"]
	case "night.action.queued", "night.pre_kill_choices", "night.ruling.pending", "dm.player.updated", "bmr.state.patch", "snv.state.patch", "exp.state.patch", "ravenkeeper.pending", "ravenkeeper.resolved", "barber_swap.pending", "barber_swap.resolved", "night.deaths.recorded":
		// Internal/DM-only state events; players see projected effects only
		return false
	case "player.alignment.changed":
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		return viewer.UserID == payload["user_id"]
	case "ai.decision":
		// Contains sensitive data (roles, results, poison status); DM only
		return false
	case "night.action.prompt", "night.action.completed":
		// Allow players to see their own night action events
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		return viewer.UserID == payload["user_id"] && payload["result"] != engine.NightActionDidNotWake
	case "bluffs.assigned":
		// Only the demon should see bluffs
		return viewer.UserID == state.DemonID
	case "whisper.sent":
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		sender := event.ActorUserID
		recipient := payload["to_user_id"]
		return viewer.UserID == sender || viewer.UserID == recipient
	case "role.assigned", "role.changed":
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		return viewer.UserID == payload["user_id"]
	case "action.requested":
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		return viewer.UserID == payload["user_id"]
	case "ability.resolved":
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		target := payload["target_user_id"]
		return viewer.UserID == event.ActorUserID || viewer.UserID == target
	default:
		return true
	}
}

func sanitizePayload(event types.Event, viewer types.Viewer) json.RawMessage {
	if !viewer.IsDM && (event.EventType == "role.assigned" || event.EventType == "role.changed") {
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		if viewer.UserID != payload["user_id"] {
			return []byte(`{}`)
		}
		// Show the character and alignment the player was told.
		if team := disguisedTeam(payload["true_role"], payload["role"]); team != "" {
			payload["team"] = team
		}
		delete(payload, "true_role")
		delete(payload, "is_demon")
		delete(payload, "is_minion")
		delete(payload, "spy_apparent_role")
		b, _ := json.Marshal(payload)
		return b
	}
	// Strip is_false / is_poisoned / is_drunk from night.info — players must never know if info is real/fake or poisoned (N01)
	if !viewer.IsDM && event.EventType == "night.info" {
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		delete(payload, "is_false")
		delete(payload, "is_poisoned")
		delete(payload, "is_drunk")
		b, _ := json.Marshal(payload)
		return b
	}
	// Strip bluffs from team.recognition for minions (only demon gets bluffs)
	if !viewer.IsDM && event.EventType == "team.recognition" {
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		if payload["user_id"] != payload["demon_id"] {
			delete(payload, "bluffs")
		}
		b, _ := json.Marshal(payload)
		return b
	}
	// Strip secret night-death causes for non-DM viewers so roles (starpass, fanggu_jump,
	// mayor bounce, gambler, gossip, godfather, assassin, demon type, etc.) are never leaked.
	if !viewer.IsDM && event.EventType == "player.died" {
		var payload map[string]string
		_ = json.Unmarshal(event.Payload, &payload)
		if payload == nil {
			payload = map[string]string{}
		}
		switch payload["cause"] {
		case "execution", "slayer":
			// Publicly visible daytime death causes
		default:
			payload["cause"] = "night"
		}
		b, _ := json.Marshal(payload)
		return b
	}
	return event.Payload
}

func ProjectedState(state engine.State, viewer types.Viewer) engine.State {
	cp := state.Copy()
	if !viewer.IsDM && state.Phase != engine.PhaseEnded {
		viewerPlayer, hasViewer := state.Players[viewer.UserID]
		isMarionette := hasViewer && viewerPlayer.TrueRole == "marionette"
		isEvilViewer := hasViewer && viewerPlayer.Team == "evil" && !isMarionette

		// Evil team members (except Marionette!) retain knowledge of their Demon & fellow Minions.
		if !isEvilViewer {
			cp.DemonID = ""
			cp.MinionIDs = nil
		}
		if viewer.UserID != state.DemonID {
			cp.BluffRoles = nil
		}
		// FIX-5: Clear sensitive fields that leak game info to players
		cp.NightActions = nil
		cp.CurrentAction = 0
		cp.NightPreKillChoices = nil
		cp.DaytimeDeath = false
		cp.DaytimeOutsiderDeath = false
		cp.AIDecisionLog = nil
		cp.PendingRuling = nil
		cp.PendingNightPrompt = nil
		cp.BMR = nil
		cp.SnV = nil
		cp.Exp = nil
		cp.RedHerringID = ""
		cp.PendingDeaths = nil
		cp.ScarletWomanTriggered = false
		cp.AwaitingRavenkeeper = false
		cp.RavenkeeperPendingID = ""
		cp.AwaitingBarberSwap = false
		cp.BarberSwapDemonID = ""
		cp.PendingNightDeathSeats = nil

		// Project the viewer's own currently-active night prompt (strictly self-only, zero leak about others)
		// so page refreshes, app reopens, or dropped WS frames never strand the active player on "夜幕降临…".
		if (state.Phase == engine.PhaseFirstNight || state.Phase == engine.PhaseNight) && state.PendingRuling == nil {
			if state.AwaitingRavenkeeper && state.RavenkeeperPendingID == viewer.UserID {
				cp.PendingNightPrompt = &engine.NightPromptInfo{
					RoleID:     "ravenkeeper",
					ActionType: "select_one",
				}
			} else if state.AwaitingBarberSwap && state.BarberSwapDemonID == viewer.UserID {
				cp.PendingNightPrompt = &engine.NightPromptInfo{
					RoleID:     "barber_swap",
					ActionType: "select_two",
				}
			} else if !state.AwaitingRavenkeeper && !state.AwaitingBarberSwap {
				for _, a := range state.NightActions {
					if a.Completed {
						continue
					}
					if a.UserID == viewer.UserID {
						actionType := a.ActionType
						if actionType == "" {
							if r := game.GetRoleByID(a.RoleID); r != nil {
								if state.Phase == engine.PhaseFirstNight {
									actionType = string(r.FirstNightActionType)
								} else {
									actionType = string(r.NightActionType)
								}
							}
						}
						cp.PendingNightPrompt = &engine.NightPromptInfo{
							RoleID:     a.RoleID,
							ActionType: actionType,
							Order:      a.Order,
						}
					}
					break
				}
			}
		}

		// Project Philosopher's own gained ability role strictly to the Philosopher player (D05)
		philAbilityForViewer := ""
		if state.SnV != nil && state.SnV.PhilosopherUsed && state.SnV.PhilosopherID == viewer.UserID && state.SnV.PhilosopherAbilityRole != "" {
			philAbilityForViewer = state.SnV.PhilosopherAbilityRole
		}
		// Project active Cerenovus madness role & pending challenge strictly to the mad player
		cereMadForViewer := ""
		cereChallengePending := false
		if state.SnV != nil && state.SnV.CerenovusTargetID == viewer.UserID && state.SnV.CerenovusMadRole != "" {
			cereMadForViewer = state.SnV.CerenovusMadRole
			cereChallengePending = state.SnV.CerenovusChallengePending
		}
		// Project Cerenovus challenge capability strictly to Cerenovus (never leaks poison!)
		cereCanChallenge := false
		cereTargetSeat := 0
		if hasViewer && viewerPlayer.TrueRole == "cerenovus" && state.SnV != nil && state.SnV.CerenovusChosenTargetID != "" {
			if tp, ok := state.Players[state.SnV.CerenovusChosenTargetID]; ok && tp.Alive {
				cereTargetSeat = tp.SeatNumber
				cereCanChallenge = state.SnV.CerenovusChallengeDay != state.DayCount
			}
		}
		// Project Mezepheles secret word & used flag strictly to Mezepheles
		mezWordForViewer := ""
		mezUsedForViewer := false
		mezConvertedForViewer := false
		if hasViewer && viewerPlayer.TrueRole == "mezepheles" && state.Exp != nil {
			mezWordForViewer = state.Exp.MezephelesWord
			mezConvertedForViewer = state.Exp.MezephelesConvertedID != ""
			mezUsedForViewer = mezConvertedForViewer || state.Exp.MezephelesRegistered || state.Exp.MezephelesPendingID != ""
		}

		for id, p := range cp.Players {
			visibleTeam := disguisedTeam(p.TrueRole, p.Role)
			p.TrueRole = ""
			// Never leak poison/protection/spy disguise/secret reminders to non-DM players (N01)
			p.IsPoisoned = false
			p.IsProtected = false
			p.SpyApparentRole = ""
			p.ButlerMaster = ""
			p.CerenovusMadRole = ""
			p.CerenovusChallengePending = false
			p.CerenovusCanChallenge = false
			p.CerenovusTargetSeat = 0
			p.MezephelesWord = ""
			p.MezephelesUsed = false
			p.MezephelesConverted = false
			if id == viewer.UserID {
				// Present the team of the disguise without granting its permissions.
				if visibleTeam != "" {
					p.Team = visibleTeam
				}
				if philAbilityForViewer != "" {
					p.PhilosopherAbilityRole = philAbilityForViewer
				}
				if cereMadForViewer != "" {
					p.CerenovusMadRole = cereMadForViewer
					p.CerenovusChallengePending = cereChallengePending
				}
				if cereTargetSeat > 0 {
					p.CerenovusCanChallenge = cereCanChallenge
					p.CerenovusTargetSeat = cereTargetSeat
				}
				if mezWordForViewer != "" {
					p.MezephelesWord = mezWordForViewer
					p.MezephelesUsed = mezUsedForViewer
					p.MezephelesConverted = mezConvertedForViewer
				}
				// Keep only player-known UI state reminders (e.g., slayer_claim_used)
				var safeReminders []string
				for _, r := range p.Reminders {
					if r == "slayer_claim_used" || (len(r) > 7 && r[:7] == "master:") {
						safeReminders = append(safeReminders, r)
					}
				}
				p.Reminders = safeReminders
			} else {
				p.Team = ""
				p.Role = ""
				p.Reminders = nil
				p.PhilosopherAbilityRole = ""
			}
			p.NightInfo = nil
			cp.Players[id] = p
		}
	}
	return cp
}

// disguisedTeam is for the target's display only, not event authorization.
func disguisedTeam(trueRole, shownRole string) string {
	switch {
	case trueRole == "marionette":
		return "good"
	case trueRole == "lunatic" && game.IsDemonRole(shownRole):
		return "evil"
	default:
		return ""
	}
}
