package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// PostInput holds the fields for creating a post.
type PostInput struct {
	Title       string
	Body        string
	Platform    string
	Tags        []string
	ScheduledAt *string // canonical timestamp or nil
	Status      string  // empty means derive from ScheduledAt
}

// PostPatch holds a partial update. Nil pointers leave a field unchanged;
// ScheduledAtSet distinguishes "set to null" from "not provided".
type PostPatch struct {
	Title          *string
	Body           *string
	Platform       *string
	Tags           *[]string
	ScheduledAt    *string
	ScheduledAtSet bool
	Status         *string
}

// PostFilter narrows ListPosts. Empty fields are ignored; From/To are
// canonical timestamps compared against scheduled_at (inclusive).
type PostFilter struct {
	Tag      string
	Platform string
	Statuses []string
	From     string
	To       string
}

const postColumns = `id, title, body, platform, tags_json, scheduled_at, status, copied_at, created_at, updated_at`

type scanner interface{ Scan(dest ...any) error }

func scanPost(row scanner) (*Post, error) {
	var p Post
	var tagsJSON string
	var scheduledAt, copiedAt sql.NullString
	if err := row.Scan(&p.ID, &p.Title, &p.Body, &p.Platform, &tagsJSON, &scheduledAt, &p.Status, &copiedAt, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(tagsJSON), &p.Tags); err != nil {
		return nil, fmt.Errorf("decode tags for post %s: %w", p.ID, err)
	}
	if p.Tags == nil {
		p.Tags = []string{}
	}
	if scheduledAt.Valid {
		p.ScheduledAt = &scheduledAt.String
	}
	if copiedAt.Valid {
		p.CopiedAt = &copiedAt.String
	}
	return &p, nil
}

// ListPosts returns posts matching the filter, scheduled posts first in
// chronological order, then unscheduled posts newest first.
func (s *Store) ListPosts(ctx context.Context, f PostFilter) ([]*Post, error) {
	var where []string
	var args []any
	if f.Tag != "" {
		where = append(where, `EXISTS (SELECT 1 FROM json_each(posts.tags_json) WHERE json_each.value = ?)`)
		args = append(args, f.Tag)
	}
	if f.Platform != "" {
		where = append(where, `platform = ?`)
		args = append(args, f.Platform)
	}
	if len(f.Statuses) > 0 {
		where = append(where, `status IN (?`+strings.Repeat(`, ?`, len(f.Statuses)-1)+`)`)
		for _, st := range f.Statuses {
			args = append(args, st)
		}
	}
	if f.From != "" {
		where = append(where, `scheduled_at >= ?`)
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, `scheduled_at <= ?`)
		args = append(args, f.To)
	}
	q := `SELECT ` + postColumns + ` FROM posts`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, ` AND `)
	}
	q += ` ORDER BY scheduled_at IS NULL, scheduled_at ASC, created_at DESC, rowid DESC`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	posts := []*Post{}
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}

