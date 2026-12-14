# Hibira chat for Laravel Go (Preview)

Customer-managed chat for [Laravel Go](https://laravel.com/go) applications.
Conversations, members, messages, read receipts and reactions live in
**your** database, created by **your** `migrate`; your users sign in with
your existing auth; and [Hibira](https://hibira.io) only carries small
"something changed" hints on private channels through Laravel's own
`reverb` broadcast connection. You need a Hibira Realtime app, not a Chat API
subscription, and message text never leaves your infrastructure.

It serves the [Hibira Chat specification v1.1](https://github.com/hibira-io/chat-ui/tree/main/spec),
so [`@hibira-io/chat-ui`](https://github.com/hibira-io/chat-ui) pages and
any client of the spec work unchanged. The chat logic is the shared Go core
[`github.com/hibira-io/go/localchat`](https://github.com/hibira-io/go/tree/main/localchat).

> **Preview.** Laravel Go is a beta (`go.laravel.com` v0.x) and may change
> between releases; this package pins the version it is tested with (see
> [Compatibility](#compatibility)).

## Install

```sh
go get github.com/hibira-io/laravel-go
```

List the package in `bootstrap/app.go`:

```go
import "github.com/hibira-io/laravel-go/chat"

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{chat.New()},
		// ...
	}
}
```

Point Laravel's `reverb` connection at your Hibira app (Hibira speaks the
same protocol, so no custom broadcaster is needed) and migrate:

```ini
BROADCAST_CONNECTION=reverb
REVERB_APP_ID=your-hibira-app-id
REVERB_APP_KEY=your-hibira-key
REVERB_APP_SECRET=your-hibira-secret
REVERB_HOST=ws.hibira.io
REVERB_PORT=443
REVERB_SCHEME=https
```

```sh
laravel migrate
```

That's it: the routes are at `/api/chat` (web group, so the session signs
users in), the channels `private-chat.{id}` and `private-chat-user.{id}` are
authorized at Laravel's `POST /broadcasting/auth` for members only, and the
outbox is published by every `serve` and `queue:work` process.

## Configuration

| Variable | Default | What it does |
| --- | --- | --- |
| `HIBIRA_CHAT_DRIVER` | `local` | Only `local` (your database). Anything else stops the app from starting: this package never uses Hibira's Managed Chat API and never falls back to it. |
| `HIBIRA_CHAT_PATH` | `/api/chat` | Where the routes are served. |
| `HIBIRA_CHAT_API_GROUP` | `false` | Serve in the API group (token auth, path relative to `/api`) instead of the web group. |
| `HIBIRA_CHAT_TABLE_PREFIX` | `chat_` | Table prefix. |
| `HIBIRA_CHAT_OUTBOX` | `all` | Which processes publish hints: `all`, `worker`, `server`, or `off` (then run `laravel hibira-chat:work`). |
| `HIBIRA_CHAT_MAX_TEXT` | `4000` | Longest message in characters. |
| `HIBIRA_CHAT_SENDS_PER_MINUTE` / `HIBIRA_CHAT_READS_PER_MINUTE` | `30` / `120` | Per-user limits (`-1` is off). |

In code, pass functions to `chat.New`:

```go
chat.New(func(cfg *chat.Config) {
	cfg.Names = func(ctx context.Context, ids []string) (map[string]localchat.User, error) {
		// read names from your users table
	}
	cfg.Authorize = func(ctx context.Context, u localchat.User, a localchat.Action, conv string) error {
		if a == localchat.ActionSend && isMuted(u.ID) {
			return errors.New("muted")
		}
		return nil
	}
	cfg.Tenant = func(r *http.Request) (string, error) { return teamOf(r), nil }
})
```

`Identity` defaults to the signed-in user (`auth.ID`); user IDs are stored
as strings, so integer, UUID and ULID keys all work. The package never
creates a users table.

## How it works

1. A page sends a message to `POST /api/chat/conversations/{id}/messages`.
   Non-members get **404**. In one transaction, the next `seq` is allocated
   under the conversation's row lock, the message is stored, and an outbox
   row is written.
2. The `hibira-chat.outbox` [tick](https://laravel.com/go/docs/tasks#ticks)
   claims outbox rows with a lease and publishes `message {seq, from, rev}`
   through `broadcast.SendNow` on your `reverb` connection, retrying with
   backoff and marking rows dead after 12 attempts.
3. Subscribed pages load what they missed from your API
   (`GET …/messages?after=&since_rev=`), including edits, deletes and
   reactions.

Hints never carry message text, names or attachments. A Hibira outage never
loses a message: your database is the source of truth.

Note: chat writes run in their own transactions on the application's
default connection, not inside a `db.Transaction` your handler may have
open.

## Commands

| Command | What it does |
| --- | --- |
| `laravel hibira-chat:outbox` | Pending, dead and published hint counts. |
| `laravel hibira-chat:retry` | Retry dead hints. |
| `laravel hibira-chat:prune --hours 24` | Delete published hints (never messages). Schedule it if you like. |
| `laravel hibira-chat:work` | Publish hints until stopped, for `HIBIRA_CHAT_OUTBOX=off`. |

## Compatibility

| | |
| --- | --- |
| Laravel Go | `go.laravel.com` v0.3.0 (Go 1.27) |
| Hibira core | `github.com/hibira-io/go` v0.4.0 (`localchat`) |
| Databases | SQLite, PostgreSQL, MySQL, MariaDB (Laravel Go's drivers) |
| Spec | Hibira Chat v1.1, Core level + reactions, replies, search, metadata, archive/mute |
| Not yet | Attachments, mentions, pins, moderation |
| Not included | Push previews, AI replies, translation (they would send content out) |

Tested in CI: package tests, and the shared conformance suite on SQLite,
PostgreSQL 16 and MySQL 8.4 (17/17). Checked live against a local Hibira
server: Laravel Go's `reverb` connection publishes the hints and Hibira
accepts the `/broadcasting/auth` grants.

## 中文摘要

Laravel Go 的「客戶自管」聊天套件（Preview）。對話、成員、訊息、已讀、表情都存在你自己的資料庫，由你的 `migrate` 建表；使用者用你原本的登入驗證；Hibira 只透過 Laravel 內建的 `reverb` 廣播連線傳送「有變更」的提示，不傳訊息內容。把 `REVERB_*` 指向 Hibira 即可，不需要自訂 broadcaster，也不需要 Chat API 訂閱，失敗時不會退回 Managed Chat。outbox 由 `serve` 與 `queue:work` 的 tick 發送，支援重試與 dead letter。
