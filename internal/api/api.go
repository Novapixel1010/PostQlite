// Package api implements PostQlite's REST JSON API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"postqlite/internal/store"
)

const maxRequestBody = 1 << 20 // 1 MiB

// Server holds API dependencies.
type Server struct {
	store   *store.Store
	log     *slog.Logger
	version string
}

// New builds the API server.
func New(st *store.Store, log *slog.Logger, version string) *Server {
	return &Server{store: st, log: log, version: version}
}

// Register mounts all API routes on mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/meta", s.meta)

	mux.HandleFunc("GET /api/posts", s.listPosts)
	mux.HandleFunc("POST /api/posts", s.createPost)
	mux.HandleFunc("GET /api/posts/{id}", s.getPost)
	mux.HandleFunc("PATCH /api/posts/{id}", s.updatePost)
	mux.HandleFunc("DELETE /api/posts/{id}", s.deletePost)
	mux.HandleFunc("POST /api/posts/{id}/copy", s.copyPost)
	mux.HandleFunc("GET /api/tags", s.listTags)

	mux.HandleFunc("GET /api/settings", s.listSettings)
	mux.HandleFunc("PUT /api/settings", s.saveSettings)

	// Anything else under /api is a JSON 404 rather than the SPA shell.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such API endpoint", "")
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error", "database": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "ok", "version": s.version})
}

func (s *Server) meta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"platforms": store.Platforms,
		"statuses":  store.Statuses,
		"version":   s.version,
	})
}

// --- response helpers ---

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v != nil {
		json.NewEncoder(w).Encode(v)
	}
}

func writeError(w http.ResponseWriter, status int, code, message, field string) {
	writeJSON(w, status, map[string]errorBody{"error": {Code: code, Message: message, Field: field}})
}

// fail maps a store/decoding error onto an HTTP response.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ve *store.ValidationError
	var re *requestError
	switch {
	case errors.As(err, &re):
		writeError(w, re.status, re.code, re.message, "")
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, "validation_error", ve.Error(), ve.Field)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "record not found", "")
	case store.IsBusy(err):
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusServiceUnavailable, "database_busy", "the database is busy; please retry", "")
	case errors.Is(err, context.Canceled):
		// Client went away; nothing useful to send.
	default:
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred", "")
	}
}

type requestError struct {
	status  int
	code    string
	message string
}

func (e *requestError) Error() string { return e.message }

func badRequest(code, format string, args ...any) error {
	return &requestError{status: http.StatusBadRequest, code: code, message: fmt.Sprintf(format, args...)}
}

// decodeJSON strictly decodes a single JSON object from the request body.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		return &requestError{status: http.StatusUnsupportedMediaType, code: "unsupported_media_type", message: "Content-Type must be application/json"}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		var maxErr *http.MaxBytesError
		switch {
		case errors.Is(err, io.EOF):
			return badRequest("malformed_json", "request body is empty")
		case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
			return badRequest("malformed_json", "request body is not valid JSON")
		case errors.As(err, &typeErr):
			if typeErr.Field != "" {
				return badRequest("malformed_json", "field %q has the wrong type", typeErr.Field)
			}
			return badRequest("malformed_json", "request body must be a JSON object")
		case errors.As(err, &maxErr):
			return &requestError{status: http.StatusRequestEntityTooLarge, code: "too_large", message: "request body is too large"}
		case strings.HasPrefix(err.Error(), "json: unknown field"):
			return badRequest("malformed_json", "%s", strings.TrimPrefix(err.Error(), "json: "))
		default:
			return badRequest("malformed_json", "request body is not valid JSON")
		}
	}
	if dec.More() {
		return badRequest("malformed_json", "request body must contain a single JSON object")
	}
	return nil
}
