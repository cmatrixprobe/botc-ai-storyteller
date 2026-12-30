// Package api 服务端历史战绩与胜率榜查询接口
package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/stats"
)

// WithHistoryStore attaches a persistent server-side match history store.
func WithHistoryStore(hs *stats.HistoryStore) ServerOption {
	return func(s *Server) {
		s.history = hs
	}
}

func (s *Server) authorizeStatsRequest(r *http.Request) bool {
	return s.authorizeStatsRequestOpts(r, false)
}

func (s *Server) authorizeAdminMutation(r *http.Request) bool {
	return s.authorizeStatsRequestOpts(r, true)
}

func (s *Server) authorizeStatsRequestOpts(r *http.Request, _ bool) bool {
	if s.accessPasscode == "" {
		return true
	}
	if s.verifyPasscode(r, "") {
		return true
	}
	// Allow a full (non-invite-scoped), non-reserved Bearer JWT.
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") && s.jwt != nil {
		tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		if tokenStr != "" {
			if claims, err := s.jwt.Parse(tokenStr); err == nil && claims != nil &&
				!auth.IsReservedUserID(claims.UserID) && claims.Scope != "invite" {
				return true
			}
		}
	}
	return false
}

func (s *Server) fetchStatsHistory(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeStatsRequest(r) {
		http.Error(w, "访问口令错误或未填写，请先在首页输入访问口令", http.StatusForbidden)
		return
	}

	nickname := strings.TrimSpace(r.URL.Query().Get("nickname"))
	edition := strings.TrimSpace(r.URL.Query().Get("edition"))
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}

	var resp stats.StatsResponse
	if s.history != nil {
		resp = s.history.Query(nickname, edition, limit)
	} else {
		resp = stats.StatsResponse{
			Nicknames:   []string{},
			Leaderboard: []stats.PlayerStats{},
			ServerSummary: stats.ServerSummary{
				ByEdition: map[string]stats.EditionServerStats{
					"tb":  {},
					"bmr": {},
					"snv": {},
					"bc":  {},
					"ud":  {},
					"cf":  {},
				},
			},
			Matches: []stats.MatchRecord{},
			Aliases: []stats.PlayerAlias{},
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) addStatsAlias(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeAdminMutation(r) {
		http.Error(w, "访问口令错误或未填写，请先在首页输入访问口令", http.StatusForbidden)
		return
	}
	if s.history == nil {
		http.Error(w, "history store unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Alias  string `json:"alias"`
		Target string `json:"target"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "无效的 JSON 请求", http.StatusBadRequest)
		return
	}
	aliases, err := s.history.AddAlias(req.Alias, req.Target)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":      true,
		"aliases": aliases,
	})
}

func (s *Server) deleteStatsAlias(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeAdminMutation(r) {
		http.Error(w, "访问口令错误或未填写，请先在首页输入访问口令", http.StatusForbidden)
		return
	}
	if s.history == nil {
		http.Error(w, "history store unavailable", http.StatusServiceUnavailable)
		return
	}
	alias := strings.TrimSpace(r.URL.Query().Get("alias"))
	if alias == "" {
		http.Error(w, "alias required", http.StatusBadRequest)
		return
	}
	aliases, err := s.history.DeleteAlias(alias)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":      true,
		"aliases": aliases,
	})
}
