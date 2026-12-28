package stats

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
)

func TestHistoryStoreRecordReloadAndQuery(t *testing.T) {
	dir := t.TempDir()
	hs, err := NewHistoryStore(dir)
	if err != nil {
		t.Fatalf("NewHistoryStore failed: %v", err)
	}

	st1 := engine.State{
		RoomID:     "100001",
		Edition:    "tb",
		Phase:      engine.PhaseEnded,
		Winner:     "good",
		WinReason:  "恶魔被处决",
		DayCount:   2,
		NightCount: 2,
		Players: map[string]engine.Player{
			"u1": {
				UserID:     "u1",
				Name:       "小染",
				SeatNumber: 1,
				Role:       "investigator",
				TrueRole:   "drunk",
				Team:       "good",
				Alive:      true,
			},
			"u2": {
				UserID:     "u2",
				Name:       "老王",
				SeatNumber: 2,
				Role:       "imp",
				TrueRole:   "imp",
				Team:       "evil",
				Alive:      false,
			},
			"bot-12345678": {
				UserID:     "bot-12345678",
				Name:       "Bot-1",
				SeatNumber: 3,
				Role:       "chef",
				TrueRole:   "chef",
				Team:       "good",
				Alive:      true,
			},
			"dm1": {
				UserID: "dm1",
				Name:   "大钟楼",
				IsDM:   true,
			},
		},
	}

	t1 := time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC)
	rec, added, err := hs.RecordFromState("100001", 42, st1, t1)
	if err != nil {
		t.Fatalf("RecordFromState err: %v", err)
	}
	if !added || rec == nil {
		t.Fatalf("expected record added=true")
	}
	if rec.PlayerCount != 3 || !rec.HasHumanDM {
		t.Fatalf("expected PlayerCount=3 HasHumanDM=true, got %d %v", rec.PlayerCount, rec.HasHumanDM)
	}

	// Duplicate same roomID+endSeq should be ignored
	_, addedAgain, err := hs.RecordFromState("100001", 42, st1, t1)
	if err != nil || addedAgain {
		t.Fatalf("expected duplicate to be skipped, added=%v err=%v", addedAgain, err)
	}

	// Second match in SnV where evil wins
	st2 := engine.State{
		RoomID:     "100002",
		Edition:    "snv",
		Phase:      engine.PhaseEnded,
		Winner:     "evil",
		WinReason:  "全镇仅存两人",
		DayCount:   3,
		NightCount: 3,
		Players: map[string]engine.Player{
			"u1b": {
				UserID:     "u1b",
				Name:       "小染",
				SeatNumber: 1,
				Role:       "vortox",
				TrueRole:   "vortox",
				Team:       "evil",
				Alive:      true,
			},
			"u2b": {
				UserID:     "u2b",
				Name:       "老王",
				SeatNumber: 2,
				Role:       "savant",
				TrueRole:   "savant",
				Team:       "good",
				Alive:      false,
			},
		},
	}
	t2 := t1.Add(30 * time.Minute)
	if _, added2, err := hs.RecordFromState("100002", 88, st2, t2); err != nil || !added2 {
		t.Fatalf("second RecordFromState failed: added=%v err=%v", added2, err)
	}

	// Simulate server restart by opening a fresh HistoryStore from the same directory
	hs2, err := NewHistoryStore(dir)
	if err != nil {
		t.Fatalf("reload NewHistoryStore failed: %v", err)
	}
	if hs2.filePath != filepath.Join(dir, historyFileName) {
		t.Fatalf("unexpected filePath: %s", hs2.filePath)
	}

	resp := hs2.Query("", "", 50)
	if resp.TotalMatches != 2 {
		t.Fatalf("expected 2 total matches, got %d", resp.TotalMatches)
	}
	if resp.ServerSummary.GoodWins != 1 || resp.ServerSummary.EvilWins != 1 {
		t.Fatalf("unexpected server summary: %+v", resp.ServerSummary)
	}
	// Bots must NOT appear in leaderboard or nicknames
	if len(resp.Leaderboard) != 3 {
		t.Fatalf("expected 3 human entries (小染, 老王, 大钟楼), got %d: %+v", len(resp.Leaderboard), resp.Leaderboard)
	}
	if resp.Leaderboard[0].Nickname != "小染" || resp.Leaderboard[0].Played != 2 || resp.Leaderboard[0].Wins != 2 || resp.Leaderboard[0].WinRate != 100 {
		t.Fatalf("expected 小染 #1 with 2/2 100%%, got %+v", resp.Leaderboard[0])
	}

	// Check DM entry
	dmResp := hs2.Query("大钟楼", "", 50)
	if dmResp.SelectedPlayer == nil || dmResp.SelectedPlayer.DMGames != 1 || dmResp.SelectedPlayer.Played != 0 {
		t.Fatalf("unexpected DM stats: %+v", dmResp.SelectedPlayer)
	}
	if len(dmResp.Matches) != 1 || dmResp.Matches[0].RoomID != "100001" {
		t.Fatalf("expected DM to match room 100001, got %+v", dmResp.Matches)
	}

	// Check edition filter
	snvResp := hs2.Query("小染", "snv", 50)
	if snvResp.TotalMatches != 1 || len(snvResp.Matches) != 1 || snvResp.Matches[0].Edition != "snv" {
		t.Fatalf("unexpected snv filter result: %+v", snvResp)
	}
}

