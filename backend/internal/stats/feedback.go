// Package stats 用户反馈与问题上报持久化（DATA_DIR/feedback.json）
package stats

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	feedbackFileName   = "feedback.json"
	maxStoredFeedbacks = 500
)

// FeedbackContext captures optional client & game diagnostics at the time of submission.
type FeedbackContext struct {
	RoomID    string `json:"room_id,omitempty"`
	Phase     string `json:"phase,omitempty"`
	Edition   string `json:"edition,omitempty"`
	Screen    string `json:"screen,omitempty"`
	SeatIndex int    `json:"seat_index,omitempty"`
	IsDM      bool   `json:"is_dm,omitempty"`
	IsOwner   bool   `json:"is_owner,omitempty"`
	RoleID    string `json:"role_id,omitempty"`
	Client    string `json:"client,omitempty"`
	Viewport  string `json:"viewport,omitempty"`
	UserAgent      string `json:"user_agent,omitempty"`
	AppVer         string `json:"app_version,omitempty"`
	WSReadyState   int    `json:"ws_ready_state,omitempty"`
	WSConnected    bool   `json:"ws_connected,omitempty"`
	WSReconnecting bool   `json:"ws_reconnecting,omitempty"`
	WSOffline      bool   `json:"ws_offline,omitempty"`
	WSAttempts     int    `json:"ws_attempts,omitempty"`
	WSLastClose    int    `json:"ws_last_close,omitempty"`
	WSLastReason   string `json:"ws_last_reason,omitempty"`
	PageOrigin     string `json:"page_origin,omitempty"`
}

// FeedbackEntry represents one submitted bug report or product suggestion.
type FeedbackEntry struct {
	ID        string           `json:"id"`
	CreatedAt string           `json:"created_at"`
	Category  string           `json:"category"` // bug | balance | ui | feature
	Message   string           `json:"message"`
	Nickname  string           `json:"nickname,omitempty"`
	Status    string           `json:"status"` // open | resolved
	Context   *FeedbackContext `json:"context,omitempty"`
}

type feedbackFileData struct {
	Version int             `json:"version"`
	Items   []FeedbackEntry `json:"items"`
}

// FeedbackStore persists user feedback entries atomically on disk.
type FeedbackStore struct {
	mu       sync.RWMutex
	filePath string
	items    []FeedbackEntry
}

// NewFeedbackStore loads or initializes feedback.json under dataDir.
// If dataDir is empty, operates purely in memory.
func NewFeedbackStore(dataDir string) (*FeedbackStore, error) {
	fs := &FeedbackStore{
		items: []FeedbackEntry{},
	}
	if strings.TrimSpace(dataDir) == "" {
		return fs, nil
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fs, fmt.Errorf("create feedback dir: %w", err)
	}
	fs.filePath = filepath.Join(dataDir, feedbackFileName)
	raw, err := os.ReadFile(fs.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fs, nil
		}
		return fs, fmt.Errorf("read feedback file: %w", err)
	}
	var data feedbackFileData
	if err := json.Unmarshal(raw, &data); err != nil {
		return fs, fmt.Errorf("parse feedback file: %w", err)
	}
	if len(data.Items) > 0 {
		fs.items = data.Items
	}
	return fs, nil
}

func normalizeFeedbackCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "bug", "balance", "ui", "feature":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "bug"
	}
}

func trimRunes(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > maxLen {
		return string(r[:maxLen])
	}
	return s
}

func generateFeedbackID(now time.Time) string {
	var buf [3]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("fb_%d_%s", now.UnixMilli(), hex.EncodeToString(buf[:]))
}

// Add validates, appends, and persists a new feedback entry.
func (fs *FeedbackStore) Add(entry FeedbackEntry) (FeedbackEntry, error) {
	msg := trimRunes(entry.Message, 2000)
	if msg == "" {
		return FeedbackEntry{}, fmt.Errorf("反馈内容不能为空")
	}

	now := time.Now().UTC()
	cleaned := FeedbackEntry{
		ID:        generateFeedbackID(now),
		CreatedAt: now.Format(time.RFC3339),
		Category:  normalizeFeedbackCategory(entry.Category),
		Message:   msg,
		Nickname:  trimRunes(entry.Nickname, 40),
		Status:    "open",
	}
	if entry.Context != nil {
		c := *entry.Context
		c.RoomID = trimRunes(c.RoomID, 32)
		c.Phase = trimRunes(c.Phase, 32)
		c.Edition = trimRunes(c.Edition, 32)
		c.Screen = trimRunes(c.Screen, 32)
		c.RoleID = trimRunes(c.RoleID, 48)
		c.Client = trimRunes(c.Client, 64)
		c.Viewport = trimRunes(c.Viewport, 64)
		c.UserAgent = trimRunes(c.UserAgent, 300)
		c.AppVer = trimRunes(c.AppVer, 32)
		cleaned.Context = &c
	}

	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.items = append([]FeedbackEntry{cleaned}, fs.items...)
	if len(fs.items) > maxStoredFeedbacks {
		fs.items = fs.items[:maxStoredFeedbacks]
	}
	if err := fs.saveLocked(); err != nil {
		return cleaned, err
	}
	return cleaned, nil
}

// List returns feedback items newest-first filtered by status and category.
func (fs *FeedbackStore) List(status, category string, limit int) []FeedbackEntry {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	status = strings.ToLower(strings.TrimSpace(status))
	category = strings.ToLower(strings.TrimSpace(category))
	if limit <= 0 || limit > maxStoredFeedbacks {
		limit = 100
	}

	out := make([]FeedbackEntry, 0)
	for _, item := range fs.items {
		if status != "" && status != "all" && item.Status != status {
			continue
		}
		if category != "" && category != "all" && item.Category != category {
			continue
		}
		out = append(out, item)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// UpdateStatus updates a feedback entry's status ("open" or "resolved").
func (fs *FeedbackStore) UpdateStatus(id, status string) (FeedbackEntry, bool, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "open" && status != "resolved" {
		return FeedbackEntry{}, false, fmt.Errorf("invalid status: %s", status)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for i := range fs.items {
		if fs.items[i].ID == id {
			fs.items[i].Status = status
			updated := fs.items[i]
			if err := fs.saveLocked(); err != nil {
				return updated, true, err
			}
			return updated, true, nil
		}
	}
	return FeedbackEntry{}, false, nil
}

// Delete removes a feedback entry by ID.
func (fs *FeedbackStore) Delete(id string) (bool, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for i := range fs.items {
		if fs.items[i].ID == id {
			fs.items = append(fs.items[:i], fs.items[i+1:]...)
			if err := fs.saveLocked(); err != nil {
				return true, err
			}
			return true, nil
		}
	}
	return false, nil
}

func (fs *FeedbackStore) saveLocked() error {
	if fs.filePath == "" {
		return nil
	}
	raw, err := json.MarshalIndent(feedbackFileData{
		Version: 1,
		Items:   fs.items,
	}, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(fs.filePath)
	tmpFile, err := os.CreateTemp(dir, "feedback-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, fs.filePath); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
