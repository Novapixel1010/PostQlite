package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"

	"postqlite/internal/secrets"
)

const maxSettingValueLen = 16 * 1024

var settingKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,127}$`)

// Setting is the client-facing view of a setting. Secret values are always
// masked; the plaintext never leaves the store through this type.
type Setting struct {
	Key          string `json:"key"`
	Value        string `json:"value"`
	IsSecret     bool   `json:"is_secret"`
	IsConfigured bool   `json:"is_configured"`
	Error        string `json:"error,omitempty"`
	UpdatedAt    string `json:"updated_at"`
}

// SettingWrite is one upsert or delete in a settings batch.
type SettingWrite struct {
	Key      string
	Value    string
	IsSecret bool
	Delete   bool
}

// ListSettings returns all settings with secret values masked.
func (s *Store) ListSettings(ctx context.Context) ([]Setting, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value_encrypted, is_secret, updated_at FROM settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Setting{}
	for rows.Next() {
		var st Setting
		var stored string
		if err := rows.Scan(&st.Key, &stored, &st.IsSecret, &st.UpdatedAt); err != nil {
			return nil, err
		}
		if st.IsSecret {
			st.IsConfigured = true
			plain, err := s.box.Decrypt(stored, st.Key)
			if err != nil {
				st.Value = secrets.Mask("")
				st.Error = "stored value cannot be decrypted with the current master key; save it again"
			} else {
				st.Value = secrets.Mask(plain)
			}
		} else {
			st.Value = stored
			st.IsConfigured = stored != ""
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// SaveSettings applies a batch of upserts and deletes atomically. Secret
// values are encrypted with AES-256-GCM before they touch the database.
func (s *Store) SaveSettings(ctx context.Context, writes []SettingWrite) error {
	for _, w := range writes {
		if !settingKeyRe.MatchString(w.Key) {
			return invalid("key", "%q must be 1-128 lowercase letters, digits, '.', '_' or '-'", w.Key)
		}
		if w.Delete {
			continue
		}
		if len(w.Value) > maxSettingValueLen {
			return invalid("value", "value for %q exceeds %d bytes", w.Key, maxSettingValueLen)
		}
		if w.IsSecret && w.Value == "" {
			return invalid("value", "secret %q needs a value; send delete: true to remove it", w.Key)
		}
	}
	now := s.timestamp()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, w := range writes {
			if w.Delete {
				if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, w.Key); err != nil {
					return err
				}
				continue
			}
			stored := w.Value
			if w.IsSecret {
				enc, err := s.box.Encrypt(w.Value, w.Key)
				if err != nil {
					return err
				}
				stored = enc
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value_encrypted, is_secret, updated_at) VALUES (?, ?, ?, ?)
				ON CONFLICT(key) DO UPDATE SET value_encrypted = excluded.value_encrypted, is_secret = excluded.is_secret, updated_at = excluded.updated_at`,
				w.Key, stored, w.IsSecret, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetSetting returns a setting's plaintext value (decrypting secrets) for
// server-side use, such as future platform publishers. Never expose its
// result through the API.
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var stored string
	var isSecret bool
	err := s.db.QueryRowContext(ctx, `SELECT value_encrypted, is_secret FROM settings WHERE key = ?`, key).Scan(&stored, &isSecret)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !isSecret {
		return stored, nil
	}
	return s.box.Decrypt(stored, key)
}
