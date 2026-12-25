package api

import (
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

func TestReviewEndpointBlockedDuringGameAndRevealedAfterEnd(t *testing.T) {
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

	roomID := "room-review-1"
	_ = st.CreateRoom(context.Background(), store.Room{ID: roomID, CreatedBy: "u1", DMUserID: "dm", Status: "playing"})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: roomID, UserID: "u1", Role: "player"})

	// Append mid-game events (not ended yet)
	midEvents := []store.StoredEvent{
		{RoomID: roomID, EventID: "e1", EventType: "player.joined", ActorUserID: "u1", PayloadJSON: `{"name":"Alice","seat_number":"1","role":"player"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e2", EventType: "player.joined", ActorUserID: "u2", PayloadJSON: `{"name":"Bob","seat_number":"2","role":"player"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e3", EventType: "role.assigned", ActorUserID: "sys", PayloadJSON: `{"user_id":"u1","role":"empath","true_role":"drunk","team":"good"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e4", EventType: "role.assigned", ActorUserID: "sys", PayloadJSON: `{"user_id":"u2","role":"imp","true_role":"imp","team":"evil","is_demon":"true"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e5", EventType: "bluffs.assigned", ActorUserID: "sys", PayloadJSON: `{"bluffs":"[\"chef\",\"monk\",\"soldier\"]"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e6", EventType: "phase.first_night", ActorUserID: "sys", PayloadJSON: `{}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e7", EventType: "night.info", ActorUserID: "sys", PayloadJSON: `{"user_id":"u1","role_id":"empath","info_type":"empath","message":"你得知：你存活的邻居中有 0 个邪恶玩家","is_false":"true"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e8", EventType: "ai.decision", ActorUserID: "sys", PayloadJSON: `{"night":"1","user_id":"u1","player_name":"Alice","role":"empath","true_result":"真实=1","given_result":"给0（AI平衡理由：保护开局恶魔）","is_drunk":"true"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e9", EventType: "phase.day", ActorUserID: "sys", PayloadJSON: `{"night_deaths":"[]"}`, ServerTime: time.Now()},
	}
	if err := st.AppendEvents(context.Background(), roomID, midEvents, nil, nil); err != nil {
		t.Fatalf("AppendEvents failed: %v", err)
	}

	token, _ := jwtMgr.Generate("u1")

	// 1. Mid-game must be forbidden for normal players!
	req := httptest.NewRequest(http.MethodGet, "/v1/rooms/"+roomID+"/review", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 during active game, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Append nomination, vote, execution, and game.ended
	endEvents := []store.StoredEvent{
		{RoomID: roomID, EventID: "e10", EventType: "nomination.created", ActorUserID: "u1", PayloadJSON: `{"nominee":"u2","nominator_user_id":"u1"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e11", EventType: "vote.cast", ActorUserID: "u1", PayloadJSON: `{"vote":"yes"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e12", EventType: "nomination.resolved", ActorUserID: "sys", PayloadJSON: `{"result":"on_the_block","votes_for":"1"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e13", EventType: "execution.resolved", ActorUserID: "sys", PayloadJSON: `{"result":"executed","executed":"u2"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e14", EventType: "player.died", ActorUserID: "sys", PayloadJSON: `{"user_id":"u2","cause":"execution"}`, ServerTime: time.Now()},
		{RoomID: roomID, EventID: "e15", EventType: "game.ended", ActorUserID: "sys", PayloadJSON: `{"winner":"good","reason":"恶魔已死亡"}`, ServerTime: time.Now()},
	}
	if err := st.AppendEvents(context.Background(), roomID, endEvents, nil, nil); err != nil {
		t.Fatalf("AppendEvents end failed: %v", err)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/v1/rooms/"+roomID+"/review", nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	rec2 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 after game ended, got %d (%s)", rec2.Code, rec2.Body.String())
	}

	var report ReviewReport
	if err := json.Unmarshal(rec2.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode ReviewReport failed: %v", err)
	}
	if report.Winner != "good" || len(report.BluffRoles) != 3 {
		t.Fatalf("unexpected report header: winner=%q bluffs=%v", report.Winner, report.BluffRoles)
	}
	if len(report.Snapshots) < 3 {
		t.Fatalf("expected setup + night + ended snapshots, got %d", len(report.Snapshots))
	}
	if len(report.NightLogs) != 1 || len(report.NightLogs[0].Infos) != 1 || !report.NightLogs[0].Infos[0].IsFalse {
		t.Fatalf("expected night 1 false info log, got %+v", report.NightLogs)
	}
	if len(report.VoteHistory) != 1 || !report.VoteHistory[0].Executed || len(report.VoteHistory[0].YesVoters) != 1 {
		t.Fatalf("expected 1 executed vote record, got %+v", report.VoteHistory)
	}
	if len(report.AIDecisions) != 1 {
		t.Fatalf("expected 1 AI decision record, got %+v", report.AIDecisions)
	}
}
