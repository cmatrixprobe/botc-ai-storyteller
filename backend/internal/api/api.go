// Package api HTTP REST API 路由与处理器
//
// [IN]  internal/auth（JWT 验证与密码哈希）
// [IN]  internal/bot（Bot 管理）
// [IN]  internal/engine（游戏状态与事件结构）
// [IN]  internal/projection（按角色过滤状态）
// [IN]  internal/realtime（WebSocket 服务器集成）
// [IN]  internal/room（RoomManager 命令路由）
// [IN]  internal/store（用户/房间/事件数据库）
// [IN]  internal/types（Viewer 权限结构）
// [OUT] cmd/server（注册到 HTTP 服务）
// [POS] HTTP 接口层，连接前端与后端业务逻辑
package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	httpSwagger "github.com/swaggo/http-swagger"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/bot"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/projection"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/realtime"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/room"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/stats"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

type contextKey string

const (
	userIDKey contextKey = "user_id"
	claimsKey contextKey = "auth_claims"
)

const maxJSONBodyBytes = 64 << 10

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst interface{}) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)).Decode(dst)
}

type Server struct {
	Router          *chi.Mux
	store           *store.Store
	jwt             *auth.JWTManager
	roomMgr         *room.RoomManager
	logger          *zap.Logger
	llmInfo         *LLMInfo
	botMgr          *bot.Manager
	history         *stats.HistoryStore
	feedback        *stats.FeedbackStore
	voiceMemos      *voiceMemoStore
	ttsCache        *ttsStore
	turnConfig      TurnConfig
	accessPasscode  string
	allowedOrigins  []string
	swaggerEnabled  bool
	staticDir       string
	assistant       AssistantAnswerer
	authLimiter     *ipRateLimiter
	assistantLimiter *ipRateLimiter
	ttsLimiter      *ipRateLimiter
	createRoomLimiter *ipRateLimiter
}

