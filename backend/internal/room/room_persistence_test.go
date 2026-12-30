package room

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
)

func TestRoomActorLoadStatePaginatesOver250Events(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	ctx := context.Background()

	const roomID = "pag-250"
	now := time.Now().UTC()
	if err := st.CreateRoom(ctx, store.Room{ID: roomID, CreatedBy: "u1", Status: "lobby", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	events := make([]store.StoredEvent, 0, 260)
	events = append(events, store.StoredEvent{
		RoomID: roomID, Seq: 1, EventID: "e1", EventType: "player.joined", ActorUserID: "u1",
		PayloadJSON: `{"name":"Alice","seat_number":"1"}`, ServerTime: now,
	})
	for i := 2; i <= 260; i++ {
		events = append(events, store.StoredEvent{
			RoomID: roomID, Seq: int64(i), EventID: fmt.Sprintf("e%d", i),
			EventType: "public.chat", ActorUserID: "u1",
			PayloadJSON: `{"message":"msg"}`, ServerTime: now,
		})
	}
	if err := st.AppendEvents(ctx, roomID, events, nil, nil); err != nil {
		t.Fatal(err)
	}

	mgr := NewRoomManager(ctx, RoomDeps{
		Store: st, Logger: logger, Metrics: metrics, SnapshotInterval: 50,
	})
	defer mgr.Close()

	ra, err := mgr.GetOrCreate(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	got := ra.GetState()
	if got.LastSeq != 260 {
		t.Fatalf("expected all 260 events replayed without truncation, got LastSeq=%d", got.LastSeq)
	}
}

func TestStateCopyDeepCopiesVotesUnderRace(t *testing.T) {
	base := engine.NewState("race-copy")
	base.Players["old"] = engine.Player{UserID: "old", SeatNumber: 1, Alive: true, Name: "Old"}
	base.SeatOrder = []string{"old"}
	base.NominationQueue = []engine.Nomination{
		{Nominator: "old", Nominee: "old", Votes: map[string]bool{"old": true}, VoteOrder: []string{"old"}},
	}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				cp := base.Copy()
				cp.Reduce(engine.EventPayload{
					Seq:   int64(j + 1),
					Type:  "seat.rebound",
					Actor: fmt.Sprintf("new-%d", idx),
					Payload: map[string]string{
						"old_user_id": "old",
						"new_user_id": fmt.Sprintf("new-%d", idx),
						"name":        "New",
						"reason":      "reclaimed_recovery_token",
					},
				})
				_, _ = json.Marshal(cp)
			}
		}(i)
	}
	wg.Wait()
}
