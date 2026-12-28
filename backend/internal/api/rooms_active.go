// Package api 活跃房间列表（大厅直入 / 中途观战）与 WebRTC ICE/TURN 配置接口
package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
)

// TurnConfig holds optional WebRTC TURN relay credentials for strict mobile NATs.
type TurnConfig struct {
	URL        string
	Username   string
	Credential string
}

// WithTurnConfig configures an optional TURN server returned by GET /v1/voice/ice.
func WithTurnConfig(cfg TurnConfig) ServerOption {
	return func(s *Server) {
		s.turnConfig = cfg
	}
}

// ActiveRoomInfo summarizes a live lobby or in-progress room for the HomeScreen room browser.
type ActiveRoomInfo struct {
	RoomID        string `json:"room_id"`
	Edition       string `json:"edition"`
	Phase         string `json:"phase"`
	DayCount      int    `json:"day_count"`
	PlayerCount   int    `json:"player_count"`
	OnlineCount   int    `json:"online_count"`
	MaxPlayers    int    `json:"max_players"`
	HasHumanDM    bool   `json:"has_human_dm"`
	DMName        string `json:"dm_name,omitempty"`
	CanSpectate   bool   `json:"can_spectate"`
	CanReclaim    bool   `json:"can_reclaim,omitempty"`
	IsParticipant bool   `json:"is_participant,omitempty"`
	MySeat        int    `json:"my_seat,omitempty"`
	CreatedAt     int64  `json:"created_at"`
	InviteToken   string `json:"invite_token,omitempty"`
}

func (s *Server) extractOptionalUserID(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Bearer ") || s.jwt == nil {
		return ""
	}
	tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if tokenStr == "" {
		return ""
	}
	claims, err := s.jwt.Parse(tokenStr)
	if err != nil || claims == nil {
		return ""
	}
	return claims.UserID
}

func (s *Server) listActiveRooms(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeStatsRequest(r) {
		http.Error(w, "访问口令错误或未填写", http.StatusForbidden)
		return
	}

	viewerUserID := s.extractOptionalUserID(r)
	viewerName := strings.TrimSpace(r.URL.Query().Get("nickname"))

	rooms, err := s.store.ListRooms(r.Context())
	if err != nil {
		http.Error(w, "failed to list rooms", http.StatusInternalServerError)
		return
	}

	now := time.Now().UTC()
	active := make([]ActiveRoomInfo, 0, len(rooms))
	for _, rm := range rooms {
		// Use loaded RoomActor if already active; otherwise reconstruct read-only from store without spawning zombie actors
		var st engine.State
		if s.roomMgr != nil {
			if ra := s.roomMgr.Get(rm.ID); ra != nil {
				st = ra.GetState()
			}
		}
		if st.RoomID == "" {
			events, _ := s.store.LoadEventsUpTo(r.Context(), rm.ID, 0)
			st = engine.NewState(rm.ID)
			for _, e := range events {
				var payload map[string]string
				_ = json.Unmarshal([]byte(e.PayloadJSON), &payload)
				st.Reduce(engine.EventPayload{
					Seq:     e.Seq,
					Type:    e.EventType,
					Actor:   e.ActorUserID,
					Payload: payload,
				})
			}
		}

		// Skip ended rooms or rooms older than 24h
		if st.Phase == engine.PhaseEnded || now.Sub(rm.CreatedAt) > 24*time.Hour {
			continue
		}
		onlineCount := 0
		onlineSet := map[string]bool{}
		if s.roomMgr != nil {
			onlineCount = s.roomMgr.OnlineCount(rm.ID)
			if viewerName != "" {
				if ra := s.roomMgr.Get(rm.ID); ra != nil {
					for _, uid := range ra.OnlineUserIDs() {
						onlineSet[uid] = true
					}
				}
			}
		}
		phase := string(st.Phase)
		if phase == "" {
			phase = string(engine.PhaseLobby)
		}
		age := now.Sub(rm.CreatedAt)
		// Keep in-progress games visible for up to 4h even if onlineCount momentarily hits 0
		// (e.g. server restart / everyone switching apps); keep empty lobbies visible for 10m.
		if onlineCount == 0 {
			if phase == string(engine.PhaseLobby) && age > 10*time.Minute {
				continue
			}
			if phase != string(engine.PhaseLobby) && age > 4*time.Hour {
				continue
			}
		}
		seated := 0
		hasHumanDM := false
		dmName := ""
		isParticipant := false
		canReclaim := false
		mySeat := 0
		viewerNameUsable := viewerName != "" && !strings.EqualFold(viewerName, "Player") && !strings.HasPrefix(viewerName, "玩家")
		for uid, p := range st.Players {
			if p.IsDM {
				hasHumanDM = true
				dmName = p.Name
			} else {
				seated++
			}
			if viewerUserID != "" && uid == viewerUserID {
				isParticipant = true
				mySeat = p.SeatNumber
			}
			if viewerNameUsable && !p.IsDM && !strings.HasPrefix(uid, "bot-") && !onlineSet[uid] &&
				strings.EqualFold(strings.TrimSpace(p.Name), viewerName) {
				canReclaim = true
			}
		}
		if isParticipant {
			canReclaim = false
		}

		ed := st.Edition
		if ed == "" {
			ed = "tb"
		}
		maxP := st.MaxPlayers
		if maxP <= 0 {
			maxP = 7
		}

		active = append(active, ActiveRoomInfo{
			RoomID:        rm.ID,
			Edition:       ed,
			Phase:         phase,
			DayCount:      st.DayCount,
			PlayerCount:   seated,
			OnlineCount:   onlineCount,
			MaxPlayers:    maxP,
			HasHumanDM:    hasHumanDM,
			DMName:        dmName,
			CanSpectate:   phase != string(engine.PhaseLobby) && !isParticipant,
			CanReclaim:    canReclaim,
			IsParticipant: isParticipant,
			MySeat:        mySeat,
			CreatedAt:     rm.CreatedAt.UnixMilli(),
			InviteToken:   s.inviteTokenForRoom(rm.ID),
		})
	}

	sort.Slice(active, func(i, j int) bool {
		// Lobby rooms first (joinable), then newest created
		iLobby := active[i].Phase == string(engine.PhaseLobby)
		jLobby := active[j].Phase == string(engine.PhaseLobby)
		if iLobby != jLobby {
			return iLobby
		}
		return active[i].CreatedAt > active[j].CreatedAt
	})

	if len(active) > 20 {
		active = active[:20]
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"rooms": active,
	})
}

func (s *Server) voiceIceConfig(w http.ResponseWriter, r *http.Request) {
	servers := []map[string]interface{}{
		{"urls": []string{"stun:stun.l.google.com:19302", "stun:stun.cloudflare.com:3478"}},
	}
	if s.turnConfig.URL != "" {
		turnEntry := map[string]interface{}{
			"urls": []string{s.turnConfig.URL},
		}
		if s.turnConfig.Username != "" {
			turnEntry["username"] = s.turnConfig.Username
		}
		if s.turnConfig.Credential != "" {
			turnEntry["credential"] = s.turnConfig.Credential
		}
		servers = append(servers, turnEntry)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"ice_servers": servers,
		"has_turn":    s.turnConfig.URL != "",
	})
}
