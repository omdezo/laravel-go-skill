# Frontend

What this covers: everything that produces HTML or a page for the browser — Inertia (React/Vue/Svelte SPA pages from Go handlers), server-rendered views (`html/template`), the template language and Laravel's template helpers, `<head>` metadata/SEO, and Vite asset bundling. Read this when writing a handler that returns a page, editing `resources/views/*.html` or `resources/js/pages/*`, wiring `inertia.Middleware`, setting titles/OG tags, or debugging missing assets/CSP.

## Inertia

Package `go.laravel.com/inertia`. Handlers render a page component (`resources/js/pages/<Name>.tsx`) with props; no JSON API needed. New apps ship React + TS + Tailwind + Vite with the middleware already wired.

```go
import ("go.laravel.com/inertia"; "go.laravel.com/model"; "go.laravel.com/web"; "app/models")

func Show(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r)
	if err != nil { return web.Fail(err) }
	return inertia.Render("Posts/Show", inertia.Props{"post": post})
}
// no props beyond shared data:
return inertia.Render("Dashboard")
// no handler at all (routes/web.go):
route.Inertia("/about", "About")
```

**Middleware** (`bootstrap/app.go`, appended to `web` group after auth). All fields optional: `Share`, `ErrorPage`, `RootView`, `Version`, `EncryptHistory`, `AllErrors`, `RootID`, `PreserveBigIntegers`.

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Web.Append(auth.Session[models.User]{})
	m.Web.Append(inertia.Middleware{Share: share, ErrorPage: "Error"})
},

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":      config.From(r).App.Name,
		"status":    r.Session().Get("status"),
		"auth.user": models.CurrentUser(r), // null for guests
	}, nil
}
```
> **Gotcha:** `inertia.Render` on a route without `inertia.Middleware` (e.g. `routes/api.go`) returns a server error.
> **Gotcha:** If `createInertiaApp` mounts somewhere other than `app`, set `RootID`.

**Root view** — default `resources/views/app.html`; data is `inertia.Root` with `.Body`, `.Head`, `.Component`, `.Props`, `.URL`, `.Version`, `.Data`.
```html
<head>
    <meta charset="utf-8">
    {{viteReactRefresh}}
    {{vite "resources/js/app.tsx" (print "resources/js/pages/" .Component ".tsx")}}
    {{.Head}}
</head>
<body>{{.Body}}</body>
```
- Root-only data (not a prop): `inertia.ViewData(r, "theme", "dark")` → `{{.Data.theme}}` (full page loads only).
- Other root view: `inertia.Middleware{RootView: "layouts.inertia", ...}`.
> **Gotcha:** Outside debug mode the Vite build is read once at startup — restart after rebuilding assets.

**Typed pages** — struct with `json` tags + `Component() string` (satisfies `inertia.Page`); fields may be `*inertia.Prop`:
```go
type ShowUserPage struct {
	User     models.User   `json:"user"`
	CanEdit  bool          `json:"canEdit"`
	Posts    *inertia.Prop `json:"posts"`
	Activity *inertia.Prop `json:"activity"`
}
func (ShowUserPage) Component() string { return "Users/Show" }
return inertia.RenderPage(ShowUserPage{User: user, CanEdit: true,
	Posts: inertia.Defer(posts.Get), Activity: inertia.Lazy(activity.Get)})
