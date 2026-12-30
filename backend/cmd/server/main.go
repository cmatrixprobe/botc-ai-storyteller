// Package main 服务入口，初始化所有依赖并启动 HTTP/WS 服务
//
// [IN]  internal/config（加载环境变量配置）
// [IN]  internal/auth（JWT 管理器）
// [IN]  internal/store（MySQL 数据库连接与存储）
// [IN]  internal/observability（Prometheus 指标与追踪）
// [IN]  internal/room（房间管理器）
// [IN]  internal/realtime（WebSocket 服务器）
// [IN]  internal/api（HTTP API 服务器）
// [IN]  internal/agent（Auto-DM AI 系统）
// [IN]  internal/bot（Bot 玩家管理）
// [IN]  internal/queue（RabbitMQ 任务队列）
// [IN]  internal/rag（规则向量检索）
// [IN]  internal/types（共享类型定义）
// [OUT] 无（顶层入口）
// [POS] 整个后端服务的启动入口，组装并连接所有模块

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/api"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/bot"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/config"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/queue"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/rag"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/realtime"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/room"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/stats"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"

	_ "github.com/qingchang/Blood-on-the-Clocktower-auto-dm/docs" // Import swagger docs
)

func main() {
	cfg := config.Load()
	logger, err := observability.SetupLogger()
	if err != nil {
		log.Fatalf("cannot init logger: %v", err)
	}
	defer logger.Sync()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tp, err := observability.SetupTracerProvider(ctx, "agentdm", cfg.TraceStdout, logger)
	if err != nil {
		logger.Fatal("cannot init tracer", zap.Error(err))
	}
	defer tp.Shutdown(ctx)

	var st *store.Store
	if cfg.DBDSN == "" || cfg.DBDSN == "memory" {
		// Mirror the in-memory store to DATA_DIR/store so an in-progress game
		// survives a container restart (event log + snapshots are replayed on load).
		if cfg.DataDir != "" {
			storeDir := filepath.Join(cfg.DataDir, "store")
			var initErr error
			st, initErr = store.NewMemoryWithDisk(storeDir)
			if initErr != nil {
				logger.Warn("cannot init disk mirror, falling back to pure memory",
					zap.String("dir", storeDir), zap.Error(initErr))
				st = nil
			} else {
				logger.Info("using in-memory store mirrored to disk", zap.String("dir", storeDir))
			}
		}
		if st == nil {
			st = store.NewMemory()
			logger.Info("using in-memory store (zero-dependency LAN/local mode)")
		}
	} else {
		db, err := store.ConnectMySQL(cfg.DBDSN)
		if err != nil {
			logger.Fatal("cannot connect db", zap.Error(err))
		}
		defer db.Close()
		st = store.New(db)
	}

	metrics := observability.NewMetrics(prometheus.DefaultRegisterer.(*prometheus.Registry))
	if auth.IsInsecureJWTSecret(cfg.JWTSecret) {
		if cfg.AccessPasscode != "" {
			logger.Fatal("refusing to start with empty or default JWT_SECRET when ACCESS_PASSCODE is set; please configure a strong random JWT_SECRET")
		}
		generated, genErr := auth.GenerateRandomSecret()
		if genErr != nil {
			logger.Fatal("failed to generate ephemeral JWT secret", zap.Error(genErr))
		}
		cfg.JWTSecret = generated
		logger.Warn("JWT_SECRET not configured; generated ephemeral random secret (sessions reset on restart)")
	}
	jwtMgr := auth.NewJWTManager(cfg.JWTSecret, 30*24*time.Hour)

	// Initialize RAG system
	var retriever *rag.RuleRetriever
	if cfg.QdrantHost != "" {
		qdrantClient := rag.NewQdrantClient(cfg.QdrantHost, cfg.QdrantPort, cfg.QdrantCollection)

		var embedder rag.EmbeddingProvider
		if cfg.AutoDMLLMProvider == "gemini" {
			gemKey := cfg.GeminiAPIKey
			if gemKey == "" {
				gemKey = cfg.AutoDMLLMAPIKey
			}
			embedder = rag.NewGeminiEmbedding(rag.GeminiEmbeddingConfig{
				APIKey:     gemKey,
				BaseURL:    cfg.AutoDMLLMBaseURL,
				Dimensions: 768,
			})
		} else {
			embedder = rag.NewOpenAIEmbedding(rag.OpenAIEmbeddingConfig{
				APIKey:     cfg.AutoDMLLMAPIKey,
				BaseURL:    cfg.AutoDMLLMBaseURL,
				Dimensions: 1536,
			})
		}
		retriever = rag.NewRuleRetriever(qdrantClient, embedder)

		// Initialize with rules from docs/rules directory
		rulesDir := "../docs/rules"
		if err := retriever.Initialize(ctx, rulesDir); err != nil {
			logger.Warn("Failed to initialize RAG", zap.Error(err))
		} else {
			logger.Info("RAG system initialized", zap.String("rules_dir", rulesDir))
		}
	}

	// Initialize task queue
	var taskQueue *queue.Queue
	if cfg.RabbitMQURL != "" {
		slogLogger := observability.ZapToSlog(logger)
		taskQueue, err = queue.New(queue.Config{
			URL:       cfg.RabbitMQURL,
			QueueName: "agentdm_tasks",
			Prefetch:  10,
			Logger:    slogLogger,
		})
		if err != nil {
			logger.Warn("Failed to connect to RabbitMQ", zap.Error(err))
		} else {
			logger.Info("Task queue connected", zap.String("url", cfg.RabbitMQURL))
			defer taskQueue.Close()
		}
	}

	// Initialize AutoDM (AI Storyteller)
	slogLogger := observability.ZapToSlog(logger)

	// Create adapters for interfaces
	var retrieverAdapter agent.RuleRetriever
	if retriever != nil {
		retrieverAdapter = &ruleRetrieverAdapter{r: retriever}
	}
	var taskQueueAdapter agent.TaskQueue
	if taskQueue != nil {
		taskQueueAdapter = &taskQueueAdapterImpl{q: taskQueue}
	}

	autoDM := agent.NewAutoDM(agent.Config{
		RoomID:           "", // Scoped dynamically per room inside AutoDM
		Enabled:          cfg.AutoDMEnabled,
		NarrationEnabled: cfg.AutoDMNarrationEnabled,
		LLM: agent.LLMRoutingConfig{
			Default: agent.LLMClientConfig{
				Provider:   cfg.AutoDMLLMProvider,
				BaseURL:    cfg.AutoDMLLMBaseURL,
				APIKey:     cfg.AutoDMLLMAPIKey,
				Model:      cfg.AutoDMLLMModel,
				Timeout:    cfg.AutoDMLLMTimeout,
				HTTPSProxy: cfg.HTTPSProxy,
			},
		},
		Logger:    slogLogger,
		Retriever: retrieverAdapter,
		TaskQueue: taskQueueAdapter,
	})

	if autoDM.Enabled() {
		logger.Info("AutoDM enabled",
			zap.String("provider", cfg.AutoDMLLMProvider),
			zap.String("model", cfg.AutoDMLLMModel),
			zap.Bool("public_narration", cfg.AutoDMNarrationEnabled))
	}

	llmRoutingCfg := agent.LLMRoutingConfig{
		Default: agent.LLMClientConfig{
			Provider:   cfg.AutoDMLLMProvider,
			BaseURL:    cfg.AutoDMLLMBaseURL,
			APIKey:     cfg.AutoDMLLMAPIKey,
			Model:      cfg.AutoDMLLMModel,
			Timeout:    cfg.AutoDMLLMTimeout,
			HTTPSProxy: cfg.HTTPSProxy,
		},
	}
	assistantRules := agent.NewRulesAnswerer(llmRoutingCfg)
	composer := agent.NewComposer(llmRoutingCfg)
	judge := agent.NewStorytellerJudge(llmRoutingCfg)
	if judge != nil {
		logger.Info("AI Storyteller balance judge enabled",
			zap.String("provider", cfg.AutoDMLLMProvider),
			zap.String("model", cfg.AutoDMLLMModel),
			zap.String("base_url", cfg.AutoDMLLMBaseURL))
	} else {
		logger.Warn("AI Storyteller balance judge running in rule-fallback mode (set AUTODM_LLM_API_KEY in backend/.env to enable LLM balancing)")
	}

	historyStore, histErr := stats.NewHistoryStore(cfg.DataDir)
	if histErr == nil {
		historyStore.SetExcludeNicknames(cfg.HistoryExcludeNicknames)
	}
	if histErr != nil {
		logger.Warn("failed to load persisted match history, starting with empty history",
			zap.String("data_dir", cfg.DataDir), zap.Error(histErr))
	} else {
		logger.Info("server-side match history ready", zap.String("data_dir", cfg.DataDir))
	}

	feedbackStore, fbErr := stats.NewFeedbackStore(cfg.DataDir)
	if fbErr != nil {
		logger.Warn("failed to load persisted user feedback, starting empty",
			zap.String("data_dir", cfg.DataDir), zap.Error(fbErr))
	} else {
		logger.Info("server-side feedback store ready", zap.String("data_dir", cfg.DataDir))
	}

	roomMgr := room.NewRoomManager(ctx, room.RoomDeps{
		Store:            st,
		Logger:           logger,
		Metrics:          metrics,
		SnapshotInterval: cfg.SnapshotInterval,
		AutoDM:           autoDM,
		Composer:         composer,
		Judge:            judge,
		OnGameEnded: func(roomID string, endSeq int64, endState engine.State, finishedAt time.Time) {
			if _, added, err := historyStore.RecordFromState(roomID, endSeq, endState, finishedAt); err != nil {
				logger.Warn("failed to persist match history",
					zap.String("room_id", roomID), zap.Error(err))
			} else if added {
				logger.Info("recorded completed match to server history",
					zap.String("room_id", roomID),
					zap.String("edition", endState.Edition),
					zap.String("winner", endState.Winner))
			}
		},
	})
	defer roomMgr.Close()
	if autoDM.Enabled() {
		autoDM.SetDispatcher(roomMgr, nil)
		autoDM.Start()
		defer autoDM.Stop()
	}

	if taskQueue != nil {
		taskQueue.RegisterHandler("autodm_event", func(ctx context.Context, task queue.Task) (map[string]interface{}, error) {
			raw, ok := task.Data["event"]
			if !ok {
				return nil, fmt.Errorf("task data missing event field")
			}

			var eventJSON []byte
			switch v := raw.(type) {
			case string:
				eventJSON = []byte(v)
			default:
				b, err := json.Marshal(v)
				if err != nil {
					return nil, err
				}
				eventJSON = b
			}

			var ev types.Event
			if err := json.Unmarshal(eventJSON, &ev); err != nil {
				return nil, err
			}
			if err := autoDM.ProcessQueuedEvent(ctx, ev); err != nil {
				return nil, err
			}

			return map[string]interface{}{
				"status": "processed",
				"room":   ev.RoomID,
				"type":   ev.EventType,
			}, nil
		})

		if err := taskQueue.Start(ctx); err != nil {
			logger.Error("Failed to start task queue", zap.Error(err))
		}
	}

	botMgr := bot.NewManager(observability.ZapToSlog(logger))
	roomMgr.SetBotNotifier(botMgr)
	roomMgr.SetOnStateLoaded(func(actorCtx context.Context, roomID string, loadedState engine.State, ra *room.RoomActor) {
		if restored := botMgr.RestoreFromState(actorCtx, roomID, loadedState, ra); restored > 0 {
			logger.Info("restored in-room bots after restart",
				zap.String("room_id", roomID),
				zap.Int("bots", restored),
				zap.String("phase", string(loadedState.Phase)))
		}
	})

	// Proactively warm up persisted active rooms on startup so restored bots immediately resume pending turns
	if persistedRooms, err := st.ListRooms(ctx); err == nil {
		for _, rm := range persistedRooms {
			if rm.Status == "ended" {
				continue
			}
			if _, loadErr := roomMgr.GetOrCreate(ctx, rm.ID); loadErr != nil {
				logger.Warn("failed to warm persisted room on startup", zap.String("room_id", rm.ID), zap.Error(loadErr))
			}
		}
	}

	wsServer := realtime.NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	wsServer.SetAllowedOrigins(cfg.AllowedOrigins)
	server := api.NewServer(st, jwtMgr, roomMgr, wsServer, logger,
		api.WithLLMInfo(&api.LLMInfo{
			Provider: cfg.AutoDMLLMProvider,
			Model:    cfg.AutoDMLLMModel,
			BaseURL:  cfg.AutoDMLLMBaseURL,
			Enabled:  cfg.AutoDMEnabled,
		}),
		api.WithBotManager(botMgr),
		api.WithHistoryStore(historyStore),
		api.WithFeedbackStore(feedbackStore),
		api.WithTurnConfig(api.TurnConfig{
			URL:        cfg.TurnURL,
			Username:   cfg.TurnUsername,
			Credential: cfg.TurnCredential,
		}),
		api.WithAccessPasscode(cfg.AccessPasscode),
		api.WithAllowedOrigins(cfg.AllowedOrigins),
		api.WithSwaggerEnabled(cfg.SwaggerEnabled),
		api.WithStaticDir(cfg.StaticDir),
		api.WithAssistantRules(assistantRules),
	)
	if cfg.StaticDir != "" {
		logger.Info("built-in frontend SPA hosting enabled", zap.String("static_dir", cfg.StaticDir))
	}
	if cfg.AccessPasscode != "" {
		logger.Info("public access passcode protection enabled")
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           server.Router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		logger.Info("starting server", zap.String("addr", cfg.HTTPAddr))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("server error", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	logger.Info("shutting down")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
	wsServer.Close()
	roomMgr.Close()
}

// ruleRetrieverAdapter adapts rag.RuleRetriever to agent.RuleRetriever
type ruleRetrieverAdapter struct {
	r *rag.RuleRetriever
}

func (a *ruleRetrieverAdapter) Retrieve(ctx context.Context, query string, limit int) ([]agent.RetrieveResult, error) {
	results, err := a.r.Retrieve(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	converted := make([]agent.RetrieveResult, len(results))
	for i, r := range results {
		converted[i] = agent.RetrieveResult{
			Content:  r.Content,
			Score:    r.Score,
			Metadata: r.Metadata,
		}
	}
	return converted, nil
}

// taskQueueAdapterImpl adapts queue.Queue to agent.TaskQueue
type taskQueueAdapterImpl struct {
	q *queue.Queue
}

func (a *taskQueueAdapterImpl) Publish(ctx context.Context, task interface{}) error {
	switch t := task.(type) {
	case queue.Task:
		return a.q.Publish(ctx, t)
	case agent.AsyncEventTask:
		eventJSON, err := json.Marshal(t.Event)
		if err != nil {
			return err
		}
		qt := queue.Task{
			ID:        uuid.NewString(),
			Type:      t.Type,
			RoomID:    t.RoomID,
			Data:      map[string]interface{}{"event": string(eventJSON)},
			Priority:  7,
			CreatedAt: time.Now().UTC(),
			MaxRetry:  3,
		}
		return a.q.Publish(ctx, qt)
	default:
		return fmt.Errorf("invalid task type")
	}
}
