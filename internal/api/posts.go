package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"postqlite/internal/store"
)

type createPostRequest struct {
	Title       string   `json:"title"`
	Body        string   `json:"body"`
	Platform    string   `json:"platform"`
	Tags        []string `json:"tags"`
	ScheduledAt *string  `json:"scheduled_at"`
	Status      string   `json:"status"`
}

// parseScheduledAt treats null and "" as unscheduled.
func parseScheduledAt(v *string) (*string, error) {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil, nil
	}
	ts, err := store.ParseTimestamp("scheduled_at", *v)
	if err != nil {
		return nil, err
	}
	return &ts, nil
}

func (s *Server) listPosts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var f store.PostFilter
	var err error
	if v := q.Get("tag"); v != "" {
		if f.Tag, err = store.NormalizeTag(v); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if v := strings.TrimSpace(q.Get("platform")); v != "" {
		if !store.ValidPlatform(v) {
			s.fail(w, r, badRequest("invalid_filter", "unknown platform %q", v))
			return
		}
		f.Platform = v
	}
	if v := q.Get("status"); v != "" {
		for _, st := range strings.Split(v, ",") {
			st = strings.TrimSpace(st)
			if !store.ValidStatus(st) {
				s.fail(w, r, badRequest("invalid_filter", "unknown status %q", st))
				return
			}
			f.Statuses = append(f.Statuses, st)
		}
	}
	if v := q.Get("from"); v != "" {
		if f.From, err = store.ParseRangeBound("from", v, false); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if v := q.Get("to"); v != "" {
		if f.To, err = store.ParseRangeBound("to", v, true); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	posts, err := s.store.ListPosts(r.Context(), f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"posts": posts, "count": len(posts)})
}

func (s *Server) getPost(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetPost(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) createPost(w http.ResponseWriter, r *http.Request) {
	var req createPostRequest
	if err := decodeJSON(w, r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	scheduledAt, err := parseScheduledAt(req.ScheduledAt)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := s.store.CreatePost(r.Context(), store.PostInput{
		Title:       req.Title,
		Body:        req.Body,
		Platform:    strings.TrimSpace(req.Platform),
		Tags:        req.Tags,
		ScheduledAt: scheduledAt,
		Status:      strings.TrimSpace(req.Status),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/posts/"+p.ID)
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) updatePost(w http.ResponseWriter, r *http.Request) {
	var raw map[string]json.RawMessage
	if err := decodeJSON(w, r, &raw); err != nil {
		s.fail(w, r, err)
		return
	}
	if raw == nil {
		s.fail(w, r, badRequest("malformed_json", "request body must be a JSON object"))
		return
	}
	var patch store.PostPatch
	str := func(field string, msg json.RawMessage) (*string, error) {
		var v *string
		if err := json.Unmarshal(msg, &v); err != nil || v == nil {
			return nil, badRequest("malformed_json", "field %q must be a string", field)
		}
		return v, nil
	}
	for field, msg := range raw {
		var err error
		switch field {
		case "title":
			patch.Title, err = str(field, msg)
		case "body":
			patch.Body, err = str(field, msg)
		case "platform":
			patch.Platform, err = str(field, msg)
		case "status":
			patch.Status, err = str(field, msg)
		case "tags":
			var tags []string
			if json.Unmarshal(msg, &tags) != nil {
				err = badRequest("malformed_json", `field "tags" must be an array of strings`)
			} else {
				if tags == nil {
					tags = []string{}
				}
				patch.Tags = &tags
			}
		case "scheduled_at":
			var v *string
			if json.Unmarshal(msg, &v) != nil {
				err = badRequest("malformed_json", `field "scheduled_at" must be a string or null`)
			} else {
				patch.ScheduledAtSet = true
				patch.ScheduledAt, err = parseScheduledAt(v)
			}
		default:
			err = badRequest("malformed_json", "unknown field %q", field)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	p, err := s.store.UpdatePost(r.Context(), r.PathValue("id"), patch)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) deletePost(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeletePost(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) copyPost(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.MarkCopied(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"text": store.FormatCopyText(p.Body, p.Tags),
		"post": p,
	})
}

func (s *Server) listTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.store.ListTags(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags})
}
