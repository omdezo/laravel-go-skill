# Architecture Concepts

What this covers: how an app boots (`laravel.Options` and `laravel.Run`, ordering of `Configure`/`Register`/`Middleware`/`services.New`), the path of a request through the kernel, middleware, and handler, graceful shutdown, the `services` package pattern (building, using, organizing, import-cycle rules, concurrency, testing), and the `context.Context` model (`config.From`, `services.From`, log values, `laravel.Once`/`OnceFor`, `OnFinish`, cancellation, `AfterResponse`, `Background`). Read it before designing packages, adding shared clients, writing code that runs outside a handler, or starting goroutines.

## Request Lifecycle

Boot (`main.go`):

```go
func main() {
	laravel.Run(bootstrap.Options())
}
```

`bootstrap.Options()` returns a `laravel.Options` (routes, middleware, migrations, commands, ...); nothing runs until `laravel.Run`. Tests build the same app from the same options via `tests.New` in `tests/tests.go`.

Build order (both serve and test):
1. **Configuration:** find the root dir, read env and `.env`, run your `Configure` function.
2. **Packages register:** each package sees the final config and adds routes, middleware, views, migrations, commands.
3. **Your app registers:** your `Register` function in `bootstrap/app.go` (runs after packages; add custom stores, mailers, queue connections, OAuth providers via `app.Env()`). Default middleware is built, packages may change it, then your `Middleware` function runs last. Your `routes/` files run after packages' routes. DB, cache, sessions, and queue are prepared; **the DB is not connected until the first query**.
4. **Validation:** invalid env vars, duplicate routes, and similar problems stop the app; all problems are listed at once and `laravel.Run` exits before serving.

Then `services.New` runs once; every request, job, and command shares the result.

- No global state: the app lives in each request/job/command context, so tests build isolated apps and run in parallel.
- `laravel.Run` then sets the app logger as the default `slog` logger, copies `.env` into the process env, and reads the command name: none means `serve` (`127.0.0.1:8000`); otherwise it runs that console command with the same config, DB, and services.

Request path:
1. **Kernel:** wraps `*http.Request` in `web.Request`; reads `X-Forwarded-*` only from trusted proxies; assigns a request ID; strips the trailing slash (`/users/` matches `/users`); puts the app into the request context. The **health route (`/up`) is answered here, before any middleware**.
2. **Global middleware** (every request, before routing): security headers, host rejection, CORS, trimming form strings, method spoofing (form `POST` to `PUT`/`DELETE`).
3. **Routing:** path matches but method doesn't gives `405`; no route serves a file from `public/`; otherwise the fallback route, else `404`.
4. **Route:** the route timeout starts, then:
   - `web` group (`routes/web.go`): decrypt cookies, start session, CSRF; the app adds session auth and Inertia middleware in `bootstrap/app.go`.
   - `api` group (`routes/api.go`): empty by default, so **no session or cookies**.
   - Route/group middleware (e.g. `auth.Authenticate`).
   - Handler: the body is read first (malformed or too-large bodies fail before your code); returns `*web.Response`.
5. **Response:** goes back through route middleware in reverse. `web.Fail(err)` or a panic is rendered as an error response first, so middleware see an ordinary `404`/`500`. A failing or panicking middleware also becomes an error response; one request never crashes the server.
6. **Finish:** `laravel.OnFinish` callbacks run, then the response is written (session already saved, so streamed responses and files start after that), then `r.AfterResponse` functions run, then the request is logged with status and duration.

Shutdown: `SIGTERM`/Ctrl+C stops new connections, closes event streams, waits up to `SERVER_SHUTDOWN_TIMEOUT` (default 20s) for requests, ticks, and background work, then runs ticks marked `RunOnShutdown`.

Where startup code goes: the `bootstrap/app.go` options hooks `Configure`, `Register`, `Middleware`, and `Services`, always applied after every package. Packages use a `Register` method with the same powers (plus startup checks); your app does not need a package of its own.

Full doc: docs/02-architecture-concepts/01-lifecycle.md

## Services

`services/services.go` holds app-wide shared dependencies (API clients, SDKs, connection pools). Built once at startup, read from any context.

```go
// services/services.go
package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct{}

func New(env *config.Env, app *laravel.App) Services {
	return Services{}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
```

Registered in `bootstrap/app.go` with `Services: laravel.BuildServices(services.New)`. Runs after Laravel's own subsystems (DB, cache, queue, tracing). Built-in subsystems are already reachable through their own packages (`db.Table`, `mail.To`, ...); only put your own clients and settings on `Services`.

Building an integration (own package plus wiring):

```go
// billing/client.go
type Client struct{ key, currency string }

func NewClient(key, currency string) *Client { return &Client{key: key, currency: currency} }

func (c *Client) Charge(ctx context.Context, cents int64) error {
	if c.key == "" {
		return errors.New("billing: STRIPE_KEY is not set")
	}
	_, err := httpclient.Token(c.key).
		Form(url.Values{"amount": {strconv.FormatInt(cents, 10)}, "currency": {c.currency}}).
		EnsureSuccessful().
		Post(ctx, "https://api.stripe.com/v1/payment_intents")
	return err
}

// services/services.go
type Services struct{ Billing *billing.Client }

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		Billing: billing.NewClient(env.String("STRIPE_KEY"), env.String("BILLING_CURRENCY", "usd")),
	}
}
```

