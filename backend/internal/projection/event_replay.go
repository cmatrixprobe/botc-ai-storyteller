package projection

import (
	"encoding/json"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// EventReplay advances the historical board and remembers which prior guest IDs
// belonged to the viewer's current seat in this match.
type EventReplay struct {
	state    engine.State
	viewerID string
	previous []seatSession
}

type seatSession struct {
	userID string
	after  int64
	before int64
}

func NewEventReplay(base engine.State, userID string, upcoming []types.Event) *EventReplay {
	return &EventReplay{state: base.Copy(), viewerID: userID, previous: previousSeatSessions(upcoming, userID)}
}

func (r *EventReplay) Advance(event types.Event) {
	var payload map[string]string
	_ = json.Unmarshal(event.Payload, &payload)
	r.state.Reduce(engine.EventPayload{Seq: event.Seq, Type: event.EventType, Actor: event.ActorUserID, Payload: payload})
}

func (r *EventReplay) Project(event types.Event) *types.ProjectedEvent {
	defer r.Advance(event)
	if pe := Project(event, r.state, ViewerForState(r.state, r.viewerID)); pe != nil {
		return pe
	}
	return r.projectInheritedInfo(event)
}

// Only personal Storyteller/game information transfers. Human whispers, old DM
// privileges, and private chat do not transfer with a seat.
func (r *EventReplay) projectInheritedInfo(event types.Event) *types.ProjectedEvent {
	if event.EventType != "night.info" && event.EventType != "team.recognition" {
		return nil
	}
	for _, session := range r.previous {
		if event.Seq <= session.after || event.Seq >= session.before {
			continue
		}
		if p, ok := r.state.Players[session.userID]; !ok || p.IsDM {
			return nil
		}
		projected := Project(event, r.state, types.Viewer{UserID: session.userID})
		if projected == nil {
			return nil
		}
		var data map[string]string
		if err := json.Unmarshal(projected.Data, &data); err != nil || data == nil {
			return nil
		}
		data["user_id"] = r.viewerID
		raw, err := json.Marshal(data)
		if err != nil {
			return nil
		}
		projected.Data = raw
		return projected
	}
	return nil
}

func previousSeatSessions(events []types.Event, userID string) []seatSession {
	var sessions []seatSession
	for i := len(events) - 1; i >= 0; i-- {
		event := events[i]
		previousID, boundary := seatReplayTransition(event, userID)
		if !boundary {
			continue
		}
		if len(sessions) > 0 {
			sessions[len(sessions)-1].after = event.Seq
		}
		if previousID == "" {
			break
		}
		sessions = append(sessions, seatSession{userID: previousID, before: event.Seq})
		userID = previousID
	}
	return sessions
}

// Stop at match/occupant changes. Only a normal same-nickname recovery continues
// the previous occupant's session; manually assigned replacements start fresh.
func seatReplayTransition(event types.Event, userID string) (previousID string, boundary bool) {
	switch event.EventType {
	case "game.started", "room.reset":
		return "", true
	case "player.joined":
		return "", event.ActorUserID == userID
	case "seat.rebound", "bot.taken_over", "player.left", "dm.claimed", "dm.released":
		// Decode only the lifecycle events relevant to the seat lineage.
	default:
		return "", false
	}
	var data map[string]string
	if err := json.Unmarshal(event.Payload, &data); err != nil {
		return "", false
	}
	switch event.EventType {
	case "seat.rebound":
		newID := data["new_user_id"]
		if newID == "" {
			newID = event.ActorUserID
		}
		oldID := data["old_user_id"]
		if newID == userID && (data["reason"] == "reclaimed_recovery_token" || data["reason"] == "reclaimed_same_nickname") && oldID != userID {
			return oldID, true
		}
		return "", newID == userID || oldID == userID
	case "bot.taken_over":
		return "", data["target_user_id"] == userID || data["bot_user_id"] == userID
	default:
		id := data["user_id"]
		if id == "" {
			id = event.ActorUserID
		}
		return "", id == userID
	}
}
