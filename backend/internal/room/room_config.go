// Package room 配置结构体：RoomActor 和 RoomManager 的初始化参数
//
// [OUT] room.go（构造函数参数）
// [POS] 减少 NewRoomActor/NewRoomManager 参数数量 (≤4)
package room

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// BotEventNotifier allows the room to notify bots about events
// without directly importing the bot package.
type BotEventNotifier interface {
	OnEvent(ctx context.Context, roomID string, ev types.Event)
}

// GameEndedHook is invoked synchronously when a game.ended event is persisted.
type GameEndedHook func(roomID string, endSeq int64, st engine.State, finishedAt time.Time)

// StateLoadedHook is invoked when a RoomActor finishes loading persisted state from store.
type StateLoadedHook func(ctx context.Context, roomID string, st engine.State, ra *RoomActor)

// RoomDeps holds shared dependencies for creating RoomActors.
type RoomDeps struct {
	Store            *store.Store
	Logger           *zap.Logger
	Metrics          *observability.Metrics
	SnapshotInterval int64
	AutoDM           *agent.AutoDM
	Composer         game.Composer
	Judge            game.StorytellerJudge
	BotNotifier      BotEventNotifier
	OnGameEnded      GameEndedHook
	OnStateLoaded    StateLoadedHook
}
