// Package api 单端口静态前端托管与公网访问口令校验（NAS / 公网域名部署专用）
package api

import (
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
				// Long-lived cache for hashed build assets (js/css/img/fonts), no-cache for index.html
				if strings.HasPrefix(cleanPath, "/js/") || strings.HasPrefix(cleanPath, "/css/") ||
					strings.HasPrefix(cleanPath, "/img/") || strings.HasPrefix(cleanPath, "/fonts/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, req)
				return
			}
		}

		// SPA fallback to index.html
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, req, indexPath)
	}

	r.Get("/*", handler)
	r.Head("/*", handler)
}
