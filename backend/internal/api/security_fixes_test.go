package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/bot"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/projection"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/realtime"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/room"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func TestSecurityFixes_InviteScopeReservedIDAndAddBotsAuth(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("strong-test-secret-123456", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store: st, Logger: logger, Metrics: metrics,
	})
	defer roomMgr.Close()
	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	botMgr := bot.NewManager(nil)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger,
		WithAccessPasscode("secret-pass"),
		WithBotManager(botMgr),
	)

	now := time.Now().UTC()
	_ = st.CreateRoom(context.Background(), store.Room{ID: "100001", CreatedBy: "owner1", Status: "lobby", CreatedAt: now})
	_ = st.CreateRoom(context.Background(), store.Room{ID: "100002", CreatedBy: "owner2", Status: "lobby", CreatedAt: now})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: "100001", UserID: "owner1", Role: "player", Joined: now})
	_ = st.AddRoomMember(context.Background(), store.RoomMember{RoomID: "100001", UserID: "guest1", Role: "player", Joined: now})

	// 1. quickLogin with invite token returns invite-scoped JWT
	invTok := srv.inviteTokenForRoom("100001")
	qReq := httptest.NewRequest(http.MethodPost, "/v1/auth/quick", bytes.NewBufferString(`{"name":"Guest","invite_room":"100001","invite_token":"`+invTok+`"}`))
	qReq.Header.Set("Content-Type", "application/json")
	qRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(qRec, qReq)
	if qRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid invite quick login, got %d: %s", qRec.Code, qRec.Body.String())
	}
	var qResp QuickLoginResponse
	_ = json.Unmarshal(qRec.Body.Bytes(), &qResp)

	// Invite-scoped JWT must NOT create rooms, access other rooms, or access stats/feedback
	createReq := httptest.NewRequest(http.MethodPost, "/v1/rooms", bytes.NewBufferString(`{"name":"Evil"}`))
	createReq.Header.Set("Authorization", "Bearer "+qResp.Token)
	cRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(cRec, createReq)
	if cRec.Code != http.StatusForbidden {
		t.Fatalf("invite-scoped JWT must not create rooms, got %d", cRec.Code)
	}

	otherReq := httptest.NewRequest(http.MethodGet, "/v1/rooms/100002/state", nil)
	otherReq.Header.Set("Authorization", "Bearer "+qResp.Token)
	oRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(oRec, otherReq)
	if oRec.Code != http.StatusForbidden {
		t.Fatalf("invite-scoped JWT must not access other rooms, got %d", oRec.Code)
	}

	statsReq := httptest.NewRequest(http.MethodGet, "/v1/stats/history", nil)
	statsReq.Header.Set("Authorization", "Bearer "+qResp.Token)
	sRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(sRec, statsReq)
	if sRec.Code != http.StatusForbidden {
		t.Fatalf("invite-scoped JWT must not access stats, got %d", sRec.Code)
	}

	fbReq := httptest.NewRequest(http.MethodGet, "/v1/feedback", nil)
	fbReq.Header.Set("Authorization", "Bearer "+qResp.Token)
	fRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(fRec, fbReq)
	if fRec.Code != http.StatusForbidden {
		t.Fatalf("invite-scoped JWT must not access feedback, got %d", fRec.Code)
	}

	// 2. Reserved identity "autodm" JWT must be rejected
	autodmTok, _ := jwtMgr.Generate("autodm")
	rReq := httptest.NewRequest(http.MethodPost, "/v1/rooms", bytes.NewBufferString(`{}`))
	rReq.Header.Set("Authorization", "Bearer "+autodmTok)
	rRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rRec, rReq)
	if rRec.Code != http.StatusUnauthorized {
		t.Fatalf("reserved autodm JWT must be rejected with 401, got %d", rRec.Code)
	}

	// 3. addBots rejects non-owner room member
	ra, err := roomMgr.GetOrCreate(context.Background(), "100001")
	if err != nil {
		t.Fatal(err)
	}
	ra.Dispatch(types.CommandEnvelope{CommandID: "j1", IdempotencyKey: "j1", RoomID: "100001", Type: "join", ActorUserID: "owner1", Payload: json.RawMessage(`{"name":"Owner"}`)})
	guestTok, _ := jwtMgr.Generate("guest1")
	botReq := httptest.NewRequest(http.MethodPost, "/v1/rooms/100001/bots", bytes.NewBufferString(`{"count":2}`))
	botReq.Header.Set("Authorization", "Bearer "+guestTok)
	botReq.Header.Set("Content-Type", "application/json")
	bRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(bRec, botReq)
	if bRec.Code != http.StatusForbidden {
		t.Fatalf("non-owner addBots must be rejected with 403, got %d", bRec.Code)
	}

	// 4. addBots rejects nonexistent room without creating zombie actor
	nfReq := httptest.NewRequest(http.MethodPost, "/v1/rooms/999999/bots", bytes.NewBufferString(`{"count":1}`))
	nfReq.Header.Set("Authorization", "Bearer "+guestTok)
	nfReq.Header.Set("Content-Type", "application/json")
	nfRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(nfRec, nfReq)
	if nfRec.Code != http.StatusNotFound {
		t.Fatalf("addBots on missing room must return 404, got %d", nfRec.Code)
	}
}