```

**Props** — `inertia.Props` is a map; dotted keys nest (`"auth.permissions"`). Keys keep exact casing (use camelCase). An omitted key is absent; a nil pointer is `null`. Add conditionally with `props["x"] = ...` before render. Every prop is visible in the browser — hide fields with `json:"-"`.
- Integers > 9007199254740991: `PreserveBigIntegers: true` on middleware, or `inertia.PreserveBigIntegers(r)` / `inertia.PreserveBigIntegers(r, false)` per page → client gets `BigInt` (type as `bigint`).

**Prop functions** take `context.Context` and return `(T, error)` — pass a query's `Get` directly, or `func(ctx context.Context) (int, error) {...}`. They run after the handler returns, at render time, with the request's context. An error fails the page like `web.Fail`.

| Prop | Behavior |
| --- | --- |
| `inertia.Defer(fn[, group])` | Omitted on first load, fetched in a background request after mount (all deferred in one request unless grouped). `.Rescue()` = report & omit on error. Frontend: `<Deferred data="posts" fallback={...}>` |
| `inertia.Lazy(fn)` | Evaluated only when the response includes the prop. A plain func in Props is lazy too. |
| `inertia.Optional(fn)` | Only on a partial reload that asks for it. Pair with `<WhenVisible data="comments" fallback={...} buffer={500}>` |
| `inertia.Always(v)` | Included even in partial reloads that didn't ask. |
| `inertia.Merge(v)` | Appended client-side. `.Prepend()`, `.MatchOn("id")`, `.AppendAt("data")` (paginator). `inertia.DeepMerge(v)` merges at every depth. |
| `inertia.Once(v)` | Cached on client. `.For(24*time.Hour)`, `.Until(t)`, `.Fresh(cond)`. |
| `inertia.Scroll(fn)` | Wraps a paginator for `<InfiniteScroll>`. |

Combine: `inertia.Defer(fn).Merge()`, `inertia.Defer(posts.Get, "posts").Rescue()`.

**Shared data** — `Share` runs before every handler; a page prop overrides a shared one of the same name. Keep it lean. Wrap expensive/handler-mutated values in `inertia.Lazy`:
```go
"cartCount": inertia.Lazy(func(context.Context) (int, error) {
	cart, _ := r.Session().Value[[]string]("cart"); return len(cart), nil
}),
```
Per route group: `inertia.Share(r, "team", team)` from middleware/handler (dotted keys merge into shared objects).
> **Gotcha:** `Share` reads the user before the handler — always redirect after login/logout.

**Links/prefetch** (frontend): `<Link href="/logout" method="post" as="button">`, `<Link href="/dashboard" prefetch>` (hover >75ms), `prefetch="mount" cacheFor="1m"`. Skip side effects on prefetch: `if !r.IsPrefetch() { ... }`.

**Forms** — `<Form action="/posts" method="post">{({errors, processing}) => ...}</Form>` or `useForm({...})` + `post("/posts")`. Handler: `form, err := r.Validate[StorePost]()` → on error `web.Fail(err)` redirects back with `errors` prop (first message per field; `AllErrors: true` → lists). Form struct may have `Authorize(r *web.Request) error` and `Rules() validation.Rules`. Manual error: `return web.Invalid("name", "This name is already in use.")`.
- Flash (in page's `flash`, not props; not replayed on Back): `inertia.Flash(r, "toast", "User created!")` then `web.Back()` (or before `inertia.Render`). React: `usePage().flash` (typed `unknown`).
- Redirects: `web.Redirect`, `web.Back()`, `web.RedirectRoute("posts.show", &post)`; middleware turns 302→303 after PUT/PATCH/DELETE. External URL / force full reload: `inertia.Location("https://...")`.

**Polling**: `usePoll(5000)`; `const {start, stop} = usePoll(5000, {only: ["notifications"]}, {autoStart: false})`.

**Live props** — refresh a prop when a broadcast event fires (default: partial reload, at most 1/sec).
```go
type OrderUpdated struct{ OrderID int64 `json:"order_id"` }
func (e OrderUpdated) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private(fmt.Sprintf("orders.%d", e.OrderID))}
}
"order": inertia.Lazy(func(ctx context.Context) (models.Order, error) {
	return model.Find[models.Order](ctx, id)
}).Live(OrderUpdated{OrderID: id}),                          // all BroadcastOn channels
"orders": inertia.Defer(model.Query[models.Order]().Latest("id").Get).
	LiveOn(broadcast.Private("orders"), events.OrderUpdated{}). // one channel; zero-value event ok
	Throttle(5 * time.Second),
