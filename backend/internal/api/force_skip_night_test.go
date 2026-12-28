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

func TestForceSkipNightRESTEndpoint(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	defer roomMgr.Close()

	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger)

	roomID := "room-skip-night-1"
	now := time.Now().UTC()
	_ = st.CreateRoom(context.Background(), store.Room{ID: roomID, CreatedBy: "owner1", DMUserID: "owner1", Status: "playing", CreatedAt: now})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: roomID, UserID: "owner1", Role: "player", Joined: now})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: roomID, UserID: "p2", Role: "player", Joined: now})

	events := []store.StoredEvent{
		{RoomID: roomID, EventID: "e1", EventType: "player.joined", ActorUserID: "owner1", PayloadJSON: `{"name":"Host","seat_number":"1","role":"player"}`, ServerTime: now},
		{RoomID: roomID, EventID: "e2", EventType: "player.joined", ActorUserID: "p2", PayloadJSON: `{"name":"Bob","seat_number":"2","role":"player"}`, ServerTime: now},
		{RoomID: roomID, EventID: "e3", EventType: "player.joined", ActorUserID: "p3", PayloadJSON: `{"name":"Eve","seat_number":"3","role":"player"}`, ServerTime: now},
		{RoomID: roomID, EventID: "e4", EventType: "role.assigned", ActorUserID: "sys", PayloadJSON: `{"user_id":"owner1","role":"fortuneteller","true_role":"fortuneteller","team":"good"}`, ServerTime: now},
		{RoomID: roomID, EventID: "e5", EventType: "role.assigned", ActorUserID: "sys", PayloadJSON: `{"user_id":"p2","role":"empath","true_role":"empath","team":"good"}`, ServerTime: now},
		{RoomID: roomID, EventID: "e6", EventType: "role.assigned", ActorUserID: "sys", PayloadJSON: `{"user_id":"p3","role":"imp","true_role":"imp","team":"evil","is_demon":"true"}`, ServerTime: now},
		{RoomID: roomID, EventID: "e7", EventType: "phase.first_night", ActorUserID: "sys", PayloadJSON: `{}`, ServerTime: now},
		{RoomID: roomID, EventID: "e8", EventType: "night.action.queued", ActorUserID: "sys", PayloadJSON: `{"user_id":"p2","role_id":"empath","order":"1","action_type":"info"}`, ServerTime: now},
		{RoomID: roomID, EventID: "e9", EventType: "night.action.queued", ActorUserID: "sys", PayloadJSON: `{"user_id":"owner1","role_id":"fortuneteller","order":"2","action_type":"select_two"}`, ServerTime: now},
	}
	if err := st.AppendEvents(context.Background(), roomID, events, nil, nil); err != nil {
		t.Fatalf("append events: %v", err)
	}

	tokOwner, _ := jwtMgr.Generate("owner1")
	tokP2, _ := jwtMgr.Generate("p2")

	postSkip := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/rooms/"+roomID+"/force-skip-night", bytes.NewReader([]byte(`{}`)))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.Router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Non-owner is rejected with 403
	if rec := postSkip(tokP2); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Owner skips 1st of 2 pending actions -> status="skipped", remaining=1, AND state.pending_night_prompt now wakes owner1!
	rec1 := postSkip(tokOwner)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on 1st skip, got %d (%s)", rec1.Code, rec1.Body.String())
	}
	var res1 struct {
		Status    string `json:"status"`
		Phase     string `json:"phase"`
		Remaining int    `json:"remaining"`
		State     struct {
			PendingNightPrompt *struct {
				RoleID     string `json:"role_id"`
				ActionType string `json:"action_type"`
			} `json:"pending_night_prompt"`
		} `json:"state"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &res1); err != nil {
		t.Fatalf("decode res1: %v", err)
	}
	if res1.Status != "skipped" || res1.Remaining != 1 {
		t.Fatalf("expected status=skipped remaining=1, got %+v", res1)
	}
	if res1.State.PendingNightPrompt == nil || res1.State.PendingNightPrompt.RoleID != "fortuneteller" {
		t.Fatalf("expected owner1 to receive pending_night_prompt for fortuneteller, got %+v", res1.State.PendingNightPrompt)
	}

	// 3. Owner skips final action -> status="dawn", remaining=0, phase="day"
	rec2 := postSkip(tokOwner)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on 2nd skip, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	var res2 struct {
		Status    string `json:"status"`
		Phase     string `json:"phase"`
		Remaining int    `json:"remaining"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &res2)
	if res2.Status != "dawn" || res2.Remaining != 0 || res2.Phase != "day" {
		t.Fatalf("expected status=dawn remaining=0 phase=day, got %+v", res2)
	}

	// 4. Calling again when room is ALREADY in day -> status="already_day" (rescues stale NightOverlay!)
	rec3 := postSkip(tokOwner)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 on already_day skip, got %d (%s)", rec3.Code, rec3.Body.String())
	}
	var res3 struct {
		Status    string `json:"status"`
		Phase     string `json:"phase"`
		Remaining int    `json:"remaining"`
	}
	_ = json.Unmarshal(rec3.Body.Bytes(), &res3)
	if res3.Status != "already_day" || res3.Phase != "day" || res3.Remaining != 0 {
		t.Fatalf("expected status=already_day phase=day remaining=0, got %+v", res3)
	}

	// 5. Generic HTTP REST command fallback (POST /v1/rooms/{id}/command) works even without WebSocket!
	cmdReq := httptest.NewRequest(http.MethodPost, "/v1/rooms/"+roomID+"/command",
		bytes.NewReader([]byte(`{"type":"public_chat","data":{"message":"hello-via-rest"}}`)))
	cmdReq.Header.Set("Authorization", "Bearer "+tokOwner)
	cmdReq.Header.Set("Content-Type", "application/json")
	cmdRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(cmdRec, cmdReq)
	if cmdRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on REST /command, got %d (%s)", cmdRec.Code, cmdRec.Body.String())
	}
	var cmdRes struct {
		Status string `json:"status"`
		State  struct {
			RoomID string `json:"room_id"`
		} `json:"state"`
	}
	if err := json.Unmarshal(cmdRec.Body.Bytes(), &cmdRes); err != nil {
		t.Fatalf("decode cmdRes: %v", err)
	}
	if cmdRes.Status != "accepted" || cmdRes.State.RoomID != roomID {
		t.Fatalf("expected accepted REST command with projected state, got %+v", cmdRes)
	}
}
