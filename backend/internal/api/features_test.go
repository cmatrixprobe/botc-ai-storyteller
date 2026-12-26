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

func TestStatsReviewActiveRoomsVoiceMemoAndICE(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("feat-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	defer roomMgr.Close()

	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger,
		WithAccessPasscode("pass2026"),
		WithTurnConfig(TurnConfig{URL: "turn:nas.example.com:3478", Username: "botc", Credential: "pwd"}),
	)

	// 1. Create a user + active lobby room + ended room
	tok, _ := jwtMgr.Generate("u1")
	_ = st.CreateRoom(context.Background(), store.Room{ID: "111222", CreatedBy: "u1", Status: "lobby", CreatedAt: time.Now().UTC()})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: "111222", UserID: "u1", Role: "player", Joined: time.Now().UTC()})
	_ = st.AppendEvents(context.Background(), "111222", []store.StoredEvent{
		{RoomID: "111222", Seq: 1, EventID: "e1", EventType: "player.joined", ActorUserID: "u1", PayloadJSON: `{"name":"阿狸","seat_number":"1"}`, ServerTime: time.Now().UTC()},
	}, nil, nil)

	_ = st.CreateRoom(context.Background(), store.Room{ID: "333444", CreatedBy: "u1", Status: "ended", CreatedAt: time.Now().UTC()})
	_ = st.AppendEvents(context.Background(), "333444", []store.StoredEvent{
		{RoomID: "333444", Seq: 1, EventID: "e1", EventType: "player.joined", ActorUserID: "u1", PayloadJSON: `{"name":"阿狸","seat_number":"1"}`, ServerTime: time.Now().UTC()},
		{RoomID: "333444", Seq: 2, EventID: "e2", EventType: "game.started", ActorUserID: "u1", PayloadJSON: `{}`, ServerTime: time.Now().UTC()},
		{RoomID: "333444", Seq: 3, EventID: "e3", EventType: "game.ended", ActorUserID: "u1", PayloadJSON: `{"winner":"good","reason":"恶魔死亡"}`, ServerTime: time.Now().UTC()},
	}, nil, nil)

	// 2. GET /v1/rooms/active requires passcode or JWT
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/rooms/active", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for /v1/rooms/active without auth, got %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/rooms/active", nil)
	req.Header.Set("X-Access-Passcode", "pass2026")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /v1/rooms/active, got %d", rec.Code)
	}
	var activeResp struct {
		Rooms []ActiveRoomInfo `json:"rooms"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &activeResp)
	if len(activeResp.Rooms) != 1 || activeResp.Rooms[0].RoomID != "111222" {
		t.Fatalf("expected only active room 111222, got %+v", activeResp.Rooms)
	}

	// 3. GET /v1/stats/review/{id}: 403 for active room, 200 for ended room
	req = httptest.NewRequest(http.MethodGet, "/v1/stats/review/111222", nil)
	req.Header.Set("X-Access-Passcode", "pass2026")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for in-progress stats review, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/stats/review/333444", nil)
	req.Header.Set("X-Access-Passcode", "pass2026")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for ended stats review, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Voice memo upload + query-token audio fetch
	upReq := httptest.NewRequest(http.MethodPost, "/v1/rooms/111222/voice-memo?duration=4", bytes.NewReader([]byte("FAKE_WEBM_AUDIO")))
	upReq.Header.Set("Authorization", "Bearer "+tok)
	upReq.Header.Set("Content-Type", "audio/webm")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, upReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 uploading voice memo, got %d: %s", rec.Code, rec.Body.String())
	}
	var upResp map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &upResp)
	memoURL, _ := upResp["url"].(string)
	if memoURL == "" {
		t.Fatalf("expected memo url in response, got %+v", upResp)
	}

	getReq := httptest.NewRequest(http.MethodGet, memoURL+"?token="+tok, nil)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, getReq)
	if rec.Code != http.StatusOK || rec.Body.String() != "FAKE_WEBM_AUDIO" {
		t.Fatalf("expected audio bytes back, got %d %q", rec.Code, rec.Body.String())
	}

	// 5. GET /v1/voice/ice includes configured TURN server
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/voice/ice", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("turn:nas.example.com:3478")) {
		t.Fatalf("expected TURN config in /v1/voice/ice, got %d %s", rec.Code, rec.Body.String())
	}
}