// LLMInfo holds LLM provider information for the health endpoint.
type LLMInfo struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"base_url"`
	Enabled  bool   `json:"enabled"`
}

func NewServer(st *store.Store, jwt *auth.JWTManager, roomMgr *room.RoomManager, wsServer *realtime.WSServer, logger *zap.Logger, opts ...ServerOption) *Server {
	s := &Server{
		store:             st,
		jwt:               jwt,
		roomMgr:           roomMgr,
		logger:            logger,
		voiceMemos:        newVoiceMemoStore(),
		ttsCache:          newTTSStore(),
		authLimiter:       newRateLimiter(20, 30),
		assistantLimiter:  newRateLimiter(6, 6),
		ttsLimiter:        newRateLimiter(30, 40),
		createRoomLimiter: newRateLimiter(15, 20),
	}

	for _, opt := range opts {
		opt(s)
	}

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(s.corsMiddleware)
	s.Router = r

	// Health & Metrics
	r.Get("/health", s.health)
	r.Handle("/metrics", s.loopbackOnly(promhttp.Handler()))
	r.Get("/v1/llm/health", s.llmHealth)
	r.With(s.authMiddleware).Get("/v1/lan-info", s.lanInfo)
	r.Get("/v1/access/status", s.accessStatus)
	r.With(s.authMiddleware).Get("/v1/voice/ice", s.voiceIceConfig)
	r.Get("/v1/stats/history", s.fetchStatsHistory)
	r.Post("/v1/stats/aliases", s.addStatsAlias)
	r.Delete("/v1/stats/aliases", s.deleteStatsAlias)
	r.Get("/v1/stats/review/{room_id}", s.fetchStatsReview)
	r.Post("/v1/feedback", s.submitFeedback)
	r.Get("/v1/feedback", s.listFeedback)
	r.Patch("/v1/feedback/{id}", s.updateFeedback)
	r.Delete("/v1/feedback/{id}", s.deleteFeedback)
	r.Get("/v1/rooms/active", s.listActiveRooms)
	r.Get("/v1/rooms/{room_id}/voice-memo/{memo_id}", s.serveVoiceMemo)
	r.Get("/v1/tts", s.limitByIP(s.ttsLimiter, s.serveTTS))

	// Swagger documentation (opt-in only)
	if s.swaggerEnabled {
		r.Get("/swagger/*", httpSwagger.Handler(
			httpSwagger.URL("/swagger/doc.json"),
		))
	}

	// Auth endpoints
	r.Post("/v1/auth/register", s.limitByIP(s.authLimiter, s.register))
	r.Post("/v1/auth/login", s.limitByIP(s.authLimiter, s.login))
	r.Post("/v1/auth/quick", s.limitByIP(s.authLimiter, s.quickLogin))

	// Room endpoints (protected)
	r.Route("/v1/rooms", func(r chi.Router) {
		r.Use(s.authMiddleware)
		r.Post("/", s.createRoom)
		r.Delete("/{room_id}", s.destroyRoom)
		r.Post("/{room_id}/join", s.joinRoom)
		r.Post("/{room_id}/settings", s.updateRoomSettings)
		r.Get("/{room_id}/events", s.fetchEvents)
		r.Get("/{room_id}/state", s.fetchState)
		r.Get("/{room_id}/replay", s.replay)
		r.Get("/{room_id}/review", s.fetchReview)
		r.Post("/{room_id}/bots", s.addBots)
		r.Post("/{room_id}/command", s.dispatchRoomCommand)
		r.Post("/{room_id}/force-skip-night", s.forceSkipNight)
		r.Get("/{room_id}/manage-info", s.getRoomManageInfo)
		r.Post("/{room_id}/takeover-bot", s.takeoverBot)
		r.Post("/{room_id}/proxy", s.togglePlayerProxy)
		r.Post("/{room_id}/voice-memo", s.uploadVoiceMemo)
		r.Post("/{room_id}/assistant", s.askAssistant)
	})

	// WebSocket endpoint
	r.Handle("/ws", wsServer)

	// Optional built-in frontend SPA hosting (single-port NAS deployment)
	if s.staticDir != "" {
		s.mountStaticSPA(r)
	}
	return s
}

// corsMiddleware handles CORS using ALLOWED_ORIGINS or same-origin when serving static SPA.
func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" {
			allowed := ""
			if len(s.allowedOrigins) > 0 {
				for _, cand := range s.allowedOrigins {
					if cand == "*" || strings.EqualFold(cand, origin) {
						allowed = origin
						break
					}
				}
			} else if s.staticDir != "" {
				if originMatchesHost(origin, r.Host) || originMatchesHost(origin, firstForwardedHost(r.Header.Get("X-Forwarded-Host"))) {
					allowed = origin
				}
			} else {
				allowed = "*"
			}
			if allowed != "" {
				w.Header().Set("Access-Control-Allow-Origin", allowed)
				w.Header().Add("Vary", "Origin")
			}
		} else if len(s.allowedOrigins) == 0 && s.staticDir == "" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-Request-ID, X-Access-Passcode, X-Invite-Room, X-Invite-Token")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func originHost(origin string) string {
	o := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
	if idx := strings.IndexByte(o, '/'); idx >= 0 {
		o = o[:idx]
	}
	return strings.TrimSpace(o)
}

func firstForwardedHost(raw string) string {
	if idx := strings.IndexByte(raw, ','); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimSpace(raw)
}

func stripPort(host string) string {
	if strings.HasPrefix(host, "[") {
		if end := strings.IndexByte(host, ']'); end >= 0 {
			return host[:end+1]
		}
		return host
	}
	if idx := strings.LastIndexByte(host, ':'); idx >= 0 {
		return host[:idx]
	}
	return host
}

func originMatchesHost(origin, candidateHost string) bool {
	origHost := originHost(origin)
	cand := strings.TrimSpace(candidateHost)
	if origHost == "" || cand == "" {
		return false
	}
	if strings.EqualFold(origHost, cand) {
		return true
	}
	return strings.EqualFold(stripPort(origHost), stripPort(cand))
}

// health godoc
// @Summary Health check endpoint
// @Description Returns server health status
// @Tags System
// @Produce plain
// @Success 200 {string} string "ok"
// @Router /health [get]
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("ok"))
}

// lanInfo returns the host machine's active LAN IPv4 addresses so QR invite codes work even if host browses via localhost.
func (s *Server) lanInfo(w http.ResponseWriter, r *http.Request) {
	var preferred, others []string
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		isTunnel := strings.HasPrefix(iface.Name, "utun") || strings.HasPrefix(iface.Name, "tun") || strings.HasPrefix(iface.Name, "bridge")
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			v4 := ip.To4()
			if v4 == nil || v4.IsLinkLocalUnicast() {
				continue
			}
			if !isTunnel {
				preferred = append(preferred, v4.String())
			} else {
				others = append(others, v4.String())
			}
		}
	}
	ips := append(preferred, others...)
	primary := ""
	if len(ips) > 0 {
		primary = ips[0]
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"primary_ip": primary,
		"lan_ips":    ips,
	})
}

// RegisterRequest represents a user registration request.
type RegisterRequest struct {
	Email    string `json:"email" example:"user@example.com"`
	Password string `json:"password" example:"password123"`
	Passcode string `json:"passcode,omitempty"`
}

// AuthResponse represents the authentication response.
type AuthResponse struct {
	Token  string `json:"token" example:"eyJhbGciOiJIUzI1NiIs..."`
	UserID string `json:"user_id" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// register godoc