func TestHistoryStoreMergesSameUserPlaceholderAndCaseInsensitiveNicknames(t *testing.T) {
	hs, err := NewHistoryStore("")
	if err != nil {
		t.Fatalf("NewHistoryStore failed: %v", err)
	}
	t1 := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)

	// Match 1: "Alice" (uppercase) loses as Evil, and DD's user_id appears as placeholder "玩家6" and wins as Good
	st1 := engine.State{
		RoomID: "265535", Edition: "tb", Phase: engine.PhaseEnded, Winner: "good",
		Players: map[string]engine.Player{
			"uid-alice-1": {UserID: "uid-alice-1", Name: "Alice", SeatNumber: 1, TrueRole: "imp", Team: "evil", Alive: false},
			"uid-dd":      {UserID: "uid-dd", Name: "玩家6", SeatNumber: 6, TrueRole: "undertaker", Team: "good", Alive: true},
		},
	}
	if _, _, err := hs.RecordFromState("265535", 10, st1, t1); err != nil {
		t.Fatal(err)
	}

	// Match 2 & 3: "alice" (lowercase, different user_id) wins twice, "DD" (same uid-dd) wins once & loses once
	st2 := engine.State{
		RoomID: "449573", Edition: "tb", Phase: engine.PhaseEnded, Winner: "good",
		Players: map[string]engine.Player{
			"uid-alice-2": {UserID: "uid-alice-2", Name: "alice", SeatNumber: 1, TrueRole: "drunk", Team: "good", Alive: true},
			"uid-dd":      {UserID: "uid-dd", Name: "DD", SeatNumber: 3, TrueRole: "monk", Team: "good", Alive: true},
		},
	}
	if _, _, err := hs.RecordFromState("449573", 20, st2, t1.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}

	st3 := engine.State{
		RoomID: "785960", Edition: "tb", Phase: engine.PhaseEnded, Winner: "evil",
		Players: map[string]engine.Player{
			"uid-alice-2": {UserID: "uid-alice-2", Name: "alice", SeatNumber: 6, TrueRole: "imp", Team: "evil", Alive: true},
			"uid-dd":      {UserID: "uid-dd", Name: "DD", SeatNumber: 2, TrueRole: "empath", Team: "good", Alive: false},
		},
	}
	if _, _, err := hs.RecordFromState("785960", 30, st3, t1.Add(60*time.Minute)); err != nil {
		t.Fatal(err)
	}

	resp := hs.Query("", "", 50)
	if len(resp.Leaderboard) != 2 {
		t.Fatalf("expected exactly 2 merged players (alice & DD), got %d: %+v", len(resp.Leaderboard), resp.Leaderboard)
	}

	byName := map[string]PlayerStats{}
	for _, ps := range resp.Leaderboard {
		byName[ps.Nickname] = ps
	}
	alice, okA := byName["alice"]
	dd, okD := byName["DD"]
	if !okA || !okD {
		t.Fatalf("expected canonical names 'alice' and 'DD', got %+v", resp.Leaderboard)
	}
	if alice.Played != 3 || alice.Wins != 2 || alice.EvilPlayed != 2 || alice.EvilWins != 1 {
		t.Fatalf("unexpected merged alice stats: %+v", alice)
	}
	if dd.Played != 3 || dd.Wins != 2 || dd.GoodPlayed != 3 || dd.GoodWins != 2 {
		t.Fatalf("unexpected merged DD stats: %+v", dd)
	}

	// Filtering by "Alice" (different case) must still find all 3 matches & SelectedPlayer="alice"
	qAlice := hs.Query("Alice", "", 50)
	if qAlice.SelectedPlayer == nil || qAlice.SelectedPlayer.Nickname != "alice" || len(qAlice.Matches) != 3 {
		t.Fatalf("case-insensitive query failed: selected=%+v matches=%d", qAlice.SelectedPlayer, len(qAlice.Matches))
	}

	// Returned match record for room 265535 must display canonical "DD" instead of "玩家6"
	for _, m := range resp.Matches {
		if m.RoomID == "265535" {
			foundDD := false
			for _, p := range m.Players {
				if p.UserID == "uid-dd" && p.Nickname == "DD" {
					foundDD = true
				}
			}
			if !foundDD {
				t.Fatalf("expected room 265535 uid-dd to display as 'DD', got %+v", m.Players)
			}
		}
	}
}

