package store

import (
	"context"
	"testing"
	"time"
)

// The disk mirror must restore users, rooms, members, events and snapshots so that an
// in-progress game keeps running after a container restart (DB_DSN=memory mode).
func TestMemoryDiskSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	st, err := NewMemoryWithDisk(dir)
	if err != nil {
		t.Fatalf("NewMemoryWithDisk: %v", err)
	}
	now := time.Now()
	if err := st.CreateUser(ctx, User{ID: "u1", Email: "a@b.c", PasswordHash: "x", CreatedAt: now}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := st.CreateRoom(ctx, Room{ID: "770806", CreatedBy: "u1", Status: "playing", CreatedAt: now}); err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if err := st.AddRoomMember(ctx, RoomMember{RoomID: "770806", UserID: "u1", Role: "player", Joined: now}); err != nil {
		t.Fatalf("AddRoomMember: %v", err)
	}
	events := []StoredEvent{
		{RoomID: "770806", EventID: "e1", EventType: "player.joined", ActorUserID: "u1", PayloadJSON: `{"user_id":"u1"}`, ServerTime: now},
		{RoomID: "770806", EventID: "e2", EventType: "phase.changed", ActorUserID: "u1", PayloadJSON: `{"phase":"day"}`, ServerTime: now.Add(time.Second)},
	}
	snap := &Snapshot{RoomID: "770806", LastSeq: 0, StateJSON: `{"room_id":"770806","phase":"day"}`, CreatedAt: now.Add(2 * time.Second)}
	if err := st.AppendEvents(ctx, "770806", events, nil, snap); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}

	// Simulate a process restart: brand new store reading the same directory.
	st2, err := NewMemoryWithDisk(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	u, err := st2.GetUserByID(ctx, "u1")
	if err != nil || u == nil || u.Email != "a@b.c" {
		t.Fatalf("user not restored: %v %+v", err, u)
	}
	if _, err := st2.GetRoom(ctx, "770806"); err != nil {
		t.Fatalf("room not restored: %v", err)
	}
	if ok, role, err := st2.IsMember(ctx, "770806", "u1"); err != nil || !ok || role != "player" {
		t.Fatalf("member not restored: ok=%v role=%q err=%v", ok, role, err)
	}
	got, err := st2.LoadEventsAfter(ctx, "770806", 0, 0)
	if err != nil || len(got) != 2 {
		t.Fatalf("events not restored: n=%d err=%v", len(got), err)
	}
	if got[0].Seq != 1 || got[1].Seq != 2 || got[1].EventType != "phase.changed" {
		t.Fatalf("event replay order/seq broken: %+v", got)
	}
	s, err := st2.GetLatestSnapshot(ctx, "770806")
	if err != nil || s == nil || s.StateJSON == "" {
		t.Fatalf("snapshot not restored: %v %+v", err, s)
	}

	// New events appended after the restart must continue the sequence, not restart at 1.
	next := []StoredEvent{{RoomID: "770806", EventID: "e3", EventType: "night.begins", ActorUserID: "u1", PayloadJSON: `{}`, ServerTime: now}}
	if err := st2.AppendEvents(ctx, "770806", next, nil, nil); err != nil {
		t.Fatalf("append after restart: %v", err)
	}
	again, err := st2.LoadEventsAfter(ctx, "770806", 2, 0)
	if err != nil || len(again) != 1 || again[0].Seq != 3 {
		t.Fatalf("seq did not continue after restart: %+v err=%v", again, err)
	}
}
