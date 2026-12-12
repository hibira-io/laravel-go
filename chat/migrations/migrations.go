// Package migrations creates the chat tables of spec/schema.md with Laravel
// Go's schema builder. The chat package registers them; `migrate` runs them
// with the application's own migrations.
package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// For returns the migrations for tables named with prefix.
func For(prefix string) []db.Migration {
	return []db.Migration{
		{Name: "2026_12_12_000001_create_" + prefix + "tables", Run: func(ctx context.Context) error { return create(ctx, prefix) }},
	}
}

func create(ctx context.Context, p string) error {
	if err := schema.Create(ctx, p+"conversations", func(t *schema.Blueprint) {
		t.ULID("id").Primary()
		t.String("tenant_id").Length(64).Nullable().Index()
		t.String("type").Length(16)
		t.String("direct_key").Length(200).Nullable().Unique()
		t.String("title").Nullable()
		t.String("visibility").Length(16).Default("private")
		t.JSON("metadata").Nullable()
		t.BigInteger("last_seq").Default(0)
		t.BigInteger("rev").Default(0)
		t.Timestamp("last_message_at").Precision(6).Nullable().Index()
		t.String("created_by").Length(64).Nullable()
		t.Timestamp("created_at").Precision(6)
		t.Timestamp("updated_at").Precision(6)
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, p+"conversation_members", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignULID("conversation_id").References(p + "conversations").CascadeOnDelete()
		t.String("user_id").Length(64)
		t.String("role").Length(16).Default("member")
		t.BigInteger("last_read_seq").Default(0)
		t.Timestamp("muted_until").Precision(6).Nullable()
		t.Timestamp("archived_at").Precision(6).Nullable()
		t.Timestamp("joined_at").Precision(6)
		t.Timestamp("left_at").Precision(6).Nullable()
		t.Unique("conversation_id", "user_id")
		t.Index("user_id", "left_at")
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, p+"messages", func(t *schema.Blueprint) {
		t.ULID("id").Primary()
		t.ForeignULID("conversation_id").References(p + "conversations").CascadeOnDelete()
		t.BigInteger("seq")
		t.BigInteger("rev")
		t.String("sender_id").Length(64).Nullable()
		t.String("kind").Length(16).Default("text")
		t.MediumText("text")
		t.JSON("metadata").Nullable()
		t.BigInteger("reply_to_seq").Nullable()
		t.JSON("forwarded_from").Nullable()
		t.String("client_id").Length(64).Nullable()
		t.Timestamp("edited_at").Precision(6).Nullable()
		t.Timestamp("deleted_at").Precision(6).Nullable()
		t.Timestamp("created_at").Precision(6)
		t.Unique("conversation_id", "seq")
		t.Unique("conversation_id", "sender_id", "client_id")
		t.Index("conversation_id", "rev")
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, p+"reactions", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignULID("message_id").References(p + "messages").CascadeOnDelete()
		t.String("user_id").Length(64)
		t.String("emoji").Length(32)
		t.Timestamp("created_at").Precision(6)
		t.Unique("message_id", "user_id", "emoji")
	}); err != nil {
		return err
	}
	return schema.Create(ctx, p+"outbox", func(t *schema.Blueprint) {
		t.ID()
		t.String("channel").Length(200)
		t.String("event").Length(100)
		t.JSON("payload")
		t.Integer("attempts").Default(0)
		t.Timestamp("available_at").Precision(6)
		t.Timestamp("claimed_until").Precision(6).Nullable()
		t.Timestamp("published_at").Precision(6).Nullable()
		t.Timestamp("dead_at").Precision(6).Nullable()
		t.String("last_error").Length(500).Nullable()
		t.Timestamp("created_at").Precision(6)
		t.Index("published_at", "dead_at", "available_at")
	})
}