// @Summary Register a new user
// @Description Create a new user account and return JWT token
// @Tags Authentication
// @Accept json
// @Produce json
// @Param request body RegisterRequest true "Registration details"
// @Success 200 {object} AuthResponse
// @Failure 400 {string} string "invalid json"
// @Failure 409 {string} string "user exists or db error"
// @Router /v1/auth/register [post]
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if !s.verifyPasscode(r, req.Passcode) {
		http.Error(w, "访问口令错误，请向房主获取正确口令", http.StatusForbidden)
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		http.Error(w, "hash error", http.StatusInternalServerError)
		return
	}
	u := store.User{ID: uuid.NewString(), Email: req.Email, PasswordHash: hash, CreatedAt: time.Now().UTC()}
	if err := s.store.CreateUser(r.Context(), u); err != nil {
		http.Error(w, "user exists or db error", http.StatusConflict)
		return
	}
	token, _ := s.jwt.Generate(u.ID)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(AuthResponse{Token: token, UserID: u.ID})
}

// LoginRequest represents a login request.
type LoginRequest struct {
	Email    string `json:"email" example:"user@example.com"`
	Password string `json:"password" example:"password123"`
	Passcode string `json:"passcode,omitempty"`
}

// login godoc
// @Summary User login
// @Description Authenticate user and return JWT token
// @Tags Authentication
// @Accept json
// @Produce json
// @Param request body LoginRequest true "Login credentials"
// @Success 200 {object} AuthResponse
// @Failure 400 {string} string "invalid json"
// @Failure 401 {string} string "invalid credentials"
// @Router /v1/auth/login [post]
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if !s.verifyPasscode(r, req.Passcode) {
		http.Error(w, "访问口令错误，请向房主获取正确口令", http.StatusForbidden)
		return
	}
	u, err := s.store.GetUserByEmail(r.Context(), req.Email)
	if err != nil {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	if err := auth.CheckPassword(u.PasswordHash, req.Password); err != nil {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	token, _ := s.jwt.Generate(u.ID)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(AuthResponse{Token: token, UserID: u.ID})
}

// QuickLoginRequest represents a quick login with just a display name.
type QuickLoginRequest struct {
	Name        string `json:"name" example:"Alice"`
	Passcode    string `json:"passcode,omitempty"`
	InviteRoom  string `json:"invite_room,omitempty"`
	InviteToken string `json:"invite_token,omitempty"`
}

// QuickLoginResponse represents the quick login response.
type QuickLoginResponse struct {
	Token  string `json:"token" example:"eyJhbGciOiJIUzI1NiIs..."`
	UserID string `json:"user_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name   string `json:"name" example:"Alice"`
}

// quickLogin godoc
// @Summary Quick login with just a display name
// @Description Create a temporary user with a display name and return JWT token (no password needed)
// @Tags Authentication
// @Accept json
// @Produce json
// @Param request body QuickLoginRequest true "Display name"
// @Success 200 {object} QuickLoginResponse
// @Failure 400 {string} string "invalid json or empty name"
// @Router /v1/auth/quick [post]
func (s *Server) quickLogin(w http.ResponseWriter, r *http.Request) {
	var req QuickLoginRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	passcodeOK := s.verifyPasscode(r, req.Passcode)
	inviteRoomID := ""
	if !passcodeOK {
		var inviteOK bool
		inviteRoomID, inviteOK = s.resolveVerifiedRoomInvite(r.Context(), r, req.InviteRoom, req.InviteToken)
		if !inviteOK {
			http.Error(w, "访问口令错误，请向房主获取正确口令", http.StatusForbidden)
			return
		}
	}
	if req.Name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return
	}
	userID := uuid.NewString()
	uniqueEmail := userID + "@quick.local"
	u := store.User{ID: userID, Email: uniqueEmail, PasswordHash: "", CreatedAt: time.Now().UTC()}
	if err := s.store.CreateUser(r.Context(), u); err != nil {
		http.Error(w, "failed to create user", http.StatusInternalServerError)
		return
	}
	var token string
	if !passcodeOK && inviteRoomID != "" {
		token, _ = s.jwt.GenerateScoped(userID, "invite", inviteRoomID, 12*time.Hour)
	} else {
		token, _ = s.jwt.Generate(userID)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(QuickLoginResponse{Token: token, UserID: userID, Name: req.Name})
}

// CreateRoomResponse represents the room creation response.
type CreateRoomResponse struct {
	RoomID            string `json:"room_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	InviteToken       string `json:"invite_token,omitempty"`
	SeatNumber        int    `json:"seat_number,omitempty"`
	SeatRecoveryToken string `json:"seat_recovery_token,omitempty"`
}

// createRoom godoc
// @Summary Create a new game room
// @Description Create a new Blood on the Clocktower game room
// @Tags Rooms
// @Security BearerAuth
// @Produce json
// @Success 200 {object} CreateRoomResponse
// @Failure 401 {string} string "unauthorized"
// @Failure 500 {string} string "db error"
// @Router /v1/rooms [post]
func (s *Server) generateShortRoomCode(ctx context.Context) string {
	for attempt := 0; attempt < 20; attempt++ {
		n, err := rand.Int(rand.Reader, big.NewInt(900000))
		if err != nil {
			break
		}
		code := fmt.Sprintf("%06d", 100000+n.Int64())
		if _, err := s.store.GetRoom(ctx, code); err == sql.ErrNoRows {
			return code
		}
	}
	return uuid.NewString()[:8]
}

func (s *Server) seatRecoveryToken(roomID, userID string) string {
	if s.jwt == nil || roomID == "" || userID == "" {
		return ""
	}
	return userID + "." + s.jwt.SignHMAC128("seat_recovery:"+roomID, userID)
}

func (s *Server) verifySeatRecoveryToken(roomID, token string) (string, bool) {
	if s.jwt == nil || roomID == "" {
		return "", false
	}
	tok := strings.TrimSpace(token)
	dot := strings.LastIndexByte(tok, '.')
	if dot <= 0 || dot >= len(tok)-1 {
		return "", false
	}
	oldUID := tok[:dot]
	mac := tok[dot+1:]
	if auth.IsReservedUserID(oldUID) {
		return "", false
	}
	expected := s.jwt.SignHMAC128("seat_recovery:"+roomID, oldUID)
	if len(mac) != len(expected) {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(mac), []byte(expected)) != 1 {
		return "", false
	}
	return oldUID, true
}

func (s *Server) seatPlayerInLobby(ctx context.Context, roomID, userID, displayName, recoveryToken string) (int, string, string) {
	ra, err := s.roomMgr.GetOrCreate(ctx, roomID)
	if err != nil || ra == nil {
		return 0, "", ""
	}
	st := ra.GetState()
	if existing, ok := st.Players[userID]; ok {
		return existing.SeatNumber, s.seatRecoveryToken(roomID, userID), ""
	}
	if st.Phase == engine.PhaseEnded {
		return 0, "", ""
	}
	name := strings.TrimSpace(displayName)
	joinPayload := map[string]string{"name": name}
	var reclaimFrom string

	// Mid-game or cross-device seat recovery requires a valid unforgeable per-seat recovery token
	// issued on initial join — never match solely on display nickname (prevents seat/owner hijacking).
	if recoveryToken != "" && !auth.IsReservedUserID(userID) {
		if oldUID, ok := s.verifySeatRecoveryToken(roomID, recoveryToken); ok && oldUID != userID {
			if p, exists := st.Players[oldUID]; exists && !p.IsDM && !strings.HasPrefix(oldUID, "bot-") {
				online := false
				for _, uid := range ra.OnlineUserIDs() {
					if uid == oldUID {
						online = true
						break
					}
				}
				if !online {
					reclaimFrom = oldUID
				}
			}
		}
	}

	if st.Phase != engine.PhaseLobby && reclaimFrom == "" {
		// In-progress game with no valid recovery token: join as spectator only.
		return 0, "", ""
	}

	payload, _ := json.Marshal(joinPayload)
	cmdID := uuid.NewString()
	resp := ra.Dispatch(types.CommandEnvelope{
		CommandID:       cmdID,
		IdempotencyKey:  cmdID,
		RoomID:          roomID,
		Type:            "join",
		ActorUserID:     userID,
		Payload:         payload,
		ReclaimSeatFrom: reclaimFrom,
	})
	if resp.Err != nil {
		return 0, "", resp.Err.Error()
	}
	updated := ra.GetState()
	if p, ok := updated.Players[userID]; ok {
		// If the old identity had AI proxy enabled (temporary host fallback), disable it now that
		// the real player reclaimed the seat so the human is prompted instead of the proxy bot.
		if oldUID := reclaimFrom; oldUID != "" && s.botMgr != nil {
			for _, pid := range s.botMgr.ProxyUserIDs(roomID) {
				if pid == oldUID {
					s.botMgr.SetProxyBot(ra.Context(), roomID, oldUID, updated, ra, false)
					break
				}
			}
		}
		return p.SeatNumber, s.seatRecoveryToken(roomID, userID), ""
	}
	return 0, "", ""
}

func (s *Server) createRoom(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	if claims, ok := r.Context().Value(claimsKey).(*auth.Claims); ok && claims.Scope == "invite" {
		http.Error(w, "邀请凭证仅限加入指定房间，无权创建新房间", http.StatusForbidden)
		return
	}
	if s.createRoomLimiter != nil && !s.createRoomLimiter.allow(userID) {
		http.Error(w, "创建房间过于频繁，请稍后再试", http.StatusTooManyRequests)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if r.Body != nil {
		_ = decodeJSONBody(w, r, &req)
	}

	roomCode := s.generateShortRoomCode(r.Context())
	rm := store.Room{ID: roomCode, CreatedBy: userID, DMUserID: userID, Status: "lobby", CreatedAt: time.Now().UTC()}
	if err := s.store.CreateRoom(r.Context(), rm); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	_ = s.store.AddRoomMember(r.Context(), store.RoomMember{RoomID: rm.ID, UserID: userID, Role: "player", Joined: time.Now().UTC()})
	seatNum, recoveryTok, _ := s.seatPlayerInLobby(r.Context(), rm.ID, userID, req.Name, "")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(CreateRoomResponse{
		RoomID:            rm.ID,
		InviteToken:       s.inviteTokenForRoom(rm.ID),
		SeatNumber:        seatNum,
		SeatRecoveryToken: recoveryTok,
	})
}

// JoinRoomResponse represents the join room response.
type JoinRoomResponse struct {
	Status            string `json:"status" example:"joined"`
	RoomID            string `json:"room_id" example:"482915"`
	InviteToken       string `json:"invite_token,omitempty"`
	SeatNumber        int    `json:"seat_number,omitempty"`
	SeatRecoveryToken string `json:"seat_recovery_token,omitempty"`
	SeatError         string `json:"seat_error,omitempty"`
}

// joinRoom godoc
// @Summary Join an existing game room
// @Description Join a Blood on the Clocktower game room as a player
// @Tags Rooms
// @Security BearerAuth
// @Produce json
// @Param room_id path string true "Room ID"
// @Success 200 {object} JoinRoomResponse
// @Failure 401 {string} string "unauthorized"
// @Failure 404 {string} string "room not found"
// @Router /v1/rooms/{room_id}/join [post]
func (s *Server) joinRoom(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	var req struct {
		Name              string `json:"name"`
		SeatRecoveryToken string `json:"seat_recovery_token,omitempty"`
	}
	if r.Body != nil {
		_ = decodeJSONBody(w, r, &req)
	}

	rawCode := strings.TrimSpace(chi.URLParam(r, "room_id"))
	rm, err := s.store.FindRoomByCode(r.Context(), rawCode)
	if err != nil {
		http.Error(w, "房间不存在，请检查房间号", http.StatusNotFound)
		return
	}
	if claims, ok := r.Context().Value(claimsKey).(*auth.Claims); ok && claims.Scope == "invite" && claims.RoomID != rm.ID {
		http.Error(w, "邀请凭证仅限访问指定房间", http.StatusForbidden)
		return
	}
	if err := s.store.AddRoomMember(r.Context(), store.RoomMember{RoomID: rm.ID, UserID: userID, Role: "player", Joined: time.Now().UTC()}); err != nil {
		http.Error(w, "failed to join room", http.StatusInternalServerError)
		return
	}
	seatNum, recoveryTok, seatErr := s.seatPlayerInLobby(r.Context(), rm.ID, userID, req.Name, req.SeatRecoveryToken)
	if strings.Contains(seatErr, "已有玩家使用昵称") {
		http.Error(w, seatErr, http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(JoinRoomResponse{
		Status:            "joined",
		RoomID:            rm.ID,
		InviteToken:       s.inviteTokenForRoom(rm.ID),
		SeatNumber:        seatNum,
		SeatRecoveryToken: recoveryTok,
		SeatError:         seatErr,
	})
}

// updateRoomSettings synchronously applies lobby settings (max_players, edition, discussion_duration_sec)
// over HTTP REST so setting changes never get silently lost when WebSocket is connecting or reconnecting.
func (s *Server) updateRoomSettings(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := strings.TrimSpace(chi.URLParam(r, "room_id"))
	ok, _, _ := s.store.IsMember(r.Context(), roomID, userID)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var payload map[string]string
	if err := decodeJSONBody(w, r, &payload); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	ra, err := s.roomMgr.GetOrCreate(r.Context(), roomID)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}
	raw, _ := json.Marshal(payload)
	cmdID := uuid.NewString()
	resp := ra.Dispatch(types.CommandEnvelope{
		CommandID:      cmdID,
		IdempotencyKey: cmdID,
		RoomID:         roomID,
		Type:           "room_settings",
		ActorUserID:    userID,
		Payload:        raw,
	})
	if resp.Err != nil {
		http.Error(w, resp.Err.Error(), http.StatusBadRequest)
		return
	}
	st := ra.GetState()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":                  "ok",
		"edition":                 st.Edition,
		"max_players":             st.MaxPlayers,
		"discussion_duration_sec": st.Config.DiscussionDurationSec,
		"last_seq":                st.LastSeq,
	})
}

// destroyRoom deletes an existing room and kicks out all connected clients (room owner or human DM only).
func (s *Server) destroyRoom(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	rawCode := strings.TrimSpace(chi.URLParam(r, "room_id"))
	rm, err := s.store.FindRoomByCode(r.Context(), rawCode)
	if err != nil {
		http.Error(w, "房间不存在", http.StatusNotFound)
		return
	}

	authorized := rm.CreatedBy == userID
	if !authorized {
		if ra, err := s.roomMgr.GetOrCreate(r.Context(), rm.ID); err == nil {
			st := ra.GetState()
			if st.OwnerID == userID || (st.Players[userID].UserID != "" && st.Players[userID].IsDM) {
				authorized = true
			}
		}
	}
	if !authorized {
		http.Error(w, "只有房主或说书人可以销毁房间", http.StatusForbidden)
		return
	}

	if s.botMgr != nil {
		s.botMgr.RemoveBots(rm.ID)
	}
	s.roomMgr.DestroyRoom(rm.ID, "房主已销毁房间")
	if err := s.store.DeleteRoom(r.Context(), rm.ID); err != nil {
		http.Error(w, "销毁房间失败", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":  "destroyed",
		"room_id": rm.ID,
	})
}

// fetchEvents godoc
// @Summary Fetch room events
// @Description Retrieve events from a room for state synchronization (supports last_seq incremental sync)
// @Tags Events
// @Security BearerAuth
// @Produce json
// @Param room_id path string true "Room ID"
// @Param after_seq query integer false "Fetch events after this sequence number"
// @Success 200 {array} store.StoredEvent
// @Failure 401 {string} string "unauthorized"
// @Failure 403 {string} string "forbidden"
// @Router /v1/rooms/{room_id}/events [get]
func (s *Server) fetchEvents(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := chi.URLParam(r, "room_id")
	afterSeq := int64(0)
	if q := r.URL.Query().Get("after_seq"); q != "" {
		afterSeq, _ = strconv.ParseInt(q, 10, 64)
	}
	ok, _, _ := s.store.IsMember(r.Context(), roomID, userID)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// A later seat transfer can grant the viewer access to earlier info, even if
	// the transfer itself is beyond this page. Use one consistent log for both.
	stored, err := s.store.LoadEventsUpTo(r.Context(), roomID, 0)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}
	projected := projectEventPage(roomID, userID, afterSeq, storedEventsToEvents(stored))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(projected)
}

