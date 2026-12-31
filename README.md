# RSS Reader

> Lightweight, self-hosted RSS aggregation and keyword notification service.

[![CI](https://github.com/LceAn/RSS-Reader/actions/workflows/ci.yml/badge.svg)](https://github.com/LceAn/RSS-Reader/actions/workflows/ci.yml)
[![Go 1.27.5+](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8.svg?logo=go&logoColor=white)](go.mod)
[![Docker](https://img.shields.io/badge/Docker-ready-2496ED.svg?logo=docker&logoColor=white)](Dockerfile)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

English · [简体中文](README.zh-CN.md)

RSS Reader periodically polls multiple RSS, Atom or JSON feeds and sends a notification to Telegram, Feishu or DingTalk when an article title matches a watched keyword. It also serves a responsive web reading page that shows content and fetch status live, and lets a single administrator edit feeds, keywords, refresh settings and notification channels from the browser. The service ships as one Go binary or a small non-root multi-arch Docker image. The web interface is currently in Simplified Chinese.

## Features

- **Concurrent fetching**: multiple feeds are fetched concurrently (up to 8 at a time) while only one refresh round runs at a time. A source that fails 3 times in a row backs off automatically (refresh interval times the failure count, capped at 60 minutes) and recovers on its next success.
- **Global and per-feed keywords**: article titles are matched against the keyword list, case-insensitively. Blank entries are ignored and duplicates merged when the config is loaded.
- **Three notification channels**: Telegram, Feishu and DingTalk, several of them active at once. A link is written to the archive only after at least one channel accepts the notification, so failed deliveries are retried on later rounds.
- **Live web UI without a build step**: Vue 3 + WebSocket interface embedded in the binary; no Node.js, bundler or external CDN.
- **Web administration**: optional single-administrator login to edit feeds, keywords, refresh interval, push interval, list height and notification channels in the settings drawer. Listen address, port and archive path stay read-only.
- **Safe config hot reload**: `config.json` is validated and reloaded without restart; an invalid new config never replaces the running one. Saves from the admin API use `ETag` / `If-Match` revision checks and atomic file replacement.
- **Secrets stay out of the browser**: config APIs redact tokens, webhooks, chat IDs and feed URLs; `GET /api/config` only returns feed hosts and channel status. Environment variables can supply every secret.
- **Everyday operations**: OPML 2.0 import/export, push history (last 200 records, persisted as JSONL), outbound proxy for fetching and notifications, health and readiness endpoints, graceful shutdown and a non-root Docker image built for linux/amd64 and linux/arm64.

## Quick Start

### Run locally

Requires Go 1.27.5 or later.

```bash
git clone https://github.com/LceAn/RSS-Reader.git
cd RSS-Reader
cp config.example.json config.json
go run .
```

PowerShell:

```powershell
git clone https://github.com/LceAn/RSS-Reader.git
Set-Location RSS-Reader
Copy-Item config.example.json config.json
go run .
```

Then open [http://127.0.0.1:8080](http://127.0.0.1:8080). Add feed URLs to `values` in `config.json`; changes to feeds, keywords, refresh interval or notification settings are reloaded automatically.

To edit settings in the web page, configure an administrator password of at least 12 characters before starting:

```bash
export RSS_READER_ADMIN_PASSWORD='replace-with-a-strong-password'
go run .
```

PowerShell:

```powershell
$env:RSS_READER_ADMIN_PASSWORD = 'replace-with-a-strong-password'
go run .
```

Without an administrator password the settings drawer stays read-only.

### Docker: published image (recommended)

Multi-arch images (linux/amd64, linux/arm64) are published to GHCR only after CI passes for the same `main` push or `v*` tag. For a manual publish, run the CI workflow on that ref; it runs the checks again:

```bash
docker run -d --name rss-reader \
  -p 8080:8080 \
  -e RSS_READER_ADMIN_PASSWORD='replace-with-a-strong-password' \
  -v rss-reader-data:/app/data \
  ghcr.io/lcean/rss-reader:latest
```

On first start the container seeds `/app/data/config.json` from the bundled example config. Open `http://127.0.0.1:8080`, sign in and add feeds, keywords, notification channels and the outbound proxy. All changes are kept in the `rss-reader-data` volume and survive restarts.

- Image tags: `latest` (latest default branch), `main` (same as latest), `vX.Y.Z` (release tags).
- To use a proxy from inside the container, set `proxy` in the web admin page (for example `http://host.docker.internal:7890`) or pass `-e RSS_READER_PROXY=...` at startup.

### Docker: build from source with Compose

```bash
cp config.example.json config.json
export RSS_READER_ADMIN_PASSWORD='replace-with-a-strong-password'
docker compose up -d
```

The Compose file uses the published image when it is already available and builds from the local Dockerfile otherwise; run `docker compose build --no-cache` to force a local rebuild. It maps the service to `127.0.0.1:8080` on the host only. The container runs as a non-root user. The local `config.json` is a seed that is copied only when the config file does not exist yet; config saved from the web page and archive data live in the `rss-reader-data` volume. For networks where the Go module proxy is slow, build with `docker compose build --build-arg GOPROXY=https://goproxy.cn,direct`.

```bash
docker compose logs -f
docker compose down
```

## Usage

### Web administration

| Setting | Behaviour in the web page |
| --- | --- |
| Feeds, watched keywords | Editable after login (up to 200 each; feed URLs up to 2048 characters, keywords up to 128). |
| Refresh interval, push interval, list height | Editable after login and hot-reloaded immediately (refresh 1–10080 minutes, push 0–10080 minutes, list height 240–1600 px). |
| Listen address, port, archive path | Read-only; address and port changes need a restart. |
| Notification channels | Can be enabled or disabled after login, and new channel credentials can be saved. |
| Token, webhook, chat ID, signing secret | Write-only: the page only shows whether a value is configured; leaving a field blank keeps the current value. |
| Notification fields managed by environment variables | Read-only; the web page cannot override them. |

Notification credentials are never returned by `GET /api/admin/config` and are not echoed in save responses. Disabling a channel clears its settings in `config.json`; a channel fully configured through environment variables has to be disabled in the deployment environment. Web saves use a config revision check and atomic replacement from a temporary file: if the config was updated by someone else, an old page cannot silently overwrite the newer content.

### OPML import and export

After login, the Feeds section of the settings drawer has OPML import and export buttons. Both use the same admin API, so the command line works for migrating subscriptions between RSS services:

- **Export**: `GET /api/admin/opml` (admin session required) returns an OPML 2.0 file with all current subscriptions. Titles prefer the fetched feed title.
- **Import**: `POST /api/admin/opml` needs a logged-in session, the CSRF token and the `If-Match` config revision (same concurrency protection as config editing). It parses every outline with an `xmlUrl` (including nested groups), de-duplicates, skips non-http(s) links and respects the 200-feed limit; on success a refresh starts immediately. Web import pauses while there are unsaved edits, so drafts are not overwritten.

```bash
curl -b cookies.txt -H "X-CSRF-Token: $CSRF" -H "If-Match: $ETAG" \
  --data-binary @subscriptions.opml http://127.0.0.1:8080/api/admin/opml
```

### Per-feed rules and status

Open **设置 → 编辑 → 订阅源**. Use **跟随全局** by default, **自定义关键词** to enter one title term per line, or **静音** to read without notifications. A rule replaces the global list for that URL. For example, this excerpt sends alerts for releases from one feed while keeping the second quiet.

```json
{
  "values": ["https://example.org/news.xml", "https://example.org/reading.xml"],
  "keywords": ["weekly"],
  "feedKeywords": {
    "https://example.org/news.xml": ["release", "update"],
    "https://example.org/reading.xml": []
  }
}
```

The authenticated editor shows the last fetch, duration, success rate, conditional cache hits and retry time at load. Counters reset on restart, exclude skipped attempts and count a valid HTTP 304 as success. RSS, Atom and JSON documents are limited to 32 MiB after decompression. Validators stay in memory. A pinned first item no longer hides later changes. Cached articles are checked against the current rules, including deliveries awaiting retry. Enabling a channel or changing keywords can therefore match older articles still in a feed. Already archived links remain excluded. OPML carries subscription addresses only.

### Push history

Every keyword hit that attempts a notification delivery (success or failure) is recorded with time, feed, title, link, success flag and failure summary. After login the settings drawer shows a push history section. Records are appended as JSONL to `notifications.jsonl` in the same directory as the archive file, restored automatically after a restart, and the in-memory buffer keeps the latest 200. Records never contain notification secrets.

### HTTP API

| Endpoint | Description |
| --- | --- |
| `GET /` | RSS reading page |
| `GET /feeds` | Feed data currently in memory |
| `GET /ws` | WebSocket status and content push |
| `GET /api/config` | Redacted config: feed hosts and notification channel status only |
| `GET /api/auth/session` | Admin session status; returns the CSRF token when authenticated |
| `POST /api/auth/login` | Create the single-admin session |
| `POST /api/auth/logout` | End the admin session |
| `GET /api/admin/config` | Read editable config and its `ETag` (login required) |
| `PUT /api/admin/config` | Save editable config (login required; `X-CSRF-Token` and `If-Match` required) |
| `GET /api/admin/opml` | Export subscriptions as OPML 2.0 (login required) |
| `POST /api/admin/opml` | Import subscriptions from OPML (login required; `X-CSRF-Token` and `If-Match` required) |
| `GET /api/admin/history` | Recent push history (login required; `?limit=` defaults to 50, maximum 200, newest first) |
| `GET /healthz` | Process liveness check |
| `GET /readyz` | Readiness check after the first fetch round has completed |
| `GET /static/` | Embedded static assets (Vue UI) with `ETag` revalidation |

Admin endpoints can change feeds, keywords, refresh interval, push interval, list height, proxy and notification channels. Notification credentials are write-only; environment-managed fields cannot be overridden from the web page. Listen address, port and archive path are read-only.

## Configuration

The full template is [`config.example.json`](config.example.json).

| Field | Type | Description |
| --- | --- | --- |
| `host` | string | HTTP listen address; `127.0.0.1` when empty |
| `port` | number | HTTP listen port, `1`–`65535` |
| `values` | string[] | RSS, Atom or JSON Feed URLs |
| `refresh` | number | Backend fetch interval in minutes, must be greater than `0` |
| `autoUpdatePush` | number | Page content check interval in minutes; `0` disables further pushes |
| `listHeight` | number | Height of each feed list in the reading page, `240`–`1600` px; narrow screens clamp it to 62% of the viewport height |
| `proxy` | string | Outbound proxy for fetching and notifications (`http://`, `https://`, `socks5://`, `socks5h://`), empty for direct connections; hot-reloadable and editable in the admin page; `localhost` / `127.0.0.1` always connect directly |
| `feedKeywords` | object | Optional exact feed URL → keyword array. Omit a URL to inherit global keywords, set `[]` to mute, or give a replacement list. |
| `keywords` | string[] | Watched keywords for article titles; matching any one starts the notification flow |
| `notify` | object | Telegram, Feishu and DingTalk settings |
| `archives` | string | Local archive file for links that were notified successfully |
| `webTitle` / `webDes` | string | Browser tab title and page description |
| `github_*` | string | Deprecated: the page no longer shows footer links; kept only for compatibility with old configs |

Changes to `host` and `port` need a restart; the other common fields hot-reload. A saved config must pass full validation, otherwise the running config is kept.

### Environment variables

Environment variables take precedence over the JSON config; use them to supply all sensitive values.

| Variable | Purpose |
| --- | --- |
| `RSS_READER_CONFIG` | Config file path, default `config.json` |
| `RSS_READER_HOST` | Overrides `host` |
| `RSS_READER_PORT` | Overrides `port` |
| `RSS_READER_PROXY` | Overrides the outbound proxy; when set, the proxy field in the admin page becomes read-only |
| `RSS_READER_ARCHIVES` | Overrides the archive file path |
| `RSS_READER_FEISHU_API` | Feishu webhook |
| `RSS_READER_TELEGRAM_API` | Telegram API template |
| `RSS_READER_TELEGRAM_TOKEN` | Telegram bot token |
| `RSS_READER_TELEGRAM_CHAT_ID` | Telegram chat ID |
| `RSS_READER_DINGTALK_WEBHOOK` | DingTalk webhook |
| `RSS_READER_DINGTALK_SIGN` | DingTalk signing secret |
| `RSS_READER_ADMIN_PASSWORD` | Web admin password, at least 12 characters; editing is disabled when empty |
| `RSS_READER_ADMIN_PASSWORD_FILE` | Read the web admin password from a file, suitable for container secrets |
| `RSS_READER_CONFIG_SEED` | Seed config copied when the config file does not exist yet (used by `docker-entrypoint.sh`; default `/app/config.example.json`) |

PowerShell example:

```powershell
$env:RSS_READER_TELEGRAM_TOKEN = "YOUR_BOT_TOKEN"
$env:RSS_READER_TELEGRAM_CHAT_ID = "YOUR_CHAT_ID"
go run .
```

### Telegram example

```json
{
  "api": "https://api.telegram.org/bot${token}/sendMessage",
  "chat_id": "YOUR_CHAT_ID",
  "token": "YOUR_BOT_TOKEN"
}
```

`${token}` is replaced with the actual bot token when sending.

## Security Notes

`config.json` and `archives.txt` are local runtime data and should not be committed to Git. The repository ignores both and provides `config.example.json` without real credentials.

If old commits contained a token, webhook, chat ID or a feed URL with credentials, adding `.gitignore` does not remove them from Git history. Rotate the credentials first, then clean history if needed.

The service listens on the loopback address by default. For remote access, remember that notification credentials are written to the service through admin requests, so put it behind a reverse proxy with TLS and authentication; do not listen directly on a public interface.

Admin sessions are kept in memory and use an `HttpOnly`, `SameSite=Strict` cookie; requests require a same-origin check and a CSRF token. Five failed logins from one client block it for 5 minutes. The admin password is never written to `config.json`; keep it out of committed Compose files and `.env` examples.

## Project Structure

```text
main.go                 HTTP server, templates, WebSocket and shutdown flow
admin.go                Single-admin auth, in-memory sessions, CSRF, login throttling
admin_config.go         Editable config API with ETag checks, validation and redaction
admin_opml.go           OPML 2.0 import/export
admin_history.go        Push history API
globals/                Thread-safe runtime state, backoff, push history, embedded static assets
models/                 Config and feed data models
utils/feed.go           Fetch scheduling, hot reload, matching and notification flow
utils/notify.go         Notification channels and HTTP delivery
globals/static/         Vue 3 reading interface
config.example.json     Safe config template
docker-entrypoint.sh    Seeds config on first container start
Dockerfile              Non-root container image
compose.yaml            Local Compose setup
.github/workflows/      CI (tests, vet, govulncheck, build, Docker build) and GHCR publishing
```

## Development and Testing

```bash
go test ./...
go vet ./...
go test -race ./...
go build ./...
```

`-race` needs CGO enabled and a working C compiler. GitHub Actions (`.github/workflows/ci.yml`) runs unit tests with the race detector, `go vet`, `govulncheck`, `go build` and a Docker build.

## Documentation

- [CHANGELOG.md](CHANGELOG.md): notable changes, following Keep a Changelog.
- [ROADMAP.md](ROADMAP.md): planned work.
- [README/function.md](README/function.md): how the service works (Chinese).
- [README/update.md](README/update.md): detailed update notes (Chinese).

## Credits

RSS Reader is built on an original open-source RSS-Reader project by its original author and has been further optimized over time: multiple notification channels, configuration hot reload and redacted config APIs were added step by step (see [CHANGELOG.md](CHANGELOG.md)).

## License

MIT — see [LICENSE](LICENSE).
