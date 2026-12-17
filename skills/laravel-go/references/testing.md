# Testing

Covers feature testing with `laraveltest` / `webtest`: the test client, requests, sessions/cookies, acting as users, every response assertion (status, redirect, header, content, validation, JSON, Inertia, views, head, errors), database refresh/seeding/assertions, fakes, replacing services, time travel, calling code directly, and console command tests. Read this before writing any `_test.go` for a Laravel Go app.

## Testing

Tests are ordinary Go tests. App tests live in `tests/feature` (package `feature_test`), including tests of jobs, listeners, and commands. Pure logic: plain Go test beside the code.

```go
func TestTheWelcomePageRenders(t *testing.T) {
	client := tests.New(t)
	client.Get("/").AssertOK()
}
```

**`tests/tests.go`** (generated):

```go
func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "APP_DEBUG": "true", "BCRYPT_ROUNDS": "4",
			"BROADCAST_CONNECTION": "discard", "CACHE_STORE": "memory", "FEATURE_STORE": "memory",
			"INERTIA_SSR": "false", "MAIL_MAILER": "log", "OTEL_SDK_DISABLED": "true",
			"QUEUE_CONNECTION": "sync", "SESSION_DRIVER": "memory", "SMS_SENDER": "log",
			"WORKFLOW_STORE": "memory",
		}),
		laraveltest.RefreshDatabase,
	}, with...)
	return laraveltest.New(t, bootstrap.Options(), with...)
}
```

- Each `tests.New` builds a fresh app (own services, clock, sessions, config) → `t.Parallel()` safe.
- Failed assertions report and the test continues; assertions return the response for chaining.
- Background work started by a handler finishes before the request returns.
- Run: `go test ./...`, `go test ./tests/feature -run Invitations`, `-v` for logs of passing tests, `-race` in CI. App logs go to the test.

**Configuration**: reads `.env` (shell wins), or `.env.testing` if present; `APP_ENV=testing`; then `laraveltest.Env` overrides. Missing/empty vars (e.g. `APP_KEY` in CI) get a fresh key and in-memory fallbacks. Per-test: `tests.New(t, laraveltest.Env(map[string]string{"APP_DEBUG": "false"}))`; later Env options layer on top; `""` clears an inherited var. Also reaches your services/packages' env reads.

### Requests

```go
client.Get("/posts?page=2"); client.Delete(path); client.Head(path)
client.Post(path, url.Values{...}); client.Put; client.Patch          // form; nil = no input
client.GetJSON; client.PostJSON(path, v); client.PutJSON; client.PatchJSON; client.DeleteJSON
client.PostBody(path, "application/json", []byte(`...`)); PutBody; PatchBody
client.Do(httptest.NewRequest("POST", "/webhooks/stripe", body))
client.GetRoute("posts.show", &post); client.GetRoute("comments.show", &post, &comment)
client.Route(...); client.SignedRoute(...); client.TemporarySignedRoute("invitations.accept", time.Hour, &inv)
client.WithHeader("Accept-Language", "fr"); client.WithToken("test-token"); client.WithIP("203.0.113.7")
```

- Client sends `Sec-Fetch-Site: same-origin` → passes CSRF without a token. Default IP `192.0.2.1`.
- Uploads: `client.Upload(path, url.Values{...}, webtest.File{Field: "avatar", Name: "avatar.png", Content: png})`; `webtest.FakeFile(field, name, kilobytes)` (zeros — fails `rule.Image`/`rule.Mimes`), `webtest.FakeImage(field, name, w, h)` (valid PNG).

**Cookies & sessions** — client is one browser; keeps cookies across requests. Every test starts with no session.

```go
client.WithSession(map[string]any{"coupon": "WELCOME10"}).Post("/checkout", nil).
	AssertSessionHas("status", "Order placed!").AssertSessionMissing("coupon")
AssertSessionPresent("cart"); AssertSessionWhere("cart", func(cart []int) bool { ... }) // dot keys ok
client.WithCookie("theme", "dark")  // plain value even for encrypted cookies
AssertCookie("theme", "dark"); AssertCookieExpired("tour"); AssertCookiePresent; AssertCookieMissing
phone := client.NewBrowser()       // same app/DB/clock/fakes, separate cookie jar
```

Session assertions only on routes with session middleware (`routes/web.go`). Clients from `WithHeader`, `WithCookie`, `From`, `ActingAs` share cookies. Gotcha: a second `tests.New` is a separate app (different key, transaction, clock), not a second browser.

