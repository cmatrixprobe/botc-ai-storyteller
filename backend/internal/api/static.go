// Package api 单端口静态前端托管与公网访问口令校验（NAS / 公网域名部署专用）
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
)

// WithAccessPasscode enables an optional shared passcode gate on auth endpoints
// to prevent unauthorized public users from consuming LLM API quota.
func WithAccessPasscode(passcode string) ServerOption {
	return func(s *Server) {
		s.accessPasscode = strings.TrimSpace(passcode)
	}
}

// WithAllowedOrigins sets an explicit CORS origin allowlist.
func WithAllowedOrigins(origins []string) ServerOption {
	return func(s *Server) {
		s.allowedOrigins = origins
	}
}

// WithSwaggerEnabled toggles mounting /swagger/*.
func WithSwaggerEnabled(enabled bool) ServerOption {
	return func(s *Server) {
		s.swaggerEnabled = enabled
	}
}

// WithStaticDir mounts a built frontend directory (e.g. frontend/dist) directly
// on the Go HTTP server so NAS deployments only need one container and one port.
func WithStaticDir(dir string) ServerOption {
	return func(s *Server) {
		s.staticDir = strings.TrimSpace(dir)
	}
}

func (s *Server) accessStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{
		"passcode_required": s.accessPasscode != "",
	})
}

func (s *Server) verifyPasscode(r *http.Request, bodyPasscode string) bool {
	if s.accessPasscode == "" {
		return true
	}
	provided := strings.TrimSpace(r.Header.Get("X-Access-Passcode"))
	if provided == "" {
		provided = strings.TrimSpace(bodyPasscode)
	}
	if len(provided) != len(s.accessPasscode) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.accessPasscode)) == 1
}

// inviteTokenForRoom derives a room-scoped unforgeable invite token so players
// who scan the host's room QR code or click the invite link can join without
// manually typing ACCESS_PASSCODE (and without exposing the master passcode).
func (s *Server) inviteTokenForRoom(roomID string) string {
	if s.jwt == nil || roomID == "" {
		return ""
	}
	return s.jwt.SignHMAC("room-invite:"+s.accessPasscode, roomID)
}

func (s *Server) verifyRoomInvite(ctx context.Context, r *http.Request, bodyRoom, bodyToken string) bool {
	_, ok := s.resolveVerifiedRoomInvite(ctx, r, bodyRoom, bodyToken)
	return ok
}

func (s *Server) resolveVerifiedRoomInvite(ctx context.Context, r *http.Request, bodyRoom, bodyToken string) (string, bool) {
	roomCode := strings.TrimSpace(bodyRoom)
	if roomCode == "" {
		roomCode = strings.TrimSpace(r.Header.Get("X-Invite-Room"))
	}
	token := strings.TrimSpace(bodyToken)
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-Invite-Token"))
	}
	if roomCode == "" || token == "" || s.store == nil || s.jwt == nil {
		return "", false
	}
	rm, err := s.store.FindRoomByCode(ctx, roomCode)
	if err != nil {
		return "", false
	}
	expected := s.inviteTokenForRoom(rm.ID)
	if expected == "" || len(token) != len(expected) {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
		return "", false
	}
	return rm.ID, true
}

