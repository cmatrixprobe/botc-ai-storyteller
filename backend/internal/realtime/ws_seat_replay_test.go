package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestWS_SeatHistoryReplaysOnlyToReclaimedGuestAcrossPages(t *testing.T) {
	_, st, jwt, _, server, cleanup := setupTestWSServer(t)
	defer cleanup()
	ctx := context.Background()
	rid := "room-seat-history"
	now := time.Now().UTC()
	if err := st.CreateRoom(ctx, store.Room{ID: rid, CreatedAt: now, Status: "in_game", CreatedBy: "old"}); err != nil {
		t.Fatal(err)
	}
	events := []store.StoredEvent{}
	add := func(kind, user, data string) {
		seq := int64(len(events) + 1)
		events = append(events, store.StoredEvent{RoomID: rid, Seq: seq, EventID: fmt.Sprint(seq), EventType: kind, ActorUserID: user, PayloadJSON: data, ServerTime: now})
	}
	add("player.joined", "old", `{"name":"Alex","seat_number":"1"}`)
	add("game.started", "old", `{}`)
	add("night.info", "system", `{"user_id":"old","info_type":"savant","message":"savant-secret","is_false":"true"}`)
	add("night.info", "system", `{"user_id":"other","message":"other-secret"}`)
	add("whisper.sent", "old", `{"to_user_id":"other","message":"whisper-secret"}`)
	for i := 0; i <= wsHistoryBatch; i++ {
		add("public.chat", "old", `{"message":"hello"}`)
	}
	add("seat.rebound", "new", `{"old_user_id":"old","new_user_id":"new","name":"Alex","reason":"reclaimed_same_nickname"}`)
	if err := st.AppendEvents(ctx, rid, events, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"new", "visitor"} {
		t.Run(uid, func(t *testing.T) {
			if err := st.AddRoomMember(ctx, store.RoomMember{RoomID: rid, UserID: uid, Role: "player", Joined: now}); err != nil {
				t.Fatal(err)
			}
			token, err := jwt.Generate(uid)
			if err != nil {
				t.Fatal(err)
			}
			conn := dialTestWS(t, server, token)
			defer conn.Close()
			writeWSJSON(t, conn, WSMessage{Type: "subscribe", Payload: mustMarshal(SubscribePayload{RoomID: rid})})
			seen := 0
			for {
				msg := readWSMsg(t, conn, 3*time.Second)
				if msg.Type == "subscribed" {
					break
				}
				if msg.Type == "event" {
					seen += checkSeatReplayEvent(t, msg)
				}
			}
			if (uid == "new" && seen != 1) || (uid == "visitor" && seen != 0) {
				t.Fatalf("unexpected private info count: %d", seen)
			}
		})
	}
}

func checkSeatReplayEvent(t *testing.T, msg WSMessage) int {
	t.Helper()
	var pe types.ProjectedEvent
	if err := json.Unmarshal(msg.Payload, &pe); err != nil {
		t.Fatal(err)
	}
	if pe.EventType == "whisper.sent" {
		t.Fatal("whispers must not follow the seat")
	}
	if pe.EventType != "night.info" {
		return 0
	}
	var data map[string]string
	if err := json.Unmarshal(pe.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data["message"] != "savant-secret" || data["user_id"] != "new" || data["is_false"] != "" {
		t.Fatalf("incorrect inherited game info: %+v", data)
	}
	return 1
}