**Acting as a user**: `user := client.Create(factories.User); client.ActingAs(&user).Get("/dashboard")`. Factory password is `password`. `AssertAuthenticated()`, `AssertAuthenticatedAs(&user)`, `AssertGuest()` read the session — `ActingAs` requests count as guest unless the handler logs in.

**Redirects** — followed automatically (GET with cookies); `AssertRedirect` checks the original redirect, later assertions check the landing page. Validation/session assertions see the pre-redirect session. Stops at external sites. `client.WithoutRedirects()` to inspect `AssertFound()`, `Location` header.

**Redirect back**: `client.From("/sign-up").Post("/sign-up", form).AssertRedirectBackWithErrors("email").AssertSessionHasInput("email", "taylor").AssertSessionMissingInput("password")` (passwords never flashed). `From` sets `Referer`.

### Assertions

- Status: `AssertStatus(code)`, `AssertOK`, `AssertCreated`, `AssertAccepted`, `AssertNoContent` (204 + empty body), `AssertSuccessful`, `AssertClientError`, `AssertServerError`, `AssertBadRequest`, `AssertUnauthorized`, `AssertPaymentRequired`, `AssertForbidden`, `AssertNotFound`, `AssertMethodNotAllowed`, `AssertNotAcceptable`, `AssertRequestTimeout`, `AssertConflict`, `AssertGone`, `AssertUnsupportedMediaType`, `AssertUnprocessable`, `AssertFailedDependency`, `AssertTooManyRequests`, `AssertInternalServerError`, `AssertServiceUnavailable`.
- Redirect: `AssertRedirect(loc)`, `AssertRedirectContains(text)`, `AssertRedirectToRoute(name, params...)`, `AssertRedirectToSignedRoute(name, params...)`, `AssertRedirectBack()`, `AssertRedirectBackWithErrors(fields...)`, `AssertRedirectBackWithoutErrors()`, `AssertMovedPermanently/Found/NotModified/TemporaryRedirect/PermanentRedirect` (only with `WithoutRedirects`).
- Header: `AssertHeader(k, v)`, `AssertHeaderContains`, `AssertHeaderPresent`, `AssertHeaderMissing`, `AssertDownload(name)`.
- Content: `AssertSee`/`AssertDontSee` (raw or escaped), `AssertSeeInOrder(...)`, `AssertSeeText`/`AssertDontSeeText` (tags stripped — use `AssertDontSeeHTML` for markup absence), `AssertSeeTextInOrder`, `AssertSeeHTML`/`AssertDontSeeHTML`.
- Validation (422 JSON or session): `AssertInvalid(fields...)`, `AssertValid(fields...)` (none = all passed), `AssertInvalidMessage(field, text)`, `AssertInvalidIn(bag, fields...)`, `AssertInvalidMessageIn`, `AssertValidIn`.
- Raw: `res.Status`, `res.Header`, `res.Body`, `res.Cookie(name)` (decrypted), `res.JSON[T]()`, `res.Request.Route().Name`.

### JSON APIs

```go
client.GetJSON("/api/users").AssertOK().AssertJSON(map[string]any{
	"data": []any{map[string]any{"name": "Taylor"}}, // subset; list items in order from first
})
AssertJSONPath("data.0.name", "Taylor"); AssertJSONCount("data", 2) // "" = body
AssertJSONPathWhere("meta.total", func(total int) bool { return total >= 2 }); AssertJSONMissingPath("data.0.password")
AssertExactJSON(v); AssertSimilarJSON(v) /* any list order */; AssertJSONFragment(m); AssertJSONMissing(m)
AssertJSONStructure(map[string]any{"data": map[string]any{"*": []any{"id", "name"}}, "meta": []any{"total"}})
AssertExactJSONStructure(...)
body := client.GetJSON(...).JSON[usersResponse]() // fields need json tags
```

Fluent (`go.laravel.com/webtest`) — fails on any unchecked key unless `Etc()`:

```go
client.GetJSON("/api/users/1").AssertJSONMatches(func(j *webtest.JSON) {
	j.Equals("id", 1).Missing("password").
		Scope("team", func(team *webtest.JSON) { team.Has("id").Etc() })
})
```

Methods: `Has`, `HasAny`, `Missing`, `Equals`, `Where(path, func(T) bool)`, `Contains`, `Count`, `CountBetween`, `Scope`, `First`, `Each`, `Etc`.

### Inertia, views, head, errors

