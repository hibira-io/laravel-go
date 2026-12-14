# Changelog

## Unreleased (0.1.0 Preview)

- Uses the released `github.com/hibira-io/go` v0.4.0.
- `chat` package for Laravel Go (`go.laravel.com` v0.3.0): customer-managed chat on the application's own database and migrations, Hibira Chat spec v1.1 routes at `/api/chat`, member-only channel auth for `private-chat.{id}` and `private-chat-user.{id}`, hint-only outbox published by a tick through the `reverb` broadcast connection, and `hibira-chat:outbox|retry|prune|work` commands.