func projectEventPage(roomID, userID string, afterSeq int64, events []types.Event) []types.ProjectedEvent {
	const pageSize = 200
	replay := projection.NewEventReplay(engine.NewState(roomID), userID, events)
	projected := make([]types.ProjectedEvent, 0)
	count := 0
	for _, event := range events {
		if event.Seq <= afterSeq {
			replay.Advance(event)
			continue
		}
		if pe := replay.Project(event); pe != nil {
			projected = append(projected, *pe)
		}
		count++
		if count == pageSize {
			break
		}
	}
	return projected
}

// fetchState godoc
// @Summary Fetch room state
// @Description Retrieve current game state with visibility projection based on user role
// @Tags State
// @Security BearerAuth
// @Produce json
// @Param room_id path string true "Room ID"
// @Success 200 {object} engine.State
// @Failure 401 {string} string "unauthorized"
// @Failure 403 {string} string "forbidden"
// @Failure 500 {string} string "room error"
// @Router /v1/rooms/{room_id}/state [get]
func (s *Server) fetchState(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := chi.URLParam(r, "room_id")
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
	state := ra.GetState()
	viewer := projection.ViewerForState(state, userID)
	projected := projection.ProjectedState(state, viewer)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(projected)
}

// replay godoc
// @Summary Replay game to specific point
// @Description Rebuild game state up to a specific sequence number for replay/debugging
// @Tags Events
// @Security BearerAuth
// @Produce json
// @Param room_id path string true "Room ID"
// @Param to_seq query integer false "Replay up to this sequence number"
// @Param viewer query string false "View state as specific user"
// @Success 200 {object} engine.State
// @Failure 401 {string} string "unauthorized"
// @Failure 403 {string} string "forbidden"
// @Router /v1/rooms/{room_id}/replay [get]
func (s *Server) replay(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := chi.URLParam(r, "room_id")
	toSeq := int64(0)
	if q := r.URL.Query().Get("to_seq"); q != "" {
		toSeq, _ = strconv.ParseInt(q, 10, 64)
	}
	viewerParam := r.URL.Query().Get("viewer")
	ok, _, _ := s.store.IsMember(r.Context(), roomID, userID)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	state, err := s.rebuildRoomState(r.Context(), roomID, toSeq)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}
	requesterViewer := projection.ViewerForState(state, userID)
	isDM := requesterViewer.IsDM
	if !isDM || viewerParam == "" {
		viewerParam = userID
	}
	viewer := projection.ViewerForState(state, viewerParam)
	viewer.IsDM = isDM
	projected := projection.ProjectedState(state, viewer)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(projected)
}

