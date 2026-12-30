// Package subagent 缓存与单飞去重包装器（CachingJudge）
//
// [IN]  internal/game（StorytellerJudge / BMRStorytellerJudge / SnVStorytellerJudge）
// [OUT] agent（judge_factory.go 实例化）、engine（engine_prefetch.go 后台预加载）
// [POS] 包裹 AIStorytellerJudge：支持阶段切换时异步预加载裁决 + in-flight 单飞去重 + 精确局态指纹防脏读
package subagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

const (
	judgeCacheTTL        = 10 * time.Minute
	judgeCacheMaxEntries = 512
	judgeCacheTrimTarget = 256
)

type judgeCacheEntry struct {
	done      chan struct{}
	val       interface{}
	err       error
	createdAt time.Time
	expiresAt time.Time
}

// CachingJudge wraps a StorytellerJudge (plus optional BMR/SnV extensions) with
// thread-safe singleflight caching keyed by board roster + exact decision parameters.
// Background prefetch calls warm this cache so night/day resolution hits in ~0ms.
type CachingJudge struct {
	base   game.StorytellerJudge
	ttl    time.Duration
	mu     sync.Mutex
	items  map[string]*judgeCacheEntry
	hits   atomic.Uint64
	misses atomic.Uint64
}

// NewCachingJudge creates a caching singleflight wrapper around base.
func NewCachingJudge(base game.StorytellerJudge) *CachingJudge {
	return &CachingJudge{
		base:  base,
		ttl:   judgeCacheTTL,
		items: make(map[string]*judgeCacheEntry),
	}
}

// Stats returns cumulative cache hits and misses.
func (c *CachingJudge) Stats() (hits, misses uint64) {
	return c.hits.Load(), c.misses.Load()
}

// JudgeSetup runs once per match at start_game and is never cached.
func (c *CachingJudge) JudgeSetup(ctx context.Context, req game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	return c.base.JudgeSetup(ctx, req)
}

// JudgeMalfunctioningInfo caches malfunctioning info decisions keyed by roster + exact role/candidate parameters.
func (c *CachingJudge) JudgeMalfunctioningInfo(ctx context.Context, req game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	key := buildMalfunctionKey(req)
	v, err := c.do(ctx, key, func(callCtx context.Context) (interface{}, error) {
		return c.base.JudgeMalfunctioningInfo(callCtx, req)
	})
	if err != nil {
		return nil, err
	}
	dec, _ := v.(*game.MalfunctionInfoDecision)
	if dec == nil {
		return nil, nil
	}
	cp := *dec
	if dec.PlayerIDs != nil {
		cp.PlayerIDs = append([]string(nil), dec.PlayerIDs...)
	}
	if dec.Count != nil {
		n := *dec.Count
		cp.Count = &n
	}
	if dec.HasDemon != nil {
		b := *dec.HasDemon
		cp.HasDemon = &b
	}
	return &cp, nil
}

// JudgeMisregistration caches Recluse/Spy misregistration decisions per night/day/subject/observer.
func (c *CachingJudge) JudgeMisregistration(ctx context.Context, req game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	key := buildMisregistrationKey(req)
	v, err := c.do(ctx, key, func(callCtx context.Context) (interface{}, error) {
		return c.base.JudgeMisregistration(callCtx, req)
	})
	if err != nil {
		return nil, err
	}
	dec, _ := v.(*game.MisregistrationDecision)
	if dec == nil {
		return nil, nil
	}
	cp := *dec
	return &cp, nil
}

// JudgeMayorBounce caches Mayor bounce rulings keyed by roster + night + exact candidate pool.
func (c *CachingJudge) JudgeMayorBounce(ctx context.Context, req game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	key := buildMayorBounceKey(req)
	v, err := c.do(ctx, key, func(callCtx context.Context) (interface{}, error) {
		return c.base.JudgeMayorBounce(callCtx, req)
	})
	if err != nil {
		return nil, err
	}
	dec, _ := v.(*game.MayorBounceDecision)
	if dec == nil {
		return nil, nil
	}
	cp := *dec
	return &cp, nil
}

