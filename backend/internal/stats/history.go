// Package stats 服务端持久化历史战绩与胜率榜（零外部数据库依赖，原子 JSON 文件落盘）
//
// [IN]  internal/engine（State 结构体，从游戏结束终态自动采集全员战绩）
// [OUT] internal/room（game.ended 事件回调写入）
// [OUT] internal/api（GET /v1/stats/history 接口查询）
// [POS] 轻量级服务端战绩持久层，适配本地局域网与 NAS 单容器部署
package stats

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
)

const (
	defaultMaxMatches = 500
	historyFileName   = "match_history.json"
)

// MatchPlayer captures one participant's authoritative outcome in a finished match.
type MatchPlayer struct {
	UserID        string `json:"user_id"`
	Nickname      string `json:"nickname"`
	SeatNumber    int    `json:"seat_number"`
	IsDM          bool   `json:"is_dm"`
	IsBot         bool   `json:"is_bot"`
	TrueRole      string `json:"true_role"`
	PerceivedRole string `json:"perceived_role"`
	Team          string `json:"team"`
	Alive         bool   `json:"alive"`
	Won           *bool  `json:"won"` // nil for Storyteller (DM)
}

// MatchRecord is one completed game persisted on the server.
type MatchRecord struct {
	ID          string        `json:"id"`
	RoomID      string        `json:"room_id"`
	Edition     string        `json:"edition"`
	Winner      string        `json:"winner"`
	WinReason   string        `json:"win_reason"`
	DayCount    int           `json:"day_count"`
	NightCount  int           `json:"night_count"`
	PlayerCount int           `json:"player_count"`
	HasHumanDM  bool          `json:"has_human_dm"`
	FinishedAt  int64         `json:"finished_at"`
	Players     []MatchPlayer `json:"players"`
}

// EditionPlayerStats tracks one player's played/win count in a specific edition.
type EditionPlayerStats struct {
	Played int `json:"played"`
	Wins   int `json:"wins"`
}

// PlayerStats aggregates one human nickname's lifetime stats across persisted matches.
type PlayerStats struct {
	Nickname     string                        `json:"nickname"`
	Played       int                           `json:"played"`
	Wins         int                           `json:"wins"`
	Losses       int                           `json:"losses"`
	WinRate      int                           `json:"win_rate"`
	GoodPlayed   int                           `json:"good_played"`
	GoodWins     int                           `json:"good_wins"`
	GoodRate     int                           `json:"good_rate"`
	EvilPlayed   int                           `json:"evil_played"`
	EvilWins     int                           `json:"evil_wins"`
	EvilRate     int                           `json:"evil_rate"`
	DMGames      int                           `json:"dm_games"`
	TopRole      string                        `json:"top_role"`
	TopRoleCount int                           `json:"top_role_count"`
	ByEdition    map[string]EditionPlayerStats `json:"by_edition"`
	LastPlayedAt int64                         `json:"last_played_at"`
}

// EditionServerStats aggregates server-wide match counts and faction wins for one edition.
type EditionServerStats struct {
	Matches  int `json:"matches"`
	GoodWins int `json:"good_wins"`
	EvilWins int `json:"evil_wins"`
}

// ServerSummary aggregates server-wide outcome metrics.
type ServerSummary struct {
	TotalMatches int                           `json:"total_matches"`
	GoodWins     int                           `json:"good_wins"`
	EvilWins     int                           `json:"evil_wins"`
	GoodRate     int                           `json:"good_rate"`
	EvilRate     int                           `json:"evil_rate"`
	ByEdition    map[string]EditionServerStats `json:"by_edition"`
}

// PlayerAlias maps a secondary/old nickname to a canonical main nickname for stats aggregation.
type PlayerAlias struct {
	Alias  string `json:"alias"`
	Target string `json:"target"`
}

// StatsResponse is returned by GET /v1/stats/history.
type StatsResponse struct {
	TotalMatches   int           `json:"total_matches"`
	Nicknames      []string      `json:"nicknames"`
	Leaderboard    []PlayerStats `json:"leaderboard"`
	ServerSummary  ServerSummary `json:"server_summary"`
	SelectedPlayer *PlayerStats  `json:"selected_player,omitempty"`
	Matches        []MatchRecord `json:"matches"`
	Aliases        []PlayerAlias `json:"aliases"`
}