func (s *Server) rebuildRoomState(ctx context.Context, roomID string, toSeq int64) (engine.State, error) {
	events, err := s.store.LoadEventsUpTo(ctx, roomID, toSeq)
	if err != nil {
		return engine.State{}, err
	}

	state := engine.NewState(roomID)
	for _, e := range events {
		var payload map[string]string
		_ = json.Unmarshal([]byte(e.PayloadJSON), &payload)
		state.Reduce(engine.EventPayload{
			Seq:        e.Seq,
			Type:       e.EventType,
			Actor:      e.ActorUserID,
			Payload:    payload,
			ServerTime: e.ServerTime,
		})
	}

	return state, nil
}

func storedEventsToEvents(events []store.StoredEvent) []types.Event {
	res := make([]types.Event, 0, len(events))
	for _, e := range events {
		res = append(res, types.Event{
			RoomID:            e.RoomID,
			Seq:               e.Seq,
			EventID:           e.EventID,
			EventType:         e.EventType,
			ActorUserID:       e.ActorUserID,
			CausationCommand:  e.CausationCommand,
			Payload:           json.RawMessage(e.PayloadJSON),
			ServerTimestampMs: e.ServerTime.UnixMilli(),
		})
	}
	return res
}

// ServerOption configures optional Server settings.
type ServerOption func(*Server)