func TestHistoryStoreManualAliasMergeChainPersistAndDelete(t *testing.T) {
	dir := t.TempDir()
	hs, err := NewHistoryStore(dir)
	if err != nil {
		t.Fatalf("NewHistoryStore failed: %v", err)
	}
	t1 := time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC)

	// Two completely different user_ids & different names (e.g. WeChat browser vs Safari)
	st := engine.State{
		RoomID: "300001", Edition: "bc", Phase: engine.PhaseEnded, Winner: "good",
		Players: map[string]engine.Player{
			"u-wx":  {UserID: "u-wx", Name: "大明", SeatNumber: 1, TrueRole: "empath", Team: "good", Alive: true},
			"u-sf":  {UserID: "u-sf", Name: "小明", SeatNumber: 2, TrueRole: "chef", Team: "good", Alive: true},
			"u-old": {UserID: "u-old", Name: "明明", SeatNumber: 3, TrueRole: "imp", Team: "evil", Alive: false},
		},
	}
	if _, _, err := hs.RecordFromState("300001", 10, st, t1); err != nil {
		t.Fatal(err)
	}

	// Merge 大明 -> 小明, and 明明 -> 大明 (should flatten to 明明 -> 小明!)
	if _, err := hs.AddAlias("大明", "小明"); err != nil {
		t.Fatalf("AddAlias 1 failed: %v", err)
	}
	aliases, err := hs.AddAlias("明明", "大明")
	if err != nil {
		t.Fatalf("AddAlias 2 failed: %v", err)
	}
	if len(aliases) != 2 {
		t.Fatalf("expected 2 aliases, got %+v", aliases)
	}
	for _, a := range aliases {
		if a.Target != "小明" {
			t.Fatalf("expected flattened target 小明, got %+v", a)
		}
	}

	// Reload from disk and verify persistence + merged stats + bc edition preserved
	hs2, err := NewHistoryStore(dir)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	resp := hs2.Query("", "", 50)
	if len(resp.Leaderboard) != 1 || resp.Leaderboard[0].Nickname != "小明" || resp.Leaderboard[0].Played != 3 || resp.Leaderboard[0].Wins != 2 {
		t.Fatalf("expected all 3 entries merged into 小明 (3 played, 2 wins), got %+v", resp.Leaderboard)
	}
	if resp.ServerSummary.ByEdition["bc"].Matches != 1 {
		t.Fatalf("expected bc edition preserved, got %+v", resp.ServerSummary.ByEdition)
	}

	// Delete alias 明明 -> separates 明明 back out!
	if _, err := hs2.DeleteAlias("明明"); err != nil {
		t.Fatalf("DeleteAlias failed: %v", err)
	}
	respAfter := hs2.Query("", "", 50)
	if len(respAfter.Leaderboard) != 2 {
		t.Fatalf("expected 2 players after deleting alias 明明, got %+v", respAfter.Leaderboard)
	}
}

func TestHistoryStoreExcludesConfiguredNicknames(t *testing.T) {
	hs, err := NewHistoryStore("")
	if err != nil {
		t.Fatalf("NewHistoryStore failed: %v", err)
	}
	hs.SetExcludeNicknames([]string{"Cmatrix", " qa-bot "})

	st := engine.State{
		RoomID:     "300001",
		Edition:    "tb",
		Phase:      engine.PhaseEnded,
		Winner:     "good",
		DayCount:   1,
		NightCount: 1,
		Players: map[string]engine.Player{
			"u1": {
				UserID:     "u1",
				Name:       "cmatrix",
				SeatNumber: 1,
				Role:       "chef",
				TrueRole:   "chef",
				Team:       "good",
				Alive:      true,
			},
			"u2": {
				UserID:     "u2",
				Name:       "老二",
				SeatNumber: 2,
				Role:       "imp",
				TrueRole:   "imp",
				Team:       "evil",
				Alive:      false,
			},
		},
	}

	rec, added, err := hs.RecordFromState("300001", 10, st, time.Now())
	if err != nil {
		t.Fatalf("RecordFromState err: %v", err)
	}
	if added || rec != nil {
		t.Fatalf("expected excluded match to be skipped, added=%v rec=%v", added, rec)
	}
	if resp := hs.Query("", "", 0); resp.TotalMatches != 0 {
		t.Fatalf("expected 0 matches persisted, got %d", resp.TotalMatches)
	}

	st.RoomID = "300002"
	st.Players["u1"] = engine.Player{
		UserID:     "u1",
		Name:       "小染",
		SeatNumber: 1,
		Role:       "chef",
		TrueRole:   "chef",
		Team:       "good",
		Alive:      true,
	}
	if _, added, err = hs.RecordFromState("300002", 11, st, time.Now()); err != nil || !added {
		t.Fatalf("expected normal match recorded, added=%v err=%v", added, err)
	}
	if resp := hs.Query("", "", 0); resp.TotalMatches != 1 {
		t.Fatalf("expected 1 match persisted, got %d", resp.TotalMatches)
	}
}