func TestProjectionSanitizesDeathCauseAndCurrentAction(t *testing.T) {
	st := engine.NewState("proj-sec")
	st.Phase = engine.PhaseDay
	st.CurrentAction = 5
	st.Players["u1"] = engine.Player{UserID: "u1", SeatNumber: 1, Alive: true, Team: "good", TrueRole: "washerwoman"}
	st.Players["dm"] = engine.Player{UserID: "dm", SeatNumber: 0, IsDM: true}

	playerViewer := projection.ViewerForState(st, "u1")
	dmViewer := projection.ViewerForState(st, "dm")

	// CurrentAction must be zeroed for players
	projState := projection.ProjectedState(st, playerViewer)
	if projState.CurrentAction != 0 {
		t.Fatalf("expected CurrentAction=0 for non-DM, got %d", projState.CurrentAction)
	}

	// Secret death cause must be sanitized to "night" for players, kept intact for DM
	ev := types.Event{
		RoomID: "proj-sec", Seq: 1, EventID: "d1", EventType: "player.died",
		Payload: json.RawMessage(`{"user_id":"u1","cause":"starpass"}`),
	}
	pePlayer := projection.Project(ev, st, playerViewer)
	if pePlayer == nil || strings.Contains(string(pePlayer.Data), "starpass") || !strings.Contains(string(pePlayer.Data), `"night"`) {
		t.Fatalf("expected player.died cause sanitized to night for player, got %+v", pePlayer)
	}
	peDM := projection.Project(ev, st, dmViewer)
	if peDM == nil || !strings.Contains(string(peDM.Data), "starpass") {
		t.Fatalf("expected DM to retain exact cause, got %+v", peDM)
	}

	// Public causes remain visible
	for _, cause := range []string{"execution", "slayer"} {
		pubEv := types.Event{
			RoomID: "proj-sec", Seq: 2, EventID: "d2", EventType: "player.died",
			Payload: json.RawMessage(`{"user_id":"u1","cause":"` + cause + `"}`),
		}
		pe := projection.Project(pubEv, st, playerViewer)
		if pe == nil || !strings.Contains(string(pe.Data), cause) {
			t.Fatalf("expected public cause %q preserved, got %+v", cause, pe)
		}
	}

	// action.requested restricted to target user
	actEv := types.Event{
		RoomID: "proj-sec", Seq: 3, EventID: "a1", EventType: "action.requested",
		Payload: json.RawMessage(`{"user_id":"u2"}`),
	}
	if projection.Project(actEv, st, playerViewer) != nil {
		t.Fatalf("expected action.requested for u2 hidden from u1")
	}
}

func TestCORSAllowsForwardedHostAndRejectsCrossOrigin(t *testing.T) {
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("strong-test-secret-123456", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store: st, Logger: logger, Metrics: metrics,
	})
	defer roomMgr.Close()
	ws := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, ws, logger, WithStaticDir(t.TempDir()))

	cases := []struct {
		name          string
		host          string
		origin        string
		forwardedHost string
		wantAllow     string
	}{
		{
			name:          "exact forwarded host with port",
			host:          "127.0.0.1:18080",
			origin:        "https://nas.example.com:8443",
			forwardedHost: "nas.example.com:8443",
			wantAllow:     "https://nas.example.com:8443",
		},
		{
			name:          "forwarded host without port",
			host:          "127.0.0.1:18080",
			origin:        "https://nas.example.com:8443",
			forwardedHost: "nas.example.com",
			wantAllow:     "https://nas.example.com:8443",
		},
		{
			name:          "comma-separated forwarded host chain",
			host:          "127.0.0.1:18080",
			origin:        "https://nas.example.com:8443",
			forwardedHost: "nas.example.com:8443, proxy.internal:80",
			wantAllow:     "https://nas.example.com:8443",
		},
		{
			name:          "reject cross-origin even with forwarded host",
			host:          "127.0.0.1:18080",
			origin:        "https://evil.example.com",
			forwardedHost: "nas.example.com:8443",
			wantAllow:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/health", nil)
			req.Host = tc.host
			req.Header.Set("Origin", tc.origin)
			if tc.forwardedHost != "" {
				req.Header.Set("X-Forwarded-Host", tc.forwardedHost)
			}
			rec := httptest.NewRecorder()
			srv.Router.ServeHTTP(rec, req)
			got := rec.Header().Get("Access-Control-Allow-Origin")
			if got != tc.wantAllow {
				t.Fatalf("Access-Control-Allow-Origin = %q, want %q", got, tc.wantAllow)
			}
		})
	}
}
