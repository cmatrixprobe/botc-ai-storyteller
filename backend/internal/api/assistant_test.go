package api

import (
	"context"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/subagent"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/realtime"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/room"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
)

type fakeAssistant struct {
	gotQuery string
	gotGS    subagent.GameStateView
}

func (f *fakeAssistant) Process(_ context.Context, gs subagent.GameStateView, query string) (string, error) {
	f.gotQuery = query
	f.gotGS = gs
	return "规则答案", nil
}

// The frontend chat channel "AI 助手" posts to /v1/rooms/{room_id}/assistant, a route the
// upstream backend never registered (so the UI always showed "AI 助手暂时不可用").
func TestAskAssistantRouteAnswersAndPassesContext(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("assistant-test-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	defer roomMgr.Close()
	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)

	fake := &fakeAssistant{}
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger, WithAssistantRules(fake))

	// Login, create room, join it (membership is required for the endpoint).
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/quick", bytes.NewBufferString(`{"name":"Q"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("quick login failed: %d %s", rec.Code, rec.Body.String())
	}
	var login QuickLoginResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &login)

	req := httptest.NewRequest(http.MethodPost, "/v1/rooms/", bytes.NewBufferString(`{}`))
	req.Header.Set("Authorization", "Bearer "+login.Token)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create room failed: %d %s", rec.Code, rec.Body.String())
	}
	var created CreateRoomResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/"+created.RoomID+"/join", bytes.NewBufferString(`{"name":"Q","seat_number":1}`))
	req.Header.Set("Authorization", "Bearer "+login.Token)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("join failed: %d %s", rec.Code, rec.Body.String())
	}

	body := `{"question":"如果恶魔被处决会怎样？","context":{"roleName":"艺术家","team":"good"}}`
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/"+created.RoomID+"/assistant", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+login.Token)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from assistant endpoint, got %d %s", rec.Code, rec.Body.String())
	}
	var resp AssistantResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Answer != "规则答案" {
		t.Fatalf("unexpected assistant response: %s", rec.Body.String())
	}
	if !strings.Contains(fake.gotQuery, "如果恶魔被处决会怎样？") || !strings.Contains(fake.gotQuery, "角色=艺术家") {
		t.Fatalf("question/context not forwarded: %q", fake.gotQuery)
	}
	if fake.gotGS.RoomID != created.RoomID {
		t.Fatalf("room state view not passed through: %q", fake.gotGS.RoomID)
	}

	// Empty question is rejected.
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/"+created.RoomID+"/assistant", bytes.NewBufferString(`{"question":"  "}`))
	req.Header.Set("Authorization", "Bearer "+login.Token)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty question, got %d", rec.Code)
	}

	// No assistant configured -> 503 (feature off, not a crash).
	srvNoAI := NewServer(st, jwtMgr, roomMgr, wsServer, logger)
	req = httptest.NewRequest(http.MethodPost, "/v1/rooms/"+created.RoomID+"/assistant", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+login.Token)
	rec = httptest.NewRecorder()
	srvNoAI.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without assistant, got %d", rec.Code)
	}
}

// The sub-agent must only see public room information: no true roles, DM excluded.
func TestAssistantGameStateViewHidesRolesAndDM(t *testing.T) {
	state := engine.State{
		RoomID:   "770806",
		Edition:  "snv",
		Phase:    engine.PhaseDay,
		DayCount: 2,
		Players: map[string]engine.Player{
			"dm":  {UserID: "dm", SeatNumber: 9, Name: "DM", IsDM: true, TrueRole: "artist"},
			"u1":  {UserID: "u1", SeatNumber: 1, Name: "张三", TrueRole: "snakecharmer", Alive: true},
			"u2":  {UserID: "u2", SeatNumber: 2, Name: "", TrueRole: "nodashii", Alive: false},
		},
		Nomination: &engine.Nomination{
			Nominator: "u1",
			Nominee:   "u2",
			Votes:     map[string]bool{"u1": true, "u3": false, "u4": true},
			Threshold: 3,
		},
	}
	gs := assistantGameStateView(state)
	if gs.Phase != "day" || gs.DayNumber != 2 || gs.Edition != "snv" {
		t.Fatalf("unexpected view header: %+v", gs)
	}
	if len(gs.Players) != 2 {
		t.Fatalf("expected DM filtered out, got %d players", len(gs.Players))
	}
	for _, p := range gs.Players {
		if p.Role != "" {
			t.Fatalf("true role leaked into assistant view: %+v", p)
		}
	}
	if len(gs.Nominations) != 1 || gs.Nominations[0].Votes != 2 || gs.Nominations[0].Threshold != 3 {
		t.Fatalf("nomination view wrong: %+v", gs.Nominations)
	}
}
