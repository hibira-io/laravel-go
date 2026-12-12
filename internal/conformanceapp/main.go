// Command conformanceapp is a Laravel Go application with the chat package
// installed, for the shared conformance suite (hibira-io/chat-ui
// spec/conformance) and the live check against a local Hibira server.
//
//	DATABASE_URL=sqlite:/tmp/chat.db go run ./internal/conformanceapp migrate
//	DATABASE_URL=sqlite:/tmp/chat.db go run ./internal/conformanceapp serve --port 8091
//
// Bearer tokens token-a, token-b, token-c (tenant t1) and token-t (tenant
// t2) are users 1, 2, 3 and 4. A real application leaves Identity unset so
// its own auth signs users in.
package main

import (
	"context"
	"net/http"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"

	"github.com/hibira-io/go/localchat"
	"github.com/hibira-io/laravel-go/chat"
)

var users = map[string]struct{ id, name, tenant string }{
	"token-a": {"1", "Ada", "t1"},
	"token-b": {"2", "Bo", "t1"},
	"token-c": {"3", "Cy", "t1"},
	"token-t": {"4", "Tia", "t2"},
}

func user(r *http.Request) (struct{ id, name, tenant string }, bool) {
	u, ok := users[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	return u, ok
}

func main() {
	laravel.Run(laravel.Options{
		Drivers: []db.Driver{sqlite.Driver, postgres.Driver, mysql.Driver},
		// The suite's clients send bearer tokens, not a browser's
		// Sec-Fetch-Site or XSRF token, so channel auth skips CSRF here.
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Replace(middleware.ValidateCSRFToken{Except: []string{"broadcasting/auth"}})
		},
		Packages: []laravel.Package{chat.New(func(cfg *chat.Config) {
			cfg.Identity = func(r *http.Request) (*localchat.User, error) {
				u, ok := user(r)
				if !ok {
					return nil, nil
				}
				return &localchat.User{ID: u.id, Name: u.name}, nil
			}
			cfg.Tenant = func(r *http.Request) (string, error) {
				u, _ := user(r)
				return u.tenant, nil
			}
			cfg.Names = func(ctx context.Context, ids []string) (map[string]localchat.User, error) {
				out := map[string]localchat.User{}
				for _, u := range users {
					out[u.id] = localchat.User{ID: u.id, Name: u.name}
				}
				return out, nil
			}
		})},
	})
}