// GetPost returns a single post or ErrNotFound.
func (s *Store) GetPost(ctx context.Context, id string) (*Post, error) {
	return getPost(ctx, s.db, id)
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func getPost(ctx context.Context, q querier, id string) (*Post, error) {
	p, err := scanPost(q.QueryRowContext(ctx, `SELECT `+postColumns+` FROM posts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// CreatePost validates and inserts a new post.
func (s *Store) CreatePost(ctx context.Context, in PostInput) (*Post, error) {
	tags, err := NormalizeTags(in.Tags)
	if err != nil {
		return nil, err
	}
	now := s.timestamp()
	p := &Post{
		ID:          newID(),
		Title:       in.Title,
		Body:        in.Body,
		Platform:    in.Platform,
		Tags:        tags,
		ScheduledAt: in.ScheduledAt,
		Status:      in.Status,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if p.Platform == "" {
		p.Platform = "other"
	}
	if p.Status == "" {
		p.Status = StatusDraft
		if p.ScheduledAt != nil {
			p.Status = StatusScheduled
		}
	}
	if p.Status == StatusCopied {
		p.CopiedAt = &now
	}
	if err := validate(p); err != nil {
		return nil, err
	}
	if err := writePost(ctx, s.db, p, true); err != nil {
		return nil, err
	}
	return p, nil
}

func writePost(ctx context.Context, q querier, p *Post, insert bool) error {
	tagsJSON, err := json.Marshal(p.Tags)
	if err != nil {
		return err
	}
	if insert {
		_, err = q.ExecContext(ctx, `INSERT INTO posts (`+postColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.Title, p.Body, p.Platform, string(tagsJSON), p.ScheduledAt, p.Status, p.CopiedAt, p.CreatedAt, p.UpdatedAt)
		return err
	}
	_, err = q.ExecContext(ctx, `UPDATE posts SET title = ?, body = ?, platform = ?, tags_json = ?, scheduled_at = ?, status = ?, copied_at = ?, updated_at = ? WHERE id = ?`,
		p.Title, p.Body, p.Platform, string(tagsJSON), p.ScheduledAt, p.Status, p.CopiedAt, p.UpdatedAt, p.ID)
	return err
}

// UpdatePost applies a partial update. When the patch changes scheduled_at
// without naming a status, a draft becomes scheduled (date added) and a
// scheduled post reverts to draft (date removed).
func (s *Store) UpdatePost(ctx context.Context, id string, patch PostPatch) (*Post, error) {
	var result *Post
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		p, err := getPost(ctx, tx, id)
		if err != nil {
			return err
		}
		if patch.Title != nil {
			p.Title = *patch.Title
		}
		if patch.Body != nil {
			p.Body = *patch.Body
		}
		if patch.Platform != nil {
			p.Platform = *patch.Platform
		}
		if patch.Tags != nil {
			tags, err := NormalizeTags(*patch.Tags)
			if err != nil {
				return err
			}
			p.Tags = tags
		}
		if patch.ScheduledAtSet {
			p.ScheduledAt = patch.ScheduledAt
			if patch.Status == nil {
				if p.ScheduledAt == nil && p.Status == StatusScheduled {
					p.Status = StatusDraft
				} else if p.ScheduledAt != nil && p.Status == StatusDraft {
					p.Status = StatusScheduled
				}
			}
		}
		now := s.timestamp()
		if patch.Status != nil {
			if *patch.Status == StatusCopied && p.Status != StatusCopied {
				p.CopiedAt = &now
			}
			p.Status = *patch.Status
		}
		p.UpdatedAt = now
		if err := validate(p); err != nil {
			return err
		}
		if err := writePost(ctx, tx, p, false); err != nil {
			return err
		}
		result = p
		return nil
	})
	return result, err
}

// MarkCopied transitions a post to "copied", stamping copied_at and leaving
// scheduled_at and the rest of its history untouched.
func (s *Store) MarkCopied(ctx context.Context, id string) (*Post, error) {
	var result *Post
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		p, err := getPost(ctx, tx, id)
		if err != nil {
			return err
		}
		now := s.timestamp()
		p.Status = StatusCopied
		p.CopiedAt = &now
		p.UpdatedAt = now
		if err := writePost(ctx, tx, p, false); err != nil {
			return err
		}
		result = p
		return nil
	})
	return result, err
}

// DeletePost removes a post or returns ErrNotFound.
func (s *Store) DeletePost(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListTags returns every tag in use with its post count, most used first.
func (s *Store) ListTags(ctx context.Context) ([]TagCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT json_each.value, COUNT(*) FROM posts, json_each(posts.tags_json) GROUP BY json_each.value`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TagCount{}
	for rows.Next() {
		var tc TagCount
		if err := rows.Scan(&tc.Tag, &tc.Count); err != nil {
			return nil, err
		}
		out = append(out, tc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortTagCounts(out)
	return out, nil
}

func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}
