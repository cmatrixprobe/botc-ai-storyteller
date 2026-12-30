// Package config 从环境变量加载所有应用配置
//
// [OUT] cmd/server（提供启动配置）
// [POS] 配置加载层，仅被 main.go 调用

package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr  string
	StaticDir string // Optional directory containing built frontend/dist for single-port NAS deployment
	DataDir   string // Directory for persistent server-side JSON data (e.g. match_history.json)
	// HistoryExcludeNicknames lists nicknames (case-insensitive) whose matches are never
	// persisted to history/leaderboard, e.g. QA or test accounts. Env: HISTORY_EXCLUDE_NICKNAMES (comma separated).
	HistoryExcludeNicknames []string
	AccessPasscode          string // Optional shared passcode to protect public-internet deployments & LLM quota
	AllowedOrigins          []string
	WSReadBufferSize        int
	WSWriteBufferSize       int
	DBDSN                   string
	JWTSecret               string
	SnapshotInterval        int64
	PrometheusAddr          string
	TraceStdout             bool
	SwaggerEnabled          bool

	// RabbitMQ configuration
	RabbitMQURL string

	// Qdrant (Vector DB) configuration
	QdrantHost       string
	QdrantPort       int
	QdrantCollection string

	// AutoDM configuration
	AutoDMEnabled          bool
	AutoDMNarrationEnabled bool   // When false (default), AI only performs setup composition & balance rulings without spamming public chat
	AutoDMLLMProvider      string // "openai", "gemini", "deepseek", or "custom"
	HTTPSProxy             string // Proxy URL, e.g., "http://127.0.0.1:7890"

	AutoDMLLMBaseURL string
	AutoDMLLMAPIKey  string
	AutoDMLLMModel   string
	AutoDMLLMTimeout time.Duration

	// Google Gemini specific configuration
	GeminiAPIKey string

	// Game configuration
	DefaultNominationTimeout  time.Duration
	DefaultVoteTimeout        time.Duration
	DefaultDiscussionDuration time.Duration
	DefaultNightActionTimeout time.Duration

	// Optional WebRTC TURN relay configuration for strict mobile 4G/5G NAT traversal
	TurnURL        string
	TurnUsername   string
	TurnCredential string
}

func getEnv(key, def string) string {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	return v
}

// splitCSV splits a comma separated env value into trimmed, non-empty items.
func splitCSV(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if item := strings.TrimSpace(p); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func getEnvInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return i
}

func getEnvBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

