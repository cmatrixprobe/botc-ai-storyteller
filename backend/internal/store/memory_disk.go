// memory_disk.go 内存存储的磁盘镜像（重启后仍能恢复正在进行的对局）
//
// 用途：DB_DSN=memory（局域网零依赖模式）时，事件日志、快照、用户与房间成员都只在内存里，
// 容器一重启在玩的对局就没了。这里把同样的数据镜像到 DATA_DIR/store/ 目录：
//
//	meta.json              用户 / 房间 / 成员 / 幂等去重记录（每次变更整体重写）
//	events/<roomID>.jsonl  事件日志，追加写（一行一个 StoredEvent）
//	snapshots/<roomID>.jsonl 状态快照，追加写
//
// 重启时 NewMemoryWithDisk 先把这些文件读回内存，RoomActor.loadState 会用
// 「最新快照 + 之后的事件」重放状态，recoverTimeoutFromState 再把阶段计时器接上，
// 因此正在进行的对局可以从断点继续。
package store

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func parseDiskTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

type diskMeta struct {
	Users   []User         `json:"users"`
	Rooms   []Room         `json:"rooms"`
	Members []RoomMember   `json:"members"`
	Dedup   []DedupRecord  `json:"dedup,omitempty"`
	Version int            `json:"version"`
}

type diskStoredEvent struct {
	RoomID           string `json:"room_id"`
	Seq              int64  `json:"seq"`
	EventID          string `json:"event_id"`
	EventType        string `json:"event_type"`
	ActorUserID      string `json:"actor_user_id"`
	CausationCommand string `json:"causation_command,omitempty"`
	PayloadJSON      string `json:"payload_json"`
	ServerTime       string `json:"server_time"`
}

type diskSnapshot struct {
	RoomID    string `json:"room_id"`
	LastSeq   int64  `json:"last_seq"`
	StateJSON string `json:"state_json"`
	CreatedAt string `json:"created_at"`
}

// NewMemoryWithDisk returns the zero-dependency in-memory store, mirrored to dir
// so rooms, users and event logs survive a restart of the process.
func NewMemoryWithDisk(dir string) (*Store, error) {
	m := newMemBackend()
	if dir != "" {
		if err := m.loadFromDisk(dir); err != nil {
			return nil, err
		}
		m.persistDir = dir
	}
	return &Store{mem: m}, nil
}

func (m *memBackend) loadFromDisk(dir string) error {
	metaPath := filepath.Join(dir, "meta.json")
	if b, err := os.ReadFile(metaPath); err == nil {
		var meta diskMeta
		if err := json.Unmarshal(b, &meta); err != nil {
			return err
		}
		for _, u := range meta.Users {
			m.usersByID[u.ID] = u
			m.usersByEmail[u.Email] = u
		}
		for _, r := range meta.Rooms {
			m.rooms[r.ID] = r
			if _, ok := m.sequences[r.ID]; !ok {
				m.sequences[r.ID] = 1
			}
		}
		for _, rm := range meta.Members {
			if m.members[rm.RoomID] == nil {
				m.members[rm.RoomID] = make(map[string]RoomMember)
			}
			m.members[rm.RoomID][rm.UserID] = rm
		}
		for _, d := range meta.Dedup {
			m.dedup[dedupKey{
				roomID:         d.RoomID,
				actorUserID:    d.ActorUserID,
				idempotencyKey: d.IdempotencyKey,
				commandType:    d.CommandType,
			}] = d
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	evDir := filepath.Join(dir, "events")
	if entries, err := os.ReadDir(evDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".jsonl") {
				continue
			}
			roomID := strings.TrimSuffix(ent.Name(), ".jsonl")
			f, err := os.Open(filepath.Join(evDir, ent.Name()))
			if err != nil {
				continue
			}
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" {
					continue
				}
				var de diskStoredEvent
				if err := json.Unmarshal([]byte(line), &de); err != nil {
					continue
				}
				se := StoredEvent{
					RoomID:           de.RoomID,
					Seq:              de.Seq,
					EventID:          de.EventID,
					EventType:        de.EventType,
					ActorUserID:      de.ActorUserID,
					CausationCommand: de.CausationCommand,
					PayloadJSON:      de.PayloadJSON,
				}
				if t, err := parseDiskTime(de.ServerTime); err == nil {
					se.ServerTime = t
				}
				if se.RoomID == "" {
					se.RoomID = roomID
				}
				m.events[roomID] = append(m.events[roomID], se)
				if se.Seq >= m.sequences[roomID] {
					m.sequences[roomID] = se.Seq + 1
				}
			}
			f.Close()
		}
	}

	snapDir := filepath.Join(dir, "snapshots")
	if entries, err := os.ReadDir(snapDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".jsonl") {
				continue
			}
			roomID := strings.TrimSuffix(ent.Name(), ".jsonl")
			f, err := os.Open(filepath.Join(snapDir, ent.Name()))
			if err != nil {
				continue
			}
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 64*1024), 32*1024*1024)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" {
					continue
				}
				var ds diskSnapshot
				if err := json.Unmarshal([]byte(line), &ds); err != nil {
					continue
				}
				snap := Snapshot{RoomID: ds.RoomID, LastSeq: ds.LastSeq, StateJSON: ds.StateJSON}
				if t, err := parseDiskTime(ds.CreatedAt); err == nil {
					snap.CreatedAt = t
				}
				if snap.RoomID == "" {
					snap.RoomID = roomID
				}
				m.snapshots[roomID] = append(m.snapshots[roomID], snap)
			}
			f.Close()
		}
	}
	return nil
}

