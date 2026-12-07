package api

import (
	"net/http"
	"strings"

	"postqlite/internal/store"
)

type settingWrite struct {
	Key      string  `json:"key"`
	Value    *string `json:"value"`
	IsSecret bool    `json:"is_secret"`
	Delete   bool    `json:"delete"`
}

type saveSettingsRequest struct {
	Settings []settingWrite `json:"settings"`
}

func (s *Server) listSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.ListSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": settings})
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	var req saveSettingsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(req.Settings) == 0 {
		s.fail(w, r, badRequest("validation_error", `"settings" must contain at least one entry`))
		return
	}
	writes := make([]store.SettingWrite, 0, len(req.Settings))
	for _, sw := range req.Settings {
		key := strings.TrimSpace(sw.Key)
		if !sw.Delete && sw.Value == nil {
			s.fail(w, r, badRequest("validation_error", "setting %q needs a value (or delete: true)", key))
			return
		}
		value := ""
		if sw.Value != nil {
			value = *sw.Value
			if sw.IsSecret {
				// Pasted keys commonly carry stray whitespace/newlines.
				value = strings.TrimSpace(value)
			}
		}
		writes = append(writes, store.SettingWrite{Key: key, Value: value, IsSecret: sw.IsSecret, Delete: sw.Delete})
	}
	if err := s.store.SaveSettings(r.Context(), writes); err != nil {
		s.fail(w, r, err)
		return
	}
	s.listSettings(w, r)
}