```
- `Live` only reads channels/name, doesn't broadcast. Works with Defer/Optional/Once/Always and `inertia.Live(value, event)`; **merge props can't be live**.
- Push values instead of reloads: event method `BroadcastProps() any` returning `map[string]any{"order": ...}`.
- Client: needs `npm install @inertiajs/react@^3.11.0 @inertiajs/vite@^3.11.0`; `configureEcho({broadcaster: 'reverb', namespace: false})` then `createInertiaApp({ live: echo(), ... })` (`import { echo } from '@inertiajs/react/echo'`). Local: `laravel reverb:start` + queue worker. `broadcast.ToOthers` ctx skips the originating tab.
> **Warning:** Every subscriber gets the same payload — only broadcast prop values everyone may see.

**Error pages** — `ErrorPage: "Error"` renders `resources/js/pages/Error.tsx` with `error: {status, message}` (message = reason phrase, except 403 = error's message). JSON requests still get JSON; debug mode still shows debug page. New apps end `routes/web.go` with a fallback so 404s run the middleware:
```go
route.Fallback(func(*web.Request) *web.Response { return web.Abort(http.StatusNotFound) })
```
Dedicated error page: give the error type `Respond(r *web.Request) *web.Response` returning `inertia.Render("Billing/CardDeclined", ...).WithStatus(http.StatusPaymentRequired)`.

**Expired CSRF** (403 `middleware.ErrCSRFTokenMismatch`; CSRF runs before inertia middleware) — set `Errors: web.Errors{Render: renderError}`:
```go
func renderError(r *web.Request, err error) *web.Response {
	if errors.Is(err, middleware.ErrCSRFTokenMismatch) && r.Header.Get("X-Inertia") != "" {
		return web.Back().WithStatus(http.StatusSeeOther).With("status", "The page expired. Please try again.")
	}
	return nil
}
```
Keep all three parts (errors.Is, X-Inertia check, 303 — 302 isn't converted yet here). Notice arrives as `props.status` via `share`. Frontend alternative: `router.on("httpException", ...)` checking header `x-csrf-error === "token-mismatch"`.

**History encryption**: `EncryptHistory: true` + `inertia.ClearHistory(r)` on logout; per page `inertia.EncryptHistory(r)` / opt out `inertia.EncryptHistory(r, false)`. Needs HTTPS or localhost (Web Crypto).

**Asset versioning**: default = hash of Vite manifest; custom `Version: func(r *web.Request) string { return os.Getenv("RELEASE") }`.

**SSR**: `INERTIA_SSR=true` (off by default). Dev: Vite renders while `npm run dev`. Prod: `npm run build:ssr`, run `node bootstrap/ssr/app.js`; default `http://127.0.0.1:13714`, override `INERTIA_SSR_URL`. Failures log and fall back to CSR.

**DevTools**: `INERTIA_DEVTOOLS_ENABLED=true` (records only with `APP_ENV=local` + loopback); remote hosts `INERTIA_DEVTOOLS_HOSTS=*.ngrok.app`.

**Testing**:
```go
client.GetRoute("users.show", &user).AssertOK().AssertInertia("Users/Show").
	AssertProp("user.name", "Taylor").AssertPropMissing("user.password")
client.Get("/posts").AssertInertia("Posts/Index").AssertPropCount("posts", 3)
link := client.Get("/events/7").AssertOK().Prop[string]("inviteLink") // also Flash[T]
page := client.Get("/posts/1").AssertPropMissing("reviews")
page.ReloadOnly("reviews").AssertProp("reviews.0.rating", 5)          // also ReloadExcept, Reload
client.Get("/dashboard").AssertDeferred("stats").LoadDeferredProps().AssertProp("stats.visits", 120)
page.LoadDeferredGroups("sidebar")
```
Also `AssertFlash(path, want)`, `AssertInertiaMatches(func(props *webtest.JSON){...})` with `Count`, `First`, `Each`, `Equals`, `Where`, `Scope`, `Has`, `Missing`, `Etc()`; `AssertTitle`, `AssertMeta`. `AssertInertia` also checks the page file exists. Scoped functions fail on unasserted props unless `.Etc()`.

Full doc: docs/04-frontend/01-inertia.md

## Views

Server-rendered HTML in `resources/views/*.html` with Go `html/template` (context-aware escaping). Use for htmx/server pages, Inertia's root view, HTML emails.

```go
import "go.laravel.com/web"
return web.View("greeting", "James")      // view reads data as `.`
return web.View("about", nil)
return web.View("admin.profile", user)    // resources/views/admin/profile.html
route.View("/about", "about", nil)        // static page, routes/web.go
```
- Dot notation = directories; **don't put dots in file names**. Include: `{{template "admin.sidebar" .}}`.
- Missing view or missing field → `500` (debug page names view + line).
- `view.Exists(r, name)` checks app + package views. `view.Render(r, name, data)` returns `([]byte, error)` (in jobs/commands pass `ctx`). Package `go.laravel.com/view`.
> **Warning:** Without a request, `csrfField`, `auth`, `head` fail — a view extending a layout that calls `head` can't render from a job/command; give it a request-free layout.

