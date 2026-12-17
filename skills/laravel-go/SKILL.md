---
name: laravel-go
description: Expert guide for building web apps with Laravel for Go (module go.laravel.com, "Laravel Go", beta 0.x, Go 1.27+). Use whenever code imports go.laravel.com, a go.mod requires it, bootstrap/app.go returns laravel.Options, or the user mentions Laravel Go / Laravel for Go. Covers routing, handlers, middleware, validation, html/template views, Inertia, models and query builder, migrations, factories, seeders, auth, sessions, CSRF, queues, events, mail, notifications, cache, scheduling, workflows, testing with laraveltest, and deployment. Bundles the complete official documentation (68 pages + upgrade guide) and per-section cheat-sheets.
---

# Laravel for Go

Laravel for Go is a full-stack framework built directly on `net/http`. Your app is an `http.Handler`, `*web.Request` embeds `*http.Request` **and implements `context.Context`**, and every subsystem (DB, cache, queue, session, auth) is reached through a context.

It is **not** PHP Laravel. Similar names, different APIs. **Never guess an API from PHP Laravel or another Go framework.** Look it up in this order:

1. The cheat-sheet in `references/` for the area (fast, dense, code-first).
2. The full page in `docs/` (complete official text; the cheat-sheets end each section with its `Full doc:` path).
3. The installed module for the exact version in use: `go doc go.laravel.com/<pkg>.<Symbol>` and the module's own docs at `$(go list -m -f '{{.Dir}}' go.laravel.com)/docs`.