// JudgeBMRDecision caches BMR rulings (sailor_drunk, innkeeper_drunk, tinker_death, shabaloth_regurgitate,
// pacifist_save, gossip_truth) keyed by exact candidate set and night/day.
func (c *CachingJudge) JudgeBMRDecision(ctx context.Context, req game.BMRDecisionRequest) (*game.BMRDecisionResult, error) {
	bmrBase, ok := c.base.(game.BMRStorytellerJudge)
	if !ok || bmrBase == nil {
		return nil, fmt.Errorf("underlying judge does not implement BMRStorytellerJudge")
	}
	key := buildBMRKey(req)
	v, err := c.do(ctx, key, func(callCtx context.Context) (interface{}, error) {
		return bmrBase.JudgeBMRDecision(callCtx, req)
	})
	if err != nil {
		return nil, err
	}
	dec, _ := v.(*game.BMRDecisionResult)
	if dec == nil {
		return nil, nil
	}
	cp := *dec
	return &cp, nil
}

// JudgeSnVDecision caches Savant daily statements (prefetched at dawn), while passing real-time
// free-text Artist questions and public-chat Madness checks directly through without caching.
func (c *CachingJudge) JudgeSnVDecision(ctx context.Context, req game.SnVDecisionRequest) (*game.SnVDecisionResult, error) {
	snvBase, ok := c.base.(game.SnVStorytellerJudge)
	if !ok || snvBase == nil {
		return nil, fmt.Errorf("underlying judge does not implement SnVStorytellerJudge")
	}
	if req.Kind != "savant_statements" {
		return snvBase.JudgeSnVDecision(ctx, req)
	}
	key := buildSavantKey(req)
	v, err := c.do(ctx, key, func(callCtx context.Context) (interface{}, error) {
		return snvBase.JudgeSnVDecision(callCtx, req)
	})
	if err != nil {
		return nil, err
	}
	dec, _ := v.(*game.SnVDecisionResult)
	if dec == nil {
		return nil, nil
	}
	cp := *dec
	if dec.StatementIDs != nil {
		cp.StatementIDs = append([]int(nil), dec.StatementIDs...)
	}
	return &cp, nil
}