func (s *Server) mountStaticSPA(r *chi.Mux) {
	absRoot, err := filepath.Abs(s.staticDir)
	if err != nil {
		return
	}
	indexPath := filepath.Join(absRoot, "index.html")
	fileServer := http.FileServer(http.Dir(absRoot))

	handler := func(w http.ResponseWriter, req *http.Request) {
		reqPath := req.URL.Path
		if strings.HasPrefix(reqPath, "/v1/") || reqPath == "/v1" ||
			strings.HasPrefix(reqPath, "/ws") || reqPath == "/health" ||
			reqPath == "/metrics" || strings.HasPrefix(reqPath, "/swagger/") {
			http.NotFound(w, req)
			return
		}

		cleanPath := path.Clean("/" + reqPath)
		relPath := strings.TrimPrefix(cleanPath, "/")
		fullPath := filepath.Join(absRoot, filepath.FromSlash(relPath))

		// Guard against path traversal outside staticDir
		if fullPath != absRoot && !strings.HasPrefix(fullPath, absRoot+string(filepath.Separator)) {
			http.NotFound(w, req)
			return
		}

		if relPath != "" {
			if info, statErr := os.Stat(fullPath); statErr == nil && !info.IsDir() {
				// Long-lived cache for hashed build assets; strict no-store for SW / manifest / APK updates
				if cleanPath == "/sw.js" || cleanPath == "/static/manifest.json" || strings.HasPrefix(cleanPath, "/download/") {
					w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
					w.Header().Set("Pragma", "no-cache")
					if strings.HasSuffix(cleanPath, ".apk") {
						w.Header().Set("Content-Type", "application/vnd.android.package-archive")
						w.Header().Set("Content-Disposition", `attachment; filename="botc-ai-storyteller.apk"`)
					}
				} else if strings.HasPrefix(cleanPath, "/js/") || strings.HasPrefix(cleanPath, "/css/") ||
					strings.HasPrefix(cleanPath, "/img/") || strings.HasPrefix(cleanPath, "/fonts/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, req)
				return
			}
		}

		// Stale hashed entry JS bundles (/js/app.<old>.js or /js/chunk-vendors.<old>.js) requested by
		// a cached index.html after a NAS container redeploy: return a non-cached self-healing JS shim
		// that purges stale Service Workers / CacheStorage and reloads fresh index.html instead of
		// leaving iOS PWA / mobile browsers stranded on a permanent white screen!
		if strings.HasPrefix(cleanPath, "/js/") && strings.HasSuffix(cleanPath, ".js") {
			base := path.Base(cleanPath)
			if strings.HasPrefix(base, "app.") || strings.HasPrefix(base, "chunk-vendors.") {
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
				w.Header().Set("Pragma", "no-cache")
				_, _ = w.Write([]byte(staleBundleRecoveryJS))
				return
			}
		}

		// Missing static assets (/js/*, /css/*, /img/*, /fonts/*, /static/*, or file extensions)
		// MUST return 404 instead of index.html so stale clients never receive HTML as JS/CSS.
		if strings.HasPrefix(cleanPath, "/js/") || strings.HasPrefix(cleanPath, "/css/") ||
			strings.HasPrefix(cleanPath, "/img/") || strings.HasPrefix(cleanPath, "/fonts/") ||
			strings.HasPrefix(cleanPath, "/static/") || strings.HasPrefix(cleanPath, "/download/") ||
			filepath.Ext(cleanPath) != "" {
			http.NotFound(w, req)
			return
		}

		// SPA fallback to index.html — strict no-store prevents iOS standalone PWA from booting
		// a stale cached index.html referencing deleted /js/app.<old>.js hashes after NAS updates.
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
		w.Header().Set("Pragma", "no-cache")
		http.ServeFile(w, req, indexPath)
	}

	r.Get("/*", handler)
	r.Head("/*", handler)
}

const staleBundleRecoveryJS = `(function(){try{var k="botc_stale_js_reload";var last=Number(sessionStorage.getItem(k)||"0");if(Date.now()-last<15000){return;}sessionStorage.setItem(k,String(Date.now()));}catch(e){}var done=false;function go(){if(done)return;done=true;try{var u=new URL(window.location.href);u.searchParams.set("_r",String(Date.now()));window.location.replace(u.toString());}catch(e){window.location.reload();}}setTimeout(go,600);try{var p=[];if(window.caches&&caches.keys){p.push(caches.keys().then(function(ks){return Promise.all(ks.map(function(n){return caches.delete(n);}));}));}if(navigator.serviceWorker&&navigator.serviceWorker.getRegistrations){p.push(navigator.serviceWorker.getRegistrations().then(function(rs){return Promise.all(rs.map(function(r){return r.unregister();}));}));}Promise.all(p).then(go,go);}catch(e){go();}})();`
