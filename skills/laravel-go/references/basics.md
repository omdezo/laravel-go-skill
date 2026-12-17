# The Basics

Covers the HTTP layer of Laravel for Go (`go.laravel.com`): routes, handlers, middleware, reading requests, validation, building responses, URL generation, sessions, cookies, CSRF, error handling, logging and tracing. Read this before writing or changing any route file, handler, middleware, form struct, `bootstrap/app.go` `Middleware`/`Errors`/`Routes` option, or `.env` logging/session/OTEL setting.

Core shapes to remember:

```go
func Handler(r *web.Request) *web.Response                       // every handler
func (M) Handle(r *web.Request, next web.Next) *web.Response      // every middleware
func Web(route *routing.Router, cfg *config.Config)               // every route file function
```

`*web.Request` embeds `*http.Request` and is itself a `context.Context`: pass `r` to queries, cache, HTTP calls, `urls.*`, `slog.*Context`.

---

## Routing

Imports: `go.laravel.com/routing`, `go.laravel.com/config`, `go.laravel.com/web`, `laravel "go.laravel.com"`.

**Route files** are functions in package `routes`, wired in `bootstrap/app.go`:

```go
func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:       routes.Web,      // web group: encrypted cookies, session, CSRF
			API:       routes.API,      // api group (empty), auto-prefixed /api, errors always JSON
			APIPrefix: "/api/v1",       // optional, overrides /api
			Bare:      routes.Webhooks, // no session, no CSRF, no prefix: choose middleware yourself
			Health:    "/up",           // GET 200 before any middleware; "" = no health route
		},
	}
}
```

- Leave `API` out if you have no API. If `APIPrefix` doesn't start with `/api`, add its paths to `HandleCORS.Paths` (CORS defaults to `api/*`).
- Route functions get `cfg`, so env-gate routes: `if cfg.App.Env == config.Local { ... }`.

**Methods**

```go
route.Get(uri, h)    // also answers HEAD
route.Post / Put / Patch / Delete / Options(uri, h)
route.Match([]string{http.MethodGet, http.MethodPost}, "/search", search.Show)
route.Any("/webhooks/stripe", webhooks.Stripe)
route.Handle("/metrics", promhttp.Handler())     // standard http.Handler, all methods
route.Handle("POST /webhooks/stripe", webhook)   // one method, ServeMux-style
route.Redirect("/here", "/there")                // 302
route.PermanentRedirect("/blog/{slug...}", "https://blog.example.com/{slug...}") // 301, params carried over
route.View("/about", "about", nil)               // view route
route.Inertia("/pricing", "Pricing")             // Inertia page, gets only shared props
route.Fallback(pages.NotFound)
```

**Parameters**

```go
route.Get("/users/{user}", users.Show)              // r.PathValue("user") string
id, err := r.PathInt("post")                         // int64; err -> web.Fail -> 404
route.Get("/files/{path...}", files.Show)            // wildcard, must be last segment
route.Get("/archive/{year?}/{month?}", archive.Show) // optional, must be at end; missing -> ""
route.Get("/users/{user}", users.Show).Where("user", routing.Number)
admin := route.Prefix("/admin").Where("id", routing.Number) // router-wide constraint
```

- A parameter fills a whole segment: `/users/user-{id}` is invalid.
- Constraints: `routing.Number`, `Alpha`, `AlphaNumeric`, `UUID`, `ULID`, `In(values...)`, `Matches(pattern)` (whole-match regex). A constraint is a `func(string) bool`, so custom funcs work. Mismatch = 404 before middleware runs; omitted optional params aren't checked. Route `Where` overrides router `Where`. Works on domain params too.
- Most-specific route wins (fixed > param > wildcard), not registration order. Ambiguous pairs (`/teams/{team}/new` vs `/teams/all/{view}`) make the app refuse to start (error names file and line).
- WARNING: wildcards may contain `..`; open files with `os.OpenInRoot`.

**Models from params**: `post, err := model.FromRoute[models.Post](r)` reads `{post}` (snake-case of type: `BlogPost` -> `{blog_post}`); other name: `model.FromRoute[models.Post](r, "article")`; by column: `/blog/{post:slug}`. Not found / not an ID -> error that renders 404. Works in middleware too. In `/users/{user}/posts/{post}`, find the post through its user.

**Named routes**

```go
route.Get("/users/{user}", users.Show).Name("users.show")
link, err := urls.Route(r, "users.show", 7)               // or "user", 7
return web.RedirectRoute("users.show", 7)
urls.Route(r, "comments.show", &post, &comment)           // models matched by snake-case name, any order
urls.Route(r, "comments.show", urls.Params{"post": &post, "comment": &comment})
web.RedirectRoute("messages.show", "sender", &sender, "recipient", &recipient) // same type twice: name them
```

Template: `{{route "posts.show" "post" .Post.ID}}`. Models fill with ID, `RouteKeyName` column, or the route's `{post:slug}` column.

**Groups**: `Prefix`, `Name`, `Middleware`, `Domain`, `Where`, `Without`, `Limits`, `Timeout`, `WithHead`, `Precognitive` each return a new router; the original is unchanged.

```go
admin := route.Prefix("/admin").Middleware(auth.Authenticate{})
admin.Get("/", dashboard.Show)
admin.Get("/status", status.Show).Without(auth.Authenticate{})

route.Prefix("/admin").Middleware(auth.Authenticate{}).Group(func(route *routing.Router) { ... })

admin := route.Prefix("/admin").Name("admin.")   // name prefix added verbatim: end with "."
admin.Get("/users", adminusers.Index).Name("users.index") // admin.users.index

route.Domain("{account}.example.com").Group(func(route *routing.Router) {
	route.Get("/users/{user}", users.Show)       // r.PathValue("account")
})
urls.Route(r, "users.show", "account", "acme", "user", 42) // domain params never taken from current request

admin := route.Prefix("/admin").WithHead(head.Head{Robots: "noindex, nofollow"}) // import go.laravel.com/head
admin.Get("/dashboard", dashboard.Show).WithHead(head.Head{Title: "Dashboard"})  // route wins over group
```