// loadDotEnv loads key=value pairs from .env if present without overriding existing env vars.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func Load() Config {
	loadDotEnv(".env")

	// Determine LLM provider (supports OpenAI-compatible APIs & Gemini)
	geminiKey := getEnv("GEMINI_API_KEY", "")
	openaiKey := firstNonEmpty(getEnv("AUTODM_LLM_API_KEY", ""), getEnv("OPENAI_API_KEY", ""))
	openaiBaseURL := firstNonEmpty(getEnv("AUTODM_LLM_BASE_URL", ""), getEnv("OPENAI_BASE_URL", ""), "https://api.openai.com/v1")
	explicitProvider := strings.ToLower(getEnv("AUTODM_LLM_PROVIDER", ""))

	provider := "openai"
	apiKey := openaiKey
	model := firstNonEmpty(getEnv("AUTODM_LLM_MODEL", ""), getEnv("OPENAI_MODEL", ""), "gpt-4o-mini")
	baseURL := openaiBaseURL

	switch explicitProvider {
	case "openai", "custom":
		provider = explicitProvider
		apiKey = openaiKey
		model = firstNonEmpty(getEnv("AUTODM_LLM_MODEL", ""), getEnv("OPENAI_MODEL", ""), "gpt-4o-mini")
		baseURL = openaiBaseURL
	case "deepseek":
		provider = "deepseek"
		apiKey = openaiKey
		model = firstNonEmpty(getEnv("AUTODM_LLM_MODEL", ""), "deepseek-chat")
		baseURL = firstNonEmpty(getEnv("AUTODM_LLM_BASE_URL", ""), "https://api.deepseek.com/v1")
	case "gemini":
		provider = "gemini"
		apiKey = firstNonEmpty(geminiKey, openaiKey)
		model = firstNonEmpty(getEnv("AUTODM_LLM_MODEL", ""), "gemini-2.5-flash")
		baseURL = firstNonEmpty(getEnv("AUTODM_LLM_BASE_URL", ""), "https://generativelanguage.googleapis.com/v1beta")
	default:
		// Auto-detect: prefer OpenAI-compatible key if set, else Gemini if set
		if openaiKey != "" {
			provider = "openai"
			apiKey = openaiKey
			model = firstNonEmpty(getEnv("AUTODM_LLM_MODEL", ""), getEnv("OPENAI_MODEL", ""), "gpt-4o-mini")
			baseURL = openaiBaseURL
		} else if geminiKey != "" {
			provider = "gemini"
			apiKey = geminiKey
			model = firstNonEmpty(getEnv("AUTODM_LLM_MODEL", ""), "gemini-2.5-flash")
			baseURL = "https://generativelanguage.googleapis.com/v1beta"
		}
	}

	return Config{
		HTTPAddr:                getEnv("HTTP_ADDR", ":8080"),
		StaticDir:               getEnv("STATIC_DIR", ""),
		DataDir:                 getEnv("DATA_DIR", "./data"),
		HistoryExcludeNicknames: splitCSV(getEnv("HISTORY_EXCLUDE_NICKNAMES", "")),
		AccessPasscode:          strings.TrimSpace(getEnv("ACCESS_PASSCODE", "")),
		AllowedOrigins:          splitCSV(getEnv("ALLOWED_ORIGINS", "")),
		WSReadBufferSize:        getEnvInt("WS_READ_BUFFER", 4096),
		WSWriteBufferSize:       getEnvInt("WS_WRITE_BUFFER", 4096),
		DBDSN:                   getEnv("DB_DSN", "memory"),
		JWTSecret:               strings.TrimSpace(getEnv("JWT_SECRET", "")),
		SnapshotInterval:        int64(getEnvInt("SNAPSHOT_INTERVAL", 50)),
		PrometheusAddr:          getEnv("PROM_ADDR", ""),
		TraceStdout:             getEnvBool("TRACE_STDOUT", false),
		SwaggerEnabled:          getEnvBool("SWAGGER_ENABLED", false),

		// RabbitMQ (empty = disabled, falls back to direct in-process async execution)
		RabbitMQURL: getEnv("RABBITMQ_URL", ""),

		// Qdrant Vector DB (empty = disabled)
		QdrantHost:       getEnv("QDRANT_HOST", ""),
		QdrantPort:       getEnvInt("QDRANT_PORT", 6333),
		QdrantCollection: getEnv("QDRANT_COLLECTION", "botc_rules"),

		// AutoDM: AI Storyteller configuration
		AutoDMEnabled:          getEnvBool("AUTODM_ENABLED", true) && apiKey != "",
		AutoDMNarrationEnabled: getEnvBool("AUTODM_NARRATION_ENABLED", false),
		AutoDMLLMProvider:      provider,
		AutoDMLLMBaseURL:       baseURL,
		AutoDMLLMAPIKey:        apiKey,
		AutoDMLLMModel:         model,
		AutoDMLLMTimeout:       time.Duration(getEnvInt("AUTODM_LLM_TIMEOUT_SEC", 30)) * time.Second,

		// Google Gemini specific
		GeminiAPIKey: geminiKey,

		HTTPSProxy: getEnv("HTTPS_PROXY", ""),

		// Game timing configuration (0 = disabled)
		DefaultNominationTimeout:  time.Duration(getEnvInt("NOMINATION_TIMEOUT_SEC", 0)) * time.Second,
		DefaultVoteTimeout:        time.Duration(getEnvInt("VOTE_TIMEOUT_SEC", 0)) * time.Second,
		DefaultDiscussionDuration: time.Duration(getEnvInt("DISCUSSION_DURATION_SEC", 0)) * time.Second,
		DefaultNightActionTimeout: time.Duration(getEnvInt("NIGHT_ACTION_TIMEOUT_SEC", 0)) * time.Second,

		// Optional WebRTC TURN relay (empty = public STUN only)
		TurnURL:        strings.TrimSpace(getEnv("TURN_URL", "")),
		TurnUsername:   strings.TrimSpace(getEnv("TURN_USERNAME", "")),
		TurnCredential: strings.TrimSpace(getEnv("TURN_CREDENTIAL", "")),
	}
}