**Data**: pass a struct (only exported fields/methods readable; compiler-checked). `map[string]any` works but misspelled keys render nothing.
- Global values: `{{config.Mail.FromAddress}}`, or custom funcs via `ViewFuncs` in `bootstrap/app.go`.
- Per-request: middleware `return next(view.Share(r, "team", team))` (returns a copy — pass it on); view reads `{{with shared "team"}}{{.Name}}{{end}}`. Closer-to-handler middleware wins on name clash. Register: `m.Web.Append(web.MiddlewareFunc(teams.ShareCurrent))`. Logged-in user is always `{{user}}`.
- Trusted HTML: pass `template.HTML(...)`. **Never** for unsanitized user input (XSS).

**Fragments** (htmx): render one `{{define "form"}}` block:
```go
res := web.View("posts.create", "")
if r.Header.Get("HX-Request") != "" { res = res.Fragment("form") }
// on validation failure, without redirect:
invalid, ok := errors.AsType[*web.InputError](err)
return web.View("posts.create", form.Title).Fragment("form").WithErrors(invalid).WithStatus(http.StatusUnprocessableEntity)
```
> **Gotcha:** No redirect → no flashed old input; pass typed values yourself (`{{old "title" .}}`). htmx doesn't swap 422 by default — configure it.

**Reloading/deploying**: debug mode reads from disk and hot-reloads (browser reloads during `npm run dev`). Otherwise views are embedded (`resources/resources.go` → `Views` option); all parsed at startup — a syntax error stops the app naming the file.

**Package views**: in `Register(app *laravel.Registrar) error`: `files, err := fs.Sub(views, "views"); app.Views("inspire", files)` → `inspire::quote`. Override at `resources/views/vendor/inspire/quote.html`; copy with `laravel vendor:publish inspire quote`. Mail components live in the `mail` namespace.

**Testing**: `AssertViewIs("users.index")`, `AssertViewHas("Users.0.Name", "Taylor")`, `AssertViewMissing`, `AssertViewPresent`, `AssertViewWhere("Users", func(users []models.User) bool {...})` (only data passed to `web.View`, not shared), `AssertSee` (matches escaped/unescaped), `AssertRenders("greeting", "James")`.

Full doc: docs/04-frontend/02-views.md

## Templates

`html/template` syntax (see `text/template` docs) + Laravel helpers. `.` = the view's data; `$` = root data inside loops/withs.

**Display/escaping**
- `{{.Title}}`, `{{.User.Name | upper}}`, `{{len .Orders}}`, `{{config.App.Name}}`, attributes `alt="{{.User.Name}}"` (quote them).
- `javascript:` URLs render as `#ZgotmplZ`. Booleans print `true`/`false`. Slices print Go-style (`[go web]`) → `{{.Tags | join ", "}}`.
- Missing field or field through a nil pointer **fails the render**; guard with `{{with .User}}Hello, {{.Name}}{{else}}Hello, guest{{end}}`. Map missing key = empty. A nil pointer alone renders `<nil>` → `{{.Bio | default "No bio yet."}}`.
- Inside `<script>`: `const points = {{.Points}};` (auto JS-encoded). In JS attributes: `x-data="{{json .Chart}}"`. **Never use `json` inside `<script>`** (becomes a string).
- Literal braces (Vue): ``{{`{{ message }} from {{ sender }}`}}``. HTML comments are stripped; use `{{/* note */}}`. Outlook conditionals: `mso` (mail).

**Expressions**: strings `"..."`/raw backticks; `{{$zones := list "UTC" "America/Chicago"}}`, `{{$sizes := dict "small" 12 "large" 18}}`; `index .Settings "first-name"`, `(index .Orders 0).Number`, `(last .Orders).Number`, `slice .Items 1 3`, `len`. Methods: `{{.CreatedAt.Format "January 2, 2006"}}` (a method returning a non-nil error fails the render).

| Function | Meaning |
| --- | --- |
| `eq ne lt le gt ge` | `eq .Status "paid"`; `eq .Status "paid" "refunded"` = matches any |
| `and or not` | `and` stops at first empty: `and .User .User.Verified` is guest-safe |
| `print`, `printf` | `print "Order #" .ID`, `printf "%.2f" .Average` |
| `x \| f` | pipeline, x becomes last arg |
| `(...)` | grouping: `len (index .Orders 0).Items` |
> **Gotcha:** comparing different types (`1` vs `"1"`) fails: "incompatible types for comparison". No arithmetic — use `sum` or compute in Go. Inline choice: `{{if .Active}}Active{{else}}Inactive{{end}}`.

