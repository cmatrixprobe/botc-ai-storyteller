package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/stats"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
)

func TestStatsHistoryEndpointAndPasscodeGate(t *testing.T) {
	hs, err := stats.NewHistoryStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewHistoryStore: %v", err)
	}
	_, _, err = hs.RecordFromState("555111", 25, engine.State{
		RoomID:     "555111",
		Edition:    "bmr",
		Phase:      engine.PhaseEnded,
		Winner:     "good",
		WinReason:  "恶魔死亡",
		DayCount:   2,
		NightCount: 2,
		Players: map[string]engine.Player{
			"u1": {UserID: "u1", Name: "小染", SeatNumber: 1, Role: "sailor", TrueRole: "sailor", Team: "good", Alive: true},
			"u2": {UserID: "u2", Name: "阿强", SeatNumber: 2, Role: "pukka", TrueRole: "pukka", Team: "evil", Alive: false},
		},
	}, time.Now().UTC())
	if err != nil {
		t.Fatalf("RecordFromState: %v", err)
	}

	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	srv := NewServer(store.NewMemory(), jwtMgr, nil, nil, zap.NewNop(),
		WithHistoryStore(hs),
		WithAccessPasscode("secret-888"),
	)

	// 1. Without passcode or JWT -> 403
	req := httptest.NewRequest(http.MethodGet, "/v1/stats/history", nil)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without passcode, got %d", rec.Code)
	}

	// 2. With X-Access-Passcode -> 200
	req2 := httptest.NewRequest(http.MethodGet, "/v1/stats/history?nickname=%E5%B0%8F%E6%9F%93", nil)
	req2.Header.Set("X-Access-Passcode", "secret-888")
	rec2 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 with passcode, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var payload stats.StatsResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.TotalMatches != 1 || payload.SelectedPlayer == nil || payload.SelectedPlayer.Nickname != "小染" || payload.SelectedPlayer.WinRate != 100 {
		t.Fatalf("unexpected stats response: %+v", payload)
	}

	// 3. With valid Bearer JWT (no passcode header) -> 200
	tok, err := jwtMgr.Generate("u1")
	if err != nil {
		t.Fatalf("Generate JWT: %v", err)
	}
	req3 := httptest.NewRequest(http.MethodGet, "/v1/stats/history", nil)
	req3.Header.Set("Authorization", "Bearer "+tok)
	rec3 := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 with JWT, got %d", rec3.Code)
	}
}
