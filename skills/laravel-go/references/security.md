# Security

Covers authentication (sessions, login, logout, request guards), authorization (policies/abilities), email verification, encryption (`crypt`), password hashing (`hash`), password resets, and social login (`auth/social`). Read this before writing login/registration flows, policies, API token auth, encrypted model columns, or OAuth login.

## Authentication

Session-based auth via the `auth.Session` middleware (identifies user from session cookie on `web` routes) plus user queries. Import `go.laravel.com/auth`.

**User type** — must implement `auth.Authenticatable` (`models/user.go`):

```go
type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}
func (u User) AuthIdentifier() string   { return strconv.FormatInt(u.ID, 10) }
func (u User) AuthPassword() string     { return u.Password }
func (u User) AuthRememberToken() string { if u.RememberToken == nil { return "" }; return *u.RememberToken }
```

Keep `json:"-"` on Password/RememberToken. Migration: `table.String("password")`, `table.RememberToken()`.

**Session middleware** (`bootstrap/app.go`, after `StartSession`, one per app / one user type):

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Web.Append(auth.Session[models.User]{})
	// options: {Username: "username"}, {RememberFor: 30 * 24 * time.Hour}
},
```

**Custom user lookup** — embed `auth.ModelUsers[User]`, override `Find`, `FindForLogin`, `FindByEmail`; wrap results with `auth.Found(&user, err)`. Register: `Users: []laravel.UserProvider{laravel.Users[models.User](models.Users{})}`. Used everywhere (login, guards, resets, verification); a suspended user already logged in is logged out next request.

**Required route names**: `login` (Authenticate redirects guests), `dashboard` else `home` (RedirectIfAuthenticated), `password.reset` (needs `{token}`), `verification.notice`, `verification.verify` (needs `{id}` and `{hash}`).

**Login**:

```go
type Login struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}
if err := auth.Attempt(r, form.Email, form.Password, form.Remember); err != nil { return web.Fail(err) }
return auth.RedirectIntendedRoute("dashboard") // auth.RedirectIntended("/dashboard") takes a path
```

- Wrong credentials → validation error "These credentials do not match our records." on `email` (or the `Username` field); JSON → 422. With two forms on a page use `r.ValidateIn[Login]("login")` (error bag `login`).
- `Attempt` regenerates session ID and rehashes if `BCRYPT_ROUNDS` changed.
- Throttle: `auth.AttemptThrottled(r, email, password, remember, rate.PerMinute(5))` (import `go.laravel.com/rate`) — keyed by email+IP, normalized for case/accents/spaces.
- Remember cookie `remember_web`, encrypted, 400 days. `auth.ViaRemember(r)` reports whether cookie logged user in this request.
- Log in without password: `auth.Login(r, &user, remember bool)`.
- Custom failure: `user, err := auth.Validate[models.User](r, email, pw)` (nil user = no match), then `web.Invalid("email", "...")`. Only `Attempt`/`AttemptThrottled` dispatch `LoginFailed`.
- Registration: `hash.Make(r, pw)` → `model.Create` → `event.Dispatch(r, auth.Registered[models.User]{User: user})` → `auth.Login`. Use `hash.Password` rule and `model.Unique[models.User]()`.
- Gotcha: PostgreSQL/SQLite compare text case-sensitively — use `transform:"lowercase"` on email.

**Retrieving the user**:

```go
user := r.User[models.User]()            // in handlers; nil for guest; never nil behind Authenticate
user := auth.User[models.User](ctx)      // below handlers, listeners
models.CurrentUser(ctx)                  // app wrapper in new apps
auth.Check(r); auth.ID(r)                // bool; ID string or ""
ctx = auth.WithUser(ctx, &j.Author)      // in jobs/commands
```

Gotcha: queued jobs, commands, scheduled tasks have no user — `auth.User` **panics** there; pass the user as a `queue:"model"` field and use `auth.WithUser`. Views: `user` template func. Inertia: share `auth.user` from `share`.

**Protecting routes**:

```go
route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) { ... })
route.Middleware(auth.RedirectIfAuthenticated{}).Group(...) // guest-only (login page)
```

`Authenticate` redirects guests to `login` (stores intended URL on GET); JSON requests or no `login` route → 401. Handlers may fail with `auth.ErrUnauthenticated`.

**Logout**: `auth.Logout(r)` (clears session, new ID + CSRF token, kills remember cookies on all devices); pair with `inertia.ClearHistory(r)` and `inertia.Middleware{EncryptHistory: true}`. `auth.LogoutCurrentDevice(r)` keeps other devices' remember cookies.

**Change password / log out other devices**: `auth.UpdatePassword(r, newPassword)` hashes, stores, keeps current device; every other session & remember cookie fails a signed password-hash fingerprint check and is logged out. Validate current password with rule `auth.CurrentPassword`. Form `Authorize` can `return auth.Authenticated(r)`. Any hash change (even from a command) logs out other devices.

**Stateless (request guards)** — func `(r *web.Request) (*models.User, error)`; return nil,nil when unauthenticated:

```go
func User(r *web.Request) (*models.User, error) {
	token := r.BearerToken()
	if token == "" { return nil, nil }
	sum := sha256.Sum256([]byte(token))
	user, err := model.Query[models.User]().WhereEq("api_token", hex.EncodeToString(sum[:])).First(r)
	return auth.Found(&user, err)
}
route.Middleware(auth.Via(apitokens.User)).Get("/me", users.Me)
auth.Via(a.User).Or(b.User)          // fallback guards
auth.Via(a.User).OrSession()         // web routes only
auth.Via(a.User).Optional()          // guests allowed; r.User returns nil
auth.Via(a.User).OrSession().Optional()
```

- Store SHA-256 of tokens, not raw tokens. Guard nil → 401.
- On `api` (sessionless) routes `Attempt`, `Login`, `Logout`, `LogoutCurrentDevice`, `UpdatePassword` return errors.
- On `web` routes `ValidateCSRFToken` runs before route middleware, so token clients doing POST/PUT/PATCH/DELETE need CSRF handling or an `api` route.
- `.Optional()` without `.OrSession()` ignores session cookies.

**Events** (package `auth`, `U` = user type): `Registered[U]` (you dispatch), `LoginThrottled`, `AttemptingLogin`, `CredentialsValidated[U]`, `LoginFailed[U]` (User nil if no account), `LoggedIn[U]`, `UserAuthenticated[U]`, `LoggedOut[U]`, `CurrentDeviceLoggedOut[U]`, `OtherDevicesLoggedOut[U]`, `PasswordResetLinkSent[U]`, `PasswordReset[U]`, `EmailVerified[U]`. Listen: `laravel.Listen(func(ctx context.Context, e auth.LoggedIn[models.User]) error {...})` in `listeners/listeners.go` `All`. Auto-dispatched events report listener errors without interrupting auth.

**Testing**: `client.ActingAs(&user).Get("/dashboard").AssertOK()` (works on guard routes without running the guard). Factory user password is `password`. Assertions: `AssertAuthenticated()`, `AssertAuthenticatedAs(&user)`, `AssertGuest()`, `AssertCookiePresent("remember_web")`. Gotcha: these assertions read the session; `ActingAs` doesn't use the session, so an `ActingAs` request counts as guest unless the handler logs someone in.

Full doc: docs/08-security/01-authentication.md

## Authorization

Policies = plain functions in a `policies` package (one file per model), each returning `auth.Ability[models.User]`. Nothing to register; compile-time checked.

```go
func UpdatePost(post *models.Post) auth.Ability[models.User] {
	return func(_ context.Context, user *models.User) error {
		return auth.Allow(user.ID == post.UserID) // nil if true, else denial
	}
}
```

- Naming: `ViewAnyPost`, `ViewPost`, `CreatePost`, `UpdatePost`, `DeletePost`, `RestorePost`, `ForceDeletePost`.
- Denials: `auth.Allow(bool)` → 403 "This action is unauthorized."; `auth.Deny("msg")` → 403 with message; `auth.DenyAsNotFound()` → 404; `auth.DenyWithStatus(401)`.
- No-record abilities take no args (`CreatePost()`); non-model abilities in own file (`policies/admin.go`).
- Guests are denied without running an `auth.Ability`. Use `auth.GuestAbility[models.User]` to receive a nil user:

```go
func ViewPost(post *models.Post) auth.GuestAbility[models.User] {
	return func(_ context.Context, user *models.User) error {
		return auth.Allow(post.Published || user != nil && user.ID == post.UserID)
	}
}
```

- Admin bypass: write a wrapper `orAdmin(ability auth.Ability[models.User]) auth.Ability[models.User]` that returns nil for admins, else calls ability. GuestAbility needs its own nil-checking wrapper.
- Abilities get `ctx` so they may query the DB. A non-denial error → 500, not 403.

**Checking**:

```go
if err := auth.Authorize(r, policies.UpdatePost(&post)); err != nil { return web.Fail(err) }
canDelete, err := auth.Can(r, policies.DeletePost(&post)) // bool; err only for unexpected failure
auth.Authorize(ctx, policies.UpdatePost(&post))            // with ctx too
auth.AuthorizeFor(r, &team, policies.CreateProject())     // non-user subject or other user; nil = guest
auth.Allows(r, &team, policies.CreateProject())           // bool variant
```

Guest: `Authorize` → 403, `Can` → false (unless GuestAbility). Abilities can take multiple records: `policies.MovePost(&post, &category)`. Abilities over other types: `auth.Ability[models.Team]`. In jobs/commands use `auth.AuthorizeFor(ctx, author, ...)`.

**Form authorization** — form type method `Authorize(r *web.Request) error` returning `auth.Authorize(...)`; `r.Validate` calls it before validating (denied users get denial, not validation errors).

**Frontend**: views — `{{if can (updatePost .Post)}}` / `cannot` (add policy funcs to `ViewFuncs` in `bootstrap/app.go`). Inertia lazy props: `"can.update": policies.UpdatePost(&post).Allowed`; shared: `"auth.permissions.post.create": policies.CreatePost().Allowed`. Hidden buttons don't protect endpoints — still `auth.Authorize` in the handler.

**Testing**: `client.ActingAs(&other).PutJSON(path, body).AssertForbidden().AssertJSONPath("message", "You do not own this post.")`. Unit-test directly: `policies.UpdatePost(&post)(t.Context(), &user)`.

Full doc: docs/08-security/02-authorization.md

## Email Verification

User implements `auth.MustVerifyEmail` (in addition to `auth.Authenticatable`):

```go
func (u User) HasVerifiedEmail() bool      { return u.EmailVerifiedAt != nil }
func (u User) EmailForVerification() string { return u.Email }
func (u User) MailAddress() mail.Address   { return mail.Address{Name: u.Name, Email: u.Email} }
```

Routes (behind `Authenticate`, throttled with separate buckets):

```go
route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
	route.Get("/email/verify", verification.Notice).Name("verification.notice")
	route.Post("/email/verification-notification", verification.Resend).
		Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-resend"))
	route.Get("/email/verify/{id}/{hash}", verification.Verify).Name("verification.verify").
		Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-verify"))
})
```

App refuses to start if `verification.verify` lacks `{id}` or `{hash}`.

- Send: `auth.SendVerificationLink(r, &user)` — queues `auth.VerificationEmail`, signed link valid 60 min; no-op if already verified (needs a queue worker).
- Verify: `user, err := auth.VerifyEmail[models.User](r)` — sets `email_verified_at`, idempotent. Errors: guest → login redirect; tampered/expired → 403 wrapping `urls.ErrExpired` / `urls.ErrInvalidSignature`; wrong user/old address → `auth.ErrInvalidVerificationLink` (403). Check with `errors.Is` and redirect to `verification.notice`.
- Middleware `auth.RequireVerifiedEmail{}` (after `Authenticate`) → redirect to notice; JSON → 403.
- Changing email: `model.Update(r, user, db.Values{"email": e, "email_verified_at": nil})` then `SendVerificationLink`; old links stop working (hash bound to current email). Use `model.Unique[models.User]().Ignore(r.User[models.User]())`.
- Customize: `laravel vendor:publish auth verify-email` → `resources/views/vendor/auth/verify-email.html` (data `.URL`, `.Minutes`). Own mailable: `auth.SendVerificationLinkWith(r, user, func(ctx context.Context, user *models.User, link string) error { return mail.To(user).Queue(ctx, VerifyYourEmail{...}) })`. Raw link: `auth.VerificationLink(r, user)`.
- Test: `emails := mailtest.New(client)`; `client.Create(factories.User.State(factories.Unverified))`; `emails.Queued[auth.VerificationEmail]()[0].Mailable.URL`. Default factory users are verified.

Full doc: docs/08-security/03-verification.md

## Encryption

Package `go.laravel.com/crypt`: AES-256 + MAC. Also used for all cookies (incl. session).

- Key: `APP_KEY` in `.env`. `laravel key:generate` (creates `.env` from `.env.example` if missing). `laravel key:generate --force` to replace.
- Cipher: `APP_CIPHER` = `AES-256-CBC` (default), `AES-128-CBC`, `AES-128-GCM`, `AES-256-GCM`. Set before generating key; changing cipher later makes all data unreadable even with previous keys.
- Rotation: `APP_PREVIOUS_KEYS=base64:...,base64:...` (comma-separated, exact). Encrypts with current; decrypts current then previous. Changing `APP_KEY` without this logs everyone out.

```go
s, err := crypt.EncryptString(r, plain)        // r or ctx
p, err := crypt.DecryptString(r, s)            // error if tampered/unknown key
c, err := crypt.Encrypt(r, anyJSONValue)
v, err := crypt.Decrypt[social.Token](r, c)
```

**Encrypted model columns**: `crypt.Encrypted[T]` field — encrypted on create/update, decrypted on load. Migration column must be `text`.

```go
GitHubToken   *crypt.Encrypted[string]     `json:"-" db:"github_token"`
RecoveryCodes *crypt.Encrypted[[]string]   `json:"-"`
DeployHook    *crypt.Encrypted[DeployHook] `json:"-"` // struct fields need json tags
```

- Writes take plain values: `db.Values{"github_token": form.Token}`. Set directly: `user.GitHubToken = new(crypt.NewEncrypted(token))`. Read: `user.GitHubToken.Value`.
- `Encrypted` prints `Encrypted([redacted])` and **refuses JSON encoding** — tag `json:"-"` or responses fail.
- `Encrypted[string]` stores raw string; other types JSON-encoded first.
- Can't `Where` on encrypted columns (non-deterministic); `WhereNull`/`WhereNotNull` work. Store a hash in a separate indexed column for lookups.
- No key decrypts → query fails naming the column.
- Re-encrypt after rotation: `user.GitHubToken.UsesPreviousKey()`; an update always rewrites a field decrypted by a previous key, so `model.Update(ctx, &user, db.Values{"github_token": user.GitHubToken.Value})` re-encrypts. Iterate with `model.Query[...]().WhereNotNull(...).LazyByID(ctx, 100)` in a console command; remove old key only after.

Full doc: docs/08-security/04-encryption.md

## Hashing

Package `go.laravel.com/hash`, bcrypt. Default 12 rounds; `BCRYPT_ROUNDS=12`. Tests via `laraveltest.New` use 4 rounds.

```go
hashed, err := hash.Make(r, password)   // ctx in seeders/commands/jobs
ok := hash.Check(plain, hashed)         // false for wrong pw or unreadable hash
hash.NeedsRehash(r, hashed)             // rounds differ from current setting
rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, rule.Confirmed)
```

- Bcrypt only reads 72 bytes: `Make` returns `hash.ErrTooLong` (422 error page). Use the `hash.Password` rule → "The password field must not be greater than 72 bytes." `rule.Max(72)` is NOT enough (counts characters, not bytes).
- Store in `string` field tagged `json:"-"`.
- Prefer `auth.Attempt` over manual `Check` (constant-time for missing accounts, auto-rehash). Raising rounds logs each user out of other devices once (new hash).

Full doc: docs/08-security/05-hashing.md

## Resetting Passwords

Prereqs: `MailAddress()` on User; queue worker running (emails queued); tokens in default cache store — use shared `database`/`redis` (not `memory`) on multi-server. Links use request host; production only answers `APP_URL` host + subdomains (add others to trusted hosts).

```go
route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
	route.Get("/forgot-password", passwords.ShowForgotPassword)
	route.Post("/forgot-password", passwords.SendResetLink)
	route.Get("/reset-password/{token}", passwords.ShowResetPassword).Name("password.reset")
	route.Post("/reset-password", passwords.ResetPassword)
})
```

(`password.reset` without `{token}` → app refuses to start.)

```go
err := auth.SendResetLink[models.User](r, form.Email)
user, err := auth.ResetPassword[models.User](r, form.Email, form.Token, form.Password)
user, err := auth.ValidateResetToken[models.User](r, email, token) // nil if invalid; doesn't consume
```

- `SendResetLink`: unknown email → sends nothing, returns nil (don't reveal existence; same status message). Re-request within 60s skipped; new link replaces old.
- Link: `/reset-password/{token}?email=...`. Token single-use, 60 minutes. Invalid → validation error on `email`: "This password reset token is invalid."
- `ResetPassword` logs user out everywhere and does NOT log in — call `auth.Login(r, user, false)` yourself.
- Customize: `laravel vendor:publish auth reset-password` → `resources/views/vendor/auth/reset-password.html` (`.URL`, `.Minutes`). Default mailable `auth.ResetPasswordEmail`, subject "Reset your password". Own: `auth.SendResetLinkWith(r, email, func(ctx context.Context, user *models.User, link string) error { return mail.To(user).Queue(ctx, mails.ResetPassword{...}) })`.
- Gotcha: keep reset links out of logs/plain queued jobs; `mail.To(..).Queue(..)` encrypts queued mail.
- Test: `emails.Queued[auth.ResetPasswordEmail]()`, parse `Mailable.URL`, `strings.TrimPrefix(link.Path, "/reset-password/")`, post with `password_confirmation`.

Full doc: docs/08-security/06-passwords.md

## Social Login

Package `go.laravel.com/auth/social`. Built-ins: `social.Google`, `social.GitHub`, `social.Microsoft`. Routes must be in `routes/web.go` (state in session).

Env: `GOOGLE_CLIENT_ID/SECRET`, `GITHUB_CLIENT_ID/SECRET`, `MICROSOFT_CLIENT_ID/SECRET`. Default callback `/auth/{provider}/callback`; override with `GOOGLE_REDIRECT_URI` etc. (path is relative to host). `GITHUB_URL` for Enterprise (profiles from `/api/v3`). `MICROSOFT_TENANT` = `common` (default) / `organizations` / `consumers` / tenant ID. Microsoft: add `xms_edov` optional claim to ID token or work/school emails count as unverified.

Users table: `password` nullable, `provider`, `provider_id` (unique pair). Model: `Password *string`, `Provider *social.Provider`, `ProviderID *string`; `AuthPassword()` returns `""` when nil.

```go
route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
	route.Get("/auth/{provider}/redirect", sociallogin.Redirect)
	route.Get("/auth/{provider}/callback", sociallogin.Callback)
})
func Redirect(r *web.Request) *web.Response {
	return social.Redirect(r, social.Provider(r.PathValue("provider")))
}
func Callback(r *web.Request) *web.Response {
	profile, err := social.User(r, social.Provider(r.PathValue("provider")))
	if errors.Is(err, social.ErrDenied) { return web.Redirect("/login") }
	if err != nil { return web.Fail(err) }
	// find by provider+provider_id, else by profile.VerifiedEmail(), else create
	if err := auth.Login(r, user, true); err != nil { return web.Fail(err) }
	return auth.RedirectIntended("/dashboard")
}
```

- Unknown provider name or unset credentials → 404 (log warning names vars).
- Always look up by `profile.Provider` + `profile.ID` first, never email alone. Link only via `profile.VerifiedEmail()` (empty if unverified). When linking an unverified local account, null its password and mark verified (prevents pre-registration takeover).
- Errors: `social.ErrDenied` (403 if passed to Fail), `social.ErrInvalidState` (403), `*social.ProviderError` (502, reported).
- Scopes/params: `social.RedirectWith(r, social.GitHub, social.Options{Scopes: []string{"repo"}})`; `social.Options{Params: url.Values{"prompt": {"select_account"}}}`. `state`/`scope`/`redirect_uri` in Params **panics**.
- Dynamic creds: `social.Options{Client: &config.OAuthClient{ClientID, ClientSecret, RedirectURI}}` to both `RedirectWith` and `social.UserWith`.
- `*social.Profile` fields: `Provider`, `ID`, `Name`, `Nickname`, `Email`, `EmailVerified`, `Avatar`, `Token social.Token` (`Access`, `Refresh`, `ExpiresAt`, `Scopes`), `Raw map[string]any`. Printing Token hides it; JSON doesn't — store in `*crypt.Encrypted[social.Token]` (text column).
- Restrict Google Workspace domain: check `profile.Raw["hd"] != "example.com"` → `web.Abort(http.StatusForbidden)` (Params `"hd"` alone is bypassable).

**Custom providers** (`bootstrap/app.go` `Register`):

```go
app.SocialProvider("gitlab", social.OAuth2{
	AuthorizeURL: gitlab + "/oauth/authorize",
	TokenURL:     gitlab + "/oauth/token",
	Scopes:       []string{"openid", "profile", "email"},
	ClientID:     app.Env().String("GITLAB_CLIENT_ID"),
	ClientSecret: app.Env().String("GITLAB_CLIENT_SECRET"),
	User:         social.UserInfo(gitlab + "/oauth/userinfo"), // OIDC mapping
})
```

Non-OIDC: `User: func(ctx context.Context, token social.Token) (*social.Profile, error)`; error or empty ID → `*social.ProviderError` 502. App-registered providers override package and built-in ones. Warning: `VerifiedEmail` trusts `email_verified` — only link by email for providers whose admins you trust.

**Testing**: `google := client.FakeSocial(social.Google, &social.Profile{ID: "google-123", Email: "...", EmailVerified: true})`; `google.Get("/auth/google/redirect").AssertRedirect("https://social.fake/google/authorize")`; fake shares cookies with `client`. Fake `Raw` is nil — set it for claim checks. Cancel: `client.FakeSocialDenied(social.Microsoft)`.

Full doc: docs/08-security/07-social-login.md