**Control**: `{{if}}{{else if}}{{else}}{{end}}`, `{{if not .User.Verified}}`, `{{if eq config.App.Env "production"}}`. Empty = `false`, `0`, `""`, empty/nil slice or map, nil pointer/interface. **Structs are never empty** (even zero `time.Time`) → `{{if not .ShippedAt.IsZero}}` or use `*time.Time`.
```html
{{range $user := .Users}}<li>{{$user.Name}} of {{$.Team.Name}}</li>{{else}}<li>No users yet.</li>{{end}}
{{range $name, $score := .Scores}}{{$name}}: {{$score}}{{end}}   {{/* maps iterate in key order */}}
{{range $i, $tag := .Tags}}{{if $i}}, {{end}}{{$tag}}{{end}}     {{/* index from 0; first is "empty" */}}
{{range .Users}}{{if not .Active}}{{continue}}{{end}}{{if gt .Rank 10}}{{break}}{{end}}<li>{{.Name}}</li>{{end}}
{{$total := sum "Total" .Orders}}   {{$status = .Status}}  {{/* := declares, = reassigns (persists across iterations/after loop) */}}
{{with .Coupon}}<p>Coupon {{.Code}} applied.</p>{{end}}
```

**Layouts**
```html
<!-- resources/views/layout.html -->
<!DOCTYPE html><html lang="en"><head>
    <meta charset="utf-8">
    {{block "head" .}}{{head}}{{end}}
    {{vite "resources/css/app.css"}}
</head><body>
    {{block "sidebar" .}}<nav><a href="/users">Users</a></nav>{{end}}
    <main>{{block "content" .}}{{end}}</main>
</body></html>

<!-- resources/views/users/index.html -->
{{template "layout" .}}
{{define "content"}}<ul>{{range .Users}}<li>{{.Name}}</li>{{end}}</ul>{{end}}
{{define "head"}}{{head (print "Orders for " .Customer.Name)}}{{end}}
```
- Undefined blocks keep their default; a defined block replaces the default entirely (to extend, move shared markup into its own view and include it from both). Each view is parsed with its includes, so `define`s don't leak across pages. Layouts may extend layouts (e.g. `admin.layout` renders `layout`, fills `content`, exposes `{{block "admin" .}}`). Any block can be rendered alone as a fragment.
- `head` writes tags where it's called — calling it inside `content` puts them in `<body>`; wrap it in a `head` block instead.
- Include: `{{template "posts.card" .}}`, multiple values: `{{template "posts.card" (dict "Post" . "Compact" true)}}`. The view name must be a literal; choose dynamic names in the handler (`view.Exists`).

**Components** (`resources/views/components/`): pass block content via `render` (output not re-escaped):
```html
<!-- components/card.html --> <section class="card"><h2>{{.Title}}</h2>{{.Content}}</section>
{{template "components.card" (dict "Title" "Orders" "Content" (render "orders" .))}}
{{define "orders"}}<p>{{len .Orders}} this week</p>{{end}}

<!-- components/button.html --> <button {{merge .Attrs (dict "type" "button" "class" "btn")}}>{{.Label}}</button>
{{template "components.button" (dict "Label" "Ship order"
    "Attrs" (dict "type" "submit" "class" "mr-2" "data-order" .ID "disabled" (not .CanShip)))}}
<!-- → <button class="btn mr-2" data-order="42" disabled type="submit">Ship order</button> -->
```
`merge`: `class`/`style` append to defaults, other attrs replace; boolean attrs render bare when true, omitted when false. Trusted URL/JS/CSS through merge: wrap in Go with `template.URL("tel:+15550100")`, `template.JS`, `template.CSS`.

