package history

import "context"

// Phone settings (docs/notes/gateway.md, "Phone settings"): a phone's own
// value of a setting, or under DefaultDevice the default every phone
// without one of its own follows. The gateway gives keys and values their
// meaning; a missing default is the gateway's built-in one.

// DefaultDevice is the device id the defaults are saved under.
const DefaultDevice = ""

// SetPhoneSetting saves a phone's value of a setting, or the default under
// DefaultDevice; an empty value deletes it.
func (s *Store) SetPhoneSetting(ctx context.Context, deviceID, key, value string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if value == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM phone_settings WHERE device_id = ? AND key = ?`, deviceID, key)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO phone_settings (device_id, key, value) VALUES (?, ?, ?)
		ON CONFLICT(device_id, key) DO UPDATE SET value=excluded.value`, deviceID, key, value)
	return err
}

// PhoneSettings returns the saved values by device id (DefaultDevice for
// the defaults), then key.
func (s *Store) PhoneSettings(ctx context.Context) (map[string]map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `SELECT device_id, key, value FROM phone_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]string{}
	for rows.Next() {
		var id, key, value string
		if err := rows.Scan(&id, &key, &value); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]string{}
		}
		out[id][key] = value
	}
	return out, rows.Err()
}
