package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/bot"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/realtime"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/room"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/stats"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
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

	// 5. GET /v1/voice/ice requires auth and includes configured TURN server when authenticated
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/voice/ice", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthenticated /v1/voice/ice to return 401, got %d", rec.Code)
	}
	iceReq := httptest.NewRequest(http.MethodGet, "/v1/voice/ice", nil)
	iceReq.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, iceReq)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("turn:nas.example.com:3478")) {
		t.Fatalf("expected TURN config in /v1/voice/ice, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestDestroyRoomAuthBroadcastAndCleanup(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewMemoryWithDisk(dir)
	if err != nil {
		t.Fatalf("NewMemoryWithDisk failed: %v", err)
	}
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("destroy-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	defer roomMgr.Close()

	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger)

	ownerTok, _ := jwtMgr.Generate("owner-1")
	guestTok, _ := jwtMgr.Generate("guest-2")

	_ = st.CreateRoom(context.Background(), store.Room{ID: "888999", CreatedBy: "owner-1", Status: "lobby", CreatedAt: time.Now().UTC()})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: "888999", UserID: "owner-1", Role: "player", Joined: time.Now().UTC()})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: "888999", UserID: "guest-2", Role: "player", Joined: time.Now().UTC()})
	_ = st.AppendEvents(context.Background(), "888999", []store.StoredEvent{
		{RoomID: "888999", Seq: 1, EventID: "e1", EventType: "player.joined", ActorUserID: "owner-1", PayloadJSON: `{"name":"房主","seat_number":"1"}`, ServerTime: time.Now().UTC()},
	}, nil, nil)

	ra, err := roomMgr.GetOrCreate(context.Background(), "888999")
	if err != nil {
		t.Fatalf("GetOrCreate failed: %v", err)
	}
	destroyedCh := make(chan types.ProjectedEvent, 1)
	ra.Subscribe("sub-guest", &room.Subscriber{
		UserID: "guest-2",
		Send: func(pe types.ProjectedEvent) {
			if pe.EventType == "room.destroyed" {
				destroyedCh <- pe
			}
		},
	})

	// Non-owner cannot destroy room
	req := httptest.NewRequest(http.MethodDelete, "/v1/rooms/888999", nil)
	req.Header.Set("Authorization", "Bearer "+guestTok)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when guest destroys room, got %d: %s", rec.Code, rec.Body.String())
	}

	// Owner can destroy room
	req = httptest.NewRequest(http.MethodDelete, "/v1/rooms/888999", nil)
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when owner destroys room, got %d: %s", rec.Code, rec.Body.String())
	}

	// Connected subscriber should receive room.destroyed
	select {
	case ev := <-destroyedCh:
		if ev.EventType != "room.destroyed" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("expected subscriber to receive room.destroyed event")
	}

	// Room should be deleted from store and disk event log
	if _, err := st.GetRoom(context.Background(), "888999"); err == nil {
		t.Fatal("expected GetRoom to fail after destroy")
	}
	if _, err := os.Stat(filepath.Join(dir, "events", "888999.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("expected disk event log to be removed, got err=%v", err)
	}
}