// WithLLMInfo sets the LLM provider info for the health endpoint.
func WithLLMInfo(info *LLMInfo) ServerOption {
	return func(s *Server) {
		s.llmInfo = info
	}
}

// WithBotManager sets the bot manager for bot endpoints.
func WithBotManager(mgr *bot.Manager) ServerOption {
	return func(s *Server) {
		s.botMgr = mgr
	}
}

// llmHealth godoc
// @Summary LLM provider health check
// @Description Returns the configured LLM provider information and connectivity status
// @Tags System
// @Produce json
// @Success 200 {object} LLMInfo
// @Router /v1/llm/health [get]
// AddBotsRequest is the request body for adding bots.
type AddBotsRequest struct {
	Count       int    `json:"count" example:"6"`
	Personality string `json:"personality,omitempty" example:"random"`
}

// AddBotsResponse is the response after adding bots.
type AddBotsResponse struct {
	BotIDs []string `json:"bot_ids"`
	Count  int      `json:"count"`
}

// addBots godoc
// @Summary Add bot players to a room
// @Description Add AI bot players to a game room for solo testing
// @Tags Rooms
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param room_id path string true "Room ID"
// @Param request body AddBotsRequest true "Bot configuration"
// @Success 200 {object} AddBotsResponse
// @Failure 400 {string} string "invalid request"
// @Failure 500 {string} string "failed to add bots"
// @Router /v1/rooms/{room_id}/bots [post]
func (s *Server) addBots(w http.ResponseWriter, r *http.Request) {
	if s.botMgr == nil {
		http.Error(w, "bot system not available", http.StatusServiceUnavailable)
		return
	}

	userID := r.Context().Value(userIDKey).(string)
	roomID := strings.TrimSpace(chi.URLParam(r, "room_id"))
	if _, err := s.store.GetRoom(r.Context(), roomID); err != nil {
		http.Error(w, "房间不存在", http.StatusNotFound)
		return
	}
	if ok, _, _ := s.store.IsMember(r.Context(), roomID, userID); !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req AddBotsRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if req.Count <= 0 {
		req.Count = 6 // Default for a 7-player game (1 human + 6 bots)
	}
	if req.Count > 15 {
		req.Count = 15
	}

	ra, err := s.roomMgr.GetOrCreate(r.Context(), roomID)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}

	// Cap bots added to the actual remaining open seats so rapid double-clicks never exceed MaxPlayers
	st := ra.GetState()
	if st.OwnerID != userID && !st.Players[userID].IsDM {
		http.Error(w, "只有房主或说书人可以添加机器人", http.StatusForbidden)
		return
	}
	if st.Phase != engine.PhaseLobby {
		http.Error(w, "游戏已开始，无法添加机器人", http.StatusBadRequest)
		return
	}
	maxP := st.MaxPlayers
	if maxP <= 0 {
		maxP = 7
	}
	seated := 0
	for _, p := range st.Players {
		if !p.IsDM {
			seated++
		}
	}
	remaining := maxP - seated
	if remaining <= 0 {
		http.Error(w, "房间座位已满", http.StatusBadRequest)
		return
	}
	if req.Count > remaining {
		req.Count = remaining
	}

	botIDs, err := s.botMgr.AddBots(r.Context(), bot.AddBotsRequest{
		RoomID:      roomID,
		Count:       req.Count,
		Personality: bot.Personality(req.Personality),
	}, ra)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(AddBotsResponse{BotIDs: botIDs, Count: len(botIDs)})
}