- Invalid env values (e.g. text for `env.Int`) stop the app at startup with a listed error.
- **Gotcha:** do not fail inside `services.New` on a missing secret. Services are built for every console command, so `laravel key:generate` would break on a fresh clone. Read with `env.String` and error when the client is called without a key.
- Dependencies between services: build the first in `New` and pass it into the second's constructor (e.g. `billing.NewClient(key, currency, taxCalculator)`). Keeps the graph explicit and compiler-checked.
- Prefer concrete pointer fields (`*billing.Client`); use an interface field (e.g. `Geocoder geo.Geocoder` wired with `geo.NewMapbox(...)`) when there are multiple implementations or for in-memory test fakes.
- Reusable HTTP client without a wrapper package:

```go
type Services struct{ GitHub *httpclient.Client }

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		GitHub: httpclient.BaseURL("https://api.github.com").
			Token(env.String("GITHUB_TOKEN")).
			AcceptJSON().
			EnsureSuccessful(),
	}
}
```

Starting from `httpclient.BaseURL` routes requests through the app in the context passed to `Get`/`Post`, so `httpclienttest` still intercepts them in tests.

Using services:

```go
// handler or middleware: pass r
if err := services.From(r).Billing.Charge(r, 2000); err != nil {
	return web.Fail(err)
}

// job, listener, command, scheduled task: pass ctx
func (j ChargeInvoice) Handle(ctx context.Context) error {
	return services.From(ctx).Billing.Charge(ctx, j.AmountCents)
}
```

Installed packages expose their own `From` (e.g. `inspire.From(r)`).

Organizing as the app grows: keep `services/` thin (just `Services`, `New`, `From`). One root-level package per integration (`billing/`, `search/`, `geo/`) so names stay crisp (`billing.Client`, not `StripeClient`) and related code co-locates (`billing.Subscribed` middleware beside `billing.Client`).

What belongs on `Services`: anything needing startup config, an external SDK or connection pool, a reusable `httpclient.Client`, or shared in-process state (e.g. a buffered metrics writer). Not stateless domain logic: no zero-field `OrderService`; write plain functions taking `ctx` first:

```go
// orders/place.go
func Place(ctx context.Context, userID int64, totalCents int64) (models.Order, error) {
	if err := services.From(ctx).Billing.Charge(ctx, totalCents); err != nil {
		return models.Order{}, err
	}
	order := models.Order{UserID: userID, TotalCents: totalCents}
	if err := model.Create(ctx, &order); err != nil {
		return models.Order{}, err
	}
	return order, nil
}
```

Not request-scoped values (logged-in user, tenant): use `r.User`, `auth.User` from a ctx, or context values.

Import-cycle rule (one-way flow):

```text
bootstrap -> handlers, jobs, commands -> orders -> services -> billing, search, geo
```

- `bootstrap` imports routes, handlers, jobs, commands, `services`.
- handlers, jobs, commands, listeners, and domain packages import `services`.
- `services` imports integrations, so **integration packages (`billing`, ...) must never import `services`**; pass their dependencies via constructors.

Concurrency: one `*services.Services` is shared by every request, job, listener, and command, so every service must be goroutine-safe. Never store per-request values in service fields; pass them as args or read from `ctx`. Guard mutable state with `sync.Mutex` or atomics; run `go test -race ./...`.

Testing (each `tests.New(t)` builds a fresh `Services` from `.env.testing`/`.env`, `tests/tests.go` overrides, and per-test `laraveltest.Env`):
1. Env: `tests.New(t, laraveltest.Env(map[string]string{"BILLING_CURRENCY": "eur"}))`.
2. Swap a field before sending requests: `services.From(client.Context()).Geocoder = &fakeGeocoder{}` (no restore needed).
3. Fake outgoing HTTP with `httpclienttest.New(t, client)` when the service uses `httpclient`.

Full doc: docs/02-architecture-concepts/02-services.md

## The Context

Every request/command runs in a standard `context.Context` carrying the app. In handlers, `r` **is** the context (same as `r.Context()`), so pass `r` to anything taking a context. Laravel helpers (`config.From`, `urls.Route`, `services.From`, ...) read from it.

```go
func (u *User) ProfileURL(ctx context.Context) (string, error) {
	return urls.Route(ctx, "users.show", u)
}
// handler: user.ProfileURL(r)
```

Where contexts come from: handlers and middleware get `r`; jobs, listeners, commands, and scheduled tasks get their own `ctx`; tests use `client.Context()`. Jobs, commands, and scheduled tasks have no logged-in user (give a job its user as a model field). Outside all of these (e.g. your own `main`), `app.Context(ctx)` returns an app-carrying context.

