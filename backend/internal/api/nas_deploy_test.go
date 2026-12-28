package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func TestPasscodeGateAndStaticSPAHosting(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "index.html"), []byte("<html><body>BOTC_SPA</body></html>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmpDir, "js"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "js", "app.js"), []byte("console.log('ok')"), 0644); err != nil {
		t.Fatal(err)
	}

	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("nas-test-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	defer roomMgr.Close()

	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	srv := NewServer(st, jwtMgr, roomMgr, wsServer, logger,
		WithAccessPasscode("secret2026"),
		WithStaticDir(tmpDir),
	)

	// 1. Access status reports passcode_required=true
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/access/status", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"passcode_required":true`) {
		t.Fatalf("unexpected access status: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Quick login without passcode rejected with 403
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/quick", bytes.NewBufferString(`{"name":"Stranger"}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without passcode, got %d", rec.Code)
	}

	// 3. Quick login with valid header passcode succeeds
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/quick", bytes.NewBufferString(`{"name":"Friend"}`))
	req.Header.Set("X-Access-Passcode", "secret2026")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid passcode, got %d (%s)", rec.Code, rec.Body.String())
	}
	var authResp QuickLoginResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &authResp); err != nil || authResp.Token == "" {
		t.Fatalf("expected valid JWT token, got %q", rec.Body.String())
	}

	// 4. Static SPA serves index.html at / and assets at /js/app.js, while unknown /v1/* stays 404
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "BOTC_SPA") {
		t.Fatalf("expected SPA index.html, got %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/js/app.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("expected static js asset, got %d %s", rec.Code, rec.Body.String())
	}

	// Missing stale hashed entry bundle (/js/app.<old>.js) returns no-store self-healing JS shim instead of white-screen 404
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/js/app.deadbeef.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "no-store") || !strings.Contains(rec.Body.String(), "botc_stale_js_reload") {
		t.Fatalf("expected self-healing JS shim for stale /js/app.deadbeef.js, got %d ct=%q cc=%q body=%q",
			rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"), rec.Body.String())
	}

	// Arbitrary missing static files still return 404
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/js/unknown.js", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown /js/unknown.js, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/nonexistent", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown /v1/ route, got %d", rec.Code)
	}

	// 5. Room QR invite token lets friends quickLogin & join without ACCESS_PASSCODE
	createReq := httptest.NewRequest(http.MethodPost, "/v1/rooms/", bytes.NewBufferString(`{}`))
	createReq.Header.Set("Authorization", "Bearer "+authResp.Token)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, createReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 creating room, got %d %s", rec.Code, rec.Body.String())
	}
	var createResp CreateRoomResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil || createResp.RoomID == "" || createResp.InviteToken == "" {
		t.Fatalf("expected room_id and invite_token, got %s", rec.Body.String())
	}

	// Wrong invite token still rejected with 403
	badInviteBody, _ := json.Marshal(map[string]string{
		"name":         "FakeGuest",
		"invite_room":  createResp.RoomID,
		"invite_token": "0000000000000000",
	})
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/quick", bytes.NewReader(badInviteBody)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for forged invite token, got %d", rec.Code)
	}

	// Valid QR invite token succeeds WITHOUT passcode!
	goodInviteBody, _ := json.Marshal(map[string]string{
		"name":         "QRGuest",
		"invite_room":  createResp.RoomID,
		"invite_token": createResp.InviteToken,
	})
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/quick", bytes.NewReader(goodInviteBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid room invite token, got %d (%s)", rec.Code, rec.Body.String())
	}
	var guestAuth QuickLoginResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &guestAuth); err != nil || guestAuth.Token == "" {
		t.Fatalf("expected guest JWT token, got %s", rec.Body.String())
	}

	// Guest joins the room using their JWT and gets the invite_token echoed back
	joinReq := httptest.NewRequest(http.MethodPost, "/v1/rooms/"+createResp.RoomID+"/join", bytes.NewBufferString(`{}`))
	joinReq.Header.Set("Authorization", "Bearer "+guestAuth.Token)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, joinReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), createResp.InviteToken) {
		t.Fatalf("expected guest join 200 with invite_token, got %d %s", rec.Code, rec.Body.String())
	}
}
