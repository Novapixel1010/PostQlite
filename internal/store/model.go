package store

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Post statuses.
const (
	StatusDraft     = "draft"
	StatusScheduled = "scheduled"
	StatusCopied    = "copied"
	StatusArchived  = "archived"
)

// Statuses lists every valid post status.
var Statuses = []string{StatusDraft, StatusScheduled, StatusCopied, StatusArchived}

// Platforms lists the target platforms a post may be planned for.
var Platforms = []string{"x", "linkedin", "threads", "bluesky", "mastodon", "instagram", "facebook", "tiktok", "other"}

const (
	maxTitleLen = 200
	maxBodyLen  = 20000
	maxTags     = 30
	maxTagLen   = 64
)

// Post is a planned social media post.
type Post struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Body        string   `json:"body"`
	Platform    string   `json:"platform"`
	Tags        []string `json:"tags"`
	ScheduledAt *string  `json:"scheduled_at"`
	Status      string   `json:"status"`
	CopiedAt    *string  `json:"copied_at"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// ValidationError describes a client input problem.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return e.Field + ": " + e.Message
}

func invalid(field, format string, args ...any) error {
	return &ValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// ValidStatus reports whether s is a known status.
func ValidStatus(s string) bool { return contains(Statuses, s) }

// ValidPlatform reports whether p is a known platform.
func ValidPlatform(p string) bool { return contains(Platforms, p) }

// NormalizeTag maps a user-entered tag to its stored form: trimmed, leading
// '#' removed, lowercased, inner whitespace removed. "#GoLang" -> "golang".
// It returns "" for tags that are empty after normalization.
func NormalizeTag(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	t = strings.TrimLeft(t, "#")
	t = strings.ToLower(t)
	t = strings.Join(strings.Fields(t), "")
	if t == "" {
		return "", nil
	}
	for _, r := range t {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return "", invalid("tags", "tag %q may only contain letters, numbers and underscores", raw)
		}
	}
	if len([]rune(t)) > maxTagLen {
		return "", invalid("tags", "tag %q is longer than %d characters", raw, maxTagLen)
	}
	return t, nil
}

// NormalizeTags normalizes, deduplicates (keeping first occurrence order)
// and validates a tag list. The result is never nil.
func NormalizeTags(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, r := range raw {
		t, err := NormalizeTag(r)
		if err != nil {
			return nil, err
		}
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	if len(out) > maxTags {
		return nil, invalid("tags", "at most %d tags are allowed", maxTags)
	}
	return out, nil
}

// ParseTimestamp parses an ISO-8601 / RFC 3339 timestamp (with an explicit
// offset or Z) and returns it in the canonical stored form.
func ParseTimestamp(field, v string) (string, error) {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(v))
	if err != nil {
		return "", invalid(field, "must be an ISO-8601 timestamp with timezone, e.g. 2026-01-31T09:30:00Z")
	}
	return t.UTC().Format(timeLayout), nil
}

// ParseRangeBound parses a filter bound. Full timestamps are used as-is; a
// bare date (YYYY-MM-DD) means the start of that UTC day for "from" and the
// end of that UTC day (inclusive) for "to".
func ParseRangeBound(field, v string, isUpper bool) (string, error) {
	v = strings.TrimSpace(v)
	if d, err := time.Parse("2006-01-02", v); err == nil {
		if isUpper {
			d = d.Add(24*time.Hour - time.Millisecond)
		}
		return d.UTC().Format(timeLayout), nil
	}
	return ParseTimestamp(field, v)
}

var hashtagRe = regexp.MustCompile(`#([\p{L}\p{N}_]+)`)

// FormatCopyText renders the clipboard text for a post: the body followed by
// a blank line and its hashtags. Tags already present as hashtags in the
// body are not repeated.
func FormatCopyText(body string, tags []string) string {
	body = strings.TrimRightFunc(body, unicode.IsSpace)
	present := map[string]bool{}
	for _, m := range hashtagRe.FindAllStringSubmatch(body, -1) {
		present[strings.ToLower(m[1])] = true
	}
	var hashtags []string
	for _, t := range tags {
		if !present[t] {
			hashtags = append(hashtags, "#"+t)
		}
	}
	if len(hashtags) == 0 {
		return body
	}
	return body + "\n\n" + strings.Join(hashtags, " ")
}

// validate checks a fully-assembled post before it is written.
func validate(p *Post) error {
	p.Title = strings.TrimSpace(p.Title)
	if strings.TrimSpace(p.Body) == "" {
		return invalid("body", "is required")
	}
	if len([]rune(p.Title)) > maxTitleLen {
		return invalid("title", "must be at most %d characters", maxTitleLen)
	}
	if len([]rune(p.Body)) > maxBodyLen {
		return invalid("body", "must be at most %d characters", maxBodyLen)
	}
	if !ValidPlatform(p.Platform) {
		return invalid("platform", "must be one of %s", strings.Join(Platforms, ", "))
	}
	if !ValidStatus(p.Status) {
		return invalid("status", "must be one of %s", strings.Join(Statuses, ", "))
	}
	if p.Status == StatusScheduled && p.ScheduledAt == nil {
		return invalid("scheduled_at", "is required when status is scheduled")
	}
	return nil
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// TagCount is a tag with the number of posts using it.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

func sortTagCounts(tc []TagCount) {
	sort.Slice(tc, func(i, j int) bool {
		if tc[i].Count != tc[j].Count {
			return tc[i].Count > tc[j].Count
		}
		return tc[i].Tag < tc[j].Tag
	})
}