// forceSkipNight lets the room owner or human DM skip the currently blocking night action over HTTP REST,
// returning the updated projected state and remaining action count so mobile/PWA clients recover immediately
// even if WebSocket is disconnected or the room already transitioned to day.
func (s *Server) forceSkipNight(w http.ResponseWriter, r *http.Request) {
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
	isOwner := st.OwnerID == userID
	isDM := st.Players[userID].IsDM
	if !isOwner && !isDM {
		http.Error(w, "只有房主或说书人可以跳过超时夜行动", http.StatusForbidden)
		return
	}

	writeResp := func(status string, cur engine.State) {
		remaining := 0
		if cur.Phase == engine.PhaseFirstNight || cur.Phase == engine.PhaseNight {
			if cur.AwaitingRavenkeeper || cur.AwaitingBarberSwap {
				remaining = 1
			} else {
				for _, a := range cur.NightActions {
					if !a.Completed {
						remaining++
					}
				}
			}
		}
		viewer := projection.ViewerForState(cur, userID)
		projected := projection.ProjectedState(cur, viewer)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":    status,
			"phase":     string(cur.Phase),
			"remaining": remaining,
			"state":     projected,
		})
	}

	if st.Phase != engine.PhaseFirstNight && st.Phase != engine.PhaseNight {
		writeResp("already_day", st)
		return
	}

	cmdID := uuid.NewString()
	resp := ra.Dispatch(types.CommandEnvelope{
		CommandID:      cmdID,
		IdempotencyKey: cmdID,
		RoomID:         roomID,
		Type:           "force_skip_night_action",
		ActorUserID:    userID,
		Payload:        json.RawMessage(`{}`),
	})
	after := ra.GetState()
	if resp.Err != nil {
		if after.Phase != engine.PhaseFirstNight && after.Phase != engine.PhaseNight {
			writeResp("already_day", after)
			return
		}
		http.Error(w, resp.Err.Error(), http.StatusBadRequest)
		return
	}

	status := "skipped"
	if after.Phase != engine.PhaseFirstNight && after.Phase != engine.PhaseNight {
		status = "dawn"
	} else if after.PendingRuling != nil {
		status = "pending_ruling"
	}
	writeResp(status, after)
}