type historyFilePayload struct {
	Version int           `json:"version"`
	Matches []MatchRecord `json:"matches"`
	Aliases []PlayerAlias `json:"aliases,omitempty"`
}

// HistoryStore manages thread-safe match history and player aliases with atomic JSON file persistence.
type HistoryStore struct {
	mu         sync.RWMutex
	filePath   string
	maxMatches int
	matches    []MatchRecord
	aliases    map[string]PlayerAlias // canonicalNickKey(alias) -> PlayerAlias

	// excludeNicknames (canonicalNickKey form) are never recorded, so QA/test accounts do not pollute history.
	excludeNicknames map[string]struct{}
}

// NewHistoryStore initializes a HistoryStore backed by <dataDir>/match_history.json.
// If dataDir is empty, operates in memory only.
func NewHistoryStore(dataDir string) (*HistoryStore, error) {
	hs := &HistoryStore{
		maxMatches: defaultMaxMatches,
		matches:    []MatchRecord{},
		aliases:    make(map[string]PlayerAlias),
	}
	dir := strings.TrimSpace(dataDir)
	if dir != "" {
		hs.filePath = filepath.Join(dir, historyFileName)
		if err := hs.loadFromDisk(); err != nil {
			return hs, err
		}
	}
	return hs, nil
}

func (h *HistoryStore) loadFromDisk() error {
	if h.filePath == "" {
		return nil
	}
	raw, err := os.ReadFile(h.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read match history: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var payload historyFilePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("parse match history: %w", err)
	}
	if payload.Matches != nil {
		h.matches = payload.Matches
	}
	if h.aliases == nil {
		h.aliases = make(map[string]PlayerAlias)
	}
	for _, a := range payload.Aliases {
		ak := canonicalNickKey(a.Alias)
		tk := canonicalNickKey(a.Target)
		if ak != "" && tk != "" && ak != tk {
			h.aliases[ak] = PlayerAlias{
				Alias:  strings.TrimSpace(a.Alias),
				Target: strings.TrimSpace(a.Target),
			}
		}
	}
	return nil
}

