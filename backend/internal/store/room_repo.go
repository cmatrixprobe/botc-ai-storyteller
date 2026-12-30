// Package store 房间与成员 CRUD 操作
//
// [OUT] api（房间创建与加入）
// [OUT] room（成员查询）
// [POS] 房间存储层，处理房间与成员的增删查
package store

import (
	"context"
	"database/sql"
)

func (s *Store) CreateRoom(ctx context.Context, r Room) error {
	if s.mem != nil {
		return s.mem.createRoom(r)
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO rooms (id,created_by,dm_user_id,status,created_at) VALUES (?,?,?,?,?)`,
		r.ID, r.CreatedBy, r.DMUserID, r.Status, r.CreatedAt,
	)
	if err != nil {
		return err
	}
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO room_sequences (room_id,next_seq) VALUES (?,1) ON DUPLICATE KEY UPDATE next_seq=next_seq`, r.ID)
	return nil
}

func (s *Store) GetRoom(ctx context.Context, id string) (*Room, error) {
	if s.mem != nil {
		return s.mem.getRoom(id)
	}
	row := s.DB.QueryRowContext(ctx, `SELECT id,created_by,dm_user_id,status,created_at FROM rooms WHERE id=?`, id)
	var r Room
	if err := row.Scan(&r.ID, &r.CreatedBy, &r.DMUserID, &r.Status, &r.CreatedAt); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) ListRooms(ctx context.Context) ([]Room, error) {
	if s.mem != nil {
		return s.mem.listRooms(), nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,created_by,dm_user_id,status,created_at FROM rooms ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []Room
	for rows.Next() {
		var r Room
		if err := rows.Scan(&r.ID, &r.CreatedBy, &r.DMUserID, &r.Status, &r.CreatedAt); err != nil {
			return nil, err
		}
		res = append(res, r)
	}
	return res, rows.Err()
}

func (s *Store) DeleteRoom(ctx context.Context, roomID string) error {
	if s.mem != nil {
		return s.mem.deleteRoom(roomID)
	}
	return s.WithTx(ctx, func(tx *sql.Tx) error {
		tables := []string{
			`DELETE FROM agent_runs WHERE room_id=?`,
			`DELETE FROM room_members WHERE room_id=?`,
			`DELETE FROM snapshots WHERE room_id=?`,
			`DELETE FROM events WHERE room_id=?`,
			`DELETE FROM commands_dedup WHERE room_id=?`,
			`DELETE FROM room_sequences WHERE room_id=?`,
			`DELETE FROM rooms WHERE id=?`,
		}
		for _, q := range tables {
			if _, err := tx.ExecContext(ctx, q, roomID); err != nil {
				return err
			}
		}
		return nil
	})
}

// FindRoomByCode resolves a room by exact ID or unique prefix (>=4 chars).
func (s *Store) FindRoomByCode(ctx context.Context, code string) (*Room, error) {
	if s.mem != nil {
		return s.mem.findRoomByCode(code)
	}
	if r, err := s.GetRoom(ctx, code); err == nil {
		return r, nil
	}
	if len(code) < 4 {
		return nil, sql.ErrNoRows
	}
	row := s.DB.QueryRowContext(ctx, `SELECT id,created_by,dm_user_id,status,created_at FROM rooms WHERE id LIKE ? LIMIT 1`, code+"%")
	var r Room
	if err := row.Scan(&r.ID, &r.CreatedBy, &r.DMUserID, &r.Status, &r.CreatedAt); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) AddRoomMember(ctx context.Context, m RoomMember) error {
	if s.mem != nil {
		return s.mem.addRoomMember(m)
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO room_members (room_id,user_id,role,joined_at) VALUES (?,?,?,?) ON DUPLICATE KEY UPDATE role=VALUES(role)`,
		m.RoomID, m.UserID, m.Role, m.Joined,
	)
	return err
}

func (s *Store) GetRoomMembers(ctx context.Context, roomID string) ([]RoomMember, error) {
	if s.mem != nil {
		return s.mem.getRoomMembers(roomID)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT room_id,user_id,role,joined_at FROM room_members WHERE room_id=?`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []RoomMember
	for rows.Next() {
		var m RoomMember
		if err := rows.Scan(&m.RoomID, &m.UserID, &m.Role, &m.Joined); err != nil {
			return nil, err
		}
		res = append(res, m)
	}
	return res, rows.Err()
}

func (s *Store) IsMember(ctx context.Context, roomID, userID string) (bool, string, error) {
	if s.mem != nil {
		return s.mem.isMember(roomID, userID)
	}
	row := s.DB.QueryRowContext(ctx, `SELECT role FROM room_members WHERE room_id=? AND user_id=?`, roomID, userID)
	var role string
	err := row.Scan(&role)
	if err != nil {
		if err == sql.ErrNoRows {
			return false, "", nil
		}
		return false, "", err
	}
	return true, role, nil
}