**Laravel helpers**
| Helper | Use |
| --- | --- |
| `vite "resources/css/app.css" "resources/js/app.tsx"`, `viteReactRefresh` (before vite), `viteAsset "resources/images/logo.png"`, `cspNonce` | Assets |
| `route "posts.show" "post" .ID`, `route "posts.index" "page" 2` (extra params → query), `url "/about"`, `vendorAsset "inspire" "inspire.css"`, `{{template "pagination::links" .Posts}}` | URLs — `route` fails the render if route/param missing (caught by tests) |
| `head`, `head "Users"` | Head metadata (handlers: `head.Merge(r, head.Head{Title: "Users"})`) |
| `csrfField` (hidden `_token`), `methodField "PUT"`, `csrfToken` (for `X-CSRF-TOKEN` header) | Forms/CSRF |
| `old "title"`, `old "title" .Book.Title` (default = current value), `old "address.city"`, `error "title"` (first msg or ""), `errors` | Validation errors & old input (`old` never returns passwords) |
| `selected "rating" $rating $.Book.Rating`, `checked "tags" . $.Post.Tags` | Select/checkbox state (matches by displayed text; lists match any item) |
| `error "email" "login"`, `errors "login"` | Named error bags |
| `auth`, `guest`, `user`, `can (updatePost .)`, `cannot` | Users/abilities |
| `feature "new_api"`, `feature "billing_v2" .Team` | Feature flags (zero value when inactive) |
| `session "status"`, `shared "team"` | Session flash / middleware-shared data |
| `dump`, `now`, `config` | Debug, clock, config |

