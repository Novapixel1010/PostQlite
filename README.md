# PostQlite

A lightweight, self-hosted social media post planner — a simple alternative to Mixpost or Postiz.
Draft posts with tags, target platforms and schedule dates, see them in a schedule view, and
copy them to your clipboard with one click for manual posting.

One Go binary with the UI built in. One SQLite file. No Redis, no Postgres, no queue.

## Quick start

```sh
docker compose up -d --build
open http://localhost:8080
```

Everything is stored in `./data`:

| File | Purpose |
| --- | --- |
| `postqlite.db` | SQLite database (WAL mode) |
| `master.key` | 32 random bytes made on first start (`0600`), used to encrypt API keys |

**Back up both files together.** Without `master.key`, saved API keys can't be decrypted
(your posts are fine; you'd just need to enter the keys again).

## Features

- **Planner**: a schedule view grouped by day (Yesterday, Today, Tomorrow, …; overdue posts are flagged) or a flat list. Filter by tag, platform, status and date range. Filters are kept in the URL.
- **Composer**: title, platform, body with a live character count against the platform's limit (hashtags included), tag chips with autocomplete, schedule date and time, status, and a live copy preview.
- **One-click copy**: puts `body + #tags` on the clipboard (hashtags already in the body aren't repeated) and marks the post `copied` with `copied_at`, keeping its scheduled date. Works over plain HTTP on a LAN through a textarea fallback; if the browser blocks the clipboard entirely, a manual-copy dialog opens.
- **Admin settings**: X, LinkedIn, Bluesky, Threads and Mastodon credentials plus custom keys. Secrets are encrypted at rest with AES-256-GCM, and the API only ever returns a masked hint such as `••••••••abcd`.

Live publishing to social networks isn't built yet. The schema and settings are laid out so that publishers and a background scheduler can be added later.

## Configuration

Only non-secret runtime options come from the environment. API keys are always entered in the UI.

| Env / flag | Default | |
| --- | --- | --- |
| `POSTQLITE_ADDR` / `-addr` | `:8080` | listen address |
| `POSTQLITE_DATA_DIR` / `-data` | `/data` | location of `postqlite.db` and `master.key` |

> PostQlite has no login. Run it on a trusted network or behind a reverse proxy that handles authentication.

## API

All responses are JSON. Errors look like `{"error": {"code": "validation_error", "message": "body: is required", "field": "body"}}`.
The codes are `malformed_json` (400), `validation_error` (400), `not_found` (404) and `database_busy` (503, with `Retry-After`).

| Method & path | |
| --- | --- |
| `GET /api/health` | liveness, including a DB ping |
| `GET /api/posts?tag=&platform=&status=&from=&to=` | list posts. `status` accepts a comma list (`draft,scheduled`). `from`/`to` accept RFC 3339 timestamps or `YYYY-MM-DD` (whole UTC day, inclusive) and filter on `scheduled_at` |
| `POST /api/posts` | create. `body` is required. `status` defaults to `scheduled` if `scheduled_at` is set, otherwise `draft` |
| `GET /api/posts/{id}` | fetch one post |
| `PATCH /api/posts/{id}` | partial update. `"scheduled_at": null` unschedules the post |
| `DELETE /api/posts/{id}` | delete |
| `POST /api/posts/{id}/copy` | returns `{text, post}` and sets status `copied` and `copied_at` |
| `GET /api/tags` | tags with usage counts |
| `GET /api/settings` | all settings, with secrets masked |
| `PUT /api/settings` | `{"settings":[{"key":"x.api_key","value":"…","is_secret":true},{"key":"old.key","delete":true}]}` |

Post rules:

- Tags are trimmed, lowercased and deduplicated, with leading `#` and inner whitespace removed, so `#GoLang` becomes `golang`. They may contain letters, digits and `_`.
- Statuses are `draft`, `scheduled`, `copied` and `archived`. `scheduled` requires a `scheduled_at` value.
- Timestamps must be ISO-8601 with a zone and are stored in UTC.

## Development

Requires Go 1.24+ and Node 22+.

```sh
cd frontend && npm install && npm run build   # outputs to web/dist (embedded via //go:embed)
cd .. && go run . -data ./data                # http://localhost:8080
```

For frontend work, run `go run . -data ./data` and `cd frontend && npm run dev`. Vite proxies `/api` to `:8080`.

Run the tests with `go test ./...` and `cd frontend && npm test && npm run typecheck`.

### Layout

```
main.go               entrypoint, HTTP server, middleware, `postqlite healthcheck`
internal/api          REST handlers and JSON error mapping
internal/store        SQLite connection, append-only migrations, posts, settings
internal/secrets      master key bootstrap and AES-256-GCM
web/                  //go:embed of the built frontend (web/dist)
frontend/             TypeScript + Vite UI, no framework
```
