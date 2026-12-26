package stats

import (
	"testing"
)

func TestFeedbackStoreAddListUpdateDeleteAndReload(t *testing.T) {
	dir := t.TempDir()
	fs, err := NewFeedbackStore(dir)
	if err != nil {
		t.Fatalf("NewFeedbackStore failed: %v", err)
	}

	if _, err := fs.Add(FeedbackEntry{Message: "   "}); err == nil {
		t.Fatal("expected error for empty message")
	}

	e1, err := fs.Add(FeedbackEntry{
		Category: "bug",
		Message:  "第2晚投票弹窗没出现",
		Nickname: "小染",
		Context: &FeedbackContext{
			RoomID:   "482915",
			Phase:    "day",
			Edition:  "snv",
			Viewport: "390x844 (dpr=3)",
			Client:   "iOS PWA",
		},
	})
	if err != nil {
		t.Fatalf("Add e1 failed: %v", err)
	}
	if e1.Status != "open" || e1.ID == "" {
		t.Fatalf("unexpected e1: %+v", e1)
	}

	e2, err := fs.Add(FeedbackEntry{
		Category: "feature",
		Message:  "希望能加复盘导出长图",
		Nickname: "阿狸",
	})
	if err != nil {
		t.Fatalf("Add e2 failed: %v", err)
	}

	// Newest-first ordering
	items := fs.List("all", "all", 10)
	if len(items) != 2 || items[0].ID != e2.ID || items[1].ID != e1.ID {
		t.Fatalf("expected newest-first [e2, e1], got %+v", items)
	}

	// Update status & filter
	updated, found, err := fs.UpdateStatus(e1.ID, "resolved")
	if err != nil || !found || updated.Status != "resolved" {
		t.Fatalf("UpdateStatus failed: updated=%+v found=%v err=%v", updated, found, err)
	}
	if openItems := fs.List("open", "all", 10); len(openItems) != 1 || openItems[0].ID != e2.ID {
		t.Fatalf("expected 1 open item (e2), got %+v", openItems)
	}

	// Reload from disk verifies persistence
	reloaded, err := NewFeedbackStore(dir)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	reloadedItems := reloaded.List("all", "all", 10)
	if len(reloadedItems) != 2 || reloadedItems[1].Status != "resolved" || reloadedItems[1].Context.RoomID != "482915" {
		t.Fatalf("reloaded items mismatch: %+v", reloadedItems)
	}

	// Delete
	deleted, err := reloaded.Delete(e2.ID)
	if err != nil || !deleted {
		t.Fatalf("Delete failed: deleted=%v err=%v", deleted, err)
	}
	if left := reloaded.List("all", "all", 10); len(left) != 1 {
		t.Fatalf("expected 1 remaining item, got %d", len(left))
	}
}