- Nested groups: prefixes concatenate; outer middleware runs before inner; route's own middleware after group's.
- Domain param matches one host label (`{account}.example.com` doesn't match `eu.acme.example.com`). Domain routes beat non-domain; fewer params beat more.
- WARNING: in production only `APP_URL` host + subdomains are answered; other domain-route hosts need `TrustHosts` or get 400.

**Resources**

```go
route.Resource("photos", routing.Resource{
	Index: photos.Index, Create: photos.Create, Store: photos.Store, Show: photos.Show,
	Edit: photos.Edit, Update: photos.Update, Destroy: photos.Destroy,
	// Parameter: "slug",  // override param name
})
```

| Field | Method | URI | Name |
| --- | --- | --- | --- |
| Index | GET | /photos | photos.index |
| Create | GET | /photos/create | photos.create |
| Store | POST | /photos | photos.store |
| Show | GET | /photos/{photo} | photos.show |
| Edit | GET | /photos/{photo}/edit | photos.edit |
| Update | PUT/PATCH | /photos/{photo} | photos.update |
| Destroy | DELETE | /photos/{photo} | photos.destroy |

- Unset fields get no route. Param = singular of name with dashes as underscores (`blog-posts` -> `{blog_post}`).
- Nested: `route.Prefix("/photos/{photo}").Name("photos.").Resource("comments", ...)` -> `photos.comments.index`. Shallow: register `Show/Update/Destroy` as a separate top-level `comments` resource.
- Singleton (no Index): `route.Singleton("profile", routing.Singleton{Show:..., Edit:..., Update:...})` -> `/profile`, `/profile/edit`; nested `route.Prefix("/users/{user}").Name("users.").Singleton("avatar", ...)`.
- Middleware on some actions: register some fields through one router, the rest through `signedIn.Middleware(auth.RequireVerifiedEmail{})`; names stay conventional.

**Fallback**: new apps end `routes/web.go` with a fallback returning `web.Abort(http.StatusNotFound)`. Fallbacks handle only GET/HEAD under their group's prefix; other methods to unknown paths get 404 without running fallback/middleware (so no CSRF 403). `/api` unknown paths already get JSON 404. `public/` files (e.g. `robots.txt`) are served before the fallback.

**Form method spoofing**: hidden `_method` field; in views `{{methodField "DELETE"}}` + `{{csrfField}}`. In multipart forms put `_method` before file inputs (only read at body start). Inertia/JS send real methods.

**Current route**

```go
current := r.Route()   // .Name "users.show", .URI "/users/{user}", .Handler "app/handlers/users.Show", plus domain, methods
if r.RouteIs("admin.*") { ... }
```

Global middleware runs before routing: `r.Route()` is empty there; `r.PathValue` returns `""` for absent params.

**Request limits** (413 when exceeded)

| Limit | Default |
| --- | --- |
| `Body` | 2 MiB (plus cumulative JSON key budget 10x Body) |
| `Uploads` | 16 MiB multipart total |
| `Fields` | 1000 (JSON, form, or query string) |
| `Files` | 20 |

```go
route.Post("/videos", videos.Store).Limits(web.Limits{Uploads: 512 << 20})
route.Post("/streams", streams.Ingest).Limits(web.Limits{Body: web.NoLimit})
route.Prefix("/imports").Limits(...)   // group
```

Zero fields keep the existing limit. App-wide: `SERVER_MAX_INPUT_VARS`, `SERVER_MAX_FILE_UPLOADS` in `.env`.

**Timeouts**: 30 s per route by default -> 503 + reported error naming the route. `.Timeout(2 * time.Minute)` on route or group; `0` = unlimited. Covers middleware + handler, not sending the response (streams/downloads can outlive it). WARNING: at the deadline the context is cancelled but your handler isn't stopped; pass `r` to every query/HTTP call.

**CORS** (`middleware.HandleCORS`, global): default any origin may call `api/*` only.

```go
m.Replace(middleware.HandleCORS{
	Paths:            []string{"api/*"},
	AllowedOrigins:   []string{"https://app.example.com"},   // supports https://*.example.com
	AllowedOriginPatterns: []*regexp.Regexp{regexp.MustCompile(`^https://pr-\d+\.preview\.example\.com$`)},
	AllowCredentials: true,
	MaxAge:           time.Hour,
})
```

Fields: `Paths` (empty = `api/*`), `AllowedOrigins` (empty = all unless patterns set), `AllowedOriginPatterns` (match any part: anchor with `^...$`), `AllowedMethods`/`AllowedHeaders` (empty = all), `ExposedHeaders` (none), `MaxAge` (browser default), `AllowCredentials` (false). With `AllowCredentials`, always list trusted origins or any site can act as the signed-in visitor.

**CLI**

```shell
laravel route:list                      # method, URI, handler, name
laravel route:list --middleware         # or -v; middleware in run order (no globals)
laravel route:list --json --path=admin --name=users --handler=photos --method=POST
```

Full doc: docs/03-the-basics/01-routing.md

---

## Handlers

Handlers are plain functions `func(r *web.Request) *web.Response` grouped by feature in packages under `handlers/` (e.g. `handlers/posts/posts.go` with `Index`, `Show`, `Store`).

```go
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[NewPost]()
	if err != nil {
		return web.Fail(err)            // invalid -> redirect back / 422 JSON
	}
	post := models.Post{Title: form.Title, Body: form.Body}
	if err := model.Create(r, &post); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("posts.show", &post)
}
```

- On any error: `return web.Fail(err)` (renders + reports server errors). Own status: `return web.Abort(http.StatusForbidden)`.
- Laravel reads (and limit-checks) the body before the handler runs; read user/model/input in any order, any number of times.

| Call | Returns |
| --- | --- |
| `model.FromRoute[models.Post](r)` | route model, or 404 error |
| `r.User[models.User]()` | logged-in user or nil |
| `r.Validate[NewPost]()` | validated body input |
| `r.Query[PostFilters]()` | parsed query string |
| `r.PathValue("post")` | route param string |
| `r.Session()` | session (web group only) |
| `services.From(r)` | app services (`app/services`) |

- Prefer `r.Validate`/`r.Bind` over `r.FormValue` or decoding `r.Body` yourself (standard methods give users no errors).
- Services: `services.From(r).Billing.Invoices(r)`; code below handlers takes `ctx context.Context` and calls `services.From(ctx)`. Package services: `inspire.From(r)`. Per-request values go in the context, not services.
- Standard `http.Handler`: mount with `route.Handle`, not `route.Post` (a `Post` route pre-reads form bodies; `Handle` leaves the body unread). Middleware still applies.
- The value `laravel.New` returns is an `http.Handler`: serve it with your own `http.Server` or mount it.

Full doc: docs/03-the-basics/02-handlers.md

---

## Middleware

Import: `go.laravel.com/web`, `go.laravel.com/middleware` (built-ins).

```go
type Subscribed struct{}

func (Subscribed) Handle(r *web.Request, next web.Next) *web.Response {
	user := r.User[models.User]()
	ok, err := store.HasSubscription(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Redirect("/pricing")    // never calls next: handler doesn't run
	}
	return next(r)
}

// function middleware
func noIndex(r *web.Request, next web.Next) *web.Response {
	return next(r).WithHeader("X-Robots-Tag", "noindex")
}
route.Get("/preview", preview.Show).Middleware(web.MiddlewareFunc(noIndex))
```

- After-handler work: code after `next(r)`. `next` always returns a response, even on handler errors (already rendered: check `res.Status`).
- Replace body but keep status/headers (`Retry-After`, `Set-Cookie`): `res.WithBody(web.JSON(...))` (strips stale `Content-Length`/`Content-Type`/`ETag`). `res.Cause()` = the error behind a Laravel-rendered error response (nil otherwise).
- After response sent: `r.AfterResponse(func() { ... })`.
- Settings via fields: `type Plan struct{ Name string }`, used as `billing.Plan{Name: "team"}`.

**Registering** (`bootstrap/app.go`):

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Global.Append(metrics.Timing{})       // or Prepend
	m.Web.Append(metrics.Timing{})
	m.API.Append(apikeys.Required{})
	m.Replace(middleware.ValidateCSRFToken{Except: []string{"webhooks/*"}})
	m.Replace(middleware.TrimStrings{Except: []string{"profile.bio"}})
	m.Remove(middleware.ConvertEmptyStrings{})
	m.Proxies = []string{"10.0.0.0/8"}      // or "*"
},
```

Routes / groups:

```go
route.Get("/profile", profile.Show).Middleware(auth.Authenticate{})
account := route.Middleware(auth.Authenticate{})                 // group
route.Get("/billing", h).Middleware(auth.Authenticate{}, auth.RequireVerifiedEmail{}) // run in listed order
func subscribers() []web.Middleware { return []web.Middleware{auth.Authenticate{}, billing.Subscribed{}} }
route.Prefix("/reports").Middleware(subscribers()...).Group(...)
account.Get("/billing", h).Without(billing.Subscribed{})
hooks := route.Prefix("/webhooks").Without(middleware.ValidateCSRFToken{})
```

- `Without` matches by type (any field values). For func middleware: `Without(web.MiddlewareFunc(noIndex))`. Cannot exclude global middleware: use `m.Replace`/`m.Remove`.
- `m.Replace`/`m.Remove` search Global, Web and API; apply to every occurrence. Your `Middleware` func runs after packages add theirs.

**Order**: 1) global, 2) `web` or `api` group (bare routes skip), 3) route-group middleware (outer before inner), 4) route's own. Response flows back in reverse.
- Global middleware runs before routing and before the session: can't read `r.Route()`, session, or user; runs even for unmatched requests.
- Route middleware always runs after `StartSession` and `auth.Session`. Append to `m.Web` after the `auth.Session` line.
- NOTE: don't read body input (`r.Bind`) in global middleware (runs before route request limits); use `r.Transform`.

**Default middleware** (in order, types in `middleware` package):

| Middleware | Where | Does |
| --- | --- | --- |
| Trusted proxies | first | drops `X-Forwarded-*` unless trusted proxy |
| `SecurityHeaders` | global | `X-Frame-Options: SAMEORIGIN`, `X-Content-Type-Options: nosniff` |
| `TrustHosts` | global | rejects other hosts (400) in production |
| `HandleCORS` | global | CORS for `api/*` |
| `SpoofMethods` | global | `_method` |
| `TrimStrings` | global | trims input except passwords |
| `ConvertEmptyStrings` | global | `""` -> nil |
| `EncryptCookies` | web | encrypt/decrypt cookies |
| `StartSession` | web | load/save session |
| `ValidateCSRFToken` | web | CSRF |

`api` group is empty. New apps append `auth.Session` and `inertia.Middleware` to `web`.

- **Proxies**: without a trusted proxy `r.IP()` is the LB and generated URLs are `http://`. `"*"` trusts the immediate proxy (visitor = last non-proxy `X-Forwarded-For` entry). On Laravel Cloud, `"*"` behavior is automatic. WARNING: with CDN + LB, `"*"` reports the CDN; list every proxy network.
- **Hosts**: production answers only `APP_URL` host + subdomains; `local`/`testing` skip the check. `m.Replace(middleware.TrustHosts{Hosts: []string{"example.com", "*.example.com", "example.org"}})` replaces the default list (include APP_URL host; `*.x` excludes `x` itself).
- **SecurityHeaders**: keeps values you set. To let one route be iframed: `m.Remove(middleware.SecurityHeaders{})`, `m.Web.Prepend(...)`, `m.API.Prepend(...)`, then `.Without(middleware.SecurityHeaders{})` on the route (public files / unmatched 404s then lose the headers).
- **Rate limiting**: `.Middleware(middleware.ThrottlePerMinute(60))` -> 429.
- **Cache headers**: `middleware.CacheHeaders{Public: true, MaxAge: time.Hour, ETag: true}` (also `Private`, `NoStore`, `SharedMaxAge`, ...). Only on successful GET/HEAD. ETag -> 304 but the handler still runs. WARNING: never `Public` in the `web` group (session cookies) or on user-specific responses.
- **Standard net/http middleware**: `m.Global.Append(web.WrapMiddleware(headers.Handler))`; exclude/remove by wrapping the same func again. Wrapped middleware can change in-memory bodies, and headers of file/streamed responses.

```shell
laravel route:list --middleware
```

Full doc: docs/03-the-basics/03-middleware.md

---

## Requests

```go
r.URL.Path               // "/users/1"
r.FullURL()              // "https://example.com/users/1?tab=posts"
r.Root()                 // "https://example.com"
r.Host / r.Hostname()    // with / without port
r.IsSecure()             // HTTPS?
r.IP()                   // client IP (needs trusted proxy behind LB)
r.Is("admin/*")          // path pattern(s)
r.FullURLWithQuery(url.Values{"sort": {"name"}})
r.FullURLWithoutQuery("page")
r.Header.Get("User-Agent"); r.Header.Values("Accept")
r.BearerToken()          // "" if none
r.Accepts("text/csv")
r.Prefers("text/html", "text/markdown")  // "" if none; no Accept -> first listed
r.ExpectsJSON()          // true for all api routes and JSON-preferring Accept
r.IsPrefetch()           // Sec-Purpose/Purpose: prefetch -> skip side effects
r.CookieValue("theme")   // "" if missing or tampered; cmp.Or(..., "light")
r.Cookie("theme")        // *http.Cookie, http.ErrNoCookie
r.Request                // underlying *http.Request for libraries
```

**Body input** (JSON, urlencoded, multipart) via structs with `json` tags; query params never bleed into body binding.

```go
input, err := r.Bind[newUser]()   // no rules; r.BindInto(&input) for a pre-filled struct
```

- Type coercion: `age=42` -> int, checkbox `on` -> `true`, `address[city]` -> nested struct, `items[0][sku]` -> slice. Missing fields keep zero values. Type mismatch -> invalid-input error ("The age field must be an integer."); pass to `web.Fail` (redirect back / 422).
- `TrimStrings` + `ConvertEmptyStrings` apply to query and body: blank fields read as missing.

**Query string**: `r.Query[T]()` / `r.QueryInto(&filters)` read only the query string. Lenient: bad optional params are dropped (field keeps zero / starting value). With `rule.Required` in `Rules()`, missing/invalid -> `400` wrapping `*web.InputError` (JSON 400 or 400 page, not a redirect).

```go
filters := ProductFilters{Page: 1}
if err := r.QueryInto(&filters); err != nil { return web.Fail(err) }
```

**Raw/JSON body**: `items, err := r.JSON[[]item]()` (any type incl. top-level arrays; 400 on empty/malformed; leaves `r.Body` readable); `r.JSONInto(&dst)`. `io.ReadAll(r.Body)` gives exact bytes as sent (pre-trim) for signature checks; empty for multipart.

**Old input**: `email, ok := r.Session().OldInput("email")`; flash yourself with `web.Back().WithInput()`. `password`, `password_confirmation`, `current_password` never flashed. Not needed with Inertia.

**Files**: form needs `enctype="multipart/form-data"`.

```go
type UpdateAvatar struct {
	Avatar *web.Upload   `json:"avatar"`  // nil if no file
	Photos []*web.Upload `json:"photos"`  // name="photos[]" multiple
}
avatar.Name            // browser-sent name, dirs stripped: NEVER trust or use as a path
avatar.Size            // bytes
avatar.ContentType()   // sniffed from bytes; unknown -> application/octet-stream
avatar.Extension()     // sniffed; unknown -> ""
f, err := avatar.Open(); defer f.Close()
avatar.Path()          // temp file path
path, err := avatar.Store(r, storage.Use("public"), "avatars")        // random name
path, err := avatar.StoreAs(r, storage.Use("public"), "avatars", "profile.png")
```

Temp files are deleted after the response: `Store` before returning. Limits 16 MiB / 20 files (413 before handler); raise with `.Limits(web.Limits{Uploads: 100 << 20})` / `SERVER_MAX_FILE_UPLOADS`.

**Middleware input**: first `r.Bind`/`r.Validate` reads the body; only do it in route/group middleware. For global normalization use `r.Transform`:

```go
r.Transform(func(key string, value any) any {   // key in dot notation
	if s, ok := value.(string); ok && key == "email" { return strings.ToLower(s) }
	return value
})
```

Per-field alternative: struct tag `transform:"lowercase"` / `transform:"uppercase"`.

Full doc: docs/03-the-basics/04-requests.md

---

## Validation

Imports: `go.laravel.com/validation`, `go.laravel.com/validation/rule`, `go.laravel.com/model` (`model.Unique`/`model.Exists`), `go.laravel.com/auth`, `go.laravel.com/hash`.

```go
type StorePost struct {
	Title   string  `json:"title"`
	Excerpt *string `json:"excerpt"`               // nil when left empty
}

func (f *StorePost) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Bail, rule.Required, rule.Max(255), model.Unique[models.Post]()),
		rule.Field(&f.Excerpt, rule.Max(500)),
	)
}

form, err := r.Validate[StorePost]()
if err != nil { return web.Fail(err) }
```

- Field pointers map to `json` tags (typos don't compile). Rules run in order. Go type is checked automatically (`int` rejects `abc`, then other rules skip).
- Most rules skip missing/blank/null: add `rule.Required` when empty must fail. A failed presence rule skips that field's remaining rules; `rule.Bail` (first) stops a field at its first failure (other fields keep validating).
- SECURITY: copy allowed fields into the model yourself; never validate straight into the model struct (mass assignment, e.g. `is_admin=1`).
- `validation.Sometimes[T]` for PATCH/partial input: omitted -> `Present == false`, all rules skipped (incl. Required). `Required` on Sometimes = "not empty if sent". `Sometimes[int]` sent as null fails Required; use `Sometimes[*T]` if null should clear. Pass directly into `db.Values` (only sent fields written). `Get` returns value + present.
- Tag `transform:"lowercase"|"uppercase"` runs at bind time (before rules); old input keeps original text. Works with `r.Validate`, `r.Bind`, `r.Query`, `*Into`.

**Failure responses** (via `web.Fail`): web-group form -> redirect back with errors + old input in session; Inertia -> same redirect, `errors` prop; JSON-expecting or api route -> `422` JSON; browser route without session -> 422 error page.

```json
{"message": "The title field is required. (and 1 more error)",
 "errors": {"title": ["The title field is required."], "author.name": ["..."]}}
```

**Displaying (templates)**: `{{old "title"}}`, `{{old "title" .Post.Title}}`, `{{with error "title"}}...{{end}}`, `{{with errors}}{{range .}}{{range .Messages}}...`. Handler: `r.Session().Errors("")`, `r.Session().OldInput("title")`. Exclude fields from old input: `web.Errors{DontFlash: [...]}`.
- Several forms: `r.ValidateIn[Login]("login")`; templates `{{with error "email" "login"}}`, `{{errors "login"}}`; Inertia `<Form errorBag="login">`. Later handler errors (e.g. `auth.Attempt`) go in the same bag. Per-item forms: hidden `_form` input (e.g. `comment-42`) becomes the bag automatically. Bags don't separate old input.

**Authorize / request-aware rules** (both optional):

```go
func (UpdateTeam) Authorize(r *web.Request) error {          // runs BEFORE binding
	user := r.User[models.User]()
	return auth.Allow(user != nil && user.IsAdmin)            // false -> 403 "This action is unauthorized."
}
func (f *UpdateTeam) Rules(r *web.Request) (validation.Rules, error) { ... } // runs AFTER binding
```

Also `auth.Deny("message")`, `auth.Authenticated(r)` (guest -> login redirect / 401), `auth.Authorize(r, policies.UpdatePost(&post))`. A form has one `Rules` (with or without `r`); returned errors propagate (e.g. `model.FromRoute` -> 404). `Rules` may read bound fields: `rule.When(f.Kind == "http", rule.URL)`.

**Precognition** (live validation with Inertia `useForm`):

```go
route.Post("/posts", posts.Store).Precognitive()     // or route.Precognitive().Group(...)
```

- On a `Precognition: true` request, `r.Validate` returns a non-nil sentinel even on success; `web.Fail` turns it into `204` (pass) or `422` (fail). WARNING: code before `r.Validate` runs on every live check; keep side effects after the error check.
- `Precognition-Validate-Only: title` limits reported fields. Unfilled fields hold zero values while `Rules` runs.
- Required uploads: `rule.When(!r.IsPrecognitive(), rule.Required)` (frontend `form.validateFiles()` to check files live). Middleware side effects: skip when `r.IsPrecognitive()`; in global middleware use `r.IsAttemptingPrecognition()`.
- Use POST/PUT/PATCH. Tests: `client.WithPrecognition().WithHeader("Precognition-Validate-Only", "title").PostJSON(...).AssertSuccessfulPrecognition()`.

**In the handler**

```go
if invalid, ok := errors.AsType[*web.InputError](err); ok {   // .Fields, .Bag
	return web.Redirect("/cart").WithErrors(invalid).WithInput()
}
err = r.ValidateInto(&form, rule.Field(&form.Name, rule.Required, model.Unique[models.Team]().Ignore(team)))
// r.ValidateIntoBag("bag", &form, ...), r.QueryInto(&q, rule.Field(...)); unexported struct fields aren't bound
return web.Invalid("starts_on", "The room is already booked for some of those dates.")
var invalid validation.Errors
invalid.Add("items.0.quantity", "Only 3 are left in stock.")
return web.InvalidErrors(invalid)       // or &web.InputError{Bag: "booking", Fields: invalid}
```

**Rules** (`rule.` prefix; with settings -> call, without -> value)

- Text/choices: `Min`, `Max` (chars for strings), `In(...)` (enum constants ok; spread slices `In(kinds...)`), `NotIn`, `Confirmed` (`<name>_confirmation`), `Same(&f.X)`, `Different(&f.X)`, `Alpha`, `AlphaNum`, `AlphaDash`, `ASCII`, `Lowercase`, `Uppercase`, `StartsWith`, `EndsWith`, `DoesntStartWith`, `DoesntEndWith`, `Digits(n)`, `DigitsBetween(a,b)`, `MinDigits`, `MaxDigits`, `String`.
- Numbers/sizes: `Min`, `Max`, `Between`, `Size` (by Go type: chars / value / items / KB for uploads; inclusive), `GT/GTE/LT/LTE(&f.Other)` (pointer only; fail if other missing), `Decimal(2)`, `DecimalBetween(2,4)`, `MultipleOf(x)` (exact), `Numeric`, `Integer`, `Boolean` (for `any`/`string` fields). Use `numeric.Decimal` (`go.laravel.com/numeric`) for money, not `float64`.
- Dates: `Date`, `DateTime` (RFC 3339 w/ seconds + offset), `DateFormat("02/01/2006")`, `Timezone`, `After`, `AfterOrEqual`, `Before`, `BeforeOrEqual`, `DateEquals` (field pointer or fixed `date.Date`/`time.Time`), `AfterToday`, `TodayOrAfter`, `BeforeToday`, `TodayOrBefore` (today in UTC). Field types `date.Date` (`go.laravel.com/date`) / `time.Time` self-validate. `datetime-local` has no offset: use `string` + `DateFormat("2006-01-02T15:04")`. Comparison rules don't understand custom formats.
- Formats: `Email`, `URL`, `URLSchemes(...)`, `UUID`, `UUIDVersion(7)`, `ULID`, `IP`, `IPv4`, `IPv6`, `MACAddress`, `HexColor`, `JSON`, `Base64`, `Regex`, `NotRegex` (Go regexp, unanchored, no look-around/backrefs). `netip.Addr` field self-validates.
- Presence: `Required` (`0`/`false` pass), `Filled`, `Present`, `Missing`, `Prohibited`, `Accepted`, `Declined`. Unchecked optional checkbox needs no rule (bool false).
- DB: `model.Unique[models.Post]()` (column = field name), `model.Unique[models.User]("email")`, `model.Exists[models.Category]()` (id) / `("slug")`, `rule.Unique("posts","slug")`, `rule.Exists("categories","id")`. Modifiers: `.Ignore(user|id)`, `.Where("archived_at", nil)`, `.WhereGroup(func(q *model.Builder[T]) *model.Builder[T])`, `.IgnoreCase()`. Misspelled column panics. Uses request DB/transaction; collation decides case-sensitivity. Lists: `rule.Each(model.Exists[models.Tag]())` = one query per item, cap with `rule.Max`.
- Passwords: `rule.Password` (default min 8). App-wide: `laravel.Options{Password: rule.Password.Min(8).Letters().MixedCase().Numbers()}`; methods `Min`, `Max`, `Letters`, `MixedCase`, `Numbers`, `Symbols`, `Message`. Always add `hash.Password` (72-byte bcrypt limit). `auth.CurrentPassword` checks the logged-in user's password.
- Files (`*web.Upload`): `File`, `Image` (JPEG/PNG/GIF/BMP/WebP by content; SVG fails), `Mimes("pdf","video/*")` (by content), `Extensions("csv")` (name only: pair with Mimes), `Min`/`Max` in KB. Multi: `rule.Field(&f.Photos, rule.Max(5), rule.Each(rule.Image, rule.Max(5120)))`.
- Conditional: `rule.When(cond, rules...)` (guard nil nested pointers in the condition).
- Nested: a nested struct (or `*Struct`, or `[]Struct`) with its own `Rules()` is validated automatically; errors keyed `shipping.city`, `items.2.quantity`.
- Lists/maps: `rule.Each(...)`, `Distinct` (inside Each), `Contains`, `DoesntContain` (exact, `1` != `"1"`), `List`, `AllowedKeys`, `RequiredKeys`.

**Messages**: `rule.Field(...).Label("email address")`, `rule.Required.Message("Please enter your :attribute.")`, `rule.Each(...).Label("tag")`, `rule.Field(&f.Quantity).Invalid("Enter a whole number of tickets.")` (type-mismatch only). Placeholders: `:attribute`, `:Attribute`, `:ATTRIBUTE`, `:min`, `:max`, `:size`, `:value`, `:digits`, `:decimal`, `:other`, `:date`, `:values`, `:format`, `:unexpected`, `:index`, `:position`. Labels don't change error keys.

**Custom rules**

```go
type Slug struct{}
func (Slug) Validate(ctx context.Context, field validation.Field) error {
	if bad(field.String()) { return field.Fail("The :attribute field must be a slug.") }
	return nil
}
rule.Func(func(ctx context.Context, field validation.Field) error { ... })
rule.Message(rules.Slug{}, "Choose a valid :attribute.")
return &validation.Failure{Rule: "slug", Message: "... :allowed.", Replace: map[string]string{"allowed": "..."}}
```

`validation.Field`: `Value`, `String()`, `Number()`, `File()`, `Path`, `Other("country")` / `Other("shipping.country")`, `Input()`. Skips empty values unless the rule has `Implicit() bool` returning true. Non-`Fail` errors abort validation and reach the error handler. DB queries in rules: use `ctx` (`db.Table(...).Exists(ctx)`), put cheap rules + `rule.Bail` first.

**Without a request**: `failed, err := validation.Validate(ctx, &user)` (or with inline `rule.Field`s); `failed.All()`, `failed.Messages("email")`; zero values count as missing for Required. In a handler: `validation.Validate(r, &x)` then `web.InvalidErrors(failed)`.

**Testing**: `AssertStatus(422).AssertInvalid("title").AssertInvalidMessage("title", "is required").AssertValid("body")`; bags `AssertInvalidIn`, `AssertInvalidMessageIn`, `AssertValidIn`; forms `client.From("/posts/create").Post(...).AssertRedirectBackWithErrors("title").AssertSessionHasInput("body", "...")`.

Full doc: docs/03-the-basics/05-validation.md

---

## Responses

Every handler returns `*web.Response`; all builders are chainable.

```go
web.Text("Hello")
web.JSON(v)                          // struct json tags; json:"-" hidden (User.Password, RememberToken)
web.View("about", map[string]any{"Company": "Laravel"})
web.HTML(trusted)                    // NOT escaped: never user input
inertia.Render("Posts/Show", inertia.Props{"post": post})
web.Created(post)                    // 201 JSON
web.NoContent()                      // 204
.WithStatus(http.StatusAccepted)
.WithHeader("Content-Type", "application/rss+xml")   // replaces; add via res.Header.Add(...)
.WithCookie(cookie.Forever("theme", "dark")) / .WithoutCookie("theme")
web.Abort(http.StatusServiceUnavailable).WithHeader("Retry-After", "60")
```

**Redirects** (302 default)

```go
web.Redirect("/home/dashboard")
web.Back()
web.RedirectRoute("posts.show", &post)                      // same args as urls.Route
web.RedirectRoute("comments.show", urls.Params{"post": &post, "comment": &comment})
web.RedirectRoute("posts.show", &post).WithQuery(url.Values{"tab": {"comments"}}).WithFragment("reply")
web.Back().With("status", "Profile saved.")                  // flash; view: session "status"
web.Back().WithError("coupon", "That coupon has expired.").WithInput()
web.Redirect("/login").WithStatus(http.StatusSeeOther)
auth.RedirectIntended("/fallback") / auth.RedirectIntendedRoute("dashboard")
```

- `With`, `WithInput`, `WithError`, `WithErrors` need the session (web group only). With Inertia use `inertia.Flash`; Inertia turns 302 into 303 after PUT/PATCH/DELETE automatically.

**Files**

```go
web.Download("storage/reports/q3.pdf", "Q3 Report.pdf")   // "" keeps own name
web.File(fmt.Sprintf("storage/invoices/%d.pdf", id))       // inline
web.DiskFile(disk, path) / web.DiskDownload(storage.From(r), "invoices/2026-11.pdf", "invoice.pdf")
web.Attachment("users.csv", reader)                         // any io.Reader, streamed, closes body
r.AfterResponse(func() { os.Remove(path) })
```

Content-Type from extension, range/conditional requests supported, 404 if missing, relative paths resolve against the app base path. WARNING: never build paths from untrusted input (`..`, leading `/`); use `r.PathInt` IDs, DB lookups or storage disks. `public/` is served without routes.

**Streaming**

```go
web.Stream(func(w io.Writer) error { ... })                 // text/plain default
web.StreamDownload("posts.csv", func(w io.Writer) error { ... })
web.StreamJSON(model.Query[models.User]().LazyByID(r, 500)) // JSON array
web.JSONStream[models.User]{Items: iter, Key: "users"}.Response()
web.StreamEvents(func(send func(web.Event) error) error {   // SSE
	... send(web.Event{Data: count}) ... case <-r.Done(): return nil
})
web.Events(seq)                                             // iter.Seq[web.Event]
web.Event{Name: "post-published", Data: web.Partial{View: "posts.row", Data: post}}
web.EventStream{Events: events, End: &web.Event{Name: "done", Data: "complete"}}.Response()
web.EventStream{Events: events, WithoutEndEvent: true}.Response()
```

- Status/headers are already sent when the stream func runs: errors can't become error pages (they're reported and the stream is cut). Do checks in the handler first.
- NOTE: session is saved before the body is sent; change the session before returning a stream.
- Route timeout doesn't cover the stream. SSE: unnamed events are `update`; final `update` event `</stream>` (close `EventSource` on it); heartbeat comment every 15 s; stop on `r.Done()`.
- Frontend: `npm install @laravel/stream-react` (or `-vue`): `useStream` (POST route), `useJsonStream`, `useEventStream`.

**Testing**: `tests.New(t).Get("/feed").AssertOK().AssertHeader(...)`, `.From("/profile").Post(...).AssertRedirectBack().AssertSessionHas("status", "...")`; streams are read fully before assertions.

Full doc: docs/03-the-basics/06-responses.md

---

## URL Generation

Import `go.laravel.com/urls`. First arg is always a `context.Context`: `r` in a request (uses request scheme/host), job/command `ctx` otherwise (uses `APP_URL`). Set `APP_URL=https://example.com` in production.

```go
urls.Route(r, "home")
urls.Route(r, "users.show", 1)                           // or "user", 1
urls.Route(r, "comments.show", "post", 1, "comment", 2)
urls.Route(r, "users.index", "page", 2)                   // extra names -> query string
urls.Route(r, "comments.show", &post, &comment)           // models, any order
urls.Route(r, "users.index", urls.Params{"page": 2})
urls.Route(r, "archive", "year", r.PathValue("year"), "month", r.PathValue("month")) // "" omits optional
urls.To(r, "/about")                                      // absolute path URL; full URLs unchanged
view.VendorAsset(r, "inspire", "inspire.css")             // package asset with ?id=hash
r.Session().PreviousURL()
```

- Returns `(string, error)`; error on unknown name/missing param or two models matching one param (`web.Fail` -> 500).
- Models fill with ID, `RouteKeyName()`, or the `{post:slug}` column. Custom types: implement `String()`.
- **Signed URLs** (need `APP_KEY`; reserve `signature` and `expires` params):

```go
urls.SignedRoute(r, "unsubscribe", 1)
urls.TemporarySignedRoute(r, "invoices.download", 30*time.Minute, 42)
urls.TemporarySignedRouteUntil(r, "invoices.pay", invoice.DueAt, &invoice)
route.Get("/unsubscribe/{user}", h).Name("unsubscribe").
	Middleware(middleware.ValidateSignature{Ignore: []string{"utm_source"}})  // 403 if bad
r.HasValidSignature()
```

- `APP_SIGNED_URL_IGNORE=utm_source,utm_campaign,fbclid` app-wide; ignored params are untrusted.
- WARNING: signature covers the URL, not the body: read signed values via `r.PathValue`/`r.Query`, never `r.Validate`/`r.Bind`. Behind a TLS-terminating LB, trust the proxy or https-signed URLs fail.
- Errors wrap `urls.ErrExpired` / `urls.ErrInvalidSignature`; customize via `Errors.Render` with `errors.Is`.

Full doc: docs/03-the-basics/07-urls.md

---

## Session

`StartSession` is in the `web` group only; api routes are stateless. `r.Session()` on a route without a session **panics**; check `r.HasSession()` in shared middleware.

```ini
SESSION_DRIVER=database   # database | redis | file | cookie (default if unset) | memory (tests)
SESSION_LIFETIME=120      # minutes idle
SESSION_ENCRYPT=false     # cookie driver always encrypts
SESSION_COOKIE=           # default from app name, e.g. laravel_session
SESSION_DOMAIN=           # none
SESSION_SECURE_COOKIE=    # default: when request was HTTPS
SESSION_SAME_SITE=lax
SESSION_EXPIRE_ON_CLOSE=false
SESSION_CONNECTION= / SESSION_TABLE=   # database driver (default connection, "sessions")
```

- Database table: `laravel make:migration create_sessions_table`, then `return session.CreateTable(ctx)` (`go.laravel.com/session`). For UUID user keys, use `schema.Create` with `table.UUID("user_id")`. Expired rows purged on 2/100 requests; change with `cfg.Session.Lottery = lottery.Odds(1, 50)` in `Configure`.
- Redis uses the `default` connection (`REDIS_URL`) or `SESSION_CONNECTION`, separate DB from cache.
- Cookie driver: 4 KB browser limit includes flashed errors/old input; an oversized session fails the request in debug/tests.

```go
s := r.Session()
theme, ok := s.Value[string]("theme")           // ok false: missing, nil, or wrong type; dot keys ok
theme := s.ValueOr("theme", "light")
s.Get("status")                                  // raw JSON-decoded (ints -> float64, structs -> map)
s.Has("k") / s.Exists("k")                       // non-nil / key exists
coupon, ok := s.Pull[string]("coupon")
s.All()
s.Put("settings.theme", "dark")                  // JSON-encodable values
s.Flash("status", "Post published!")             // this + next request
s.Reflash(); s.Keep("status", "error"); s.Now("status", "...")
s.Forget("coupon"); s.Flush()                    // Flush keeps CSRF token
s.Regenerate()                                   // keep data, new ID + CSRF token
s.Invalidate()                                   // clear + new ID (auth.Logout calls it)
s.OldInput("email"); s.Errors(""); s.PreviousURL()
```

- NOTE: session saved after handler returns, before body is sent: change it before returning `web.Stream`.
- Cookie driver can't revoke old session copies on logout; use a server-side driver if that matters.
- Custom store: implement `session.Store` (`Read(ctx, id) ([]byte, error)`, `Write(ctx, id, payload, write session.Write) error` (respect `write.Existing`), `Destroy(ctx, id) error`); optional `session.GarbageCollector`, `session.UserSessions`. Register: `Register: func(app *laravel.Registrar) error { app.SessionStore("memcached", &sessions.MemcachedStore{...}); return nil }`, then `SESSION_DRIVER=memcached`.
- Tests use `memory`: `client.WithSession(map[string]any{...})`, `AssertSessionHas`, `AssertSessionMissing`, `AssertSessionPresent`.

Full doc: docs/03-the-basics/08-session.md

---

## Cookies

Import `go.laravel.com/cookie`; each builder returns a standard `*http.Cookie`.

```go
c, err := r.Cookie("theme")          // http.ErrNoCookie if missing or tampered
r.CookieValue("theme"); r.Cookies()
web.Text("Saved").WithCookie(cookie.New("theme", "dark", 30*24*time.Hour)) // 0 = session cookie
cookie.Session("embed", "1")
cookie.Forever("cookie_consent", "accepted")   // 400 days
web.Text("Dismissed").WithoutCookie("tour")
tour := cookie.Forget("tour"); tour.Path = "/admin"   // removal with custom path/domain
```

- Fields: `Expires`, `Path`, `Domain`, `Secure`, `HttpOnly` (on by default; set false for JS), `SameSite`. Defaults for Path/Domain/Secure/SameSite come from session config.
- Same name+path+domain replaces an earlier cookie on the response. Works on any response type and in middleware.
- `EncryptCookies` (first in `web` group) encrypts with the app key. WARNING: cookies set by middleware outside the web group (e.g. global) go out unencrypted; api routes send plain cookies.
- Exclude from encryption: `m.Replace(middleware.EncryptCookies{Except: []string{"theme"}})` (and `HttpOnly = false` for JS). Treat unencrypted values as untrusted.
- Tests: `client.WithCookie("theme", "dark")`, `AssertCookie("theme", "dark")`, `AssertCookieExpired("tour")` (plain values).

Full doc: docs/03-the-basics/09-cookies.md

---

## CSRF Protection

`middleware.ValidateCSRFToken` in the `web` group checks every method except GET, HEAD, OPTIONS (so those must never change data).

1. `Sec-Fetch-Site` same-origin -> allowed (modern browsers, HTTPS only).
2. Otherwise the session token must match -> else `403` with `X-CSRF-Error: token-mismatch`. Token rotates on login/logout.

Always send the token (old browsers, plain HTTP):

```html
<form method="POST" action="/profile">{{csrfField}}</form>       <!-- hidden _token -->
<meta name="csrf-token" content="{{csrfToken}}">
```

- Axios/Inertia read the `XSRF-TOKEN` cookie and send `X-XSRF-TOKEN` automatically. `fetch`: send `X-CSRF-TOKEN` read from the meta tag on every request (token changes at sign-in).
- Exclude: `m.Replace(middleware.ValidateCSRFToken{Except: []string{"stripe/*", "webhooks/*"}})` or `.Without(middleware.ValidateCSRFToken{})` per route/router. Better: put webhooks in `routes/api.go` or `Bare` and verify provider signatures.
- Subdomains posting to each other: `m.Replace(middleware.ValidateCSRFToken{AllowSameSite: true})`.
- Inertia: handle expired pages via `Errors.Render` + `middleware.ErrCSRFTokenMismatch`.

Full doc: docs/03-the-basics/10-csrf.md

---

## Error Handling

**Debug**: `APP_DEBUG=true` shows message, Go type, source, wrapped errors, headers, stack (JSON adds `error`, `trace`). Off by default. `false` -> failures show "Server Error" (except `web.Abort`/`Abortf` messages). WARNING: always `APP_DEBUG=false` in production.

**Returning errors**: handlers `return web.Fail(err)`; default status 500. Code below handlers returns plain `error` (`errors.New`, `fmt.Errorf`).

```go
var ErrBelowMinimum = errors.New("...")                 // sentinel -> errors.Is
type DeclinedError struct{ Reason string }               // type -> errors.As / errors.AsType
func (e *DeclinedError) StatusCode() int { return http.StatusPaymentRequired } // own status
// sentinel with status: unexported struct type with Error() + StatusCode()
web.Fail(&web.Error{Status: http.StatusServiceUnavailable, Err: err})          // status for library errors
func (subscriptionRequired) Respond(r *web.Request) *web.Response { ... }      // web.Responder: own response
web.Fail(fmt.Errorf("loading post %s for editing: %w", r.PathValue("post"), err)) // context keeps status
```

Context is for logs; responses show only the message of the error that chose the status. `model.FromRoute` miss -> `*db.NotFoundError` (404).

**HTTP errors**

```go
return web.Abort(http.StatusForbidden)                         // reason phrase
return web.Abortf(http.StatusConflict, "The name %q is taken.", name)
return web.Errorf(http.StatusConflict, "Ticket #%d is already resolved.", id) // error, for code below handlers
return web.Abort(http.StatusServiceUnavailable).WithHeader("Retry-After", "60")
return &web.Error{Status: http.StatusTooManyRequests, Message: "...", Header: http.Header{"Retry-After": {"60"}}}
return web.Invalid("email", "That email is already invited.")  // validation-style 422 / redirect back
```

**Failures vs expected outcomes**: 5xx are reported (logged + `Report` hook) and hidden outside debug; others (4xx) aren't reported and JSON shows their message. A status chosen via `Abort`/`Abortf`/`web.Error` without `Err` is not reported, even 503; add a cause (`%w` or `Err`) to report it.

- Report and continue: `r.Report(err)` in handlers; `laravel.Report(ctx, err)` anywhere (jobs, commands, listeners, tasks). Skips expected outcomes.
- Panics in handlers/middleware are recovered -> `*web.PanicError` reported, 500. WARNING: panics in your own goroutines crash the process; use `r.Background` or recover yourself.

**Error pages**: JSON for `ExpectsJSON()` and all api routes (`{"message": "Not Found"}`); else HTML showing status + reason (403 shows the message). Custom views `resources/views/errors/404.html`, fallbacks `errors/4xx.html`, `errors/5xx.html`; data is `web.ErrorPage{Status, Title, Message}`. Inertia: `inertia.Middleware` `ErrorPage: "Error"`.

**Customizing** (`bootstrap/app.go`, all fields optional):

```go
Errors: web.Errors{
	Ignore:    func(err error) bool { return errors.Is(err, search.ErrUnavailable) }, // not reported, still rendered
	Report:    func(ctx context.Context, err error) { if r, ok := ctx.(*web.Request); ok { _ = r.Route().Name } },
	Render:    func(r *web.Request, err error) *web.Response { return nil },          // nil = default
	Respond:   func(r *web.Request, res *web.Response, err error) *web.Response { return res.WithHeader("Cache-Control", "no-store") },
	DontFlash: []string{"ssn", "card.number", "card.cvc"},
},
```

- `Render` runs for every error (incl. unmatched 404s) before an error's own `Respond`. Set status with `WithStatus` or it's 200. Show `web.PublicMessage(r, err)`, never `err.Error()`.
- RFC 7807: in `Respond`, `res.WithBody(web.JSON(body)).WithHeader("Content-Type", "application/problem+json")`, add `invalid.Fields` for `*web.InputError`. Prefer `Errors.Respond` over route middleware `res.Cause()` (unmatched 404/405 skip route middleware).
- Packages register via `app.Errors`; your options apply after them (your `Render` first, your `Respond` last).
- Log lines include `location` (file:line of `web.Fail`/`Abort`) and `type`.
- Inspect: `web.StatusOf(err)` (500 default), `web.PublicMessage(r, err)`, `errors.Is`, `errors.AsType`.

**Testing**: `AssertError(billing.ErrBelowMinimum)`, `AssertErrorWhere(func(err *T) bool)`, `AssertReported`, `AssertReportedWhere`, `AssertNotReported`, `AssertNothingReported`; outside requests `client.AssertReported(...)`. Tests run in debug mode and log to the test.

Full doc: docs/03-the-basics/11-errors.md

---

## Logging

Use Go's `log/slog`; Laravel installs its logger as the default. Always use the `*Context` variants with `r` or `ctx` (otherwise no request_id/command/job tags):

```go
slog.DebugContext(ctx, "Looking up the user.")
slog.InfoContext(r, "Order placed.", "order", order.ID, "total", order.Total)   // constant message + fields
slog.InfoContext(r, "Order placed.", slog.Group("customer", "id", id, "email", email))
slog.WarnContext(ctx, "..."); slog.ErrorContext(ctx, "...")
```

| Env var | Default |
| --- | --- |
| `LOG_LEVEL` (`debug`/`info`/`warning`/`error`; per-package: `info,app/orders=debug,sms=warning`) | `info` |
| `LOG_FORMAT` (`text`/`json`) | `text` |
| `LOG_CHANNEL` (`stderr`, `stdout`, `daily`; comma list) | `stderr` |
| `LOG_DAILY_LEVEL`, `LOG_STDERR_LEVEL`, `LOG_STDOUT_LEVEL` | `LOG_LEVEL` |
| `LOG_DAILY_FORMAT`, `LOG_STDERR_FORMAT`, `LOG_STDOUT_FORMAT` | `LOG_FORMAT` |
| `LOG_DAILY_DAYS` (`0` = keep all) | `14` |

- `daily` writes `storage/logs/laravel-YYYY-MM-DD.log`; no files unless enabled. Laravel Cloud: `laravel-cloud-socket` channel.
- JSON lines: `time` (UTC), `level`, `message`, fields, tags; `log.With` values under `context`; `trace_id`/`span_id` when tracing.
- Request IDs: `X-Request-Id` response header (incoming one preserved); `r.ID()`, `web.RequestID(ctx)`. Commands tag `command`; tasks `task`, ticks `tick`, jobs `job`/`job_id`, workflows `workflow`/`workflow_run`/`step`/`attempt`.
- Add context in middleware: `return next(r.WithContext(log.With(r, "tenant", tenant)))` (`go.laravel.com/log`); propagates to reported errors and dispatched jobs, not the request-finished line. Hidden: `log.WithHidden`.
- 5xx failures auto-logged at `error` with `location`, `type`, panic `stack`. Don't log handled errors yourself: `r.Report` / `laravel.Report`.
- Framework lines mostly `debug` (`query`, cache hits, `mail sent`, outgoing HTTP, `process finished`, `command finished`). Request lines are `info` only when `APP_ENV=local` (shortened like `GET 200 /users/7 1.5ms`), else `debug`; re-enable with `LOG_LEVEL=info,web=debug`. Hide them with `LOG_LEVEL=warning`.
- Forward elsewhere: `LogHandler: func(next slog.Handler, env *config.Env) (slog.Handler, error)` returning e.g. `slog.NewMultiHandler(next, web.LogHandler(h))`. Replace channels: `Logger: slog.New(web.LogHandler(slog.NewJSONHandler(os.Stdout, nil)))` (ignores `LOG_` vars). Packages: `app.LogHandler`.
- Sentry: `go get github.com/getsentry/sentry-go github.com/getsentry/sentry-go/slog github.com/getsentry/sentry-go/otel`; init in `LogHandler` (logger is built before services) with `sentry.NewHTTPSyncTransport()`; open issues from `Errors.Report` via `hub.Client().CaptureException(err, &sentry.EventHint{Context: ctx}, scope)`, tagging `web.RequestID(ctx)` and `log.Attrs(ctx)`. Empty `SENTRY_DSN` sends nothing.

Full doc: docs/03-the-basics/12-logging.md

---

## Tracing

OpenTelemetry OTLP/HTTP export, auto-enabled once an endpoint is set (zero cost otherwise).

```ini
OTEL_SERVICE_NAME=storefront                       # default APP_NAME
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318  # /v1/traces appended
OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=...             # full URL instead
OTEL_EXPORTER_OTLP_HEADERS= / OTEL_EXPORTER_OTLP_TRACES_HEADERS="x-sentry-auth=sentry sentry_key=..."
OTEL_RESOURCE_ATTRIBUTES=deployment.environment.name=production
OTEL_SDK_DISABLED=true
OTEL_TRACES_SAMPLER=parentbased_traceidratio
OTEL_TRACES_SAMPLER_ARG=0.1                        # default: export every trace
```

```shell
docker run --rm -p 4318:4318 -p 16686:16686 jaegertracing/jaeger   # local UI :16686
```

- Auto spans: HTTP requests (`GET /users/{user}`, not health route), commands (not long-running), job attempts, scheduled tasks, ticks, `background`, workflows/steps, outgoing HTTP attempts, DB queries (`SELECT orders`), `BEGIN/COMMIT/ROLLBACK`, cache ops, Redis, `mail.render`/`mail.send`, `sms.send`. Failed on 5xx, errors, outgoing 4xx/5xx.
- Redaction: SQL literals -> `?`, URL query values -> `REDACTED`, no Redis args/cache values/email or SMS content; Laravel errors exported as short descriptions; JSON errors as `JSON error`. Your own error messages, log lines, URL paths, route params and cache keys ARE exported: keep secrets out.
- Spans attach only through the passed context; `context.Background()` loses the trace.

```go
ctx, span := tracing.Start(ctx, "PopularPosts", "user.id", user.ID)   // go.laravel.com/tracing
defer span.End()
// span is tracing.Span (= otel trace.Span): span.SetAttributes(...), span.SetStatus(codes.Error, err.Error())
```

- Attrs: slog-style pairs, `slog.Attr`, or `attribute.KeyValue`. Logs with a span's context become span events. In long-running commands `tracing.Start` starts a new trace per pass.
- Propagation: W3C `traceparent` in/out; jobs continue the dispatcher's trace; scheduler links commands; `TRACEPARENT`/`TRACESTATE` env vars for child processes. Public apps: `Configure: func(cfg *config.Config, _ *config.Env) { cfg.Tracing.IgnoreIncomingTraces = true }`.
- Custom exporter: `options.TracerProvider = sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter))` in `main.go` before `laravel.Run(options)` (keeps tests quiet). The SDK then reads `OTEL_*` only from the process env, not `.env`; use `sdktrace.WithResource` to name the service.

Full doc: docs/03-the-basics/13-tracing.md
