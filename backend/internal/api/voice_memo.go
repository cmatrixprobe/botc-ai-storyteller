// Package api 聊天语音条上传与流式播放接口（无 NAT 穿透依赖，兼容手机端 Safari/Chrome）
package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const (
	maxVoiceMemoBytes = 512 * 1024 // 512 KiB (~15-20s opus/aac voice clip)
	maxVoiceMemoCount = 240        // Bounded in-memory LRU cap
)

type voiceMemoItem struct {
	ID          string
	RoomID      string
	UserID      string
	ContentType string
	Data        []byte
	DurationSec int
	CreatedAt   time.Time
}

type voiceMemoStore struct {
	mu    sync.RWMutex
	order []string
	items map[string]*voiceMemoItem
}

func newVoiceMemoStore() *voiceMemoStore {
	return &voiceMemoStore{
		items: make(map[string]*voiceMemoItem),
	}
}

func (v *voiceMemoStore) put(item *voiceMemoItem) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.items[item.ID] = item
	v.order = append(v.order, item.ID)
	for len(v.order) > maxVoiceMemoCount {
		evict := v.order[0]
		v.order = v.order[1:]
		delete(v.items, evict)
	}
}

func (v *voiceMemoStore) get(roomID, memoID string) *voiceMemoItem {
	v.mu.RLock()
	defer v.mu.RUnlock()
	item, ok := v.items[memoID]
	if !ok || item.RoomID != roomID {
		return nil
	}
	return item
}

func (s *Server) uploadVoiceMemo(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := strings.TrimSpace(chi.URLParam(r, "room_id"))

	ok, _, err := s.store.IsMember(r.Context(), roomID, userID)
	if err != nil || !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	ct := strings.TrimSpace(r.Header.Get("Content-Type"))
	if idx := strings.IndexByte(ct, ';'); idx > 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	if ct == "" {
		ct = "audio/webm"
	}
	if !strings.HasPrefix(ct, "audio/") && ct != "video/webm" && ct != "application/octet-stream" {
		http.Error(w, "unsupported audio content type", http.StatusBadRequest)
		return
	}

	limited := io.LimitReader(r.Body, maxVoiceMemoBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		http.Error(w, "failed to read audio body", http.StatusBadRequest)
		return
	}
	if len(data) == 0 {
		http.Error(w, "empty audio", http.StatusBadRequest)
		return
	}
	if len(data) > maxVoiceMemoBytes {
		http.Error(w, "语音条超出 512KB 上限，请缩短录制时长", http.StatusRequestEntityTooLarge)
		return
	}

	durSec := 1
	if rawDur := strings.TrimSpace(r.URL.Query().Get("duration")); rawDur != "" {
		var parsed int
		if _, err := fmt.Sscanf(rawDur, "%d", &parsed); err == nil && parsed > 0 {
			if parsed > 60 {
				parsed = 60
			}
			durSec = parsed
		}
	}

	memoID := strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	s.voiceMemos.put(&voiceMemoItem{
		ID:          memoID,
		RoomID:      roomID,
		UserID:      userID,
		ContentType: ct,
		Data:        data,
		DurationSec: durSec,
		CreatedAt:   time.Now().UTC(),
	})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"id":           memoID,
		"duration_sec": durSec,
		"url":          fmt.Sprintf("/v1/rooms/%s/voice-memo/%s", roomID, memoID),
	})
}

func (s *Server) serveVoiceMemo(w http.ResponseWriter, r *http.Request) {
	roomID := strings.TrimSpace(chi.URLParam(r, "room_id"))
	memoID := strings.TrimSpace(chi.URLParam(r, "memo_id"))

	// Authorize via Authorization header, ?token= query param (for HTML5 <audio src>), or passcode
	authorized := false
	tokenStr := ""
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		tokenStr = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}
	if tokenStr == "" {
		tokenStr = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if tokenStr != "" && s.jwt != nil {
		if claims, err := s.jwt.Parse(tokenStr); err == nil {
			if ok, _, _ := s.store.IsMember(r.Context(), roomID, claims.UserID); ok {
				authorized = true
			}
		}
	}
	if !authorized {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	item := s.voiceMemos.get(roomID, memoID)
	if item == nil {
		http.Error(w, "voice memo not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", item.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(item.Data)))
	_, _ = w.Write(item.Data)
}