func (h *HistoryStore) saveToDiskLocked() error {
	if h.filePath == "" {
		return nil
	}
	dir := filepath.Dir(h.filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	payload := historyFilePayload{
		Version: 1,
		Matches: h.matches,
		Aliases: h.sortedAliasesLocked(),
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal match history: %w", err)
	}

	tmp, err := os.CreateTemp(dir, "match_history.*.tmp")
	if err != nil {
		return fmt.Errorf("create temp history file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temp history file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp history file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp history file: %w", err)
	}
	if err := os.Rename(tmpPath, h.filePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename temp history file: %w", err)
	}
	return nil
}

// SetExcludeNicknames marks nicknames (case-insensitive) whose matches must never be recorded.
// Used for QA/test accounts so they stay out of history and the leaderboard.
func (h *HistoryStore) SetExcludeNicknames(names []string) {
	if len(names) == 0 {
		h.excludeNicknames = nil
		return
	}
	set := make(map[string]struct{}, len(names))
	for _, n := range names {
		if key := canonicalNickKey(n); key != "" {
			set[key] = struct{}{}
		}
	}
	h.excludeNicknames = set
}

// hasExcludedPlayer reports whether any non-bot participant uses an excluded nickname.
func (h *HistoryStore) hasExcludedPlayer(players []MatchPlayer) bool {
	if len(h.excludeNicknames) == 0 {
		return false
	}
	for _, p := range players {
		if p.IsBot {
			continue
		}
		if _, hit := h.excludeNicknames[canonicalNickKey(p.Nickname)]; hit {
			return true
		}
	}
	return false
}

// RecordFromState extracts and persists a completed game's authoritative match record.
// Deduplicates by roomID + endSeq so the same match is never recorded twice.
func (h *HistoryStore) RecordFromState(roomID string, endSeq int64, st engine.State, finishedAt time.Time) (*MatchRecord, bool, error) {
	if st.Winner == "" || roomID == "" {
		return nil, false, nil
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}

	recID := fmt.Sprintf("%s:%d", roomID, endSeq)
	edition := normalizeEdition(st.Edition)

	players := make([]MatchPlayer, 0, len(st.Players))
	seatedCount := 0
	hasHumanDM := false

	for _, p := range st.Players {
		isBot := strings.HasPrefix(p.UserID, "bot-")
		nick := strings.TrimSpace(p.Name)
		if nick == "" {
			if p.IsDM {
				nick = "说书人"
			} else if p.SeatNumber > 0 {
				nick = fmt.Sprintf("玩家%d", p.SeatNumber)
			} else {
				nick = "未命名玩家"
			}
		}

		mp := MatchPlayer{
			UserID:     p.UserID,
			Nickname:   nick,
			SeatNumber: p.SeatNumber,
			IsDM:       p.IsDM,
			IsBot:      isBot,
			Alive:      p.Alive,
		}
		if p.IsDM {
			if !isBot {
				hasHumanDM = true
			}
			mp.TrueRole = "storyteller"
			mp.PerceivedRole = "storyteller"
			mp.Team = ""
			mp.Alive = true
			mp.Won = nil
		} else {
			seatedCount++
			trueRole := p.TrueRole
			if trueRole == "" {
				trueRole = p.Role
			}
			perceivedRole := p.Role
			if perceivedRole == "" {
				perceivedRole = trueRole
			}
			won := p.Team != "" && p.Team == st.Winner
			mp.TrueRole = trueRole
			mp.PerceivedRole = perceivedRole
			mp.Team = p.Team
			mp.Won = &won
		}
		players = append(players, mp)
	}

	if h.hasExcludedPlayer(players) {
		// QA/test accounts: skip persistence entirely so the leaderboard stays clean.
		return nil, false, nil
	}

	sort.Slice(players, func(i, j int) bool {
		if players[i].IsDM != players[j].IsDM {
			return !players[i].IsDM // Seated players first, DM at the end
		}
		if players[i].SeatNumber != players[j].SeatNumber {
			return players[i].SeatNumber < players[j].SeatNumber
		}
		return players[i].Nickname < players[j].Nickname
	})

	record := MatchRecord{
		ID:          recID,
		RoomID:      roomID,
		Edition:     edition,
		Winner:      st.Winner,
		WinReason:   st.WinReason,
		DayCount:    st.DayCount,
		NightCount:  st.NightCount,
		PlayerCount: seatedCount,
		HasHumanDM:  hasHumanDM,
		FinishedAt:  finishedAt.UnixMilli(),
		Players:     players,
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for _, existing := range h.matches {
		if existing.ID == recID {
			cp := existing
			return &cp, false, nil
		}
	}

	h.matches = append([]MatchRecord{record}, h.matches...)
	if len(h.matches) > h.maxMatches {
		h.matches = h.matches[:h.maxMatches]
	}

	err := h.saveToDiskLocked()
	cp := record
	return &cp, true, err
}

// FindLatestByRoomID returns the most recent persisted MatchRecord for roomID, if any.
func (h *HistoryStore) FindLatestByRoomID(roomID string) (MatchRecord, bool) {
	if h == nil || roomID == "" {
		return MatchRecord{}, false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, m := range h.matches {
		if m.RoomID == roomID {
			return m, true
		}
	}
	return MatchRecord{}, false
}

// Query computes leaderboard, server summary, and filtered matches.
func (h *HistoryStore) Query(nickname string, edition string, limit int) StatsResponse {
	nickFilter := strings.TrimSpace(nickname)
	edFilter := strings.TrimSpace(strings.ToLower(edition))
	if limit <= 0 {
		limit = 100
	}
	if limit > defaultMaxMatches {
		limit = defaultMaxMatches
	}

	h.mu.RLock()
	snapshot := make([]MatchRecord, len(h.matches))
	copy(snapshot, h.matches)
	aliasSnapshot := make(map[string]string, len(h.aliases))
	for k, a := range h.aliases {
		aliasSnapshot[k] = a.Target
	}
	aliasList := h.sortedAliasesLocked()
	h.mu.RUnlock()

	applyAlias := func(name string) string {
		cur := strings.TrimSpace(name)
		// Guard against any hypothetical cycle with a small step cap
		for i := 0; i < 8 && cur != ""; i++ {
			next, ok := aliasSnapshot[canonicalNickKey(cur)]
			if !ok || next == "" || canonicalNickKey(next) == canonicalNickKey(cur) {
				break
			}
			cur = next
		}
		return cur
	}

	// Build cross-match identity map from FULL history (newest-first) BEFORE edition filtering:
	// 1. Any user_id that has ever used a non-placeholder nickname maps all of its records
	//    (including default placeholders like "玩家6" / "Player" or prior renames) to its latest real nickname.
	// 2. Manual player aliases (alias -> target) remap old/cross-browser names onto the chosen main name.
	// 3. Nicknames differing only by ASCII case or surrounding whitespace (e.g. "alice" vs "Alice")
	//    merge under the same canonical key, displaying the most-used (tie-break: most recent) spelling.
	userIDRealNick := make(map[string]string)
	for _, m := range snapshot {
		for _, p := range m.Players {
			if p.IsBot || p.UserID == "" {
				continue
			}
			nick := strings.TrimSpace(p.Nickname)
			if nick == "" || isPlaceholderNickname(nick) {
				continue
			}
			if _, exists := userIDRealNick[p.UserID]; !exists {
				userIDRealNick[p.UserID] = nick
			}
		}
	}

	resolveRawNick := func(p MatchPlayer) string {
		raw := strings.TrimSpace(p.Nickname)
		// Check explicit alias on the original nickname first (e.g. manual "玩家6 -> DD" even across user_ids)
		if mapped := applyAlias(raw); canonicalNickKey(mapped) != canonicalNickKey(raw) {
			return mapped
		}
		if !p.IsBot && p.UserID != "" {
			if realNick, ok := userIDRealNick[p.UserID]; ok {
				return applyAlias(realNick)
			}
		}
		return applyAlias(raw)
	}

	// Pick canonical display spelling per case-insensitive key across all human records
	type spellingStat struct {
		count    int
		latestAt int64
	}
	keySpellings := make(map[string]map[string]*spellingStat)
	for _, m := range snapshot {
		for _, p := range m.Players {
			if p.IsBot {
				continue
			}
			name := resolveRawNick(p)
			if name == "" {
				continue
			}
			key := canonicalNickKey(name)
			if keySpellings[key] == nil {
				keySpellings[key] = make(map[string]*spellingStat)
			}
			st, ok := keySpellings[key][name]
			if !ok {
				st = &spellingStat{}
				keySpellings[key][name] = st
			}
			st.count++
			if m.FinishedAt > st.latestAt {
				st.latestAt = m.FinishedAt
			}
		}
	}
	canonicalDisplay := make(map[string]string, len(keySpellings))
	for key, spellings := range keySpellings {
		bestName := ""
		bestCount := -1
		bestLatest := int64(-1)
		for name, st := range spellings {
			if st.count > bestCount ||
				(st.count == bestCount && st.latestAt > bestLatest) ||
				(st.count == bestCount && st.latestAt == bestLatest && name < bestName) {
				bestName = name
				bestCount = st.count
				bestLatest = st.latestAt
			}
		}
		canonicalDisplay[key] = bestName
	}

	resolveDisplayNick := func(p MatchPlayer) (string, string) {
		name := resolveRawNick(p)
		key := canonicalNickKey(name)
		if disp, ok := canonicalDisplay[key]; ok && disp != "" {
			return key, disp
		}
		return key, name
	}

	nickFilterKey := canonicalNickKey(applyAlias(nickFilter))

	// Filter by edition first if requested
	edMatches := make([]MatchRecord, 0, len(snapshot))
	for _, m := range snapshot {
		if edFilter != "" && normalizeEdition(m.Edition) != edFilter {
			continue
		}
		edMatches = append(edMatches, m)
	}

	// Build ServerSummary & per-human-nickname aggregates
	srv := ServerSummary{
		TotalMatches: len(edMatches),
		ByEdition: map[string]EditionServerStats{
			"tb":  {},
			"bmr": {},
			"snv": {},
			"bc":  {},
			"ud":  {},
			"cf":  {},
		},
	}

	type playerAgg struct {
		stats    PlayerStats
		roleFreq map[string]int
	}
	byKey := make(map[string]*playerAgg)

	getOrCreate := func(key, displayNick string) *playerAgg {
		agg, ok := byKey[key]
		if !ok {
			agg = &playerAgg{
				stats: PlayerStats{
					Nickname: displayNick,
					ByEdition: map[string]EditionPlayerStats{
						"tb":  {},
						"bmr": {},
						"snv": {},
						"bc":  {},
						"ud":  {},
						"cf":  {},
					},
				},
				roleFreq: make(map[string]int),
			}
			byKey[key] = agg
		}
		return agg
	}

	filteredMatches := make([]MatchRecord, 0, len(edMatches))

	for _, m := range edMatches {
		ed := normalizeEdition(m.Edition)
		edStat := srv.ByEdition[ed]
		edStat.Matches++
		if m.Winner == "good" {
			srv.GoodWins++
			edStat.GoodWins++
		} else if m.Winner == "evil" {
			srv.EvilWins++
			edStat.EvilWins++
		}
		srv.ByEdition[ed] = edStat

		// Clone match players with merged canonical display nicknames so match cards stay consistent
		matchCopy := m
		matchCopy.Players = make([]MatchPlayer, len(m.Players))
		copy(matchCopy.Players, m.Players)

		matchedNick := nickFilterKey == ""
		for idx, p := range matchCopy.Players {
			if p.IsBot {
				continue
			}
			key, displayNick := resolveDisplayNick(p)
			matchCopy.Players[idx].Nickname = displayNick

			if nickFilterKey != "" && key == nickFilterKey {
				matchedNick = true
			}

			agg := getOrCreate(key, displayNick)
			if m.FinishedAt > agg.stats.LastPlayedAt {
				agg.stats.LastPlayedAt = m.FinishedAt
			}
			if p.IsDM {
				agg.stats.DMGames++
				continue
			}

			agg.stats.Played++
			won := p.Won != nil && *p.Won
			if won {
				agg.stats.Wins++
			}
			if p.Team == "good" {
				agg.stats.GoodPlayed++
				if won {
					agg.stats.GoodWins++
				}
			} else if p.Team == "evil" {
				agg.stats.EvilPlayed++
				if won {
					agg.stats.EvilWins++
				}
			}
			pe := agg.stats.ByEdition[ed]
			pe.Played++
			if won {
				pe.Wins++
			}
			agg.stats.ByEdition[ed] = pe

			if p.TrueRole != "" {
				agg.roleFreq[p.TrueRole]++
			}
		}

		if matchedNick {
			filteredMatches = append(filteredMatches, matchCopy)
		}
	}

	srv.GoodRate = pct(srv.GoodWins, srv.TotalMatches)
	srv.EvilRate = pct(srv.EvilWins, srv.TotalMatches)

	leaderboard := make([]PlayerStats, 0, len(byKey))
	for _, agg := range byKey {
		ps := agg.stats
		ps.Losses = ps.Played - ps.Wins
		ps.WinRate = pct(ps.Wins, ps.Played)
		ps.GoodRate = pct(ps.GoodWins, ps.GoodPlayed)
		ps.EvilRate = pct(ps.EvilWins, ps.EvilPlayed)

		topRole := ""
		topCount := 0
		for rid, cnt := range agg.roleFreq {
			if cnt > topCount || (cnt == topCount && rid < topRole) {
				topRole = rid
				topCount = cnt
			}
		}
		ps.TopRole = topRole
		ps.TopRoleCount = topCount
		leaderboard = append(leaderboard, ps)
	}

	sort.Slice(leaderboard, func(i, j int) bool {
		a, b := leaderboard[i], leaderboard[j]
		if (a.Played > 0) != (b.Played > 0) {
			return a.Played > 0
		}
		if a.Wins != b.Wins {
			return a.Wins > b.Wins
		}
		if a.WinRate != b.WinRate {
			return a.WinRate > b.WinRate
		}
		if a.Played != b.Played {
			return a.Played > b.Played
		}
		if a.DMGames != b.DMGames {
			return a.DMGames > b.DMGames
		}
		return a.LastPlayedAt > b.LastPlayedAt
	})

	nicknames := make([]string, 0, len(leaderboard))
	var selected *PlayerStats
	for i := range leaderboard {
		nicknames = append(nicknames, leaderboard[i].Nickname)
		if nickFilterKey != "" && canonicalNickKey(leaderboard[i].Nickname) == nickFilterKey {
			cp := leaderboard[i]
			selected = &cp
		}
	}

	if len(filteredMatches) > limit {
		filteredMatches = filteredMatches[:limit]
	}

	return StatsResponse{
		TotalMatches:   len(edMatches),
		Nicknames:      nicknames,
		Leaderboard:    leaderboard,
		ServerSummary:  srv,
		SelectedPlayer: selected,
		Matches:        filteredMatches,
		Aliases:        aliasList,
	}
}

// AddAlias registers a persistent nickname merge rule (alias -> target), flattening transitive chains
// and preventing self-loops/cycles.
func (h *HistoryStore) AddAlias(alias, target string) ([]PlayerAlias, error) {
	a := strings.TrimSpace(alias)
	t := strings.TrimSpace(target)
	ak := canonicalNickKey(a)
	tk := canonicalNickKey(t)
	if ak == "" || tk == "" {
		return nil, fmt.Errorf("旧昵称和主昵称均不能为空")
	}
	if len([]rune(a)) > 32 || len([]rune(t)) > 32 {
		return nil, fmt.Errorf("昵称长度不能超过 32 个字符")
	}
	if ak == tk {
		return nil, fmt.Errorf("旧昵称与主昵称相同，无需合并")
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.aliases == nil {
		h.aliases = make(map[string]PlayerAlias)
	}

	// If target was itself mapped to an even newer canonical target (unless flipping a direct pair), flatten to root
	if existingTarget, ok := h.aliases[tk]; ok {
		if canonicalNickKey(existingTarget.Target) == ak {
			// User is reversing A -> B into B -> A: drop old reverse link cleanly
			delete(h.aliases, tk)
		} else {
			t = existingTarget.Target
			tk = canonicalNickKey(t)
		}
	}
	if ak == tk {
		return nil, fmt.Errorf("不能形成循环别名")
	}

	h.aliases[ak] = PlayerAlias{Alias: a, Target: t}
	// Flatten any existing rules whose target was `alias` so they point directly to `t`
	for k, rule := range h.aliases {
		if k != ak && canonicalNickKey(rule.Target) == ak {
			rule.Target = t
			h.aliases[k] = rule
		}
	}

	if err := h.saveToDiskLocked(); err != nil {
		return nil, err
	}
	return h.sortedAliasesLocked(), nil
}

// DeleteAlias removes a previously registered nickname alias rule.
func (h *HistoryStore) DeleteAlias(alias string) ([]PlayerAlias, error) {
	ak := canonicalNickKey(alias)
	if ak == "" {
		return nil, fmt.Errorf("alias required")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.aliases[ak]; !ok {
		return h.sortedAliasesLocked(), nil
	}
	delete(h.aliases, ak)
	if err := h.saveToDiskLocked(); err != nil {
		return nil, err
	}
	return h.sortedAliasesLocked(), nil
}

// ListAliases returns all configured player alias rules sorted by target then alias.
func (h *HistoryStore) ListAliases() []PlayerAlias {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sortedAliasesLocked()
}

func (h *HistoryStore) sortedAliasesLocked() []PlayerAlias {
	out := make([]PlayerAlias, 0, len(h.aliases))
	for _, a := range h.aliases {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		ti, tj := canonicalNickKey(out[i].Target), canonicalNickKey(out[j].Target)
		if ti != tj {
			return ti < tj
		}
		return canonicalNickKey(out[i].Alias) < canonicalNickKey(out[j].Alias)
	})
	return out
}

func canonicalNickKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func isPlaceholderNickname(name string) bool {
	s := strings.TrimSpace(name)
	if s == "" || s == "未命名玩家" || strings.EqualFold(s, "player") {
		return true
	}
	if strings.HasPrefix(s, "玩家") {
		rest := s[len("玩家"):]
		return isAllASCIIUnsignedDigits(rest)
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "player") {
		rest := strings.TrimLeft(lower[len("player"):], " _-#")
		return isAllASCIIUnsignedDigits(rest)
	}
	return false
}

func isAllASCIIUnsignedDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func normalizeEdition(ed string) string {
	switch strings.ToLower(strings.TrimSpace(ed)) {
	case "bmr", "snv", "tb", "bc", "ud", "cf":
		return strings.ToLower(strings.TrimSpace(ed))
	default:
		return "tb"
	}
}

func pct(wins, played int) int {
	if played <= 0 {
		return 0
	}
	return int(math.Round(float64(wins) * 100.0 / float64(played)))
}
