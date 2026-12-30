// Package api 用户反馈与 Bug 上报接口（POST/GET/PATCH/DELETE /v1/feedback）
package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/stats"
)

const maxFeedbackBodyBytes = 32 * 1024

// WithFeedbackStore attaches a persistent user feedback store.
func WithFeedbackStore(fs *stats.FeedbackStore) ServerOption {
	return func(s *Server) {
		s.feedback = fs
	}
}

type submitFeedbackRequest struct {
	Category string                 `json:"category"`
	Message  string                 `json:"message"`
	Nickname string                 `json:"nickname,omitempty"`
	Context  *stats.FeedbackContext `json:"context,omitempty"`
}

func (s *Server) submitFeedback(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeStatsRequest(r) {
		http.Error(w, "访问口令错误或未填写，请先在首页输入访问口令", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxFeedbackBodyBytes+1))
	if err != nil || len(body) > maxFeedbackBodyBytes {
		http.Error(w, "请求体过大或无法读取", http.StatusBadRequest)
		return
	}
	var req submitFeedbackRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "无效的 JSON 格式", http.StatusBadRequest)
		return
	}
	if s.feedback == nil {
		s.feedback, _ = stats.NewFeedbackStore("")
	}
	created, err := s.feedback.Add(stats.FeedbackEntry{
		Category: req.Category,
		Message:  req.Message,
		Nickname: req.Nickname,
		Context:  req.Context,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	roomID := ""
	client := ""
	if created.Context != nil {
		roomID = created.Context.RoomID
		client = created.Context.Client
	}
	s.logger.Info("user feedback received",
		zap.String("id", created.ID),
		zap.String("category", created.Category),
		zap.String("nickname", created.Nickname),
		zap.String("room_id", roomID),
		zap.String("client", client),
		zap.String("message", created.Message),
	)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(created)
}

func (s *Server) listFeedback(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeStatsRequest(r) {
		http.Error(w, "访问口令错误或未填写，请先在首页输入访问口令", http.StatusForbidden)
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	var items []stats.FeedbackEntry
	if s.feedback != nil {
		items = s.feedback.List(status, category, limit)
	} else {
		items = []stats.FeedbackEntry{}
	}
	openCount := 0
	for _, it := range items {
		if it.Status == "open" {
			openCount++
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"items":      items,
		"total":      len(items),
		"open_count": openCount,
	})
}

func (s *Server) updateFeedback(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeAdminMutation(r) {
		http.Error(w, "访问口令错误或未填写", http.StatusForbidden)
		return
	}
	if s.feedback == nil {
		http.Error(w, "反馈记录不存在", http.StatusNotFound)
		return
	}
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "无效的 JSON 格式", http.StatusBadRequest)
		return
	}
	updated, found, err := s.feedback.UpdateStatus(id, req.Status)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !found {
		http.Error(w, "反馈记录不存在", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(updated)
}

func (s *Server) deleteFeedback(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeAdminMutation(r) {
		http.Error(w, "访问口令错误或未填写", http.StatusForbidden)
		return
	}
	if s.feedback == nil {
		http.Error(w, "反馈记录不存在", http.StatusNotFound)
		return
	}
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	deleted, err := s.feedback.Delete(id)
	if err != nil {
		http.Error(w, "删除失败", http.StatusInternalServerError)
		return
	}
	if !deleted {
		http.Error(w, "反馈记录不存在", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted", "id": id})
}
