// Package store owns PostQlite's SQLite database: connection setup,
// schema migrations, and persistence for posts and settings.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"postqlite/internal/secrets"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("not found")

// timeLayout is the single canonical timestamp format stored in the
// database: UTC, fixed width, so lexicographic order equals time order.
const timeLayout = "2006-01-02T15:04:05.000Z"

// Store wraps the database handle and the secret box.
type Store struct {
	db  *sql.DB
	box *secrets.Box
	now func() time.Time
}

// Open opens (creating if needed) the SQLite database at path and applies
// pending migrations.
func Open(ctx context.Context, path string, box *secrets.Box) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(1)")
	// BEGIN IMMEDIATE takes the write lock up front, avoiding lock-upgrade
	// deadlocks between concurrent read-then-write transactions.
	q.Set("_txlock", "immediate")
	dsn := "file:" + path + "?" + q.Encode()

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect database: %w", err)
	}
	s := &Store{db: db, box: box, now: time.Now}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks database connectivity.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// IsBusy reports whether err is SQLite's busy/locked condition, which
// persisted past the busy timeout.
func IsBusy(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return true
		}
	}
	return false
}

func (s *Store) timestamp() string { return s.now().UTC().Format(timeLayout) }

// migrations are append-only: never edit a shipped entry, add a new one.
// Status and platform are deliberately not CHECK-constrained so that future
// values (e.g. "published", "failed", new networks) need no table rebuild.
var migrations = []string{
	// 1: initial schema
	`CREATE TABLE posts (
		id           TEXT PRIMARY KEY,
		title        TEXT NOT NULL DEFAULT '',
		body         TEXT NOT NULL,
		platform     TEXT NOT NULL DEFAULT 'other',
		tags_json    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags_json)),
		scheduled_at TEXT,
		status       TEXT NOT NULL DEFAULT 'draft',
		copied_at    TEXT,
		created_at   TEXT NOT NULL,
		updated_at   TEXT NOT NULL
	);
	CREATE INDEX idx_posts_status ON posts(status);
	CREATE INDEX idx_posts_scheduled_at ON posts(scheduled_at);
	CREATE INDEX idx_posts_platform ON posts(platform);
	CREATE TABLE settings (
		key             TEXT PRIMARY KEY,
		value_encrypted TEXT NOT NULL,
		is_secret       INTEGER NOT NULL DEFAULT 0 CHECK (is_secret IN (0, 1)),
		updated_at      TEXT NOT NULL
	);`,
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	var current int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if current > len(migrations) {
		return fmt.Errorf("database schema version %d is newer than this binary supports (%d)", current, len(migrations))
	}
	for i := current; i < len(migrations); i++ {
		version := i + 1
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", version, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, s.timestamp()); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %d: %w", version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", version, err)
		}
	}
	return nil
}