func TestFeedbackEndpointsCRUDAndAuth(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("fb-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	defer roomMgr.Close()

	fbStore, err := stats.NewFeedbackStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFeedbackStore failed: %v", err)
	}
	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger,
		WithAccessPasscode("fb2026"),
		WithFeedbackStore(fbStore),
	)

	// 1. Unauthenticated submit rejected with 403
	req := httptest.NewRequest(http.MethodPost, "/v1/feedback", bytes.NewBufferString(`{"category":"bug","message":"test"}`))
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without passcode, got %d", rec.Code)
	}

	// 2. Submit feedback with passcode -> 201
	body := `{"category":"ui","message":"iOS 按钮遮挡","nickname":"小染","context":{"room_id":"123456","phase":"day","client":"iOS PWA"}}`
	req = httptest.NewRequest(http.MethodPost, "/v1/feedback", bytes.NewBufferString(body))
	req.Header.Set("X-Access-Passcode", "fb2026")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 submitting feedback, got %d: %s", rec.Code, rec.Body.String())
	}
	var created stats.FeedbackEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("unexpected created entry: %s", rec.Body.String())
	}

	// 3. List feedback -> 1 open item
	req = httptest.NewRequest(http.MethodGet, "/v1/feedback?status=open", nil)
	req.Header.Set("X-Access-Passcode", "fb2026")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 listing feedback, got %d", rec.Code)
	}
	var listResp struct {
		Items     []stats.FeedbackEntry `json:"items"`
		OpenCount int                   `json:"open_count"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listResp)
	if len(listResp.Items) != 1 || listResp.OpenCount != 1 || listResp.Items[0].Context.Client != "iOS PWA" {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// 4. PATCH feedback status -> resolved
	req = httptest.NewRequest(http.MethodPatch, "/v1/feedback/"+created.ID, bytes.NewBufferString(`{"status":"resolved"}`))
	req.Header.Set("X-Access-Passcode", "fb2026")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"resolved"`)) {
		t.Fatalf("expected 200 resolved, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. DELETE feedback
	req = httptest.NewRequest(http.MethodDelete, "/v1/feedback/"+created.ID, nil)
	req.Header.Set("X-Access-Passcode", "fb2026")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting feedback, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoomManageProxyAndTakeoverEndpoints(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("mgr-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	botMgr := bot.NewManager(observability.ZapToSlog(logger))
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:       st,
		Logger:      logger,
		Metrics:     metrics,
		BotNotifier: botMgr,
	})
	defer roomMgr.Close()

	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger, WithBotManager(botMgr))

	ownerTok, _ := jwtMgr.Generate("owner-1")
	p2Tok, _ := jwtMgr.Generate("human-2")

	_ = st.CreateRoom(context.Background(), store.Room{ID: "555666", CreatedBy: "owner-1", Status: "playing", CreatedAt: time.Now().UTC()})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: "555666", UserID: "owner-1", Role: "player", Joined: time.Now().UTC()})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: "555666", UserID: "human-2", Role: "player", Joined: time.Now().UTC()})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: "555666", UserID: "late-3", Role: "player", Joined: time.Now().UTC()})
	_ = st.AppendEvents(context.Background(), "555666", []store.StoredEvent{
		{RoomID: "555666", Seq: 1, EventID: "e1", EventType: "player.joined", ActorUserID: "owner-1", PayloadJSON: `{"name":"房主","seat_number":"1"}`, ServerTime: time.Now().UTC()},
		{RoomID: "555666", Seq: 2, EventID: "e2", EventType: "player.joined", ActorUserID: "human-2", PayloadJSON: `{"name":"小张","seat_number":"2"}`, ServerTime: time.Now().UTC()},
		{RoomID: "555666", Seq: 3, EventID: "e3", EventType: "player.joined", ActorUserID: "bot-001", PayloadJSON: `{"name":"Alice","seat_number":"3"}`, ServerTime: time.Now().UTC()},
	}, nil, nil)

	// 1. Owner enables AI temporary proxy for human-2
	req := httptest.NewRequest(http.MethodPost, "/v1/rooms/555666/proxy", bytes.NewBufferString(`{"user_id":"human-2","enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"human-2"`)) {
		t.Fatalf("expected 200 enabling proxy, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. human-2 can self-cancel their own AI proxy
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/555666/proxy", bytes.NewBufferString(`{"user_id":"human-2","enabled":false}`))
	req.Header.Set("Authorization", "Bearer "+p2Tok)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 self-canceling proxy, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Non-owner cannot assign bot takeover (403)
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/555666/takeover-bot", bytes.NewBufferString(`{"bot_user_id":"bot-001","target_user_id":"late-3","target_name":"迟到老王"}`))
	req.Header.Set("Authorization", "Bearer "+p2Tok)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner takeover, got %d", rec.Code)
	}

	// 4. Owner assigns late-3 to take over bot-001 -> 200
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/555666/takeover-bot", bytes.NewBufferString(`{"bot_user_id":"bot-001","target_user_id":"late-3","target_name":"迟到老王"}`))
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner takeover, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCreateAndJoinRoomSeatPlayersSynchronously(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("seat-sync-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	defer roomMgr.Close()
	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger)

	tok1, _ := jwtMgr.Generate("human-1")
	tok2, _ := jwtMgr.Generate("human-2")

	// 1. Create room with nickname -> creator immediately seated at seat 1 (no WS needed!)
	req := httptest.NewRequest(http.MethodPost, "/v1/rooms", bytes.NewBufferString(`{"name":"房主甲"}`))
	req.Header.Set("Authorization", "Bearer "+tok1)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("createRoom failed: %d %s", rec.Code, rec.Body.String())
	}
	var created CreateRoomResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.SeatNumber != 1 {
		t.Fatalf("expected creator seated synchronously at seat 1, got %+v", created)
	}

	// 2. Second human joins via REST -> immediately seated at seat 2!
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/"+created.RoomID+"/join", bytes.NewBufferString(`{"name":"真人乙"}`))
	req.Header.Set("Authorization", "Bearer "+tok2)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("joinRoom failed: %d %s", rec.Code, rec.Body.String())
	}
	var joined JoinRoomResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &joined)
	if joined.SeatNumber != 2 || joined.SeatError != "" {
		t.Fatalf("expected human-2 seated synchronously at seat 2, got %+v", joined)
	}

	// 3. GET /state immediately shows both humans seated with their names!
	req = httptest.NewRequest(http.MethodGet, "/v1/rooms/"+created.RoomID+"/state", nil)
	req.Header.Set("Authorization", "Bearer "+tok2)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fetchState failed: %d %s", rec.Code, rec.Body.String())
	}
	var stateResp map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &stateResp)
	players, _ := stateResp["players"].(map[string]interface{})
	if len(players) != 2 {
		t.Fatalf("expected 2 seated players in /state immediately after REST join, got %d: %v", len(players), players)
	}

	// 4. Synchronously lower max_players from 7 -> 6 -> 5 via REST POST /settings (even with zero WS!)
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/"+created.RoomID+"/settings", bytes.NewBufferString(`{"max_players":"6"}`))
	req.Header.Set("Authorization", "Bearer "+tok1)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("updateRoomSettings(6) failed: %d %s", rec.Code, rec.Body.String())
	}
	var setResp map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &setResp)
	if int(setResp["max_players"].(float64)) != 6 {
		t.Fatalf("expected max_players=6, got %+v", setResp)
	}

	// Verify GET /state persists max_players=6 and does NOT revert to 7!
	req = httptest.NewRequest(http.MethodGet, "/v1/rooms/"+created.RoomID+"/state", nil)
	req.Header.Set("Authorization", "Bearer "+tok1)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &stateResp)
	if int(stateResp["max_players"].(float64)) != 6 {
		t.Fatalf("expected persisted state max_players=6, got %v", stateResp["max_players"])
	}

	// Lower to 5 as well
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/"+created.RoomID+"/settings", bytes.NewBufferString(`{"max_players":"5"}`))
	req.Header.Set("Authorization", "Bearer "+tok1)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("updateRoomSettings(5) failed: %d %s", rec.Code, rec.Body.String())
	}
}
