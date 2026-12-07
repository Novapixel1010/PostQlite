package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"postqlite/internal/secrets"
	"postqlite/internal/store"
)

type testEnv struct {
	t     *testing.T
	srv   *httptest.Server
	store *store.Store
	dir   string
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	box, _ := secrets.NewBox(key)
	st, err := store.Open(context.Background(), filepath.Join(dir, "postqlite.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), "test").Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(func() { srv.Close(); st.Close() })
	return &testEnv{t: t, srv: srv, store: st, dir: dir}
}

func (e *testEnv) do(method, path, body string) (int, map[string]any) {
	e.t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rdr)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			e.t.Fatalf("%s %s: non-JSON response %q", method, path, raw)
		}
	}
	return resp.StatusCode, out
}

func (e *testEnv) create(body string) map[string]any {
	e.t.Helper()
	code, p := e.do("POST", "/api/posts", body)
	if code != http.StatusCreated {
		e.t.Fatalf("create: %d %v", code, p)
	}
	return p
}

func errCode(m map[string]any) string {
	if e, ok := m["error"].(map[string]any); ok {
		s, _ := e["code"].(string)
		return s
	}
	return ""
}

func postIDs(m map[string]any) []string {
	var ids []string
	for _, p := range m["posts"].([]any) {
		ids = append(ids, p.(map[string]any)["title"].(string))
	}
	return ids
}

func TestHealth(t *testing.T) {
	e := newEnv(t)
	code, body := e.do("GET", "/api/health", "")
	if code != 200 || body["status"] != "ok" {
		t.Fatalf("%d %v", code, body)
	}
}