// persistMetaLocked writes users / rooms / members / dedup records atomically.
// Caller must hold m.mu for writing.
func (m *memBackend) persistMetaLocked() {
	if m.persistDir == "" {
		return
	}
	meta := diskMeta{Version: 1}
	for _, u := range m.usersByID {
		meta.Users = append(meta.Users, u)
	}
	for _, r := range m.rooms {
		meta.Rooms = append(meta.Rooms, r)
	}
	for _, byUser := range m.members {
		for _, rm := range byUser {
			meta.Members = append(meta.Members, rm)
		}
	}
	for _, d := range m.dedup {
		meta.Dedup = append(meta.Dedup, d)
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return
	}
	if err := os.MkdirAll(m.persistDir, 0o755); err != nil {
		return
	}
	tmpFile, err := os.CreateTemp(m.persistDir, "meta-*.json.tmp")
	if err != nil {
		return
	}
	tmpName := tmpFile.Name()
	if _, err := tmpFile.Write(b); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, filepath.Join(m.persistDir, "meta.json")); err != nil {
		_ = os.Remove(tmpName)
	}
}

// persistEventsLocked appends the new events (and optional snapshot) to disk.
// Caller must hold m.mu for writing.
func (m *memBackend) persistEventsLocked(roomID string, events []StoredEvent, snap *Snapshot) {
	if m.persistDir == "" || roomID == "" {
		return
	}
	if len(events) > 0 {
		evDir := filepath.Join(m.persistDir, "events")
		if err := os.MkdirAll(evDir, 0o755); err == nil {
			if f, err := os.OpenFile(filepath.Join(evDir, roomID+".jsonl"),
				os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
				w := bufio.NewWriter(f)
				for _, e := range events {
					de := diskStoredEvent{
						RoomID:           e.RoomID,
						Seq:              e.Seq,
						EventID:          e.EventID,
						EventType:        e.EventType,
						ActorUserID:      e.ActorUserID,
						CausationCommand: e.CausationCommand,
						PayloadJSON:      e.PayloadJSON,
						ServerTime:       e.ServerTime.Format("2006-01-02T15:04:05.999999999Z07:00"),
					}
					if de.RoomID == "" {
						de.RoomID = roomID
					}
					if b, err := json.Marshal(de); err == nil {
						_, _ = w.Write(b)
						_ = w.WriteByte('\n')
					}
				}
				_ = w.Flush()
				_ = f.Close()
			}
		}
	}
	if snap != nil {
		snapDir := filepath.Join(m.persistDir, "snapshots")
		if err := os.MkdirAll(snapDir, 0o755); err == nil {
			if f, err := os.OpenFile(filepath.Join(snapDir, roomID+".jsonl"),
				os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
				ds := diskSnapshot{
					RoomID:    snap.RoomID,
					LastSeq:   snap.LastSeq,
					StateJSON: snap.StateJSON,
					CreatedAt: snap.CreatedAt.Format("2006-01-02T15:04:05.999999999Z07:00"),
				}
				if ds.RoomID == "" {
					ds.RoomID = roomID
				}
				if b, err := json.Marshal(ds); err == nil {
					_, _ = f.Write(b)
					_, _ = f.Write([]byte("\n"))
				}
				_ = f.Close()
			}
		}
	}
}

// deleteRoomFilesLocked removes per-room event and snapshot files on disk.
// Caller must hold m.mu for writing.
func (m *memBackend) deleteRoomFilesLocked(roomID string) {
	if m.persistDir == "" || roomID == "" {
		return
	}
	_ = os.Remove(filepath.Join(m.persistDir, "events", roomID+".jsonl"))
	_ = os.Remove(filepath.Join(m.persistDir, "snapshots", roomID+".jsonl"))
}
