package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/realtime"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/room"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
)

func TestMidGameSameNicknameOfflineSeatReclaim(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("reclaim-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	defer roomMgr.Close()

	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger)

	now := time.Now().UTC()
	if err := st.CreateRoom(context.Background(), store.Room{ID: "444555", CreatedBy: "old-seat1", Status: "in_game", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendEvents(context.Background(), "444555", []store.StoredEvent{
		{RoomID: "444555", Seq: 1, EventID: "e1", EventType: "player.joined", ActorUserID: "old-seat1", PayloadJSON: `{"name":"Cmatrix","role":"player","seat_number":"1"}`, ServerTime: now},
		{RoomID: "444555", Seq: 2, EventID: "e2", EventType: "phase.first_night", ActorUserID: "sys", PayloadJSON: `{}`, ServerTime: now},
	}, nil, nil); err != nil {
		t.Fatal(err)
	}

	newTok, _ := jwtMgr.Generate("new-seat1")

	// Active rooms list with nickname should mark the room as reclaimable for the new identity.
	req := httptest.NewRequest(http.MethodGet, "/v1/rooms/active?nickname=Cmatrix", nil)
	req.Header.Set("Authorization", "Bearer "+newTok)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("active rooms status=%d body=%s", rec.Code, rec.Body.String())
	}
	var activeResp struct {
		Rooms []ActiveRoomInfo `json:"rooms"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &activeResp); err != nil {
		t.Fatal(err)
	}
	foundReclaim := false
	for _, rm := range activeResp.Rooms {
		if rm.RoomID == "444555" && rm.CanReclaim {
			foundReclaim = true
		}
	}
	if !foundReclaim {
		t.Fatalf("expected room 444555 can_reclaim=true, got %+v", activeResp.Rooms)
	}

	// Joining mid-game with the same nickname reclaims the exact offline seat & keeps seat number 1.
	joinReq := httptest.NewRequest(http.MethodPost, "/v1/rooms/444555/join", bytes.NewBufferString(`{"name":"Cmatrix"}`))
	joinReq.Header.Set("Authorization", "Bearer "+newTok)
	joinReq.Header.Set("Content-Type", "application/json")
	joinRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("join status=%d body=%s", joinRec.Code, joinRec.Body.String())
	}
	var joinResp struct {
		SeatNumber int    `json:"seat_number"`
		SeatError  string `json:"seat_error"`
	}
	if err := json.Unmarshal(joinRec.Body.Bytes(), &joinResp); err != nil {
		t.Fatal(err)
	}
	if joinResp.SeatNumber != 1 || joinResp.SeatError != "" {
		t.Fatalf("expected reclaimed seat 1, got %+v", joinResp)
	}

	// New identity must now be the seated player at seat 1 in the room state.
	stateReq := httptest.NewRequest(http.MethodGet, "/v1/rooms/444555/state", nil)
	stateReq.Header.Set("Authorization", "Bearer "+newTok)
	stateRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(stateRec, stateReq)
	if stateRec.Code != http.StatusOK {
		t.Fatalf("state status=%d body=%s", stateRec.Code, stateRec.Body.String())
	}
	var stateResp struct {
		Players map[string]struct {
			SeatNumber int    `json:"seat_number"`
			Name       string `json:"name"`
		} `json:"players"`
	}
	if err := json.Unmarshal(stateRec.Body.Bytes(), &stateResp); err != nil {
		t.Fatal(err)
	}
	me, ok := stateResp.Players["new-seat1"]
	if !ok || me.SeatNumber != 1 || me.Name != "Cmatrix" {
		t.Fatalf("expected new-seat1 seated at 1 as Cmatrix, got %+v", stateResp.Players)
	}
	if _, oldStillThere := stateResp.Players["old-seat1"]; oldStillThere {
		t.Fatalf("expected old seat identity removed, got %+v", stateResp.Players)
	}
}