```go
AssertInertia("Users/Show").AssertProp("user.name", "Taylor").AssertPropMissing("user.password").AssertPropCount("users", 3)
AssertViewIs("users.index").AssertViewHas("Users.0.Name", "Taylor") // also AssertRenders
AssertTitle("Hello World · Laravel").AssertMeta("og:title", "...").AssertMetaMissing("robots") // HTML <head> or Inertia head prop
AssertError(store.ErrCardDeclined)                                 // errors.Is
AssertErrorWhere(func(err *store.DeclinedError) bool { ... })      // errors.As
AssertReported(...); AssertNotReported(...); AssertNothingReported()
client.AssertReported(...) // errors reported outside a request (jobs via laravel.Report)
```

### Database

`laraveltest.RefreshDatabase` gives each test package a numbered copy (`<db>_test_1`, `_2`, …) of the DB from `DATABASE_URL` (never the dev DB). PostgreSQL/MySQL: user needs CREATE DATABASE permission; SQLite: in-memory per client. Copies persist; rebuilt when code/tests/migrations change (squashed schema file loaded first). No DB? Remove `RefreshDatabase`.

Each client runs in a never-committed transaction (requests, factories, `client.Context()` code; app transactions become savepoints). Gotchas:
- Auto-increment IDs aren't reset — don't assert fixed IDs like `1`.
- Create tables only in migrations (MySQL `CREATE TABLE` commits).
- Rows invisible to other connections (e.g. a worker you start).

```go
user := client.Create(factories.User)
client.Create(factories.User, func(u *models.User) { u.Name = "Taylor" })
posts := client.CreateMany(3, factories.Post.For(user))
client.Seed("posts")            // in transaction; no names = all seeders
laraveltest.SeedOnce("roles")   // in tests.New beside RefreshDatabase; committed once per copy
client.AssertDatabaseHas("imports", db.Values{"id": 7, "status": "failed"}) // nil matches NULL
client.AssertDatabaseMissing(t, v); AssertDatabaseCount(t, n); AssertDatabaseEmpty(t)
client.AssertModelExists(&m); client.AssertModelMissing(&m)
client.OnConnection("reporting").AssertDatabaseCount("audits", 1)
imported := client.Find[models.Import](id); client.Refresh(&imported)
```

`Seed`/`SeedOnce` require `RefreshDatabase`. Every test in a package must use the same `SeedOnce` (put it in `tests.New`). SeedOnce seeders run without the test's fakes.

### Fakes

Build the client, then pass it to the fake's `New` (installs into that app):

`broadcasttest.New`, `eventtest.New`, `httpclienttest.New`, `mailtest.New`, `notificationtest.New`, `processtest.New`, `queuetest.New`, `slacktest.New`, `smstest.New`. Also `laraveltest.FakeDisk("public")`, `feature.Fake(client.Context(), features.NewAPI, true)`.

```go
emails := mailtest.New(client)
dispatched := eventtest.New(client)
client.Post("/orders", url.Values{"total": {"2500"}}).AssertRedirect("/orders")
emails.AssertSent[mails.OrderConfirmed]()
dispatched.AssertDispatched[events.OrderPlaced]()
```

Gotcha: one fake per kind per app — a second `New` of the same package fails the test; reuse the first.

### Replacing dependencies

Swap fields on `services.From(client.Context())` (e.g. `.Billing = billingClient` pointed at an `httptest.NewServer`, or an interface fake). Each test owns its app, so nothing to restore. Warning: replace before the first request that uses it, never mid-request. For services using Laravel's HTTP client, use `httpclienttest` instead.

### Time travel

```go
client.Travel(25 * time.Hour)                     // then time stands still until TravelBack
client.TravelTo(client.Now().AddDate(0, 1, 0))
client.Now(); client.Freeze(); client.FreezeSecond(); client.TravelBack()
```

Affects sessions, cache, signed URLs, rate limits, delayed jobs, model timestamps; per-app clock. Your code must use `date.Now(ctx)`, not `time.Now()`.

### Calling code directly

Pass `client.Context()` (carries app, services, fakes, transaction). As a user: `client.ActingAs(&user).Context()`. Jobs through middleware: `client.Attempt` (see queues). Gotcha: `t.Context()` / `context.Background()` carry no app → Laravel functions **panic**.

### Console commands

```go
client.Command("posts:prune --days=30").AssertSuccessful().AssertErrorOutputContains("Deleted 2 drafts.")
client.Command("user:create",
	laraveltest.Answer("What is the user's name?", "Taylor"),
	laraveltest.Answer("Create the user?", "yes"),
).AssertSuccessful()
```

stdout (`Line`, `Table`) → `AssertOutputContains`; stderr (`Info`, `Success`, `Warn`, `Error`, `Run`'s returned error) → `AssertErrorOutputContains`. Also `AssertOutputMissing`, `AssertErrorOutputMissing`, `AssertNoOutput`.

Full doc: docs/11-testing/01-testing.md