```html
<form method="POST" action="{{route "posts.update" "post" .ID}}">{{csrfField}}{{methodField "PUT"}}...</form>
<input id="title" name="title" value="{{old "title"}}">{{with error "title"}}<p class="error">{{.}}</p>{{end}}
<select name="rating">{{range $rating := seq 5}}<option value="{{$rating}}"{{if selected "rating" $rating $.Book.Rating}} selected{{end}}>{{$rating}}</option>{{end}}</select>
<input type="hidden" name="published" value="0">  <!-- single checkbox: hidden field first -->
<input type="checkbox" name="published" value="1"{{if checked "published" 1 .Post.Published}} checked{{end}}>
{{with errors}}<ul class="errors">{{range .}}{{range .Messages}}<li>{{.}}</li>{{end}}{{end}}</ul>{{end}}
<nav>{{with user}}<span>{{.Name}}</span>{{else}}<a href="{{route "login"}}">Log in</a>{{end}}</nav>
{{with session "status"}}<div class="alert">{{.}}</div>{{end}}
```
Policies for `can` must be added to `ViewFuncs` (values aren't pointers — take value, pass address):
```go
"updatePost": func(post models.Post) auth.Ability[models.User] { return policies.UpdatePost(&post) },
```
> **Gotcha:** Without a request (mail views, job/command renders) these **fail the render**: `csrfField csrfToken old selected checked error errors session auth guest can cannot head`. Still OK: `user` (nothing), `feature` (app-wide flag or explicit scope), `route`/`url` (use `APP_URL`), `vite`/`viteAsset`/`vendorAsset`.
> **Gotcha:** Outside the `web` middleware group (no session) `csrfField csrfToken old selected checked error session` render/return nothing.
> **Warning:** Hiding a link isn't authorization — the handler must still call `auth.Authorize`.

**Formatting** (options first, value last → pipeline-friendly):
| Function | Result |
| --- | --- |
| `upper`, `lower`, `title` | case |
| `date "Jan 2, 15:04" .PlacedAt`, `date "Jan 2, 15:04" "America/Chicago" .PlacedAt` | default layout `January 2, 2006`; omit location for `date` columns |
| `forHumans`, `compactForHumans` | `3 minutes ago` / `3m ago`, `in 2 hours`; `today` for today's date |
| `now` | app clock (time travel in tests): `{{date "2006" now}}` |
| `default` | fallback for "", 0, nil, zero time |
| `round`, `round 2 .Average` | `numeric.Decimal` rounds exactly, keeps decimals (`19.50`) |
Date funcs accept `date.Date`; render nothing for nil/zero.

**Lists**: `list`, `join`, `first`, `last`, `sort ["Field"]`, `reverse`, `unique`, `pluck "Email"`, `groupBy "Status"` (each has `.Key`, `.Items`), `batch 3`, `sum`/`min`/`max ["Field"]`, `seq 5` / `seq 1 5`. Fields may be nested (`Author.Name`) or map keys; `numeric.Decimal` exact. `min`/`max` of empty → nothing (pair with `default`/`with`).
```html
{{range groupBy "Status" .Orders}}<h2>{{title .Key}} ({{len .Items}})</h2><p>Total: {{sum "Total" .Items | round 2}}</p>{{end}}
```

**Functions of your own** (`bootstrap/app.go`, receives each render's `ctx`):
```go
ViewFuncs: func(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"statusLabel": orders.StatusLabel,
		"daysLeft": func(end time.Time) int { return int(end.Sub(date.Now(ctx)).Hours() / 24) },
		"limit": str.Limit, "plural": str.Plural, "cents": number.Cents[int64], // generics need [T]
		"headline": func(value any) string { return str.Headline(fmt.Sprint(value)) },
	}
},
```
Usage: `{{limit .Description 60}}`, `{{plural "item" (len .Items)}}`, `{{cents .TotalCents "USD"}}`. More in `str`, `number` (`number.FileSize`), `date` (`date.ForHumans`) packages.
> **Gotcha:** Values aren't converted — a `func(string)` fails on `type Status string` ("wrong type for value; expected string"); take `any` + `fmt.Sprint`. Your func overrides a same-named Laravel helper. Packages add funcs via `app.ViewFuncs`.

**Whitespace**: `{{- range .Items}}` / `{{- end}}` trims that side (space required: `{{-3}}` is the number -3).
**Debugging**: parse errors / undefined funcs stop startup naming the file; misspelled fields/view names fail only when that line renders (500 naming view+line) — test every branch. `{{dump .Invoice.LineItems}}` / `{{dump user}}` renders Go-syntax in `<pre>` only in debug mode.

Full doc: docs/04-frontend/03-templates.md

## Head metadata

Package `go.laravel.com/head` (JSON-LD: `go.laravel.com/head/jsonld`). Server-rendered `<title>`, description, canonical, OG/Twitter, icons, JSON-LD for views and Inertia (crawlers don't run JS).

```go
head.Merge(r, head.Head{Title: post.Title, Description: post.Summary}) // call before returning; ctx works too
return web.View("posts.show", post)
```
- Views: `{{head}}` in layout `<head>` after charset/viewport, before `vite`. `{{head "Users"}}` sets the title from the view (wins over merged title).
- Inertia: root view `{{.Head}}`; tags also sent in a `head` prop; enable with `createInertiaApp({ serverHead: true })`. Drop Inertia's client `title` callback (server applies the template); keep `<Head>` only for tags the server doesn't render. Partial reloads omit the `head` prop.

**Defaults** (`bootstrap/app.go`):
```go
Head: head.Config{
	Defaults: head.Head{
		Description: "Build something great.",
		Canonical:   head.CurrentURL(),   // strips query; head.CurrentURL("page") keeps page; head.CanonicalURL("/posts/1")
		Type: "website", SiteName: "Laravel", TwitterCard: "summary_large_image",
		TitleTemplate: "%s | Laravel News",
	},
	Errors: func(status int) head.Head {
		if status == http.StatusNotFound { return head.Head{Robots: "noindex, follow", Description: "..."} }
		return head.Head{Robots: "noindex, follow"}
	},
},
```
- Title template default `%s · <AppName>`; no title → app name alone; a `Title` in Defaults renders as written. One page raw: `head.Merge(r, head.Head{Title: "...", TitleTemplate: "%s"})`.
- Error pages: title = reason phrase; `Errors` metadata overrides route/handler metadata (error views + Inertia error page); a custom `Render` error page should call `head.ErrorPage(r, status)`. Error pages omit canonical unless set.

**Routes**: `route.View("/contact","contact",nil).WithHead(head.Head{Title: "Contact Us"})`, `admin := route.Prefix("/admin").WithHead(head.Head{Robots: "noindex, nofollow"})` — most specific wins.

**Layer precedence (low→high)**: app name → `head.Config.Defaults` → route groups then route → each `head.Merge` (in call order) → view's `{{head "X"}}` → error reason phrase + `Errors`. Per-field override. `Meta`, `Links`, `ThemeColors`, `Icons`, `Preconnect`, `Preloads`, `Feeds` combine (matching entries replaced); `Images` replace lower layers; `Schemas` accumulate.

Model pattern: `func (p Post) Head() head.Head {...}` → `head.Merge(r, post.Head())`.

**Fields/types**: `Title`, `Description`, `Canonical`, `Type`, `SiteName`, `TwitterCard`, `TitleTemplate`, `Robots`, `Images []head.Image{URL, Alt, Width, Height}`, `Meta map[string]string`, `Links []head.Link{Rel, Href, Hreflang, Type, Title}`, `ThemeColors []head.ThemeColor{Color, Media: head.Dark}`, `Icons []head.Icon{Href, Type}` + `head.AppleTouchIcon("/apple-touch-icon.png", "180x180")`, `Manifest`, `Preconnect []string`, `Preloads []head.Preload{Href, As, Type, CrossOrigin}`, `Feeds []head.Feed` via `head.Atom(href, title)` / `head.RSS`, `Schemas []head.Schema`.
- OG title/description fall back to page title/description once any OG field is set; Twitter tags fall back to OG once `TwitterCard` is set; `Meta` entries always win (`og:`/`article:` names render as `property`, others `name`). Relative image URLs become absolute. Font preloads get `crossorigin` automatically.
- Pagination: `head.Merge(r, head.Paginated(posts))` → keeps `page`/`cursor` in canonical + `rel=prev/next`.

**JSON-LD**: `jsonld.Article, BlogPosting, Product, Offer, Brand, Breadcrumbs, FAQ, Organization, Person, WebPage, WebSite`, `jsonld.InStock`, `jsonld.Thing{"@type": "Recipe", "name": "Pancakes"}`, or your own struct with `SchemaType() string`.
```go
Schemas: []head.Schema{
	jsonld.Product{Name: p.Name, Offers: &jsonld.Offer{Price: p.Price, Currency: "USD", Availability: jsonld.InStock}},
	jsonld.Breadcrumbs{{Name: "Home", URL: "https://example.com"}},
},
```
> **Gotcha:** An empty value in a schema fails the page with 500 — tag optional fields `omitzero`.

**Testing** (views and Inertia alike): `AssertTitle(text)`, `AssertMeta(name, content)`, `AssertMetaMissing(name)`, `AssertLink(rel, href)`, `AssertLinkMissing(rel)`, `AssertSchema(type)`; `client.Get("/products/1").ReloadOnly("reviews").AssertPropMissing("head")`.

Full doc: docs/04-frontend/04-head.md

## Asset bundling (Vite)

Scripts in `resources/js`, styles in `resources/css`, config `vite.config.ts` (Laravel's Vite plugin). Go package `go.laravel.com/vite`.

- Dev: `laravel dev` (app + Vite dev server; page reloads on view save/app restart) or `npm run dev:vite` alone.
- Prod: `npm run build` → `public/build` + manifest. **Restart the app after rebuilding** outside debug mode (manifest read once).
```ts
laravel({
    input: ['resources/css/app.css', 'resources/js/app.tsx'],
    assets: ['resources/images/**', 'resources/fonts/**'], // files views use via viteAsset
}),
```
```html
{{head}}{{viteReactRefresh}}{{vite "resources/css/app.css" "resources/js/app.tsx"}}
<img src="{{viteAsset "resources/images/logo.png"}}" alt="Acme">
```
- `viteReactRefresh` must precede `vite`; writes only while dev server runs; omit if not React.
- No build and no dev server → `vite` writes an HTML comment + logs a warning (unstyled page = assets not built).
- `viteAsset` of a file not in the build fails the render; needs no request (works in mail/job views). Files in `public` linked by absolute path (`/favicon.ico`) bypass Vite. In JS/CSS, imports/relative paths are versioned automatically.
- Env: only `VITE_*` vars reach scripts via `import.meta.env.VITE_SENTRY_DSN`. **Never put secrets in `VITE_` vars.**

**CSP nonce**:
```go
func (ContentSecurityPolicy) Handle(r *web.Request, next web.Next) *web.Response {
	nonce := rand.Text() // crypto/rand
	res := next(r.WithContext(vite.WithCSPNonce(r.Context(), nonce)))
	return res.WithHeader("Content-Security-Policy",
		"script-src 'nonce-"+nonce+"' 'strict-dynamic'; object-src 'none'; base-uri 'none'")
}
// bootstrap/app.go: m.Global.Append(security.ContentSecurityPolicy{})
```
Views: `<script nonce="{{cspNonce}}">`; Go: `vite.CSPNonce(r)`. `vite`/`viteReactRefresh` tags and built-in error pages carry the nonce automatically.

**SRI**: `npm install --save-dev vite-plugin-manifest-sri`; add `manifestSRI()` to `plugins` → `integrity` attributes after next build (none in dev).

**Tests**: no build needed — `vite` writes its comment, `viteAsset` returns "" (warning logged). With a build present, a bad `viteAsset` path fails the test.

Full doc: docs/04-frontend/05-vite.md