func TestPostCRUDAndValidation(t *testing.T) {
	e := newEnv(t)

	// Empty body rejected.
	code, body := e.do("POST", "/api/posts", `{"body":"   "}`)
	if code != 400 || errCode(body) != "validation_error" || body["error"].(map[string]any)["field"] != "body" {
		t.Fatalf("empty body: %d %v", code, body)
	}
	// Malformed JSON.
	if code, body = e.do("POST", "/api/posts", `{"body": "x"`); code != 400 || errCode(body) != "malformed_json" {
		t.Fatalf("malformed: %d %v", code, body)
	}
	// Unknown field.
	if code, body = e.do("POST", "/api/posts", `{"body":"x","nope":1}`); code != 400 {
		t.Fatalf("unknown field: %d %v", code, body)
	}
	// Bad status, platform, timestamp.
	for _, bad := range []string{
		`{"body":"x","status":"published"}`,
		`{"body":"x","platform":"myspace"}`,
		`{"body":"x","scheduled_at":"tomorrow"}`,
		`{"body":"x","scheduled_at":"2026-01-01T10:00:00"}`,
		`{"body":"x","status":"scheduled"}`,
		`{"body":"x","tags":["c++"]}`,
	} {
		if code, body = e.do("POST", "/api/posts", bad); code != 400 || errCode(body) != "validation_error" {
			t.Fatalf("%s: %d %v", bad, code, body)
		}
	}

	// Unscheduled draft.
	p := e.create(`{"body":"Hello world","tags":["#GoLang"," golang ","SQLite","#"],"platform":"x"}`)
	if p["status"] != "draft" || p["scheduled_at"] != nil {
		t.Fatalf("draft: %v", p)
	}
	tags := p["tags"].([]any)
	if len(tags) != 2 || tags[0] != "golang" || tags[1] != "sqlite" {
		t.Fatalf("tags not normalized: %v", tags)
	}
	id := p["id"].(string)

	// Scheduled post (offset normalized to UTC); status derived.
	s := e.create(`{"body":"Later","scheduled_at":"2026-03-01T10:00:00+02:00"}`)
	if s["status"] != "scheduled" || s["scheduled_at"] != "2026-03-01T08:00:00.000Z" || s["platform"] != "other" {
		t.Fatalf("scheduled: %v", s)
	}

	// Get / patch / 404s.
	if code, _ = e.do("GET", "/api/posts/"+id, ""); code != 200 {
		t.Fatal(code)
	}
	if code, body = e.do("GET", "/api/posts/missing", ""); code != 404 || errCode(body) != "not_found" {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ = e.do("PATCH", "/api/posts/missing", `{"title":"x"}`); code != 404 {
		t.Fatal(code)
	}
	if code, _ = e.do("DELETE", "/api/posts/missing", ""); code != 404 {
		t.Fatal(code)
	}

	code, body = e.do("PATCH", "/api/posts/"+id, `{"title":"  Launch  ","scheduled_at":"2026-02-01T09:00:00Z"}`)
	if code != 200 || body["title"] != "Launch" || body["status"] != "scheduled" || body["body"] != "Hello world" {
		t.Fatalf("patch: %d %v", code, body)
	}
	// Clearing the date demotes scheduled -> draft.
	code, body = e.do("PATCH", "/api/posts/"+id, `{"scheduled_at":null}`)
	if code != 200 || body["status"] != "draft" || body["scheduled_at"] != nil {
		t.Fatalf("unschedule: %d %v", code, body)
	}
	if code, _ = e.do("PATCH", "/api/posts/"+id, `{"body":""}`); code != 400 {
		t.Fatalf("patch empty body: %d", code)
	}
	if code, _ = e.do("PATCH", "/api/posts/"+id, `{"body":null}`); code != 400 {
		t.Fatalf("patch null body: %d", code)
	}
	if code, _ = e.do("PATCH", "/api/posts/"+id, `{"status":"bogus"}`); code != 400 {
		t.Fatalf("patch bad status: %d", code)
	}
	if code, _ = e.do("PATCH", "/api/posts/"+id, `[1]`); code != 400 {
		t.Fatalf("patch array: %d", code)
	}

	if code, _ = e.do("DELETE", "/api/posts/"+id, ""); code != 204 {
		t.Fatal(code)
	}
	if code, _ = e.do("GET", "/api/posts/"+id, ""); code != 404 {
		t.Fatal(code)
	}
	if code, body = e.do("GET", "/api/nope", ""); code != 404 || errCode(body) != "not_found" {
		t.Fatalf("unknown route: %d %v", code, body)
	}
}

func TestListFilters(t *testing.T) {
	e := newEnv(t)
	e.create(`{"title":"a","body":"a","platform":"x","tags":["go"],"scheduled_at":"2026-01-10T12:00:00Z"}`)
	e.create(`{"title":"b","body":"b","platform":"linkedin","tags":["Go","career"],"scheduled_at":"2026-01-05T08:00:00Z"}`)
	e.create(`{"title":"c","body":"c","platform":"x","tags":["career"],"scheduled_at":"2026-01-31T23:30:00Z"}`)
	e.create(`{"title":"d","body":"d","platform":"bluesky"}`)
	arch := e.create(`{"title":"e","body":"e","platform":"x","status":"archived"}`)
	_ = arch

	cases := map[string]string{
		"":                               "b,a,c,e,d",
		"?tag=%23GO":                     "b,a",
		"?tag=career&platform=x":         "c",
		"?platform=bluesky":              "d",
		"?status=scheduled":              "b,a,c",
		"?status=draft,archived":         "e,d",
		"?from=2026-01-06":               "a,c",
		"?to=2026-01-10":                 "b,a",
		"?from=2026-01-06&to=2026-01-31": "a,c",
		"?from=2026-01-10T12:00:00Z&to=2026-01-10T12:00:00Z": "a",
	}
	for q, want := range cases {
		code, body := e.do("GET", "/api/posts"+q, "")
		if code != 200 {
			t.Fatalf("%s: %d %v", q, code, body)
		}
		if got := strings.Join(postIDs(body), ","); got != want {
			t.Errorf("%s: got %s want %s", q, got, want)
		}
	}
	for _, q := range []string{"?status=nope", "?platform=nope", "?from=yesterday", "?tag=c%2B%2B"} {
		if code, _ := e.do("GET", "/api/posts"+q, ""); code != 400 {
			t.Errorf("%s: want 400, got %d", q, code)
		}
	}

	code, body := e.do("GET", "/api/tags", "")
	if code != 200 {
		t.Fatal(code)
	}
	tags := body["tags"].([]any)
	if len(tags) != 2 || tags[0].(map[string]any)["tag"] != "career" || tags[0].(map[string]any)["count"].(float64) != 2 {
		t.Fatalf("tags: %v", tags)
	}
}

func TestCopy(t *testing.T) {
	e := newEnv(t)
	p := e.create(`{"body":"Shipping #golang today!\n\n","tags":["golang","sqlite","OpenSource"],"scheduled_at":"2026-05-01T09:00:00Z"}`)
	id := p["id"].(string)
	code, body := e.do("POST", "/api/posts/"+id+"/copy", "")
	if code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	if want := "Shipping #golang today!\n\n#sqlite #opensource"; body["text"] != want {
		t.Fatalf("text = %q, want %q", body["text"], want)
	}
	post := body["post"].(map[string]any)
	if post["status"] != "copied" || post["copied_at"] == nil || post["scheduled_at"] != "2026-05-01T09:00:00.000Z" || post["created_at"] != p["created_at"] {
		t.Fatalf("post after copy: %v", post)
	}

	plain := e.create(`{"body":"No tags here"}`)
	_, body = e.do("POST", "/api/posts/"+plain["id"].(string)+"/copy", "")
	if body["text"] != "No tags here" {
		t.Fatalf("text = %q", body["text"])
	}
	if code, _ = e.do("POST", "/api/posts/missing/copy", ""); code != 404 {
		t.Fatal(code)
	}
}

func TestSettingsEncryptionAndMasking(t *testing.T) {
	e := newEnv(t)
	code, body := e.do("GET", "/api/settings", "")
	if code != 200 || len(body["settings"].([]any)) != 0 {
		t.Fatalf("%d %v", code, body)
	}

	secret := "xai-SUPERSECRET-token-9876"
	code, body = e.do("PUT", "/api/settings", `{"settings":[
		{"key":"x.api_key","value":"  `+secret+`\n","is_secret":true},
		{"key":"bluesky.handle","value":"me.bsky.social"},
		{"key":"x.short","value":"abc","is_secret":true}
	]}`)
	if code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "SUPERSECRET") {
		t.Fatal("PUT response leaked the secret")
	}
	byKey := map[string]map[string]any{}
	for _, s := range body["settings"].([]any) {
		m := s.(map[string]any)
		byKey[m["key"].(string)] = m
	}
	if v := byKey["x.api_key"]; v["value"] != "••••••••9876" || v["is_configured"] != true || v["is_secret"] != true {
		t.Fatalf("masked: %v", v)
	}
	if v := byKey["x.short"]; v["value"] != "••••••••" {
		t.Fatalf("short masked: %v", v)
	}
	if v := byKey["bluesky.handle"]; v["value"] != "me.bsky.social" || v["is_secret"] != false {
		t.Fatalf("plain: %v", v)
	}

	// GET never returns the plaintext either.
	_, body = e.do("GET", "/api/settings", "")
	raw, _ = json.Marshal(body)
	if strings.Contains(string(raw), "SUPERSECRET") {
		t.Fatal("GET leaked the secret")
	}

	// At rest it is encrypted, and decryptable server-side.
	got, err := e.store.GetSetting(context.Background(), "x.api_key")
	if err != nil || got != secret {
		t.Fatalf("GetSetting = %q, %v", got, err)
	}
	dbBytes := readFile(t, filepath.Join(e.dir, "postqlite.db"), filepath.Join(e.dir, "postqlite.db-wal"))
	if bytes.Contains(dbBytes, []byte("SUPERSECRET")) {
		t.Fatal("secret stored in plaintext")
	}
	if !bytes.Contains(dbBytes, []byte("me.bsky.social")) {
		t.Fatal("sanity: expected non-secret in db file")
	}

	// Delete + validation.
	code, body = e.do("PUT", "/api/settings", `{"settings":[{"key":"x.short","delete":true}]}`)
	if code != 200 || len(body["settings"].([]any)) != 2 {
		t.Fatalf("delete: %d %v", code, body)
	}
	for _, bad := range []string{
		`{"settings":[]}`,
		`{"settings":[{"key":"Bad Key!","value":"x"}]}`,
		`{"settings":[{"key":"x.empty","value":"  ","is_secret":true}]}`,
		`{"settings":[{"key":"x.novalue"}]}`,
		`not json`,
	} {
		if code, _ := e.do("PUT", "/api/settings", bad); code != 400 {
			t.Errorf("%s: want 400 got %d", bad, code)
		}
	}
}

func readFile(_ *testing.T, paths ...string) []byte {
	var out []byte
	for _, p := range paths {
		b, _ := os.ReadFile(p)
		out = append(out, b...)
	}
	return out
}
