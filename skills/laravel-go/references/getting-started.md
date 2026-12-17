# Getting Started

What this covers: installing the Laravel CLI, creating and running an app, the AI-agent upgrade flow, the daily dev loop and verification commands, `.env`/`config.Config` configuration (every built-in env var with defaults), the directory/package layout and what must be registered, and production deployment (build, env, server tuning, migrations, workers, scheduler, Laravel Cloud). Read it when scaffolding an app, wiring settings or services, deciding where code goes, or shipping to production.

> Beta: Laravel for Go is pre-1.0; APIs and config may break between releases. Module path `go.laravel.com`, Go 1.27+.

## Installation

Requirements: Go 1.27+, Node.js (LTS), Git. Built directly on `net/http`: the app is an `http.Handler`, each request embeds `*http.Request`, and standard Go handlers/middleware work.

```shell
# macOS / Linux
curl -fsSL https://laravel.com/install.sh | sh
# Windows (PowerShell)
powershell -ExecutionPolicy Bypass -c "irm https://laravel.com/install.ps1 | iex"

laravel --version          # must start with "Laravel CLI"
laravel new example-app    # choose Go when asked, or pass --go
cd example-app
laravel migrate            # creates users, sessions, queue tables (offers to create the DB)
laravel dev                # app + queue worker + Vite Plus -> http://127.0.0.1:8000
laravel route:list         # app console commands run through the CLI (compiles first)
laravel list               # all commands
npm run check              # frontend format/lint/types; npm run check:fix applies fixes
```

