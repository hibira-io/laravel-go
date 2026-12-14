// Package chat adds customer-managed chat to a Laravel Go application:
// conversations, members, messages, read receipts and reactions live in the
// application's own database (through its migrations and connection), its
// own users sign in the way they already do, and Hibira only carries
// "something changed" hints on private channels through the application's
// `reverb` broadcast connection.
//
// It serves the Hibira Chat specification v1.1 routes, so pages built on
// @hibira-io/chat-ui work unchanged. The chat logic is the shared Go core,
// github.com/hibira-io/go/localchat.
//
//	Packages: []laravel.Package{chat.New()},
//
// Preview: Laravel Go is a beta, and this package follows it.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hibira-io/go/localchat"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/broadcast"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/hibira-io/laravel-go/chat/migrations"
)

// Config is the package's settings, read from the environment and then
// changed by the functions passed to [New].
type Config struct {
	// Driver must be "local" (HIBIRA_CHAT_DRIVER). This package stores
	// chat in your database; it never uses Hibira's Managed Chat API.
	Driver string
	// Path is where the routes are served (HIBIRA_CHAT_PATH, default
	// /api/chat), in the web middleware group so the session signs users in.
	Path string
	// API serves the routes in the API group instead (HIBIRA_CHAT_API_GROUP),
	// for token-authenticated clients. Path is then relative to /api.
	API bool
	// TablePrefix of the chat tables (HIBIRA_CHAT_TABLE_PREFIX, default chat_).
	TablePrefix string
	// Outbox chooses which processes publish hints (HIBIRA_CHAT_OUTBOX):
	// "all" (default: servers and queue workers), "worker", "server" or
	// "off" (run hibira-chat:work yourself).
	Outbox string
	// OutboxEvery is the interval between outbox passes (default 1 s).
	OutboxEvery time.Duration
	// MaxText, SendsPerMinute and ReadsPerMinute are the limits
	// (HIBIRA_CHAT_MAX_TEXT, HIBIRA_CHAT_SENDS_PER_MINUTE,
	// HIBIRA_CHAT_READS_PER_MINUTE; defaults 4000, 30, 120; -1 is off).
	MaxText        int
	SendsPerMinute int
	ReadsPerMinute int

	// Identity returns the signed-in user. Default: the application's
	// authenticated user (auth.ID) with no name; set Names for names.
	Identity func(r *http.Request) (*localchat.User, error)
	// Names returns display names for user IDs, for example from your
	// users table.
	Names func(ctx context.Context, ids []string) (map[string]localchat.User, error)
	// Tenant scopes every query by tenant.
	Tenant func(r *http.Request) (string, error)
	// Authorize is your policy hook: an error denies the action.
	Authorize func(ctx context.Context, user localchat.User, action localchat.Action, conversationID string) error
	// Removed runs after a member was removed.
	Removed func(ctx context.Context, conversationID, userID string)
}

// Chat is the package. Install it with laravel.Options.Packages.
type Chat struct {
	configure []func(cfg *Config)
	cfg       Config

	once sync.Once
	svc  *localchat.Service
	err  error
}

// New returns the package. Each configure function changes the settings
// read from the environment.
func New(configure ...func(cfg *Config)) *Chat {
	return &Chat{configure: configure}
}

// From returns the Chat that ctx's application installed.
func From(ctx context.Context) *Chat {
	return laravel.ServicesOf[*Chat](ctx)
}

// Register installs the package.
func (c *Chat) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		Driver:         env.String("HIBIRA_CHAT_DRIVER", "local"),
		Path:           env.String("HIBIRA_CHAT_PATH", "/api/chat"),
		API:            env.Bool("HIBIRA_CHAT_API_GROUP", false),
		TablePrefix:    env.String("HIBIRA_CHAT_TABLE_PREFIX", "chat_"),
		Outbox:         env.String("HIBIRA_CHAT_OUTBOX", "all"),
		OutboxEvery:    time.Second,
		MaxText:        env.Int("HIBIRA_CHAT_MAX_TEXT", 4000),
		SendsPerMinute: env.Int("HIBIRA_CHAT_SENDS_PER_MINUTE", 30),
		ReadsPerMinute: env.Int("HIBIRA_CHAT_READS_PER_MINUTE", 120),
	}
	for _, change := range c.configure {
		change(&cfg)
	}
	if cfg.Driver != "local" {
		return fmt.Errorf("HIBIRA_CHAT_DRIVER=%q: this package only runs the local driver (chat in your database); for Hibira-hosted chat use the Chat API client in github.com/hibira-io/go", cfg.Driver)
	}
	switch cfg.Outbox {
	case "all", "worker", "server", "off":
	default:
		return fmt.Errorf("HIBIRA_CHAT_OUTBOX=%q: use all, worker, server or off", cfg.Outbox)
	}
	if cfg.OutboxEvery <= 0 {
		cfg.OutboxEvery = time.Second
	}
	cfg.Path = "/" + strings.Trim(cfg.Path, "/")
	c.cfg = cfg
	c.once = sync.Once{}
	c.svc, c.err = nil, nil

	app.Services(c)
	app.Migrations(migrations.For(cfg.TablePrefix)...)

	routes := func(route *routing.Router, _ *config.Config) {
		h := http.HandlerFunc(c.serve)
		route.Handle(cfg.Path+"/{path...}", h).Name("hibira-chat.api")
	}
	if cfg.API {
		app.API(routes)
	} else {
		app.Web(routes)
	}

	app.Channels(func(channel *routing.Channels) {
		channel.PrivateRequest("chat.{conversation}", c.authorizeConversation)
		channel.PrivateRequest("chat-user.{user}", c.authorizeUser)
	})

	app.Commands(&outboxCommand{c}, &retryCommand{c}, &pruneCommand{c: c}, &workCommand{c})

	if cfg.Outbox != "off" {
		app.Ticks(laravel.Tick{
			Name:        "hibira-chat.outbox",
			Every:       cfg.OutboxEvery,
			Jitter:      cfg.OutboxEvery / 5,
			Immediately: true,
			When: func(host laravel.Host) bool {
				switch cfg.Outbox {
				case "worker":
					return host.IsWorker()
				case "server":
					return host.IsServer()
				}
				return host.IsWorker() || host.IsServer()
			},
			Run: func(ctx context.Context) error {
				_, err := c.Publish(ctx)
				return err
			},
		})
	}
	return nil
}