func (c *CachingJudge) do(ctx context.Context, key string, fn func(context.Context) (interface{}, error)) (interface{}, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	now := time.Now()
	c.mu.Lock()
	if existing, ok := c.items[key]; ok {
		// Wait for in-flight entry OR reuse fresh completed entry
		select {
		case <-existing.done:
			if existing.err == nil && existing.val != nil && now.Before(existing.expiresAt) {
				c.mu.Unlock()
				c.hits.Add(1)
				slog.Debug("ai.judge.cache: hit", "key_prefix", truncateStr(key, 24))
				return existing.val, nil
			}
			delete(c.items, key)
		default:
			c.mu.Unlock()
			c.hits.Add(1)
			slog.Debug("ai.judge.cache: joining in-flight prefetch", "key_prefix", truncateStr(key, 24))
			select {
			case <-existing.done:
				return existing.val, existing.err
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}

	entry := &judgeCacheEntry{
		done:      make(chan struct{}),
		createdAt: now,
		expiresAt: now.Add(c.ttl),
	}
	c.items[key] = entry
	c.evictLocked(now)
	c.mu.Unlock()

	c.misses.Add(1)

	// Detach singleflight execution from an individual caller's cancellation (e.g. async prefetch timeout)
	// with its own bounded deadline so joining real commands don't spuriously receive prefetch ctx.Err().
	workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	val, err := fn(workCtx)

	c.mu.Lock()
	entry.val = val
	entry.err = err
	if err != nil || val == nil {
		if c.items[key] == entry {
			delete(c.items, key)
		}
	} else {
		entry.expiresAt = time.Now().Add(c.ttl)
	}
	close(entry.done)
	c.mu.Unlock()

	return val, err
}

func (c *CachingJudge) evictLocked(now time.Time) {
	if len(c.items) <= judgeCacheMaxEntries {
		return
	}
	type agedKey struct {
		key string
		ts  time.Time
	}
	var alive []agedKey
	for k, e := range c.items {
		select {
		case <-e.done:
			if now.After(e.expiresAt) {
				delete(c.items, k)
				continue
			}
			alive = append(alive, agedKey{key: k, ts: e.createdAt})
		default:
			// Keep in-flight entries
		}
	}
	if len(c.items) <= judgeCacheMaxEntries {
		return
	}
	sort.Slice(alive, func(i, j int) bool {
		return alive[i].ts.Before(alive[j].ts)
	})
	for i := 0; i < len(alive) && len(c.items) > judgeCacheTrimTarget; i++ {
		delete(c.items, alive[i].key)
	}
}

// rosterDigest uniquely identifies the room & role assignments (without busting on unrelated deaths/poisoning).
func rosterDigest(board game.BoardSnapshot) string {
	parts := make([]string, 0, len(board.Players))
	for _, p := range board.Players {
		parts = append(parts, fmt.Sprintf("%s:%d:%s:%s", p.UserID, p.SeatNumber, p.TrueRole, p.Team))
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:8])
}

func sortedJoin(items []string) string {
	if len(items) == 0 {
		return ""
	}
	cp := append([]string(nil), items...)
	sort.Strings(cp)
	return strings.Join(cp, ",")
}

func buildMalfunctionKey(req game.MalfunctionInfoRequest) string {
	// For first-night pair roles (washerwoman/librarian/investigator), TrueSummary picks one random example
	// candidate, whereas CandidateUserIDs & AllowedRoleIDs completely determine validity -> omit TrueSummary
	// so prefetch hits 100%. For empath/chef/undertaker/ravenkeeper, TrueSummary encodes the exact truth!
	summaryPart := req.TrueSummary
	if req.RoleID == "washerwoman" || req.RoleID == "librarian" || req.RoleID == "investigator" {
		summaryPart = ""
	}
	return fmt.Sprintf("malf|%s|n%d|d%d|%s|%s|drk=%t|poi=%t|tgt=%s|cand=%s|allow=%s|%d:%d|%s",
		rosterDigest(req.Board), req.Board.NightNumber, req.Board.DayNumber,
		req.ActorUserID, req.RoleID, req.IsDrunk, req.IsPoisoned,
		sortedJoin(req.TargetIDs), sortedJoin(req.CandidateUserIDs), sortedJoin(req.AllowedRoleIDs),
		req.MinCount, req.MaxCount, summaryPart)
}

func buildMisregistrationKey(req game.MisregistrationRequest) string {
	return fmt.Sprintf("misreg|%s|n%d|d%d|%s|%s|%s|%s|need=%t|allow=%s",
		boardDigest(req.Board), req.Board.NightNumber, req.Board.DayNumber,
		req.SubjectUserID, req.SubjectRole, req.ObserverUserID, req.ObserverRole,
		req.NeedSpecificRole, sortedJoin(req.AllowedRoleIDs))
}

func buildMayorBounceKey(req game.MayorBounceRequest) string {
	return fmt.Sprintf("mayor|%s|n%d|d%d|%s|%s|cand=%s",
		boardDigest(req.Board), req.Board.NightNumber, req.Board.DayNumber,
		req.MayorUserID, req.DemonUserID, sortedJoin(req.CandidateTargetIDs))
}

func buildBMRKey(req game.BMRDecisionRequest) string {
	if req.Kind == "gossip_truth" {
		return fmt.Sprintf("bmr|gossip|%s|%s|%s|%s", boardDigest(req.Board), req.ActorUserID, sortedJoin(req.CandidateUserIDs), req.Statement)
	}
	return fmt.Sprintf("bmr|%s|%s|n%d|d%d|%s|cand=%s|stmt=%s",
		req.Kind, boardDigest(req.Board), req.Board.NightNumber, req.Board.DayNumber,
		req.ActorUserID, sortedJoin(req.CandidateUserIDs), req.Statement)
}

func buildSavantKey(req game.SnVDecisionRequest) string {
	return fmt.Sprintf("snv|savant|%s|n%d|d%d|%s|v=%t|m=%t",
		boardDigest(req.Board), req.Board.NightNumber, req.Board.DayNumber,
		req.ActorUserID, req.VortoxActive, req.IsMalfunction)
}

// Snapshot-sensitive decisions must not reuse results after a fact changes within the same day.
func boardDigest(board game.BoardSnapshot) string {
	board.Players = append([]game.BoardPlayer(nil), board.Players...)
	sort.Slice(board.Players, func(i, j int) bool { return board.Players[i].UserID < board.Players[j].UserID })
	raw, _ := json.Marshal(board) // BoardSnapshot contains only JSON primitive types and slices.
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
