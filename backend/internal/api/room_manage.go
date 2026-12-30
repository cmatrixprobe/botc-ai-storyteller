// room_manage.go — 房主/说书人高级控场：晚到真人顶替 Bot 座位 + 真人临时 AI 托管
package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type OnlineSpectator struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

func (s *Server) getRoomManageInfo(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := strings.TrimSpace(chi.URLParam(r, "room_id"))
	ok, _, _ := s.store.IsMember(r.Context(), roomID, userID)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	ra, err := s.roomMgr.GetOrCreate(r.Context(), roomID)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}
	st := ra.GetState()
	onlineIDs := ra.OnlineUserIDs()

	spectators := make([]OnlineSpectator, 0)
	for _, uid := range onlineIDs {
		if strings.HasPrefix(uid, "bot-") {
			continue
		}
		if _, seated := st.Players[uid]; seated {
			continue
		}
		displayName := uid
		if u, uErr := s.store.GetUserByID(r.Context(), uid); uErr == nil && u.Email != "" {
			if parts := strings.SplitN(u.Email, "@", 2); len(parts) > 0 && parts[0] != "" {
				displayName = parts[0]
			}
		}
		if len(displayName) > 16 {
			displayName = displayName[:12] + "…"
		}
		spectators = append(spectators, OnlineSpectator{
			UserID: uid,
			Name:   displayName,
		})
	}

	proxyIDs := []string{}
	if s.botMgr != nil {
		proxyIDs = s.botMgr.ProxyUserIDs(roomID)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"online_spectators": spectators,
		"proxy_user_ids":    proxyIDs,
	})
}

type takeoverBotRequest struct {
	BotUserID    string `json:"bot_user_id"`
	TargetUserID string `json:"target_user_id"`
	TargetName   string `json:"target_name,omitempty"`
}

func (s *Server) takeoverBot(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := strings.TrimSpace(chi.URLParam(r, "room_id"))
	if _, err := s.store.GetRoom(r.Context(), roomID); err != nil {
		http.Error(w, "房间不存在", http.StatusNotFound)
		return
	}
	var req takeoverBotRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	ra, err := s.roomMgr.GetOrCreate(r.Context(), roomID)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}
	st := ra.GetState()
	isOwner := st.OwnerID == userID
	isDM := st.Players[userID].IsDM
	if !isOwner && !isDM {
		http.Error(w, "只有房主或说书人可以分配真人接管座位", http.StatusForbidden)
		return
	}

	sourceUID := strings.TrimSpace(req.BotUserID)
	if sourceUID == "" {
		http.Error(w, "缺少目标座位", http.StatusBadRequest)
		return
	}
	if !strings.HasPrefix(sourceUID, "bot-") {
		// Reassigning an offline human seat: only allowed while that human has no active WS session.
		oldP, exists := st.Players[sourceUID]
		if !exists || oldP.IsDM {
			http.Error(w, "目标座位不存在或为说书人", http.StatusBadRequest)
			return
		}
		for _, onlineID := range ra.OnlineUserIDs() {
			if onlineID == sourceUID {
				http.Error(w, "该玩家当前在线，无法将其座位分配给其他人", http.StatusConflict)
				return
			}
		}
	}

	payload, _ := json.Marshal(map[string]string{
		"bot_user_id":    sourceUID,
		"target_user_id": strings.TrimSpace(req.TargetUserID),
		"target_name":    strings.TrimSpace(req.TargetName),
	})
	cmdID := uuid.NewString()
	resp := ra.Dispatch(types.CommandEnvelope{
		CommandID:      cmdID,
		IdempotencyKey: cmdID,
		RoomID:         roomID,
		Type:           "takeover_bot",
		ActorUserID:    userID,
		Payload:        payload,
	})
	if resp.Err != nil {
		http.Error(w, resp.Err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":         "ok",
		"bot_user_id":    sourceUID,
		"target_user_id": req.TargetUserID,
	})
}

type toggleProxyRequest struct {
	UserID  string `json:"user_id"`
	Enabled bool   `json:"enabled"`
}

func (s *Server) togglePlayerProxy(w http.ResponseWriter, r *http.Request) {
	actorID := r.Context().Value(userIDKey).(string)
	roomID := strings.TrimSpace(chi.URLParam(r, "room_id"))
	if s.botMgr == nil {
		http.Error(w, "bot manager unavailable", http.StatusServiceUnavailable)
		return
	}
	if _, err := s.store.GetRoom(r.Context(), roomID); err != nil {
		http.Error(w, "房间不存在", http.StatusNotFound)
		return
	}
	var req toggleProxyRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	targetUID := strings.TrimSpace(req.UserID)
	if targetUID == "" {
		http.Error(w, "user_id required", http.StatusBadRequest)
		return
	}
	ra, err := s.roomMgr.GetOrCreate(r.Context(), roomID)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}
	st := ra.GetState()
	isOwner := st.OwnerID == actorID
	isDM := st.Players[actorID].IsDM
	// Owner/DM can enable or disable proxy for any human player; a player can also cancel their own proxy.
	if !isOwner && !isDM && !(actorID == targetUID && !req.Enabled) {
		http.Error(w, "只有房主或说书人可以开启/关闭 AI 临时托管", http.StatusForbidden)
		return
	}

	p, exists := st.Players[targetUID]
	if !exists || p.IsDM || strings.HasPrefix(targetUID, "bot-") {
		http.Error(w, "目标不是在座真人玩家", http.StatusBadRequest)
		return
	}

	s.botMgr.SetProxyBot(ra.Context(), roomID, targetUID, st, ra, req.Enabled)
	enabledStr := "false"
	if req.Enabled {
		enabledStr = "true"
	}
	ra.BroadcastSystemEvent("player.proxy.changed", map[string]string{
		"user_id":     targetUID,
		"seat_number": strings.TrimSpace(intToStr(p.SeatNumber)),
		"name":        p.Name,
		"enabled":     enabledStr,
	})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":         "ok",
		"user_id":        targetUID,
		"enabled":        req.Enabled,
		"proxy_user_ids": s.botMgr.ProxyUserIDs(roomID),
	})
}

func intToStr(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