// Config returns the settings in use.
func (c *Chat) Config() Config { return c.cfg }

// Service returns the chat service on the application's default database
// connection. ctx must carry the application (a request, job or command).
func (c *Chat) Service(ctx context.Context) (*localchat.Service, error) {
	c.once.Do(func() {
		conn := db.From(ctx)
		if conn == nil {
			c.err = errors.New("hibira chat: the application has no database connection: set DATABASE_URL")
			return
		}
		var dialect localchat.Dialect
		switch conn.Dialect() {
		case db.SQLite:
			dialect = localchat.SQLite
		case db.Postgres:
			dialect = localchat.Postgres
		case db.MySQL, db.MariaDB:
			dialect = localchat.MySQL
		default:
			c.err = fmt.Errorf("hibira chat: unsupported database dialect %v", conn.Dialect())
			return
		}
		cfg := c.cfg
		identity := cfg.Identity
		if identity == nil {
			identity = func(r *http.Request) (*localchat.User, error) {
				id := auth.ID(r.Context())
				if id == "" {
					return nil, nil
				}
				return &localchat.User{ID: id}, nil
			}
		}
		c.svc, c.err = localchat.New(localchat.Config{
			DB:             conn.Pool(),
			Dialect:        dialect,
			Prefix:         cfg.TablePrefix,
			Identity:       identity,
			Tenant:         cfg.Tenant,
			Names:          cfg.Names,
			Authorize:      cfg.Authorize,
			Removed:        cfg.Removed,
			Publisher:      Publisher(),
			MaxText:        cfg.MaxText,
			SendsPerMinute: cfg.SendsPerMinute,
			ReadsPerMinute: cfg.ReadsPerMinute,
		})
	})
	return c.svc, c.err
}

// Publish runs one outbox pass and returns how many hints it published.
func (c *Chat) Publish(ctx context.Context) (int, error) {
	svc, err := c.Service(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	w := localchat.NewWorker(svc, Publisher())
	for {
		n, err := w.RunOnce(ctx)
		total += n
		if err != nil || n == 0 {
			return total, err
		}
	}
}

// Publisher sends hints through the application's broadcast connection
// (BROADCAST_CONNECTION=reverb pointed at Hibira) right away; the outbox
// is the queue, so hints never wait for a second one.
func Publisher() localchat.Publisher {
	return localchat.PublisherFunc(func(ctx context.Context, channel, event string, data json.RawMessage) error {
		var payload map[string]any
		if err := json.Unmarshal(data, &payload); err != nil {
			return err
		}
		name, ok := strings.CutPrefix(channel, "private-")
		if !ok {
			return fmt.Errorf("hibira chat: hint on a public channel %q", channel)
		}
		return broadcast.SendNow(ctx, broadcast.Private(name), event, payload)
	})
}

func (c *Chat) scope(r *http.Request, svc *localchat.Service) (localchat.Scope, bool, error) {
	user, err := svc.Config().Identity(r)
	if err != nil || user == nil || user.ID == "" {
		return localchat.Scope{}, false, err
	}
	sc := localchat.Scope{User: *user}
	if c.cfg.Tenant != nil {
		if sc.Tenant, err = c.cfg.Tenant(r); err != nil {
			return sc, false, err
		}
	}
	return sc, true, nil
}

func (c *Chat) serve(w http.ResponseWriter, r *http.Request) {
	svc, err := c.Service(r.Context())
	if err != nil {
		localchat.WriteError(w, err)
		return
	}
	sc, ok, err := c.scope(r, svc)
	if err != nil {
		localchat.WriteError(w, err)
		return
	}
	if !ok {
		localchat.WriteError(w, localchat.ErrUnauthenticated)
		return
	}
	inner := r.Clone(r.Context())
	inner.URL.Path = strings.TrimPrefix(r.URL.Path, c.mount())
	svc.Route(w, inner, sc)
}

func (c *Chat) mount() string {
	if c.cfg.API {
		return "/api" + c.cfg.Path
	}
	return c.cfg.Path
}

func (c *Chat) authorizeConversation(r *web.Request) (bool, error) {
	return c.authorizeChannel(r, "private-chat."+r.PathValue("conversation"))
}

func (c *Chat) authorizeUser(r *web.Request) (bool, error) {
	return c.authorizeChannel(r, "private-chat-user."+r.PathValue("user"))
}

func (c *Chat) authorizeChannel(r *web.Request, channel string) (bool, error) {
	svc, err := c.Service(r)
	if err != nil {
		return false, err
	}
	sc, ok, err := c.scope(r.Request, svc)
	if err != nil || !ok {
		return false, err
	}
	return svc.AuthorizeChannel(r, sc, channel)
}
