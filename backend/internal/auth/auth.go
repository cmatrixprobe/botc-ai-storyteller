// Package auth JWT 令牌生成/验证与 bcrypt 密码哈希
//
// [OUT] api（认证中间件与用户注册/登录）
// [OUT] realtime（WebSocket 连接认证）
// [POS] 认证基础设施，为 API 和 WebSocket 提供身份验证

package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type JWTManager struct {
	secret []byte
	TTL    time.Duration
}

type Claims struct {
	UserID string `json:"user_id"`
	Scope  string `json:"scope,omitempty"`
	RoomID string `json:"room_id,omitempty"`
	jwt.RegisteredClaims
}

func NewJWTManager(secret string, ttl time.Duration) *JWTManager {
	return &JWTManager{secret: []byte(secret), TTL: ttl}
}

func (m *JWTManager) Generate(userID string) (string, error) {
	return m.GenerateScoped(userID, "", "", m.TTL)
}

func (m *JWTManager) GenerateScoped(userID, scope, roomID string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = m.TTL
	}
	claims := Claims{
		UserID: userID,
		Scope:  scope,
		RoomID: roomID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(m.secret)
}

func (m *JWTManager) Parse(tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		return m.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, jwt.ErrTokenInvalidClaims
	}
	claims, ok := token.Claims.(*Claims)
	if !ok {
		return nil, jwt.ErrTokenInvalidClaims
	}
	return claims, nil
}

// SignHMAC produces a short, unforgeable 16-hex-char MAC bound to the JWT secret.
func (m *JWTManager) SignHMAC(purpose, data string) string {
	mac := hmac.New(sha256.New, m.secret)
	_, _ = mac.Write([]byte(purpose))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(data))
	sum := mac.Sum(nil)
	return hex.EncodeToString(sum[:8])
}

// SignHMAC128 produces a 32-hex-char (128-bit) MAC bound to the JWT secret.
func (m *JWTManager) SignHMAC128(purpose, data string) string {
	mac := hmac.New(sha256.New, m.secret)
	_, _ = mac.Write([]byte(purpose))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(data))
	sum := mac.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// IsReservedUserID reports whether id belongs to an internal/synthetic actor
// that must never be authenticated via external HTTP/WS JWTs.
func IsReservedUserID(id string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(id))
	switch trimmed {
	case "", "autodm", "auto-dm", "system":
		return true
	}
	return strings.HasPrefix(trimmed, "bot-")
}

// IsInsecureJWTSecret reports whether secret is empty, a known default, or a template placeholder.
func IsInsecureJWTSecret(secret string) bool {
	s := strings.TrimSpace(secret)
	switch s {
	case "", "dev-secret-change", "dev-secret-change-in-production", "change-me", "secret":
		return true
	}
	return strings.Contains(s, "请务必替换")
}

// GenerateRandomSecret returns a cryptographically random 32-byte hex string.
func GenerateRandomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(hash, pw string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw))
}
