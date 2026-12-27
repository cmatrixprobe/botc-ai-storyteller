package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
)

func TestListActiveRoomsVisibilityAndParticipantFlag(t *testing.T) {
	st := store.NewMemory()
	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	now := time.Now().UTC()

	// 1. In-progress game created 15 minutes ago with 0 online connections -> MUST still show!
	if err := st.CreateRoom(context.Background(), store.Room{ID: "111111", CreatedAt: now.Add(-15 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	_ = st.AppendEvents(context.Background(), "111111", []store.StoredEvent{
		{RoomID: "111111", Seq: 1, EventID: "e1", EventType: "player.joined", ActorUserID: "u-seated", PayloadJSON: `{"user_id":"u-seated","seat_number":"2","name":"DD"}`, ServerTime: now},
		{RoomID: "111111", Seq: 2, EventID: "e2", EventType: "phase.day", ActorUserID: "sys", PayloadJSON: `{"night_deaths":"[]"}`, ServerTime: now},
	}, nil, nil)

	// 2. Fresh lobby created 2 minutes ago with 0 online connections -> MUST still show (<10m grace)
	if err := st.CreateRoom(context.Background(), store.Room{ID: "222222", CreatedAt: now.Add(-2 * time.Minute)}); err != nil {
		t.Fatal(err)
	}

	// 3. Abandoned lobby created 20 minutes ago with 0 online connections -> MUST be hidden (>10m)
	if err := st.CreateRoom(context.Background(), store.Room{ID: "333333", CreatedAt: now.Add(-20 * time.Minute)}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{store: st, jwt: jwtMgr}

	// Request AS seated player u-seated -> sees 111111 as is_participant=true, can_spectate=false!
	tokSeated, err := jwtMgr.Generate("u-seated")
	if err != nil {
		t.Fatal(err)
	}
	reqSeated := httptest.NewRequest(http.MethodGet, "/v1/rooms/active", nil)
	reqSeated.Header.Set("Authorization", "Bearer "+tokSeated)
	recSeated := httptest.NewRecorder()
	srv.listActiveRooms(recSeated, reqSeated)
	if recSeated.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recSeated.Code)
	}
	var resSeated struct {
		Rooms []ActiveRoomInfo `json:"rooms"`
	}
	if err := json.Unmarshal(recSeated.Body.Bytes(), &resSeated); err != nil {
		t.Fatal(err)
	}
	byID := map[string]ActiveRoomInfo{}
	for _, rm := range resSeated.Rooms {
		byID[rm.RoomID] = rm
	}
	if _, ok := byID["333333"]; ok {
		t.Fatal("expected abandoned lobby >10m old with 0 online to be hidden")
	}
	if _, ok := byID["222222"]; !ok {
		t.Fatal("expected recent lobby (<10m old) to stay visible even when online_count=0")
	}
	rm1, ok := byID["111111"]
	if !ok {
		t.Fatal("expected in-progress game (<4h old) to stay visible even when online_count=0")
	}
	if !rm1.IsParticipant || rm1.CanSpectate || rm1.MySeat != 2 {
		t.Fatalf("expected seated player to see is_participant=true can_spectate=false my_seat=2, got %+v", rm1)
	}

	// Request AS an outsider -> sees 111111 as is_participant=false, can_spectate=true!
	tokOther, _ := jwtMgr.Generate("u-outsider")
	reqOther := httptest.NewRequest(http.MethodGet, "/v1/rooms/active", nil)
	reqOther.Header.Set("Authorization", "Bearer "+tokOther)
	recOther := httptest.NewRecorder()
	srv.listActiveRooms(recOther, reqOther)
	var resOther struct {
		Rooms []ActiveRoomInfo `json:"rooms"`
	}
	_ = json.Unmarshal(recOther.Body.Bytes(), &resOther)
	for _, rm := range resOther.Rooms {
		if rm.RoomID == "111111" {
			if rm.IsParticipant || !rm.CanSpectate {
				t.Fatalf("expected outsider to see is_participant=false can_spectate=true, got %+v", rm)
			}
		}
	}
}