- CLI installs to `~/.laravel/bin`; open a new terminal after install. `laravel new` offers CLI self-updates.
- PATH conflicts: Herd and the old Composer installer also provide `laravel`. Check with `which -a laravel` (or `Get-Command laravel -All`); move the `~/.laravel/bin` PATH line below Herd/Composer entries; `composer global remove laravel/installer` removes the old one.
- `laravel new` downloads the app, creates `.env`, installs frontend deps, compiles, and generates `APP_KEY` (encrypts cookies and sessions; keep it secret; see the encryption guide's key-rotation section to change it).
- Stack out of the box: Inertia, React, TypeScript, Tailwind, Vite Plus.
- **The Go module is always named `app`**, whatever the project is called, so imports look like `app/models`.
- Never commit `.env`.

Database: defaults to PostgreSQL.

```ini
DATABASE_URL=postgres://postgres@127.0.0.1/laravel
```

To switch to SQLite/MySQL/MariaDB: in `bootstrap/app.go` replace `postgres.Driver` in the `Drivers` list with `sqlite.Driver` or `mysql.Driver`, import `go.laravel.com/db/sqlite` or `go.laravel.com/db/mysql` instead of `go.laravel.com/db/postgres`, then run `go mod tidy` (`go.sum` only lists the Postgres driver's deps).

```ini
DATABASE_URL=sqlite:storage/database.sqlite   # file is created on first connect
```

`laravel dev` rebuilds/restarts on `.go` or `.env` changes and refreshes the browser; Vite hot-reloads frontend; edits in `resources/views/` refresh the page.

Production-like local run:

```shell
npm run build          # or: npm run build:ssr (with INERTIA_SSR=true), then run node bootstrap/ssr/app.js alongside
go build -o app .
./app
```

Health check: `/up` returns `200` once the app starts. Configured in `bootstrap/app.go`:

```go
Routes: laravel.Routes{
	Web:      routes.Web,
	API:      routes.API,
	Channels: routes.Channels,
	Health:   "/up",
},
```

Gotcha: before deploying, `APP_ENV=production` and `APP_DEBUG=false`; debug mode shows error messages and panic stack traces to anyone.

Full doc: docs/01-getting-started/01-installation.md

## Upgrading

Upgrades are designed to be done by an AI coding agent:

- Each `go.laravel.com` release bundles version-matched docs inside the module, including `docs/upgrade.md` (every breaking change, what to search for, before/after examples, default/behavior changes), organized chronologically by release.
- New apps ship `.agents/skills/upgrading-laravel-go/SKILL.md`, listed in `AGENTS.md`.

Prompt: `Upgrade Laravel to the latest version.` (or "Upgrade Laravel to v0.2.0"). The skill:
1. Records the current `go.laravel.com` version.
2. Bumps it in `go.mod`, runs `go mod tidy`.
3. Locates the new module's `docs/` and reads `docs/upgrade.md` in full.
4. Applies every version section strictly newer than the starting version, oldest to newest (multi-release jumps in one pass); updates local `.agents/skills/` examples.
5. Verifies: `gofmt`, `go vet ./...`, `go test ./...`, `go run . route:list`; reports behavioral and `.env` default changes.

Adding the skill to an older app (prompt to an agent):

```text
Download https://raw.githubusercontent.com/laravel/go/0.x/.agents/skills/upgrading-laravel-go/SKILL.md into .agents/skills/upgrading-laravel-go/SKILL.md, list `upgrading-laravel-go` under the Skills section of AGENTS.md if it isn't already there, and then follow that skill to upgrade this application to the latest release of go.laravel.com.
```

Full doc: docs/01-getting-started/02-upgrading.md

## Development

```shell
laravel dev            # server + queue worker + Vite together
npm run dev:server     # individual processes
npm run dev:queue
npm run dev:vite
go run . route:list    # run commands without the laravel CLI
laravel reverb:start   # local WebSocket server in another terminal, if broadcasting
```

`laravel dev` rebuilds and restarts server and worker when a `.go` file, `go.mod`, `go.sum`, or `.env` is saved.

Verification before a PR:

```shell
go test ./...
gofmt -w .
go vet ./...
npm run types:check
npm run check            # npm run check:fix to auto-fix
go test ./tests/feature -run TestPosts   # focus one package/test
go test -count=1 ./...   # bypass Go's test cache after changing .env / env vars / external state
```

Gotcha: Go caches passing test runs when Go files are unchanged; `.env` changes alone will not re-run tests without `-count=1`.

Agent files in every new app:
- `AGENTS.md` (layout, verification commands, conventions); `CLAUDE.md` just imports `@AGENTS.md`.
- `.agents/skills/` holds 8 skills: `writing-laravel-go-apps`, `database-and-models`, `validation-and-input`, `auth-and-authorization`, `queues-and-workflows`, `testing-laravel-go-apps`, `inertia-frontend`, `upgrading-laravel-go`.
- APIs those skills name: `r.Validate`, `r.Bind`, `r.Query`, `r.QueryInto`, `validation.For` with `rule.Field`, `model.Unique`/`model.Exists`, `auth.Session[models.User]`, `models.CurrentUser`, `auth.Ability`, `auth.Authorize`, `migrations.All`, `jobs.All`/`workflows.All`/`listeners.All`, `laraveltest.RefreshDatabase`, `client.Context()`; tests under `tests/feature/`, factories in `database/factories/`, reusable actions in `actions/`.
- Version-matched docs: `.agents/skills/writing-laravel-go-apps/scripts/docs-path.sh` prints the installed docs directory for the current `go.mod`; read `<docs>/documentation.md` then the specific guide before writing code.
- Cloud agents: keep tests fast and self-contained (`RefreshDatabase`, subsystem fakes) and keep `AGENTS.md` current.

Full doc: docs/01-getting-started/03-development.md

## Configuration

Settings come from env vars, exposed as a typed `config.Config` struct (misspelled fields fail to compile). Code-only changes go in a `Configure` function.

`.env` rules:
- Process/server env vars take precedence over `.env`.
- At startup Laravel copies `.env` vars into the process environment (so `os.Getenv` in third-party SDKs sees them).
- Quote values with spaces in `"..."`; reference with `${NAME}`; use single quotes to keep `$` literal.

```ini
APP_NAME="My Application"
MAIL_FROM_NAME="${APP_NAME} Support"
DATABASE_URL='postgres://app:s3cr$t@127.0.0.1/app'
```

Environment: `APP_ENV` (unset means `production`). Constants `config.Local`, `config.Testing`, `config.Staging`, `config.Production`. Tests always run as `testing`. In production, destructive commands like `migrate` ask to confirm and Laravel only answers requests for the `APP_URL` host and its subdomains.

```go
env := config.From(r).App.Env
if env == config.Local || env == config.Staging { /* ... */ }
```

Built-in settings:

| Field | Variable | Default |
| --- | --- | --- |
| `App.Name` | `APP_NAME` | `Laravel` |
| `App.Env` | `APP_ENV` | `production` |
| `App.Debug` | `APP_DEBUG` | `false` |
| `App.URL` | `APP_URL` | `http://localhost` |
| `App.Key` | `APP_KEY` | none |
| `Server.Host` | `SERVER_HOST` | `127.0.0.1` |
| `Server.Port` | `SERVER_PORT` | `8000` |
| `Database.URL` | `DATABASE_URL` | none |
| `Database.WriteURL` | `DB_WRITE_URL` | `DATABASE_URL` |
| `Database.ReadHosts` | `DB_READ_HOSTS` | none (comma-separated hosts or URLs) |
| `Database.Sticky` | `DB_STICKY` | `config.StickyAfterWrites` (`false` sets `config.NeverSticky`) |
| `Session.Driver` | `SESSION_DRIVER` | `cookie` |
| `Session.Lifetime` | `SESSION_LIFETIME` | `120` minutes |
| `Cache.Store` | `CACHE_STORE` | `memory` |
| `Cache.Connection` | `DB_CACHE_CONNECTION` | default database |
| `Cache.LockConnection` | `DB_CACHE_LOCK_CONNECTION` | `Cache.Connection` |
| `Filesystems.Default` | `FILESYSTEM_DISK` | `local` |
| `Log.Level` | `LOG_LEVEL` | `info` |
| `Log.Channels` | `LOG_CHANNEL` | `stderr` (`stderr`, `stdout`, `daily`, or comma list) |
| `Mail.Mailer` | `MAIL_MAILER` | `log` |
| `Queue.Default` | `QUEUE_CONNECTION` | `database` if `DATABASE_URL` set, else `sync` |
| `Redis.Connections["default"]` | `REDIS_URL` | `redis://127.0.0.1:6379` |
| `Inertia.SSR` | `INERTIA_SSR` | `false` |

Other env vars from these pages: `APP_BASE_PATH`, `SERVER_SHUTDOWN_TIMEOUT`, `SERVER_MAX_CONNECTIONS`, `SERVER_BODY_TIMEOUT` (see Deployment).

`Configure` in `bootstrap/app.go` (runs after env is loaded, and also in tests):

```go
import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure: configure,
		// ...
	}
}

func configure(cfg *config.Config, env *config.Env) {
	cfg.Database.Connections = map[string]config.Connection{
		"reporting": {URL: env.String("REPORTING_DATABASE_URL")},
	}
}
```

`*config.Env` readers (missing or empty gives `""`, `0`, `false` unless a default is passed):

```go
env.String("APP_NAME", "Laravel")
env.Int("SESSION_LIFETIME", 120)
env.Bool("SESSION_SECURE_COOKIE", true)
env.Require("STRIPE_KEY")                 // missing: reported at startup with all other problems
env.List("ADMIN_ROLES")                   // "admin,editor" gives ["admin", "editor"]
env.Value("REPORTING_TIMEOUT", 10*time.Second, time.ParseDuration)
```

An invalid value (`APP_DEBUG=maybe`, `SERVER_PORT=http`) makes the app refuse to start and list every problem, including vars your own code reads.

Reading config: `config.From(ctx)` anywhere with a context (handler, middleware, job, command).

```go
func Show(r *web.Request) *web.Response {
	return web.Text("Welcome to " + config.From(r).App.Name)
}
```

Route functions and the `Middleware` function run at build time with no context; they get the config as a second argument:

```go
func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)
	if cfg.App.Env == config.Local {
		route.Get("/mail-preview", mailpreview.Show)
	}
}
```

Gotcha: every request shares one `config.Config`; treat it as read-only after build. Mutating a field in a handler changes it for every request.

Your own settings go on `services.Services` (built by `services.New(env *config.Env, app *laravel.App) Services`), not on `config.Config`:

```go
type Services struct{ Stripe Stripe }
type Stripe struct {
	Key     string
	Timeout time.Duration
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{Stripe: Stripe{
		Key:     env.String("STRIPE_KEY"),
		Timeout: time.Duration(env.Int("STRIPE_TIMEOUT", 10)) * time.Second,
	}}
}

func From(ctx context.Context) *Services { return laravel.ServicesOf[*Services](ctx) }
```

Use it with `services.From(r).Stripe` in handlers, `services.From(ctx)` in jobs and commands. Example call: `httpclient.Token(stripe.Key).Timeout(stripe.Timeout).Form(url.Values{...}).Post(r, url)`.

Gotcha: do not use `env.Require` or fail in `services.New` for secrets. Services are built for every command, so that would break `key:generate` on a fresh clone with no `.env`. Read with `env.String` and return an error naming the variable when the code that needs it finds it empty.

Debug mode: `APP_DEBUG=true` shows the error message/type and panic stack, and reloads views without restart. Off shows only "Server Error". `.env.example` enables it locally. Always `false` in production.

Base path: `config.From(ctx).App.StoragePath("app", "invoices", "1234.pdf")` and `App.PublicPath("images", "logo.svg")`. Relative paths for `web.File`/`web.Download` resolve against it too. In dev the base path is the dir containing `go.mod`; a deployed binary uses the directory it is started from. If the process manager starts it elsewhere, set `APP_BASE_PATH=/var/www/app`. `.env` is still read from the `go.mod` dir or the start dir, not from `APP_BASE_PATH`.

Tests: each test gets its own config from `.env` (or `.env.testing` if present) plus the overrides in `tests/tests.go`. Override per test:

```go
client := tests.New(t, laraveltest.Env(map[string]string{"APP_NAME": "Bookings"}))
client.Get("/").AssertOK().AssertProp("name", "Bookings")
```

`laraveltest.Env` changes only the named vars and applies to both Laravel settings and your services.

Full doc: docs/01-getting-started/04-configuration.md

## Directory Structure

Git-ignored: the `app` binary, `node_modules/`, `public/build/`, `bootstrap/ssr/`, `.env`.

| Path | Holds |
| --- | --- |
| `main.go` | Entry point: `laravel.Run(bootstrap.Options())` (no args serves; a command name runs that command) |
| `bootstrap/app.go` | `Options()`: routes, views, DB drivers, services, `web` group session auth and Inertia middleware, `share` function for Inertia shared data, collects `migrations.All`, `commands.All`, etc. |
| `routes/web.go` | Session, encrypted cookies, CSRF, Inertia |
| `routes/api.go` | Stateless; URIs prefixed with `/api` (`/version` becomes `/api/version`) |
| `routes/channels.go` | Private/presence broadcast channel authorization |
| `handlers/<resource>/` | One package per resource (`posts.Index`, `posts.Store`); starts with `welcome.Show` |
| `models/` | Models; starts with `models/user.go` (`User`, used by auth) |
| `services/services.go` | `Services`, `New`, `From` |
| `commands/` | `commands.go` (`All`), `schedule.go`, example `inspire.go` |
| `events/`, `listeners/` | `ExampleEvent`, `HandleExample`; `listeners.go` lists `All` |
| `jobs/` | `jobs.go` lists `All` (starts empty; `laravel make:job` appends) |
| `database/migrations/`, `schema/`, `seeders/`, `factories/` | Migrations, `schema:dump` output, seeders, factories |
| `resources/js/app.tsx`, `resources/js/pages/` | Inertia entry and pages; `inertia.Render("Welcome", ...)` renders `Welcome.tsx`; `Error.tsx` renders error pages |
| `resources/views/app.html` | Inertia root view; other views also live in `resources/views` |
| `resources/resources.go` | `Views` var embedding `resources/views` into the binary |
| `resources/css/app.css`, `resources/images/` | Tailwind styles; images bundled by Vite |
| `public/` | Static assets plus `public/build/` |
| `storage/app/public` | `public` disk, served at `/storage` (`avatars/1.png` at `/storage/avatars/1.png`) |
| `storage/app/private` | `local` disk |
| `storage/logs/` | `daily` log channel files |
| `tests/tests.go` | `New(t)` built from the same `Options`, applies `laraveltest.Env`, adds `laraveltest.RefreshDatabase` |
| `tests/feature/` | Package `feature_test`; `welcome_test.go`, `api_test.go`; need PostgreSQL |

Conventions and gotchas:
- No `middleware` package in your app: put middleware in its feature package (`billing.Subscribed` in `app/billing`). A local `middleware` package would collide with Laravel's `middleware` and force import aliases.
- `services` is its own package because `bootstrap` imports handlers and jobs; a job importing `bootstrap` creates an import cycle.
- Services are shared by all requests, so they must be goroutine-safe. Pass per-request values (such as the logged-in user) as method arguments, never store them in fields.
- Usual extra packages: `features/` (feature flags), `mails/`, `notifications/`, `policies/`. Name packages for what they provide (`billing.Charge`), not `util`. Put them at the root, not under `internal`.
- **Laravel does not scan directories.** It runs only what `bootstrap.Options` lists. Jobs, listeners, commands, and feature flags must be listed (even in other packages); mailables and policies need no listing.

```go
// jobs/jobs.go
package jobs

import "app/store"

var All = []any{
	store.FulfillOrder{},
}
```

- **Silent failure:** an unlisted job errors on dispatch (telling you to add it), but an **unlisted listener is never called and nothing warns you**.
- Removing the example `inspire` command: delete `&Inspire{}` from `All` in `commands.go` and its entry in `schedule.go`.
- In production, store uploads in Laravel Cloud Object Storage or an S3-compatible disk (`AWS_*` vars), not local `storage/`.

Full doc: docs/01-getting-started/05-structure.md

## Deployment

Build (binary embeds Go code, migrations, seeders, views):

```shell
npm run build                       # or npm run build:ssr + INERTIA_SSR=true
go build -o app .
GOOS=linux GOARCH=amd64 go build -o app .   # cross-compile
```

On the server, next to the binary: `public/` (with `public/build/`), `storage/`, and `bootstrap/ssr/` if using SSR. Start from the app directory, or set `APP_BASE_PATH`.

Minimum production env (host env vars override `.env`):

```ini
APP_ENV=production
APP_DEBUG=false
APP_KEY=base64:...          # different from local; ./app key:generate --show
APP_URL=https://example.com
DATABASE_URL=postgres://app:secret@db.internal/example
```

Serving:

```shell
./app                     # serve (default 127.0.0.1:8000, local-only)
```

```ini
SERVER_HOST=0.0.0.0          # required in containers or for external access
SERVER_PORT=8000
SERVER_SHUTDOWN_TIMEOUT=30   # graceful stop wait, default 20s; set slightly below the process manager's kill timeout
SERVER_MAX_CONNECTIONS=2048  # default 8192 concurrent TCP conns (incl. keep-alive and event streams); 0 disables
SERVER_BODY_TIMEOUT=120      # seconds a body may stall, default 60; 0 removes the limit
```

- Run under a process manager (systemd, container platform); deploy means replace the binary and restart.
- Graceful stop (`SIGTERM`/Ctrl+C): stops accepting connections, closes event streams immediately, waits for in-flight requests, ticks, and background work; after the timeout it cancels the request context and returns `503`. Ticks marked `RunOnShutdown` run once at the end.
- Connections whose request headers take longer than 10s are closed. Gotcha: `SERVER_BODY_TIMEOUT=0` is risky because the route timeout does not cover form bodies (read before route matching).
- Behind a load balancer, trust proxies so `r.IP()` and generated `https://` URLs are correct:

```go
// bootstrap/app.go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Proxies = []string{"10.0.0.0/8"}
},
```

- Health check at `/up` (`200` once started), answered before middleware.

Migrations, workers, scheduler:

```shell
./app migrate --force      # --force skips the production confirmation; DB lock makes concurrent runs safe
./app queue:work           # run under the process manager
./app queue:restart        # after replacing the binary: workers finish current jobs and exit
./app schedule:interrupt   # after deploy if you have sub-minute tasks
```

```cron
* * * * * cd /path/to/app && ./app schedule:run >> /dev/null 2>&1
```

Gotcha: workers run the binary they started with; without `queue:restart` they keep running old code.

Laravel Cloud: no config needed. It sets listen address/port (do not set `SERVER_HOST`/`SERVER_PORT`), trusts its proxies, and generates `APP_KEY` per environment.

```shell
# Build commands
npm ci && npm run build
go build -o app .
# Deploy commands
./app migrate --force
```

- `QUEUE_CONNECTION=cloud` for managed queues; use Cloud's managed Reverb, not `reverb:start`, in production.
- Enable the **Scheduler** toggle (Cloud runs `schedule:run` every minute). With multiple instances, mark run-once tasks `OnOneRunner` and set `CACHE_STORE` to a shared store such as `database`.
- Logs, scheduled command output, and reported errors stream to Cloud Logs automatically.

Full doc: docs/01-getting-started/06-deployment.md