`docs/` was captured from laravel.com/go/docs for v0.4.0. If `go.mod` requires a newer version, read `docs/01-getting-started/07-upgrade-guide.md` (or the module's `docs/upgrade.md`) for renamed APIs.

## Reference index

| Task | Cheat-sheet | Full docs |
| --- | --- | --- |
| Install, CLI, `.env` keys and defaults, layout, deploy | `references/getting-started.md` | `docs/01-getting-started/` |
| Request lifecycle, services, the context | `references/architecture.md` | `docs/02-architecture-concepts/` |
| Routes, handlers, middleware, requests, validation, responses, URLs, session, cookies, CSRF, errors, logging, tracing | `references/basics.md` | `docs/03-the-basics/` |
| Inertia, views, **templates and view helpers**, head metadata, Vite | `references/frontend.md` | `docs/04-frontend/` |
| Broadcasting, cache, tasks, console, events, feature flags, storage, HTTP client, packages, processes, queues, rate limiting, scheduling, WebSockets, workflows | `references/digging-deeper.md` | `docs/05-digging-deeper/` |
| Connections, query builder, pagination, schema, migrations, seeding, Redis | `references/database.md` | `docs/06-database/` |
| Models, relationships, factories, search | `references/models.md` | `docs/07-models/` |
| Authentication, authorization, email verification, encryption, hashing, password reset, social login | `references/security.md` | `docs/08-security/` |
| Mail, notifications, Slack, SMS | `references/communication.md` | `docs/09-communication/` |
| Dates and time, lottery, strings and numbers | `references/utilities.md` | `docs/10-utilities/` |
| Testing (HTTP, DB, fakes, time travel, commands) | `references/testing.md` | `docs/11-testing/` |

Search everything at once: `grep -rn "SymbolName" docs/ references/`.

## Mental model

- **Module name is always `app`.** Imports look like `app/models`, `app/handlers/posts`.
- **Nothing is discovered.** Laravel only runs what `bootstrap.Options()` lists: routes, middleware, migrations, seeders, commands, schedule, listeners, jobs, services, view funcs. An unlisted job errors when dispatched; an **unlisted listener is silently never called**.
- **Context first.** Pass `r` (from handlers), the job/command `ctx`, or the transaction's `ctx`. Never `context.Background()` or `t.Context()`; Laravel helpers panic without an application in the context. Your own functions take `ctx context.Context`, not `*web.Request`.
- **Handlers return a response, they don't write one:** `func(r *web.Request) *web.Response`. Failures go out with `web.Fail(err)` (maps validation to 422/redirect, not found to 404, and so on) or `web.Abort(status)`.
- **Time comes from `date.Now(ctx)`**, never `time.Now()`, so tests can time-travel.
- Services (`services/services.go`) are built once and shared by every goroutine. Keep them stateless per request.

## Project layout

```
main.go                 laravel.Run(bootstrap.Options())
bootstrap/app.go        Options(): routes, middleware, Views, ViewFuncs, Drivers, Migrations, Seeders, Commands, Schedule, Listeners, Jobs, Services
routes/web.go           func Web(route *routing.Router, cfg *config.Config)   (session + CSRF + encrypted cookies)
routes/api.go           func API(...)   stateless, auto-prefixed /api
handlers/<resource>/    one package per resource: Index Create Store Show Edit Update Destroy
models/                 structs embedding model.Model; models.CurrentUser(ctx)
database/migrations/    func createXTable(ctx) error + listed in migrations.All
database/factories/     factory.New(func(fake *factory.Faker) models.X {...})
database/seeders/       []laravel.Seeder{{Name, Run}}
resources/views/        html/template views (embedded via resources.Views)
public/                 served automatically for unmatched GET/HEAD
services/               Services struct, New(env, app), From(ctx)
tests/tests.go          tests.New(t) wraps laraveltest.New with test env overrides
```

Don't create a package named `middleware` (it collides with `go.laravel.com/middleware`). Put middleware in the feature package it belongs to. An action that isn't CRUD becomes its own resource package (`handlers/orderstatuses` with `Update`), not a custom verb.

## Commands

With the CLI: `laravel <cmd>`. Without it, every command works through the app itself: `go run . <cmd>` (or a built binary `./app <cmd>`). Add `-n` for non-interactive runs.

```
go run . serve                  # http://127.0.0.1:8000  (SERVER_HOST=0.0.0.0 in containers)
go run . key:generate           # sets APP_KEY in .env
go run . migrate [-n] [--force] # --force in production deploys
go run . migrate:fresh -n       # drop everything, re-run
go run . db:seed -n
go run . route:list
go run . make:migration create_posts_table | make:job | make:command
go run . queue:work             # queue:restart after deploys
go test ./... -count=1          # -count=1: Go's test cache ignores .env changes
```

## The core patterns

### Routes

```go
func Web(route *routing.Router, cfg *config.Config) {
	route.Redirect("/", "/dashboard")

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")       // "login" is the name auth.Authenticate redirects to
		route.Post("/login", sessions.Store).Name("login.store")
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/dashboard", dashboard.Show).Name("dashboard") // RedirectIfAuthenticated / RedirectIntendedRoute target
		route.Resource("posts", routing.Resource{                 // posts.index … posts.destroy, param {post}
			Index: posts.Index, Create: posts.Create, Store: posts.Store,
			Show: posts.Show, Edit: posts.Edit, Update: posts.Update, Destroy: posts.Destroy,
		})
		route.Put("/posts/{post}/status", poststatuses.Update).Name("posts.status.update")
	})

	route.Fallback(func(*web.Request) *web.Response { return web.Abort(http.StatusNotFound) })
}
```

Other router methods: `Prefix`, `Name` (name prefix), `Where`, `Without`, `Timeout`, `Limits`, `Singleton`, `View`, `Static`, `Handle` (plain `http.Handler`).

### Handler with validation

```go
type PostForm struct {
	Title string `json:"title"`                       // json tags are the input names
	Email string `json:"email" transform:"lowercase"` // transforms run before rules
	Body  string `json:"body"`

	ignore *models.Post // unexported: not bound from input
}

func (f *PostForm) Rules() validation.Rules {
	unique := model.Unique[models.Post]("slug")
	if f.ignore != nil {
		unique = unique.Ignore(f.ignore) // allow the record's own value on update
	}
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(255)),
		rule.Field(&f.Body, rule.Required),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[PostForm]() // browsers: redirect back with errors + old input; JSON: 422
	if err != nil {
		return web.Fail(err)
	}
	post := models.Post{Title: form.Title, Body: form.Body} // never validate straight into the model
	if err := model.Create(r, &post); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("posts.show", &post).With("status", "Post created.") // flash
}

func Update(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r) // binds {post}; 404 when missing
	if err != nil {
		return web.Fail(err)
	}
	form := PostForm{ignore: &post}
	if err := r.ValidateInto(&form); err != nil { // pre-populated form value
		return web.Fail(err)
	}
	post.Title, post.Body = form.Title, form.Body
	if err := model.Save(r, &post); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("posts.show", &post).With("status", "Saved.")
}
```

- Query strings: `filters, err := r.Query[Filters]()`. Optional fields that fail a rule fall back to their zero value, so `?status=bogus` doesn't error. `rule.In(...)` on a filter field is therefore safe.
- Named error bags for pages with several forms: `r.ValidateIn[T]("password")`, read in views with `{{error "field" "password"}}`.
- Rules (`go.laravel.com/validation/rule`): `Required`, `Email`, `Max`, `Min`, `Between`, `In`, `NotIn`, `Confirmed`, `Regex`, `Date`, `After`, `Same`, `Exists`, `Unique`, `Each`, `When`, `Message`, `Bail`, … Also `model.Unique[T]()`, `hash.Password` (bcrypt's 72-byte limit), `auth.CurrentPassword`.
- Most rules skip empty values. Add `rule.Required` when empty must fail.

Response builders (`go.laravel.com/web`): `View`, `JSON`, `Text`, `HTML`, `Redirect`, `RedirectRoute`, `Back`, `Created`, `NoContent`, `Download`, `File`, `Stream`, `StreamJSON`, `Abort`, `Fail`, `Invalid`. Chain `.With(k, v)` (flash), `.WithStatus`, `.WithHeader`, `.WithCookie`, `.WithInput`, `.WithErrors`, `.Fragment(name)` (htmx partials).

### Models and queries

```go
type Order struct {
	model.Model                                  // embed for model features

	ID         int64     `json:"id"`
	CustomerID int64     `json:"customer_id"`    // column = snake_case(field)
	SKU        string    `json:"sku" db:"sku"`   // tag acronyms explicitly; don't trust the conversion
	Status     string    `json:"status" db:",default"` // omit zero value so the DB default applies
	ShippedAt  *time.Time `json:"shipped_at"`    // nullable -> pointer
	PlacedAt   time.Time `json:"placed_at"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`

	Customer *Customer `json:"customer,omitzero" model:"belongs_to"`
	Items    []Item    `json:"items,omitzero" model:"has_many"`
}
```

```go
orders, err := model.Query[models.Order]().
	With("customer").                               // eager load; NOTHING is lazy-loaded
	WhereEqIf(status != "", "status", status).
	When(search != "", func(q *model.Builder[models.Order]) *model.Builder[models.Order] {
		return q.WhereGroup(func(q *model.Builder[models.Order]) *model.Builder[models.Order] {
			return q.WhereLike("number", "%"+search+"%", false).OrWhereLike("email", "%"+search+"%", false)
		})
	}).
	Latest("placed_at").OrderByDesc("id").           // deterministic order for pagination
	Paginate(r, r.Page(15))                          // reads ?page=; .WithQueryString() keeps filters in links

n, err := model.Query[models.Order]().WhereEq("status", "paid").Count(r)
sum, err := model.Query[models.Order]().Sum[int64](r, "total_cents")
o, err := model.Find[models.Order](r, id)
err = model.Update(r, &o, map[string]any{"status": "shipped"})
err = model.Delete(r, &o)
err = model.Load(r, &o, "customer", "items")
err = model.InsertMany(ctx, orders) // bulk: skips hooks, events, search sync
rows, err := db.Table("orders").SelectRaw("status, count(*) as total").GroupBy("status").Get[StatusRow](r)
```

Builder also has `WhereIn`, `WhereNull`, `WhereBetween`, `WhereDate`, `WhereColumn`, `WhereBelongsTo(&parent)`, `Has`, `HasWhere`, `WithCount`, `OrderByCount`, `Pluck[V]`, `Value[V]`, `Exists`, `Chunk`, `Cursor`, `LockForUpdate`, `SimplePaginate`, `CursorPaginate`, `ToSQL`. Run `go doc go.laravel.com/model.Builder` for the full list.

Money: use `int64` cents (format with `number.Cents(c, "USD")`) or `numeric.Decimal`. Never `float64`.

Transactions: `db.Transaction(ctx, func(ctx context.Context) error {...})`. Use the **inner** `ctx` for every call inside; using `r` silently runs outside the transaction. Events, jobs and mail dispatched with the inner ctx wait for commit.

### Migrations, factories, seeders

```go
func createOrdersTable(ctx context.Context) error {
	return schema.Create(ctx, "orders", func(table *schema.Blueprint) {
		table.ID()
		table.String("number").Unique()
		table.ForeignID("customer_id").Constrained().CascadeOnDelete()
		table.BigInteger("total_cents")
		table.String("status").Index()
		table.Boolean("active").Default(true)
		table.Timestamp("placed_at").Nullable()
		table.Timestamps()
	})
}
// migrations.All = append(..., db.Migration{Name: "0002_01_01_000000_create_orders_table", Run: createOrdersTable})
```

Migrations are forward-only (no down). Never edit one that has already run; add a new one.

```go
var Customer = factory.New(func(fake *factory.Faker) models.Customer {
	return models.Customer{Name: fake.Name(), Email: fake.Unique().Email(), CreatedAt: fake.Past(90 * 24 * time.Hour)}
})
customers, err := factories.Customer.CreateMany(ctx, 50)
user, err := factories.User.Create(ctx, func(u *models.User) { u.Email = "admin@example.com" }) // password: "password"
order, err := factories.Order.For(customer).For(product).Create(ctx)
```

Faker: `Name FirstName LastName Email Company City Country Words Sentence Paragraph Number Float Decimal Boolean Pick[T] Past Future Between Now UUID ULID Alphanumeric Password Unique()`.

### Views (server-rendered, no JavaScript needed)

`web.View("customers.index", page)` renders `resources/views/customers/index.html` (dots are directories). Pass a **struct**: the compiler checks fields, while a misspelled map key renders nothing.

```html
<!-- layout.html -->
<head>{{block "head" .}}{{head}}{{end}}</head>
<body>
  {{with user}}{{.Name}}{{end}}
  {{with session "status"}}<div class="alert">{{.}}</div>{{end}}
  {{block "content" .}}{{end}}
</body>

<!-- customers/form.html -->
{{template "layout" .}}
{{define "head"}}{{head "Edit customer"}}{{end}}
{{define "content"}}
<form method="POST" action="{{route "customers.update" "customer" .Customer.ID}}">
  {{csrfField}} {{methodField "PUT"}}
  <input name="email" value="{{old "email" .Customer.Email}}">
  {{with error "email"}}<p class="error">{{.}}</p>{{end}}
  <select name="category">{{range .Categories}}<option{{if selected "category" . $.Customer.Category}} selected{{end}}>{{.}}</option>{{end}}</select>
  <input type="hidden" name="active" value="0"><input type="checkbox" name="active" value="1"{{if checked "active" 1 .Customer.Active}} checked{{end}}>
</form>
{{template "components.pager" .Customers}}   {{/* include another view; build args with dict */}}
{{end}}
```

Built-in helpers: `route url csrfField csrfToken methodField old error errors selected checked session shared user auth guest can cannot feature config head vite viteAsset dict list render merge`. Formatting: `upper lower title date forHumans compactForHumans now default round join first last sort reverse unique pluck groupBy batch sum min max seq`.

Your own funcs go in `ViewFuncs: func(ctx context.Context) template.FuncMap {...}` in `bootstrap/app.go`. Typical additions: `"money": func(c int64) string { return number.Cents(c, "USD") }`, `str.Limit`, `str.Plural`.

Pagination in a view: either `{{template "pagination::links" .Posts}}` (Tailwind-styled) or your own markup from `.Links` (`URL Label Page Active`), `.CurrentPage`, `.LastPage`, `.Total`, `.Items`.

Charts with no JS: compute geometry (x, y, height, labels) in Go and draw `<svg><rect x="{{.X}}" …>` in the view. Keep math out of templates.

Error pages: `resources/views/errors/404.html`, `4xx.html`, `5xx.html` receive a `web.ErrorPage` (`.Status .Title .Message`).

Template traps:
- Reading a field through a nil pointer (an unloaded `belongs_to`) fails the render on that line only. Load relations with `With(...)` and test every branch.
- Structs (even a zero `time.Time`) are truthy in `{{if}}`. Use `{{if not .T.IsZero}}`.
- A func taking `string` fails on a named string type (`type Status string`). Accept `any`.
- `csrfField`, `old`, `error`, `session`, `auth`, `can` and `head` fail outside a request (mail views, jobs, commands).
- Debug mode reloads views from disk. Production uses the embedded copy, parsed at startup, so a syntax error stops boot.

For Inertia/React instead of Go views, see `references/frontend.md` (`inertia.Render("Posts/Index", inertia.Props{...})`).

### Auth

```go
// bootstrap/app.go
Middleware: func(m *laravel.Middleware, cfg *config.Config) { m.Web.Append(auth.Session[models.User]{}) },

// login
if err := auth.AttemptThrottled(r, form.Email, form.Password, form.Remember, rate.PerMinute(5)); err != nil {
	return web.Fail(err) // wrong credentials -> validation error on "email"
}
return auth.RedirectIntendedRoute("dashboard")

// logout
if err := auth.Logout(r); err != nil { return web.Fail(err) }

user := models.CurrentUser(r)                 // *models.User or nil
hashed, err := hash.Make(r, plain)            // before storing passwords
err = auth.UpdatePassword(r, newPassword)     // also signs out other devices
err = auth.Login(r, &user, remember)          // log in a user you already have
```

Authorization uses `auth.Ability[models.User]` policies with `auth.Authorize(r, ability)` in handlers and `{{if can (updatePost .)}}` in views (register the policy func in `ViewFuncs`). Hiding a link never replaces `auth.Authorize`. Authentication is not authorization, and validation is not authorization either.

### Testing

```go
func TestCustomersCanBeCreated(t *testing.T) {
	client := tests.New(t)                       // fresh app; SQLite = new in-memory DB per client
	user := client.Create(factories.User)

	client.ActingAs(&user).Post("/customers", url.Values{"name": {"Ada"}, "email": {"ADA@x.io"}}).
		AssertInvalid("company").                // or AssertValid(), AssertRedirect(...), AssertSessionHas(...)
		AssertInvalidMessage("company", "required")

	client.AssertDatabaseHas("customers", db.Values{"email": "ada@x.io"})
}
```

- Requests: `Get Post Put Patch` (form `url.Values`), `Delete(url)` (no body), `PostJSON`, `Upload`, `Do`. Use `client.Route("posts.show", &post)` for URLs.
- Assertions: `AssertOK AssertStatus AssertRedirect AssertSee AssertDontSee AssertViewIs AssertViewHas("Field.0.Name", v) AssertJSON AssertInvalid AssertValid AssertSessionHas AssertAuthenticatedAs AssertGuest AssertDatabaseHas AssertDatabaseCount AssertModelMissing`.
- `client.Now()`, `client.Travel(...)`, `client.Refresh(&m)`, `client.Find[T](id)`, `client.Context()`. Use these and never `t.Context()`.
- A request sent with `ActingAs` counts as a guest for `AssertAuthenticated`. A second visitor is `client.NewBrowser()`, not another `tests.New`.
- Fakes: `queuetest`, `mailtest`, `eventtest`, `notificationtest`, `httpclienttest`, … Each can be installed once per client.

## Top gotchas (from the whole docs set)

1. `APP_DEBUG=false` and `APP_ENV=production` in production. Debug pages leak stack traces.
2. Production serves only the `APP_URL` host (others get 400 unless listed in `TrustHosts`). Behind a load balancer, configure `m.Proxies`, or `r.IP()` and https URLs break.
3. Global middleware runs before routing and the session. Calling `r.Session()` on a sessionless (api) route panics.
4. Route timeouts (30s default) cancel the context but don't stop your handler, so pass `r` to every query.
5. Only 5xx errors are reported. Wrap causes with `fmt.Errorf("…: %w", err)`, which keeps the status.
6. Column names are snake_case of the field, and acronyms split (`GitHubToken` → `git_hub_token`). Add a `db:"…"` tag when that's wrong. The `db` and `json` tags are independent.
7. Unknown columns or relation names in model queries **panic**. Allowlist user-chosen sort and filter columns.
8. `like` is case-sensitive on PostgreSQL. Use `WhereLike(col, pattern, false)` or `transform:"lowercase"` on emails.
9. Query-level `Update`/`Delete`, `InsertMany` and `Upsert` skip hooks, events, timestamps and search sync.
10. Plain `go func()` with `r` breaks once the response is sent, and a panic in it kills the process. Use `r.Background` / `laravel.Background`, or a queued job when it must survive.
11. Jobs default to one attempt. Set retries or backoff explicitly. Workers run old code until `queue:restart`.
12. Locks, unique jobs, rate limits and scheduler overlap need a **shared** cache store (`database`/`redis`), not `memory`.
13. Renaming a Go type breaks stored data (queued jobs, morph types, workflows, feature flags) unless you add `JobName()` / `MorphName()` / `WorkflowName()`.
14. Mailable `Build()` and notification `Messages()` get no ctx. Pass data and URLs in as fields.
15. `Send` mail doesn't wait for the transaction; `Queue` does.
16. Changing the password hash in any way (including raising `BCRYPT_ROUNDS`) signs the user out on other devices.
17. Encrypted columns (`crypt.Encrypted[T]`) must be `json:"-"`, can't be queried, and need a `text` column.
18. The session is saved before a streamed body is sent, so change the session before returning `web.Stream`.
19. CSRF only checks non-GET/HEAD/OPTIONS methods. Never change data in a GET handler.
20. The cookie session driver is limited to 4 KB and can't revoke a session on logout.

## Workflow for a new feature

1. Read the cheat-sheet section for every subsystem you'll touch. Open the full doc when a detail matters.
2. Migration → model → factory → handler package → route (named) → view → feature test.
3. List anything new in `bootstrap/app.go` / `All` slices (migrations, jobs, listeners, commands, view funcs).
4. `gofmt -w . && go vet ./... && go test ./... -count=1`, then `go run . migrate -n` and load the page.
5. When unsure of a signature: `go doc go.laravel.com/<pkg>.<Type>.<Method>`. It's the source of truth for the installed version.
