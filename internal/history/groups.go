package history

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Device groups and tags (docs/notes/fleet-tasks.md, D6). A group is a
// named set of phones a task can target; groups may overlap. A tag only
// filters the phone wall. Removing a phone (SetDeviceRemoved) deletes its
// memberships and tags.

// Limits of groups and tags.
const (
	MaxGroups    = 100
	MaxGroupName = 40 // characters
	MaxTags      = 20 // per phone
	MaxTag       = 24 // characters
)

// Errors of groups and tags.
var (
	ErrGroupName     = errors.New("a group's name has 1 to 40 characters")
	ErrGroupTaken    = errors.New("another group has this name")
	ErrTooManyGroups = errors.New("Automan keeps at most 100 groups")
	ErrUnknownGroup  = errors.New("unknown group")
	ErrTag           = errors.New("a tag has 1 to 24 characters")
	ErrTooManyTags   = errors.New("a phone has at most 20 tags")
)

// Group is a named set of phones.
type Group struct {
	ID, Name string
	Created  time.Time
	Members  []string // device ids, sorted
}

// Groups returns every group with its members, by name.
func (s *Store) Groups(ctx context.Context) ([]Group, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, created FROM device_groups ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	var out []Group
	for rows.Next() {
		var g Group
		var created int64
		if err := rows.Scan(&g.ID, &g.Name, &created); err != nil {
			rows.Close()
			return nil, err
		}
		g.Created = fromMS(created)
		out = append(out, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Members, err = s.strings(ctx, `SELECT device_id FROM device_group_members WHERE group_id = ? ORDER BY device_id`, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SaveGroup creates a group named name when id is "", and renames group id
// otherwise. It returns the group as saved.
func (s *Store) SaveGroup(ctx context.Context, id, name string) (Group, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxGroupName {
		return Group{}, ErrGroupName
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Group{}, err
	}
	defer tx.Rollback()
	var taken int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM device_groups WHERE name = ? COLLATE NOCASE AND id != ?`, name, id).Scan(&taken); err != nil {
		return Group{}, err
	}
	if taken > 0 {
		return Group{}, ErrGroupTaken
	}
	g := Group{ID: id, Name: name}
	if id == "" {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM device_groups`).Scan(&n); err != nil {
			return Group{}, err
		}
		if n >= MaxGroups {
			return Group{}, ErrTooManyGroups
		}
		g.ID, g.Created = NewID("g_"), time.Now()
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_groups (id, name, created) VALUES (?, ?, ?)`, g.ID, name, ms(g.Created)); err != nil {
			return Group{}, err
		}
	} else {
		var created int64
		if err := tx.QueryRowContext(ctx, `SELECT created FROM device_groups WHERE id = ?`, id).Scan(&created); errors.Is(err, sql.ErrNoRows) {
			return Group{}, ErrUnknownGroup
		} else if err != nil {
			return Group{}, err
		}
		g.Created = fromMS(created)
		if _, err := tx.ExecContext(ctx, `UPDATE device_groups SET name = ? WHERE id = ?`, name, id); err != nil {
			return Group{}, err
		}
		if g.Members, err = txStrings(ctx, tx, `SELECT device_id FROM device_group_members WHERE group_id = ? ORDER BY device_id`, id); err != nil {
			return Group{}, err
		}
	}
	return g, tx.Commit()
}

// DeleteGroup deletes a group; its phones stay.
func (s *Store) DeleteGroup(ctx context.Context, id string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM device_groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUnknownGroup
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_group_members WHERE group_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// AddMembers adds phones to a group; those in it already stay.
func (s *Store) AddMembers(ctx context.Context, id string, devices []string) error {
	return s.members(ctx, id, devices, `INSERT OR IGNORE INTO device_group_members (group_id, device_id) VALUES (?, ?)`)
}

// RemoveMembers takes phones out of a group.
func (s *Store) RemoveMembers(ctx context.Context, id string, devices []string) error {
	return s.members(ctx, id, devices, `DELETE FROM device_group_members WHERE group_id = ? AND device_id = ?`)
}

func (s *Store) members(ctx context.Context, id string, devices []string, q string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM device_groups WHERE id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrUnknownGroup
	}
	for _, d := range devices {
		if d == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, q, id, d); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Tags returns the tags of every phone that has some, by device id, each
// phone's sorted.
func (s *Store) Tags(ctx context.Context) (map[string][]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `SELECT device_id, tag FROM device_tags ORDER BY device_id, tag COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var d, tag string
		if err := rows.Scan(&d, &tag); err != nil {
			return nil, err
		}
		out[d] = append(out[d], tag)
	}
	return out, rows.Err()
}

// SetTags replaces a phone's tags. Tags are trimmed, and one that differs
// from another only in case counts once.
func (s *Store) SetTags(ctx context.Context, deviceID string, tags []string) error {
	var keep []string
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if n := utf8.RuneCountInString(t); n < 1 || n > MaxTag {
			return ErrTag
		}
		if !slices.ContainsFunc(keep, func(k string) bool { return strings.EqualFold(k, t) }) {
			keep = append(keep, t)
		}
	}
	if len(keep) > MaxTags {
		return ErrTooManyTags
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_tags WHERE device_id = ?`, deviceID); err != nil {
		return err
	}
	for _, t := range keep {
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_tags (device_id, tag) VALUES (?, ?)`, deviceID, t); err != nil {
			return err
		}
	}
	return tx.Commit()
}
