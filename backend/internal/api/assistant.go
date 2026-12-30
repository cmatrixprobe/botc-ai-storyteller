// assistant.go 玩家侧「AI 助手」问答接口
//
// 前端聊天里的「AI 助手」频道会 POST /v1/rooms/{room_id}/assistant，
// 但上游后端一直没有注册这个路由，所以前端永远拿到 404 并显示
// 「AI 助手暂时不可用」。这里把接口补上：用规则子代理（subagent.Rules）
// 回答规则类问题，并附上当前房间的公开局面作为上下文。
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/subagent"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
)

// AssistantAnswerer answers a player's free-form question.
// *subagent.Rules satisfies this interface.
type AssistantAnswerer interface {
	Process(ctx context.Context, gs subagent.GameStateView, query string) (string, error)
}

// AssistantRequest is the body posted by the frontend (ApiService.askAssistant).
type AssistantRequest struct {
	Question string            `json:"question"`
	Context  map[string]string `json:"context"`
}

// AssistantResponse is returned to the frontend; it reads response.answer first.
type AssistantResponse struct {
	Answer string `json:"answer"`
}

// assistantTimeout bounds one question/answer round trip.
const (
	assistantTimeout     = 45 * time.Second
	maxAssistantBody     = 4 << 10
	maxAssistantQuestion = 500
	maxAssistantCtxLen   = 40
)

// WithAssistantRules enables the /v1/rooms/{room_id}/assistant endpoint.
func WithAssistantRules(answerer AssistantAnswerer) ServerOption {
	return func(s *Server) {
		s.assistant = answerer
	}
}

// askAssistant godoc
// @Summary Ask the AI assistant a question about the current game
// @Description Answers rules / state questions for a player in the room using the rules sub-agent
// @Tags Rooms
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param room_id path string true "Room ID"
// @Param body body AssistantRequest true "Question"
// @Success 200 {object} AssistantResponse
// @Failure 400 {string} string "invalid json"
// @Failure 403 {string} string "forbidden"
// @Failure 503 {string} string "assistant unavailable"
// @Router /v1/rooms/{room_id}/assistant [post]
func (s *Server) askAssistant(w http.ResponseWriter, r *http.Request) {
	if s.assistant == nil {
		http.Error(w, "assistant unavailable", http.StatusServiceUnavailable)
		return
	}
	userID := r.Context().Value(userIDKey).(string)
	roomID := chi.URLParam(r, "room_id")
	if ok, _, _ := s.store.IsMember(r.Context(), roomID, userID); !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.assistantLimiter != nil && !s.assistantLimiter.allow(userID) {
		http.Error(w, "提问过于频繁，请稍后再试", http.StatusTooManyRequests)
		return
	}

	var req AssistantRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAssistantBody)).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		http.Error(w, "question is required", http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(question) > maxAssistantQuestion {
		question = string([]rune(question)[:maxAssistantQuestion])
	}

	ra, err := s.roomMgr.GetOrCreate(r.Context(), roomID)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}
	state := ra.GetState()

	query := question
	if note := assistantContextNote(req.Context); note != "" {
		query = fmt.Sprintf("%s\n（提问者信息：%s）", question, note)
	}

	ctx, cancel := context.WithTimeout(r.Context(), assistantTimeout)
	defer cancel()
	answer, err := s.assistant.Process(ctx, assistantGameStateView(state), query)
	if err != nil {
		s.logger.Warn("assistant question failed",
			zap.String("room_id", roomID),
			zap.Error(err))
		http.Error(w, "assistant unavailable", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(AssistantResponse{Answer: strings.TrimSpace(answer)})
}

// assistantContextNote renders the optional role/team hint the frontend sends.
func assistantContextNote(ctx map[string]string) string {
	var parts []string
	if v := truncateRunes(strings.TrimSpace(ctx["roleName"]), maxAssistantCtxLen); v != "" {
		parts = append(parts, "角色="+v)
	}
	if v := truncateRunes(strings.TrimSpace(ctx["team"]), maxAssistantCtxLen); v != "" {
		parts = append(parts, "阵营="+v)
	}
	return strings.Join(parts, "，")
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// assistantGameStateView exposes only public room information (no true roles),
// so the rules sub-agent can answer "现在几号位还活着" style questions safely.
func assistantGameStateView(state engine.State) subagent.GameStateView {
	players := make([]subagent.PlayerView, 0, len(state.Players))
	for _, p := range state.Players {
		if p.IsDM {
			continue
		}
		name := p.Name
		if name == "" {
			name = fmt.Sprintf("%d号位", p.SeatNumber)
		}
		players = append(players, subagent.PlayerView{
			ID:      p.UserID,
			Name:    fmt.Sprintf("%d号 %s", p.SeatNumber, name),
			IsAlive: p.Alive,
		})
	}

	all := state.NominationQueue
	if state.Nomination != nil {
		all = append(append([]engine.Nomination(nil), all...), *state.Nomination)
	}
	nominations := make([]subagent.NominationView, 0, len(all))
	for _, n := range all {
		votes := 0
		for _, yes := range n.Votes {
			if yes {
				votes++
			}
		}
		nominations = append(nominations, subagent.NominationView{
			Nominator: n.Nominator,
			Nominee:   n.Nominee,
			Votes:     votes,
			Threshold: n.Threshold,
		})
	}

	return subagent.GameStateView{
		RoomID:      state.RoomID,
		Phase:       string(state.Phase),
		DayNumber:   state.DayCount,
		Players:     players,
		Nominations: nominations,
		Edition:     state.Edition,
	}
}
