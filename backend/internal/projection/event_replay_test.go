package projection

import (
	"encoding/json"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestSeatReplayBoundariesAndRepeatedRecovery(t *testing.T) {
	base := engine.NewState("replay")
	add := func(events []types.Event, kind, actor, payload string) []types.Event {
		return append(events, types.Event{Seq: int64(len(events) + 1), EventType: kind, ActorUserID: actor, Payload: json.RawMessage(payload)})
	}
	events := add(nil, "player.joined", "a", `{"name":"Alex"}`)
	events = add(events, "game.started", "a", `{}`)
	events = add(events, "night.info", "dm", `{"user_id":"a","message":"previous match"}`)
	events = add(events, "room.reset", "a", `{}`)
	events = add(events, "game.started", "a", `{}`)
	events = add(events, "night.info", "dm", `{"user_id":"a","message":"first card"}`)
	events = add(events, "seat.rebound", "b", `{"old_user_id":"a","new_user_id":"b","reason":"reclaimed_same_nickname"}`)
	events = add(events, "night.info", "dm", `{"user_id":"b","message":"second card"}`)
	events = add(events, "seat.rebound", "c", `{"old_user_id":"b","new_user_id":"c","reason":"reclaimed_same_nickname"}`)
	assertReplayPrivateSeqs(t, base, events, "c", []int64{6, 8})
	events = add(events, "seat.rebound", "host", `{"old_user_id":"c","new_user_id":"replacement","reason":"host_assigned"}`)
	assertReplayPrivateSeqs(t, base, events, "replacement", nil)
}

func assertReplayPrivateSeqs(t *testing.T, base engine.State, events []types.Event, uid string, want []int64) {
	t.Helper()
	var got []int64
	for _, pe := range ProjectEventStream(base, events, uid) {
		if pe.EventType != "night.info" {
			continue
		}
		var data map[string]string
		if err := json.Unmarshal(pe.Data, &data); err != nil || data["user_id"] != uid {
			t.Fatalf("unexpected projected payload %s: %v", pe.Data, err)
		}
		got = append(got, pe.Seq)
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
