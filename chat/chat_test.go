package chat_test

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/broadcasttest"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"github.com/hibira-io/laravel-go/chat"
)

// User is a minimal application user; the package never creates a users table.
type User struct {
	ID   int64  `db:"id"`
	Name string `db:"name"`
}

func (u User) AuthIdentifier() string    { return strconv.FormatInt(u.ID, 10) }
func (u User) AuthPassword() string      { return "" }
func (u User) AuthRememberToken() string { return "" }

func newApp(t *testing.T, env map[string]string, configure ...func(*chat.Config)) *laraveltest.Client {
	t.Helper()
	vars := map[string]string{
		"DATABASE_URL":         "sqlite:" + filepath.Join(t.TempDir(), "chat.sqlite"),
		"BROADCAST_CONNECTION": "reverb",
		"REVERB_APP_ID":        "app",
		"REVERB_APP_KEY":       "key",
		"REVERB_APP_SECRET":    "secret",
	}
	for k, v := range env {
		vars[k] = v
	}
	client := laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{chat.New(configure...)},
	}, laraveltest.Env(vars))
	client.Command("migrate").AssertSuccessful()
	return client
}

func TestGuestsGet401InTheSpecErrorShape(t *testing.T) {
	client := newApp(t, nil)
	res := client.Get("/api/chat/me").AssertUnauthorized()
	body := res.JSON[map[string]map[string]string]()
	if body["error"]["code"] != "unauthenticated" {
		t.Fatalf("body %v", body)
	}
}

func TestTheSignedInUserIsTheChatUserAndMessagesFlowThroughTheOutbox(t *testing.T) {
	client := newApp(t, nil)
	broadcasts := broadcasttest.New(client)
	ada := client.ActingAs(&User{ID: 1, Name: "Ada"}).WithHeader("Sec-Fetch-Site", "same-origin")

	me := ada.Get("/api/chat/me").AssertOK().JSON[map[string]any]()
	if me["user_channel"] != "private-chat-user.1" {
		t.Fatalf("me %v", me)
	}
	conv := ada.PostJSON("/api/chat/conversations", map[string]any{"type": "direct", "members": []string{"2"}}).AssertCreated().JSON[map[string]map[string]any]()["conversation"]
	id := conv["id"].(string)
	ada.PostJSON("/api/chat/conversations/"+id+"/messages", map[string]any{"text": "top secret", "client_id": "k1"}).AssertCreated()

	// nothing is published until the outbox runs
	if n := len(broadcasts.Named("message")); n != 0 {
		t.Fatalf("published %d before the outbox ran", n)
	}
	if err := client.Tick("hibira-chat.outbox"); err != nil {
		t.Fatal(err)
	}
	msgs := broadcasts.Named("message")
	if len(msgs) != 1 || msgs[0].Channels[0].String() != "private-chat."+id || msgs[0].Queued {
		t.Fatalf("broadcasts %+v", msgs)
	}
	if strings.Contains(string(msgs[0].Data), "secret") {
		t.Fatalf("hint carried text: %s", msgs[0].Data)
	}
	client.Command("hibira-chat:outbox").AssertSuccessful().AssertOutputContains("0")
}

func TestChannelAuthIsForMembersOnly(t *testing.T) {
	client := newApp(t, nil)
	ada := client.ActingAs(&User{ID: 1, Name: "Ada"}).WithHeader("Sec-Fetch-Site", "same-origin")
	conv := ada.PostJSON("/api/chat/conversations", map[string]any{"type": "group", "members": []string{"2"}}).AssertCreated().JSON[map[string]map[string]any]()["conversation"]
	id := conv["id"].(string)
	ada.PostJSON("/broadcasting/auth", map[string]string{"socket_id": "1234.5678", "channel_name": "private-chat." + id}).AssertOK()
	ada.PostJSON("/broadcasting/auth", map[string]string{"socket_id": "1234.5678", "channel_name": "private-chat-user.1"}).AssertOK()
	ada.PostJSON("/broadcasting/auth", map[string]string{"socket_id": "1234.5678", "channel_name": "private-chat-user.2"}).AssertForbidden()
	cy := client.NewBrowser().ActingAs(&User{ID: 3, Name: "Cy"}).WithHeader("Sec-Fetch-Site", "same-origin")
	cy.PostJSON("/broadcasting/auth", map[string]string{"socket_id": "1234.5678", "channel_name": "private-chat." + id}).AssertForbidden()
	cy.Get("/api/chat/conversations/" + id).AssertNotFound()
}

func TestTheManagedDriverIsRefusedAtStartup(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Env:      nil,
		Packages: []laravel.Package{chat.New(func(c *chat.Config) { c.Driver = "managed" })},
	})
	if err == nil || !strings.Contains(err.Error(), "local driver") {
		t.Fatalf("err %v", err)
	}
}
