// Package store 零依赖内存存储后端（用于局域网/本地快速启动，无需 MySQL/Docker）
package store

import (
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"
)

type dedupKey struct {
	roomID         string
	actorUserID    string
	idempotencyKey string
	commandType    string
}

type memBackend struct {
	mu           sync.RWMutex
	usersByID    map[string]User
	usersByEmail map[string]User
	rooms        map[string]Room
	members      map[string]map[string]RoomMember // roomID -> userID -> RoomMember
	sequences    map[string]int64                 // roomID -> next_seq
	events       map[string][]StoredEvent         // roomID -> ordered events
	dedup        map[dedupKey]DedupRecord
	snapshots    map[string][]Snapshot // roomID -> ordered snapshots
	// persistDir, when non-empty, enables disk mirroring of this in-memory backend
	// (see memory_disk.go) so active rooms survive a process restart.
	persistDir string
}

func newMemBackend() *memBackend {
	return &memBackend{
		usersByID:    make(map[string]User),
		usersByEmail: make(map[string]User),
		rooms:        make(map[string]Room),
		members:      make(map[string]map[string]RoomMember),
		sequences:    make(map[string]int64),
		events:       make(map[string][]StoredEvent),
		dedup:        make(map[dedupKey]DedupRecord),
		snapshots:    make(map[string][]Snapshot),
	}
}

func (m *memBackend) createUser(u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.usersByEmail[u.Email]; exists {
		return fmt.Errorf("duplicate email: %s", u.Email)
	}
	m.usersByID[u.ID] = u
	m.usersByEmail[u.Email] = u
	m.persistMetaLocked()
	return nil
}

func (m *memBackend) getUserByEmail(email string) (*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.usersByEmail[email]
	if !ok {
		return nil, sql.ErrNoRows
	}
	cp := u
	return &cp, nil
}

func (m *memBackend) getUserByID(id string) (*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.usersByID[id]
	if !ok {
		return nil, sql.ErrNoRows
	}
	cp := u
	return &cp, nil
}

func (m *memBackend) createRoom(r Room) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rooms[r.ID] = r
	if _, ok := m.sequences[r.ID]; !ok {
		m.sequences[r.ID] = 1
	}
	m.persistMetaLocked()
	return nil
}

func (m *memBackend) getRoom(id string) (*Room, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.rooms[id]
	if !ok {
		return nil, sql.ErrNoRows
	}
	cp := r
	return &cp, nil
}

func (m *memBackend) listRooms() []Room {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		out = append(out, r)
	}
	return out
}

func (m *memBackend) deleteRoom(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rooms, id)
	delete(m.members, id)
	delete(m.sequences, id)
	delete(m.events, id)
	delete(m.snapshots, id)
	for k := range m.dedup {
		if k.roomID == id {
			delete(m.dedup, k)
		}
	}
	m.persistMetaLocked()
	m.deleteRoomFilesLocked(id)
	return nil
}

func (m *memBackend) findRoomByCode(code string) (*Room, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, sql.ErrNoRows
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if r, ok := m.rooms[code]; ok {
		cp := r
		return &cp, nil
	}
	lower := strings.ToLower(code)
	var matched *Room
	for id, r := range m.rooms {
		if strings.ToLower(id) == lower {
			cp := r
			return &cp, nil
		}
		if len(lower) >= 4 && strings.HasPrefix(strings.ToLower(id), lower) {
			if matched != nil {
				return nil, fmt.Errorf("ambiguous room code prefix: %s", code)
			}
			cp := r
			matched = &cp
		}
	}
	if matched != nil {
		return matched, nil
	}
	return nil, sql.ErrNoRows
}

func (m *memBackend) addRoomMember(rm RoomMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.members[rm.RoomID] == nil {
		m.members[rm.RoomID] = make(map[string]RoomMember)
	}
	m.members[rm.RoomID][rm.UserID] = rm
	m.persistMetaLocked()
	return nil
}

func (m *memBackend) getRoomMembers(roomID string) ([]RoomMember, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	roomMembers := m.members[roomID]
	res := make([]RoomMember, 0, len(roomMembers))
	for _, rm := range roomMembers {
		res = append(res, rm)
	}
	return res, nil
}

func (m *memBackend) isMember(roomID, userID string) (bool, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if roomMembers, ok := m.members[roomID]; ok {
		if rm, exists := roomMembers[userID]; exists {
			return true, rm.Role, nil
		}
	}
	return false, "", nil
}

func (m *memBackend) getDedupRecord(roomID, actorUserID, idempotencyKey, commandType string) (*DedupRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.dedup[dedupKey{
		roomID:         roomID,
		actorUserID:    actorUserID,
		idempotencyKey: idempotencyKey,
		commandType:    commandType,
	}]
	if !ok {
		return nil, nil
	}
	cp := rec
	return &cp, nil
}

func (m *memBackend) getLatestSnapshot(roomID string) (*Snapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snaps := m.snapshots[roomID]
	if len(snaps) == 0 {
		return nil, nil
	}
	cp := snaps[len(snaps)-1]
	return &cp, nil
}

func (m *memBackend) loadEventsAfter(roomID string, afterSeq int64, limit int) ([]StoredEvent, error) {
	if limit <= 0 {
		limit = 200
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	all := m.events[roomID]
	var res []StoredEvent
	for _, e := range all {
		if e.Seq > afterSeq {
			res = append(res, e)
			if len(res) >= limit {
				break
			}
		}
	}
	return res, nil
}

func (m *memBackend) loadEventsUpTo(roomID string, toSeq int64) ([]StoredEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	all := m.events[roomID]
	var res []StoredEvent
	for _, e := range all {
		if toSeq <= 0 || e.Seq <= toSeq {
			res = append(res, e)
		}
	}
	return res, nil
}

func (m *memBackend) appendEvents(roomID string, events []StoredEvent, dedup *DedupRecord, snap *Snapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.sequences[roomID]
	if !ok {
		current = 1
	}
	for i := range events {
		events[i].Seq = current + int64(i)
	}
	m.sequences[roomID] = current + int64(len(events))
	m.events[roomID] = append(m.events[roomID], events...)
	if dedup != nil {
		if len(m.dedup) > 10000 {
			for k, d := range m.dedup {
				if time.Since(d.CreatedAt) > 2*time.Hour {
					delete(m.dedup, k)
				}
			}
		}
		m.dedup[dedupKey{
			roomID:         dedup.RoomID,
			actorUserID:    dedup.ActorUserID,
			idempotencyKey: dedup.IdempotencyKey,
			commandType:    dedup.CommandType,
		}] = *dedup
	}
	if snap != nil {
		// Retain only the latest snapshot per room in memory to bound RAM usage.
		m.snapshots[roomID] = []Snapshot{*snap}
	}
	m.persistEventsLocked(roomID, events, snap)
	if dedup != nil {
		m.persistMetaLocked()
	}
	return nil
}
