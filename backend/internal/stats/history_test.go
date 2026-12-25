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