- **Rule:** declare your functions with `ctx context.Context`, not `*web.Request`, so they also run from jobs, commands, and tests. Read request-only data (input, session, route) in the handler and pass it as arguments.
- **Gotcha (panics):** passing `context.Background()` or `t.Context()` to Laravel functions panics, e.g. `urls.Route needs the application's context, but ctx doesn't carry it: ...`.

Log values (package `go.laravel.com/log`), typically added in middleware:

```go
func Identify(r *web.Request, next web.Next) *web.Response {
	tenant, _, _ := strings.Cut(r.Host, ".")
	return next(r.WithContext(log.With(r, "tenant", tenant)))
}

slog.InfoContext(ctx, "Order placed.", "order", order.ID)   // carries log values + request ID
if tenant, ok := log.Value(ctx, "tenant"); ok { _ = tenant.String() }
ctx = log.Without(ctx, "tenant")
```

- `log.With` returns a new context (like `context.WithValue`); pass it on with `r.WithContext`. Re-adding a key replaces it. Log with `slog.*Context` functions or values are lost.
- Queued jobs inherit the dispatching context's log values; error reports carry them; a report hook reads them with `log.Attrs(r)`.
- Hidden values (carried to jobs, not logged):

```go
ctx = log.WithHidden(ctx, "impersonator", admin.ID)
impersonator, ok := log.Hidden[int64](ctx, "impersonator")
// remove: log.WithoutHidden
```

Jobs receive hidden values as JSON, so name a type the JSON decodes into (`int64` for IDs).

Own request-scoped values: private key type plus an accessor function in one package.

```go
type contextKey struct{}

func Resolve(r *web.Request, next web.Next) *web.Response {
	team, err := model.Query[models.Team]().WhereEq("slug", r.PathValue("team")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	return next(r.WithContext(context.WithValue(r.Context(), contextKey{}, team)))
}

func FromContext(ctx context.Context) (models.Team, bool) {
	team, ok := ctx.Value(contextKey{}).(models.Team)
	return team, ok
}
```

Use context only for request-wide values; if one function needs it, pass an argument.

Per-request memoization:

```go
var UserCount = laravel.Once(func(ctx context.Context) (int, error) {
	return model.Query[User]().Count(ctx)
})

var FindUser = laravel.OnceFor(func(ctx context.Context, id int64) (User, error) {
	return model.Find[User](ctx, id)
})
// models.UserCount(r); models.FindUser(r, 1)
```

- Declare as package-level vars. Runs once per request (or per job attempt, command, or scheduled-task run), even under concurrent goroutines.
- Errors are memoized too (not retried until the next request); panics and context-ended failures are not memoized.
- **Gotcha:** pointers, slices, and maps are shared by all callers; don't mutate (copy first).
- `OnceFor` key must be `==`-comparable (pass `user.ID`, not a `User`).

Finish callbacks (cleanup when a request, command, or job ends, even on error):

```go
laravel.OnFinish(ctx, func(ctx context.Context) error {
	return os.RemoveAll(workingDir)
})

laravel.OnFinishFor(ctx, "bulk-ops", func(ctx context.Context) error {
	// flush buffered changes; same key replaces the pending callback
	return nil
})
```

Run in registration order; errors and panics are reported but don't affect the response or exit code. For HTTP, they run **before** the response is sent (use background work if they're slow). Any comparable key works; use an unexported struct type to avoid collisions.

Cancellation: the request context is canceled when the client leaves, the route timeout passes, a shutdown deadline hits (these two answer `503`), or after the response is sent. Canceling doesn't stop your function; it makes context-aware calls fail. Pass `r` to every query and HTTP call and timeouts are handled for free (such errors are not reported). Long CPU-only loops must check:

```go
for _, row := range rows {
	if err := r.Err(); err != nil {
		return web.Fail(err)
	}
	total += score(row)
}
```

After the response (quick cleanup only):

```go
r.AfterResponse(func() { os.Remove(path) })
return web.Download(path, "report.pdf")
```

Runs after flush, on success or failure; the context has ended by then and the connection stays busy until it returns.

Background work:

```go
r.Background(func(ctx context.Context) error {
	return webhooks.OrderShipped(ctx, order.ID)   // use this ctx, not r
})

// from a job, command, or scheduled task:
laravel.Background(ctx, func(ctx context.Context) error {
	return webhooks.PostPublished(ctx, post.ID)
})
```

- **Gotcha:** a bare `go func()` given `r` sees its queries fail once the response is sent, and **a panic in it kills the whole app**. Use `r.Background`.
- Background `ctx` carries the app, added values, and the request's `Once` results, and isn't canceled at response end.
- Started inside a transaction, it runs only after commit; rollback discards it.
- Read everything from the request first: the body is closed and uploads are removed once the handler returns.
- Errors and panics are reported; shutdown waits up to `SERVER_SHUTDOWN_TIMEOUT`; in tests a request returns only after its background work finishes. A command waits for its background work before exiting.
- **Not a queue:** no retries, and work is lost on crash or a deploy that outlasts the timeout. Use a queued job for must-happen work (charging cards, receipts). For results within the handler or parallel work, see the concurrency/tasks guide.

Full doc: docs/02-architecture-concepts/03-context.md