// dispatchRoomCommand provides an authoritative HTTP REST fallback for gameplay/lobby commands
// (start_game, shuffle_seats, kick_player, transfer_owner, vote, ability.use, etc.) whenever
// a client's WebSocket is reconnecting after a redeploy or blocked by a restrictive proxy.
func (s *Server) dispatchRoomCommand(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := strings.TrimSpace(chi.URLParam(r, "room_id"))
	ok, _, _ := s.store.IsMember(r.Context(), roomID, userID)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		CommandID      string          `json:"command_id"`
		IdempotencyKey string          `json:"idempotency_key"`
		Type           string          `json:"type"`
		Data           json.RawMessage `json:"data"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil || strings.TrimSpace(req.Type) == "" {
		http.Error(w, "invalid command payload", http.StatusBadRequest)
		return
	}
	ra, err := s.roomMgr.GetOrCreate(r.Context(), roomID)
	if err != nil {
		http.Error(w, "room error", http.StatusInternalServerError)
		return
	}
	cmdID := strings.TrimSpace(req.CommandID)
	if cmdID == "" {
		cmdID = uuid.NewString()
	}
	idemKey := strings.TrimSpace(req.IdempotencyKey)
	if idemKey == "" {
		idemKey = cmdID
	}
	payload := req.Data
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	resp := ra.Dispatch(types.CommandEnvelope{
		CommandID:      cmdID,
		IdempotencyKey: idemKey,
		RoomID:         roomID,
		Type:           strings.TrimSpace(req.Type),
		ActorUserID:    userID,
		Payload:        payload,
	})
	st := ra.GetState()
	viewer := projection.ViewerForState(st, userID)
	projected := projection.ProjectedState(st, viewer)

	w.Header().Set("Content-Type", "application/json")
	if resp.Err != nil {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"command_id": cmdID,
			"status":     "rejected",
			"reason":     resp.Err.Error(),
			"state":      projected,
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"command_id": cmdID,
		"status":     "accepted",
		"state":      projected,
	})
}

func (s *Server) llmHealth(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeStatsRequest(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if s.llmInfo == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "unconfigured",
			"enabled": false,
		})
		return
	}
	status := "disabled"
	if s.llmInfo.Enabled {
		status = "ok"
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":   status,
		"provider": s.llmInfo.Provider,
		"model":    s.llmInfo.Model,
		"enabled":  s.llmInfo.Enabled,
	})
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if len(authHeader) < 8 || !strings.HasPrefix(authHeader, "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		tokenStr := strings.TrimSpace(authHeader[7:])
		claims, err := s.jwt.Parse(tokenStr)
		if err != nil || claims == nil || auth.IsReservedUserID(claims.UserID) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if claims.Scope == "invite" {
			if roomParam := strings.TrimSpace(chi.URLParam(r, "room_id")); roomParam != "" && roomParam != claims.RoomID {
				http.Error(w, "邀请凭证仅限访问指定房间", http.StatusForbidden)
				return
			}
		}
		ctx := context.WithValue(r.Context(), userIDKey, claims.UserID)
		ctx = context.WithValue(ctx, claimsKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

var _ = strings.TrimSpace
