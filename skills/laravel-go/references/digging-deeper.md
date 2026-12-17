# Digging Deeper

What this covers: the "beyond request/response" subsystems of Laravel for Go — broadcasting (Reverb/Echo), cache and atomic locks, concurrency (`task`, background work, ticks), console commands, events/listeners, feature flags, file storage (local/S3/Cloud), the HTTP client, package development, OS processes, queues/jobs, rate limiting, the scheduler, the local WebSocket server, and durable workflows. Read the relevant `##` section before writing code that touches any of these packages; each ends with a pointer to the full doc for details not captured here.

## Broadcasting

Push events to browsers over WebSockets via a Reverb server. Package `go.laravel.com/broadcast`; events in `go.laravel.com/event`; test fake `go.laravel.com/broadcasttest`. Public channels: anyone; private/presence: authorized by your app (presence also lists members).

**Config** — `BROADCAST_CONNECTION`: `reverb` (publish), `log` (new-app local default; logs name/channels/payload), `discard` (default when unset).
```ini
BROADCAST_CONNECTION=reverb
REVERB_APP_ID=my-app
REVERB_APP_KEY=my-key
REVERB_APP_SECRET=my-secret   # server only; browser needs only the key
REVERB_HOST=localhost
REVERB_PORT=8080
REVERB_SCHEME=http
```
- Local server: `laravel reverb:start` (separate terminal next to `laravel dev`, which runs app + queue worker + Vite). Production: Laravel Cloud managed Reverb.
- Delivered via the **queue**: app + queue worker + Reverb must all run. `BROADCAST_QUEUE_CONNECTION`, `BROADCAST_QUEUE` (default: app's default).
> **Gotcha:** with `log`/`discard`, every private/presence subscription gets `403` even if your callback allows it — only Reverb can sign.

**Broadcast an event** — add `BroadcastOn()`:
```go
type OrderShipped struct {
	OrderID        int64  `json:"order_id"`
	TrackingNumber string `json:"tracking_number"`
	InternalNote   string `json:"-"`          // json tags shape the payload; unexported never sent
}
func (e OrderShipped) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private(fmt.Sprintf("orders.%d", e.OrderID))} // → private-orders.42
}
err := event.Dispatch(r, events.OrderShipped{OrderID: 42, TrackingNumber: "TRACK-123"})
```
- Broadcast happens before listeners; a failed broadcast doesn't stop listeners, but `event.Dispatch` returns the joined errors.
- Channels: `broadcast.Public(name)`, `broadcast.Private(name)`, `broadcast.Presence(name)` (no prefix). Names: letters, digits, `_ - = @ , . ;` — use dots (`orders.42`).
- Optional methods: `BroadcastWith() any` (payload; must be a JSON object), `BroadcastAs() string` (default = type name, e.g. `OrderUpdated`), `BroadcastWhen() bool`, `BroadcastProps() any` (Inertia live props), `BroadcastVia() string` (connection in `cfg.Broadcasting.Connections`), `BroadcastQueue() (connection, queue string)` ("" = default), `BroadcastNow() bool`.
- `BroadcastWhen` false or no channels → skip broadcast, listeners still run.
> **Warning:** every subscriber gets the same payload — include only what all authorized subscribers may see.

**Authorizing** — `routes/channels.go` (passed as `Routes.Channels`; serves `POST /broadcasting/auth`):
```go
func Channels(channel *routing.Channels) {
	channel.Private("orders.{order}", order)
	channel.Presence("teams.{team}", team)
}
func order(r *web.Request, user *models.User) (bool, error) {
	order, err := model.FromRoute[models.Order](r)
	if err != nil { return false, err }
	return order.UserID == user.ID, nil
}
func team(r *web.Request, user *models.User) (*broadcast.Member, error) {
	if strconv.FormatInt(user.TeamID, 10) != r.PathValue("team") { return nil, nil } // nil = deny
	return &broadcast.Member{ID: strconv.FormatInt(user.ID, 10), Info: map[string]any{"id": user.ID, "name": user.Name}}, nil
}
```
- Guests get `403` before the callback (`user` never nil). `{param}` = one dot segment. Unregistered private/presence channels can't be subscribed.
- Callback errors mapping to 401/403/404 → subscription `403` (reason logged); other errors fail like a handler.
- No user model: `channel.PrivateRequest` / `channel.PresenceRequest` (only `*web.Request`; you handle guests). New apps ship a sample `example-channel` — replace it.
- Member `Info`: only fields every subscriber may see; take from the signed-in user, never request input.

**Browser (Echo)**:
```shell
npm install @laravel/echo-react laravel-echo pusher-js
```
```ini
VITE_REVERB_APP_KEY="${REVERB_APP_KEY}"
VITE_REVERB_HOST="${REVERB_HOST}"
VITE_REVERB_PORT="${REVERB_PORT}"
VITE_REVERB_SCHEME="${REVERB_SCHEME}"
```
```js
import { configureEcho, useEcho, useEchoPublic, useEchoPresence, useConnectionStatus } from '@laravel/echo-react';
configureEcho({ broadcaster: 'reverb', namespace: false }); // namespace:false drops "App.Events" prefix
useEcho(`orders.${order.id}`, 'OrderShipped', (e) => e.tracking_number);        // private by default
useEcho(`orders.${id}`, ['OrderShipped', 'OrderCancelled'], cb);               // returns {stopListening, listen, leaveChannel}
useEchoPublic('deploys', 'DeployFinished', cb);
const { channel } = useEchoPresence(`teams.${team.id}`); // channel()?.here(...).joining(...).leaving(...)
channel()?.whisper('typing', {name}); channel()?.listenForWhisper('typing', cb); // client events (private/presence)
useConnectionStatus(); // connected | connecting | reconnecting | disconnected | failed
```
> **Gotcha:** Echo turns dots in event names into backslashes — listen with a leading dot: `'.order.updated'`, `'.export.progress'`.
- Prefer Inertia live props when a page only needs to refresh props.

**Exclude the sender**: `event.Dispatch(broadcast.ToOthers(r), ev)` (reads `X-Socket-ID`; no header → excludes no one). Inertia: `socketId.resolveUsing(() => echo().socketId())`; fetch: `useSocketId` hook → `X-Socket-ID`. Outside requests: `broadcast.ExceptSocket(ctx, "123.456")`.

**One-off broadcasts** (no event type, no listeners):
```go
return broadcast.Send(ctx, broadcast.Private(fmt.Sprintf("exports.%d", j.ExportID)), "export.progress", map[string]any{"percent": 75})
```
`Send` = queued, `SendNow` = immediate. Choose route: `broadcast.Via(...)`, `broadcast.OnConnection(...)`, `broadcast.OnQueue("exports").Send(...)`.

**Queues & transactions**: dispatch pushes a job; unreachable Reverb → retries; rejected (e.g. bad secret) → fails immediately. Inside `db.Transaction` the broadcast waits for outermost commit; rollback discards it. `BroadcastNow` returns Reverb errors directly; post-commit failure surfaces as `*db.AfterCommitError` (data stays committed). Prefer the queue.

**Testing**:
```go
broadcasts := broadcasttest.New(client)
client.Post("/orders/42/ship", nil).AssertNoContent()
broadcasts.AssertBroadcasted(func(_ events.OrderShipped, b broadcasttest.Broadcast) bool {
	return b.Channels[0] == broadcast.Private("orders.42") && b.Payload()["tracking_number"] == "TRACK-123"
})
broadcasts.AssertBroadcasted[events.OrderShipped]()
progress := broadcasts.Named("export.progress") // one-offs; Payload() numbers are float64; b.JSON[T]()
```
Also `AssertBroadcastedTimes`, `AssertNotBroadcasted`, `AssertNothingBroadcasted`. Listeners still run.
> **Gotcha:** an event fake records without broadcasting — use `broadcasttest.New` alone. If you fake the queue, install the broadcast fake too.

Full doc: docs/05-digging-deeper/01-broadcasting.md

## Cache

Package `go.laravel.com/cache`. One API over all stores. Every function takes a `context.Context` first: `r` in handlers, `ctx` in jobs/listeners/commands. For goroutines outliving the request use `r.Background`, not bare `go`.

```go
users, err := cache.Remember(r, "users:count", 10*time.Minute, func(ctx context.Context) (int, error) {
	return db.Table("users").Count(ctx)
})
```

**Stores** (`CACHE_STORE`): `memory` (per-process; default when unset), `database` (new apps' default; shared), `redis`, `failover`, `discard` (always miss). `CACHE_PREFIX` prefixes keys (default from app name, e.g. `laravel_cache_`).
- **database**: tables `cache` + `cache_locks` created by `cache.CreateTables(ctx)` in the `create_cache_table` migration → `laravel migrate`. Env: `DB_CACHE_TABLE`, `DB_CACHE_LOCK_TABLE`, `DB_CACHE_CONNECTION`, `DB_CACHE_LOCK_CONNECTION` (connections from `cfg.Database.Connections`). Expired rows auto-deleted ~hourly; `laravel cache:prune [store]`.
  > **Gotcha:** cache writes on the store's DB join your transaction (roll back with it); locks don't (except on SQLite). Use `DB_CACHE_CONNECTION` to decouple.
- **redis**: `cache` Redis connection (DB 1 unless `REDIS_CACHE_DB`), locks on `default`. `REDIS_CACHE_CONNECTION`, `REDIS_CACHE_LOCK_CONNECTION`. Works with Valkey.
  > **Warning:** flushing redis deletes every key in that Redis DB regardless of prefix — keep it on its own DB.
- **failover**: `CACHE_FAILOVER_STORES=redis,database` (default `database,memory`). Values aren't copied; **locks never fail over** (always first store).
- Second store: `reports := cache.Use("database")` → `*cache.Cache` with the same methods (`reports.Remember(...)`). Unknown name panics on first method call.

**API**
```go
name, ok, err := cache.Get[string](r, "user:42:name")       // type param required
has, err := cache.Has(r, "user:42:name")
code, ok, err := cache.Pull[string](r, "invitation:42:code") // get + delete
names, err := cache.Many[string](r, "user:1:name", "user:2:name") // map; missing keys absent
posts, err := cache.Flexible(r, "posts:count", 5*time.Minute, 10*time.Minute, fn) // stale-while-revalidate
err = cache.Put(r, "user:42:name", "Taylor", 10*time.Minute) // lifetime always required
started, err := cache.Add(r, "report:monthly:started", true, 10*time.Minute) // atomic set-if-absent
err = cache.PutMany(r, map[string]any{"user:1:name": "Taylor"}, 10*time.Minute)
touched, err := cache.Touch(r, "report:monthly", 30*time.Minute)
hits, err := cache.IncrementOrAdd(r, "hits:"+r.IP(), 1, time.Minute)
visits, ok, err := cache.Increment(r, "visits", 1)  // negative to decrement; keeps TTL; false if missing
err = cache.Forget(r, "user:42:name"); err = cache.Flush(r)
settings := cache.Memo(); theme, ok, err := settings.Get[string](r, "settings:theme") // per-request memo; cache.Use("database").Memo()
```
- Values stored as JSON. `Get` on undecodable value → error; `Remember`/`Flexible` treat it as a miss (safe across struct changes).
- `Remember` returns fn's error without caching; concurrent misses each call fn (use a lock to dedupe).
- `Flexible`: fresh → cached; stale window → returns stale and refreshes in a goroutine with a non-cancelled ctx (use that `ctx`, not `r`); errors logged, stale kept; after total → recompute inline.
- CLI: `laravel cache:clear [store]`. Can't clear another process's `memory` store (restart).
> **Warning:** `Flush` ignores `CACHE_PREFIX` — flushing `database` empties the whole table for every app sharing it.

**Atomic locks** (shared on database/redis; per-process on memory; not enforced on discard):
```go
lock := cache.Lock("reports", 10*time.Second)
acquired, err := lock.Run(r, func(ctx context.Context) error { return nil })   // auto-release
err = lock.BlockRun(r, 5*time.Second, fn)  // wait up to 5s; *cache.LockTimeoutError → 423 via web.Fail
if _, ok := errors.AsType[*cache.LockTimeoutError](err); ok { /* ... */ }
acquired, err = lock.Acquire(r); defer lock.Release(r)   // also Block(...)
token := lock.Owner()                                     // hand to a job...
_, err = cache.RestoreLock("processing", j.Owner).Release(ctx) // ...release elsewhere
err = cache.ForceReleaseLock(r, "processing")
refreshed, err := lock.Refresh(r)          // extend by original TTL; false if another owner holds it
restored.RefreshFor(ctx, 2*time.Minute)    // restored locks don't know their TTL
```
- Take the lock **before** starting a DB transaction. Refresh **before** each step. Manual `Acquire`/`Block` must `Release` or the lock lives until TTL.

**Logging**: `LOG_LEVEL=debug` shows `cache hit`, `cache missed`, `cache written`, `cache forgotten`, `cache flushed` (store + unprefixed key, never values, with request ID).

**Custom store**: implement `cache.Store` (bytes by key; Laravel handles JSON/prefix/TTL/logging):
```go
type Store interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	CompareAndSwap(ctx context.Context, key string, old, value []byte, ttl time.Duration) (bool, error) // must be atomic
	Increment(ctx context.Context, key string, by int64) (int64, bool, error)
	Forget(ctx context.Context, key string) error
	Flush(ctx context.Context) error
	AcquireLock(ctx context.Context, name, owner string, ttl time.Duration) (bool, error)
	ReleaseLock(ctx context.Context, name, owner string) (bool, error)
	LockOwner(ctx context.Context, name string) (string, error)
}
```
Optional: `cache.ManyStore` (`GetMany`, `PutMany`), `cache.PruningStore` (`Prune`, used by `cache:prune`). Register: `Register: func(app *laravel.Registrar) error { app.CacheStore("memcached", stores.NewMemcachedStore(app.Env().String("MEMCACHED_ADDR", "127.0.0.1:11211"))); return nil }` → `CACHE_STORE=memcached`. Same name as a built-in replaces it.

**Testing**: tests use `memory`, empty per test. `cache.Has(client.Context(), "report:monthly")`. Expiry follows app clock → `client.Travel(2 * time.Hour)`.

Full doc: docs/05-digging-deeper/02-cache.md

## Concurrency and tasks

Package `go.laravel.com/task`. Prefer it to bare `go`: each func gets a ctx carrying the app, user, and trace; a panic comes back as an error (500) instead of killing the process. **Pass each func's `ctx` to its work, not `r`.**

```go
var users, orders int
err := task.Run(r,
	func(ctx context.Context) (err error) { users, err = db.Table("users").Count(ctx); return err },
	func(ctx context.Context) (err error) { orders, err = db.Table("orders").Count(ctx); return err },
) // first error returned; others' contexts cancelled
users, orders, err := task.Both(r, fnA, fnB)              // two typed results
g := task.NewGroup(r); g.Go(func(ctx context.Context) error { ... }); err := g.Wait() // dynamic set
res, err := task.First(r, fnPrimary, fnBackup)           // first to return wins (even with error); others cancelled, not awaited
responses, err := task.Map(r, orgs, 5, func(ctx context.Context, org string) (*httpclient.Response, error) {
	return httpclient.URLParameters("org", org).Get(ctx, "https://api.github.com/orgs/{org}")
}) // ≤5 concurrent, results in input order
err = task.Each(r, emails, 5, func(ctx context.Context, email string) error { ... })
res, err := task.Timeout(r, 3*time.Second, fn)            // *task.TimeoutError → 504; returns at limit even if fn ignores ctx
if _, ok := errors.AsType[*task.TimeoutError](err); ok { /* fallback */ }
if err := task.Sleep(ctx, 500*time.Millisecond); err != nil { return err } // ctx-aware sleep
orders := task.Go(r, db.Table("orders").Count); n, err := orders.Wait() // *task.Task; errors NOT auto-reported
```
- Functions in your code should check `ctx` so losers of `First` stop.
- `task.Go`'s ctx ends with the request; not waited on at shutdown.

**Background work** (fire-and-forget after response):
```go
r.Background(func(ctx context.Context) error {
	_, err := httpclient.JSON(map[string]int64{"order_id": id}).EnsureSuccessful().Post(ctx, "https://example.com/webhooks/shipped")
	return err
})
```
- Ctx has the app but not the request's cancellation/transaction. Read request data first (body/uploads gone after return). Errors/panics reported. Inside a transaction, starts after commit. Shutdown waits up to `SERVER_SHUTDOWN_TIMEOUT`. Commands/jobs: `laravel.Background(ctx, ...)`.
> **Warning:** not a queue — no retries, lost on crash. Use a queued job for must-succeed work.

**In transactions** (incl. `RefreshDatabase` tests): task funcs still run concurrently; their queries take turns on the transaction's connection.

**Ticks** — interval function in every server process, queue worker, and long-running command with `WithTicks() bool` (not other commands, scheduler, or tests):
```go
Ticks: []laravel.Tick{{
	Name: "flush-view-counts", Every: 10 * time.Second,
	When: func(host laravel.Host) bool { return host.IsServer() },
	Run:  flushViewCounts,       // func(ctx context.Context) error
	RunOnShutdown: true,
}},
```
Fields: `Name` (unique, required), `Every`, `Immediately`, `Jitter` (< Every), `RunOnShutdown`, `When`, `Run`. Interval counts from end of previous run (never overlap). Errors/panics reported; next tick still runs. Packages: `app.Ticks`.
- Host: `host.IsServer()`, `host.IsWorker()` (`host.Connection`, `host.Queues`), `host.IsCommand()` (`host.Command`). Anywhere: `host, ok := laravel.CurrentHost(ctx)` (false in one-off commands/tests).
> **Note:** every matching process runs every tick — for once-across-servers or time-of-day work use the scheduler.
- Test: `client.Tick("flush-view-counts")`.

Full doc: docs/05-digging-deeper/03-tasks.md

## Console

Commands run from the app's own binary (no session/cookies; ctx carries the app, so `config.From(ctx)`, DB, logs, `services.From(ctx)` work). Package `go.laravel.com/console`.

```shell
laravel serve | laravel route:list | laravel list | laravel help route:list
laravel make:command posts:prune     # writes commands/prune_posts.go, appends to commands.All
./app migrate --force                # production: run the built binary
```

**Writing a command** — type with `Name()`, `Description()`, `Run(ctx, c *console.Console) error`; optional `Flags(*flag.FlagSet)`, `Arguments() []laravel.Argument`, `Aliases() []string`, `Isolation([]string) console.Isolation`, `Signals() []os.Signal`, `LongRunning() bool`, `WithTicks() bool`.
```go
type PrunePosts struct{ days int }
func (*PrunePosts) Name() string        { return "posts:prune" }
func (*PrunePosts) Description() string { return "Delete drafts that nobody has edited in a while" }
func (p *PrunePosts) Flags(flags *flag.FlagSet) {
	flags.IntVar(&p.days, "days", 30, "Delete drafts last edited more than this many `days` ago")
}
func (*PublishPosts) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "ID", Description: "The IDs of the posts to publish", Required: true, Many: true}}
}
func (p *PrunePosts) Run(ctx context.Context, c *console.Console) error {
	cutoff := date.Now(ctx).AddDate(0, 0, -p.days)
	deleted, err := db.Table("posts").WhereNull("published_at").Where("updated_at", "<", cutoff).Delete(ctx)
	if err != nil { return err }
	c.Successf("Deleted %d drafts.", deleted)
	return nil
}
```
- Positional args in `c.Args`. No `Arguments` method → any argument rejected. Flags reset to defaults each run.
- Reserved: `-q -v -vv -vvv -n -h` — don't declare these.
- Register: `var All = []laravel.Command{&PrunePosts{}, ...}` in `commands/commands.go`; `bootstrap/app.go`: `Commands: commands.All`. Your command replaces a package's same-named one; duplicates with Laravel's/your own → app refuses to start.

**Exit status**: nil → 0; error/panic → printed + reported + 1; CLI misuse → 2; Ctrl+C (ctx error) → 130 silently; custom → `return console.Exit(3)` (no print/report).

**Isolation** (atomic lock on default cache store; adds `--isolated`):
```go
func (*ImportUsers) Isolation(args []string) console.Isolation {
	return console.Isolation{Always: true, ID: args[0], ExpiresAfter: 15 * time.Minute} // default expiry 1h; ID default = command name
}
```
`laravel posts:prune --isolated` / `--isolated=12` (exit code when skipped; default 0). Skipped prints `The [posts:prune] command is already running.`
> **Warning:** cross-server isolation needs a shared cache store + prefix (`database`/`redis`), not `memory`.

**Output** (messages → stderr; `Line`/`Table` results → stdout):
`c.Info`, `c.Step`, `c.Success`, `c.Warn`, `c.Error`, `c.Line`, `c.NewLine`, `c.Note(title, body)`, `c.Table(headers, rows)` with `c.Paint(console.Success|Warning|Error|Info|Accent|Muted, text)`; each has an `...f` variant. `c.Stdout()` for `io.Writer` libs. `c.Markup("<fg=black;bg=cyan> Notice </> <fg=emerald-400;options=bold>Ready</>")` — colors: ANSI names, Tailwind names, hex; **wrap untrusted text in `console.Escape`**.
- Verbosity: `c.Verbose`, `c.VeryVerbose`, `c.Debug` (+f) shown at `-v`, `-vv`, `-vvv`; `-q` shows only errors. Guard expensive work: `if c.Verbosity >= console.Verbose { ... }`.

**Prompts** (take ctx; Ctrl+C returns ctx error → exit 130):
```go
name, err := c.Ask(ctx, "What is the user's name?", console.Required())
pw, err := c.Secret(ctx, "Choose a password", console.Required())
ok, err := c.Confirm(ctx, "Create the user?", true)            // last arg = Enter default
q, err := c.Ask(ctx, "Which queue?", console.Default("default"))
ok, err = c.ConfirmToProceed(ctx, p.force)                     // prompts only when APP_ENV=production && !force
env, err := c.Choice(ctx, "Which environment?", []string{"production", "staging"}, console.Default("staging"))
roles, err := c.MultiChoice(ctx, "Which roles?", []string{"admin", "editor"}, console.Defaults("editor"))
env, err := c.Select(ctx, "Which environment?", []console.Item[Environment]{{Value: Production, Label: "Production", Hint: "Live"}}, console.Default(Staging))
userID, err := c.Search(ctx, "Which user?", func(ctx context.Context, query string) ([]console.Item[int64], error) { ... })
```
Options: `console.Required()`, `console.Validate(func(v T) error)`, `console.Placeholder`, `console.Hint`, `console.Default`, `console.Defaults`, `console.Searchable()`, `console.Suggest(...)`, `console.SuggestFunc(func(input string) []string)` (runs per keystroke — preload data), `console.Multiline()`. Also `c.MultiSelect`.
- Unattended: `-n`/`--no-interaction` or non-TTY stdin → prompts take defaults; **a prompt without a default fails**. `c.Search` accepts no default → always fails unattended (also accept a flag/arg). `--quiet` doesn't disable prompts: use `--quiet --no-interaction`.

**Progress**: `bar := c.Progress(len(items), "Deleting drafts...")` → `bar.Advance(1)` (goroutine-safe), `bar.Message`, `bar.Hint`, end with `Finish`/`Cancel`/`Fail` (display only — still return the error). `c.Spinner("...")`, `c.ProgressEach("msg", items, func(item T, bar *console.Progress) error)`, `users, err := c.Spin("Loading...", func() ([]models.User, error) {...})`, `c.ProgressGroup` → `*console.ProgressGroup`. Ask questions before starting one; one at a time.

**Signals**: default Ctrl+C/SIGTERM cancels `ctx` (second Ctrl+C kills). Trap with `func (*PrunePosts) Signals() []os.Signal { return console.ShutdownSignals() }` → read `<-c.Signals` at checkpoints, `return console.Exit(130)`. Unix can also trap `SIGTERM, SIGHUP, SIGQUIT, SIGUSR1, SIGUSR2`.

**Long-running**: loop with `select { case <-ctx.Done(): return nil; case <-ticker.C: }`; add `LongRunning() bool { return true }` (no forever-open trace span) and optionally `WithTicks() bool { return true }` (host = `HostCommand`, `Command` set). Prefer the scheduler for timetabled work.

**Background work**: `laravel.Background(ctx, func(ctx context.Context) error {...})` — command waits up to `SERVER_SHUTDOWN_TIMEOUT` (default 20s) before exit; errors logged, exit status unchanged.

**Testing**:
```go
client.Command("posts:prune --days=30").AssertSuccessful().AssertErrorOutputContains("Deleted 2 drafts.")
client.CommandArgs([]string{"posts:publish", "42", "--force"}).AssertSuccessful()
client.Command("user:create", laraveltest.Answer("What is the user's name?", "Taylor"), laraveltest.Answer("Create the user?", "yes"))
client.Command("users:ban", laraveltest.AnswerSearch("Which user?", "tay", "Taylor Otwell"))
client.Command("posts:prune", laraveltest.Signal(os.Interrupt)).AssertExitCode(130)
```
`AssertOutputContains` (stdout), `AssertErrorOutputContains` (stderr: messages + returned error), `AssertOutputMissing`, `AssertErrorOutputMissing`, `AssertNoOutput`, `AssertExitCode`, `AssertFailed`. MultiChoice answer `"admin, editor"`; Select answers use labels; multiline joins with `\n`. Unanswered prompts take defaults; mismatched/unused answers fail the test.
> **Warning:** commands do real work in tests (e.g. `key:generate` without `--show` writes `.env`); `serve` never returns — use HTTP tests.

Full doc: docs/05-digging-deeper/04-console.md

## Events

Package `go.laravel.com/event`; registration in root `laravel "go.laravel.com"`; fake `go.laravel.com/eventtest`. An event is a plain struct (no methods/tags needed); a listener is `func(ctx context.Context, e T) error`. Copy IDs/values into the event — never the `*web.Request`.

```go
// events/order_placed.go
type OrderPlaced struct { OrderID int64; Email string; Total int64 }

// listeners/send_receipt.go
func SendReceipt(ctx context.Context, e events.OrderPlaced) error {
	return mail.To(mail.Addr(e.Email)).Send(ctx, mails.OrderReceipt{OrderID: e.OrderID})
}

// listeners/listeners.go — passed to the app by bootstrap.Options
var All = []laravel.Listener{
	laravel.Listen(SendReceipt),           // type from 2nd arg
	laravel.ListenQueued(QueueReceipt),    // queued
	laravel.ListenAtDispatch(ReserveStock),// runs inside the transaction
}

err := event.Dispatch(ctx, events.OrderPlaced{OrderID: order.ID, Email: customer.Email, Total: total})
if event.HasListeners[events.OrderPlaced](ctx) { /* load extra data only if needed */ }
```
- Listeners run sequentially in listed order; ctx is the dispatch ctx (so `auth.User` works during a request).
- Interface event type → receives every event implementing it; `any` → every event.
- Packages: `app.Listeners(laravel.Listen(q.QuoteOnSignUp))` in `Register`; package listeners run **before** app listeners.
- `laravel event:list [--event=OrderPlaced] [--json] [-vv]` — marks at-dispatch and queued; duplicates run twice.

**Failures**: first listener error stops the rest and is returned. To not fail the request: `laravel.Report(ctx, err)` and return nil.
**Background**: `laravel.Background(ctx, func(ctx context.Context) error { return event.Dispatch(ctx, placed) })` (handlers: `r.Background`) — errors reported; after commit in a transaction; in-memory only, no retries.

**Queued listeners** = builder func + job:
```go
type SendReceipt struct { OrderID int64; Email string }
func QueueReceipt(e events.OrderPlaced) SendReceipt { return SendReceipt{OrderID: e.OrderID, Email: e.Email} }
func (j SendReceipt) Handle(ctx context.Context) error { ... }
func (SendReceipt) JobOptions() queue.Options { return queue.Options{Queue: "emails", Tries: 3, Backoff: []time.Duration{time.Minute}} }
laravel.ListenQueued(QueueReceipt).Connection("redis").Delay(10 * time.Minute)
```
- Job type auto-added to queue jobs (no `jobs.All` entry). Fields stored as JSON; model fields (`queue:"model"`) re-read on worker; deleted row → job deleted unless `FailWhenMissingModels`.
- Optional job methods: `Failed(ctx, err) error`, `ShouldQueue() bool` (checked before push), `JobOptions() queue.Options`, `Middleware() []queue.Middleware`, `DebounceID() string`.
- Stored under type name (`app/listeners.SendReceipt`) — add `JobName()` returning the old name before renaming/moving.
- Debounce: `queue.Options{DebounceFor: time.Minute, MaxWait: 5 * time.Minute}` + `DebounceID()` (without it, all jobs of that type share one group). Uses default cache store — must be shared (`database`/`redis`). Model event example: listen to `model.Updated[models.User]` (`e.Model`).

**Transactions**: inside `db.Transaction`, `Dispatch` returns nil immediately and listeners run after the **outermost** commit (discarded on rollback); post-commit listener errors are reported, `db.Transaction` returns nil.
> **Gotcha:** dispatch with the `ctx` passed into the transaction func — using outer `r` runs listeners immediately, before commit.
- `ListenAtDispatch` listeners run in the transaction (their error fails Dispatch → return it to roll back); keep them fast. Event-wide: `func (StockReserved) AtDispatch() bool { return true }`.

**Testing**:
```go
dispatched := eventtest.New(client) // records instead of running listeners; create fixtures BEFORE installing (model events are recorded)
dispatched.AssertDispatched[events.OrderPlaced]()
dispatched.AssertDispatched(func(e events.OrderPlaced) bool { return e.Total == 2500 })
dispatched.AssertDispatchedTimes[events.OrderPlaced](1)
evs := dispatched.Dispatched[events.OrderPlaced]()
eventtest.New(client, eventtest.Only(events.OrderPlaced{}, events.OrderCancelled{})) // or eventtest.Except(...)
err := listeners.ReserveStock(client.Context(), events.OrderPlaced{OrderID: 42})     // test one listener
queued := queuetest.New(client); queued.AssertPushed(func(job queuetest.Job[listeners.SendReceipt]) bool { return job.Queue == "emails" })
client.Attempt(listeners.QueueReceipt(ev)).AssertSucceeded()
```
Also `AssertNotDispatched`, `AssertNothingDispatched()`.
> **Gotcha:** with both event fake and queue fake installed nothing reaches the queue — use the queue fake alone for queued listeners.

Full doc: docs/05-digging-deeper/05-events.md

## Feature flags

Package `go.laravel.com/feature` (+ `go.laravel.com/lottery` for % rollouts). A feature is a Go func that decides the **first** value for a scope; Laravel stores it, so later checks return the stored value until changed/forgotten.

**Config**: `FEATURE_STORE` (`database` default | `memory` | package store), `DB_FEATURE_CONNECTION`, `DB_FEATURE_TABLE` (default `features`). `memory` auto-used when `DATABASE_URL` unset. Database store needs a migration calling `feature.CreateTable(ctx)` (listed in `migrations.All`) → `laravel migrate`.

**Define + register**:
```go
// features/features.go
var NewAPI = feature.Define("new_api", func(ctx context.Context, user *models.User) (bool, error) {
	return user.IsStaff || lottery.Odds(1, 100).Draw(ctx), nil
})
var All = []feature.Definition{NewAPI, PurchaseButton, BillingV2}
// bootstrap/app.go
Features: features.All,
```
- Checking an unlisted feature **panics**. Packages add via `app.Features`.
- Values stored under the **string name**, not the Go var — keep the name when renaming the var.
- Function may query DB/`services.From(ctx)`/`config.From(ctx)`; error → check fails, nothing stored, retried next check. Runs only on first check per scope.
- Rich values: return any JSON-encodable type; zero value (`""`, nil) = inactive. Undecodable stored value (type changed) → function re-runs.
```go
type ButtonColor string
var PurchaseButton = feature.Define("purchase-button", func(ctx context.Context, user *models.User) (ButtonColor, error) {
	return []ButtonColor{BlueSapphire, SeafoamGreen, TartOrange}[user.ID%3], nil
})
```

**Scopes** — model method `FeatureScope() string`:
```go
func (u *User) FeatureScope() string { return feature.KeyOf("User", u.ID) } // kind string must never change
active, err := feature.For(user).Active(r, features.NewAPI)   // user := r.User[models.User]()
color, err := feature.For(user).Value(r, features.PurchaseButton)
active, err = feature.For(team).Active(r, features.BillingV2)  // team feature: func(ctx, *models.Team)
```
- Typed per scope (team feature for a user won't compile). Values memoized per request; commands/jobs re-read per run/attempt.
- Guests: nil user → inactive, function not run, unless `.ForGuests()` (function gets nil user; all guests share one value).
- App-wide: func takes `_ feature.Global`; use top-level `feature.Active(r, f)`, `feature.Value`, `feature.Activate`, `feature.Deactivate`, etc.
- Eager load: `feature.Load(r, features.BillingV2, teams...)` before looping.

**Middleware** (`go.laravel.com/middleware`): inactive → `400`.
```go
route.Middleware(middleware.RequireFeature(features.NewAPI)).Get("/servers", servers.Index)
middleware.RequireFeature(features.NewAPI).Otherwise(func(r *web.Request) *web.Response { return web.Redirect("/upgrade") })
middleware.RequireFeature(features.BillingV2).For(func(r *web.Request) (*models.Team, error) { team, err := model.FromRoute[models.Team](r); return &team, err })
```

**Pages**: `flags, err := feature.For(user).All(r)` → `map` keyed by stored name (`{"new_api": true, "purchase-button": "seafoam-green"}`), excludes app-wide (add `feature.All(r)`); put in Inertia `share` as `"features"`. Views: `{{if feature "new_api"}}`, `{{if eq (feature "purchase-button") "tart-orange"}}`, `{{if feature "billing_v2" .Team}}` (unknown name fails render).
> **Warning:** hiding UI doesn't protect routes — check in the handler or use `RequireFeature`.

**Before hooks** (override without touching stored values):
```go
.Before(func(ctx context.Context, user *models.User) (bool, bool) { // (value, decides)
	if os.Getenv("CHECKOUT_PAUSED") != "true" { return false, false }
	return user.IsStaff, true
})
```

**Updating**: `flags := feature.For(user)`; `flags.Activate(r, f)`, `flags.ActivateWith(r, f, features.TartOrange)`, `flags.Deactivate(r, f)`, `flags.Forget(r, f)`. All scopes: `feature.ForEveryone().Activate(...)` / `ActivateWith` / `Deactivate` (only **already stored** values — update the function too) / `Forget`.
- CLI: `laravel feature:purge new_api purchase-button`, no names = purge all, `--except name` (repeatable), `--except-defined` (purge features no longer in `Options.Features`).

**By name** (admin APIs): `flag, ok := feature.Find(r, name)` → `feature.Definition`; `feature.For(&user).Set(r, flag, value)` (`false`/`null` deactivates; wrong type → `422`); `ValueOf`; `feature.Defined(r)` lists all.

**Custom store** — implement `feature.Store` (`Get(ctx, features, scopes []string) (map[feature.Pair][]byte, error)`, `Add` (atomic insert-if-absent, returns stored bytes), `Set`, `UpdateAll`, `Forget`, `Purge(ctx, features ...string)`, `Names`); register `app.FeatureStore("redis", ...)` in `Register`; `FEATURE_STORE=redis`.

**Testing**: memory store, empty per test.
```go
feature.Fake(client.Context(), features.NewAPI, true)
feature.Fake(client.Context(), features.PurchaseButton, features.TartOrange)
feature.FakeUsing(client.Context(), features.NewAPI, func(user *models.User) bool { return user.ID == 1 })
```
Lottery: `laraveltest.Lottery(lottery.AlwaysWin|AlwaysLose)`. Prefer `feature.Fake` over `lottery.Fix` in HTTP tests (session middleware may consume fixed draws).

Full doc: docs/05-digging-deeper/06-feature-flags.md

## File storage

Package `go.laravel.com/storage`; disk config types in `go.laravel.com/config`. One API for local dirs, Laravel Cloud Object Storage, and S3-compatible buckets (no AWS SDK needed).

**Disks** (`FILESYSTEM_DISK` = default):
| Disk | Location | Access |
| --- | --- | --- |
| `local` (default) | `storage/app/private` | handlers + temporary URLs |
| `public` | `storage/app/public` | anyone at `/storage/...` |
| `s3` | added when `AWS_BUCKET` is set | bucket policy |

```go
// bootstrap/app.go — Options{Configure: configure}
func configure(cfg *config.Config, env *config.Env) {
	cfg.Filesystems.Disks["images"] = config.LocalDisk{Root: "storage/app/images", Mount: "/images", Public: true}
	cfg.Filesystems.Disks["documents"] = config.LocalDisk{Root: "storage/app/documents", Mount: "/documents"} // temp URLs only
	cfg.Filesystems.Disks["docs-s3"] = config.S3Disk{Bucket: "acme-documents", Region: "eu-west-1",
		Endpoint: "https://objects.example.com", PathStyle: true, URL: "https://documents.example.com",
		ConnectTimeout: 5 * time.Second, Timeout: 30 * time.Second,
		Credentials: config.AWSCredentials{AccessKeyID: env.String("DOCS_AWS_ACCESS_KEY_ID"), SecretAccessKey: env.String("DOCS_AWS_SECRET_ACCESS_KEY")}}
	cfg.Filesystems.Disks["avatars"] = config.CloudDisk{Bucket: "avatars", Endpoint: env.String("CLOUD_BUCKET_ENDPOINT"),
		URL: "https://avatars.laravel.cloud", Credentials: config.AWSCredentials{...}} // omit URL for private bucket
	cfg.Filesystems.Disks["uploads"] = config.ReadThroughDisk{Primary: "s3", Fallback: "local"}
}
```
- Local roots are relative to the base path. A local disk is served only with `Mount`; `Public: true` allows direct download. App routes win over mounts.
- S3 env: `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_DEFAULT_REGION` (default `us-east-1`; R2 = `auto`), `AWS_BUCKET`, `AWS_ENDPOINT`, `AWS_USE_PATH_STYLE_ENDPOINT` (MinIO), `AWS_URL` (CDN/public URL base), `AWS_PROFILE`. No keys → env, then profile, then EC2/ECS/EKS role (auto-refresh). S3 default: 30s connect timeout, **no request timeout**.
- Laravel never changes file permissions — bucket policy controls public access.
- Laravel Cloud: attaching a bucket adds/replaces a disk of that name (e.g. `local`/`public`); private buckets = temporary URLs (≤7 days). Recommended: private default bucket + public bucket named `public`. Cloud deploys have fresh, unshared disks — don't store on server disk.
- Read-through: reads primary then fallback (copies to primary; `Promotion: config.PromoteRequired` / `config.PromoteNever`); writes to primary; deletes from both.

**Using disks** (ctx first: `r` or job/command `ctx`):
```go
err := storage.Put(r, "reports/monthly.csv", []byte("name,total\nTaylor,42\n"))
err = storage.Use("s3").Put(r, "reports/monthly.csv", data)   // unknown name panics
disk := storage.From(r)                                          // default disk as a value
imports, err := storage.Build(ctx, config.LocalDisk{Root: "/var/imports"}) // on-demand; no mount/URLs (S3/Cloud built disks do URLs)
```
> **Gotcha:** paths starting with `/` or containing `..` fail with `fs.ErrInvalid`.

**Reading**:
```go
contents, err := storage.Get(r, "reports/monthly.csv")         // ≤ 8 MiB else storage.ErrTooLarge
settings, err := storage.JSON[Settings](r, "settings.json")
contents, err = storage.GetWithLimit(ctx, "exports/orders.csv", 32<<20)
file, err := storage.ReadStream(ctx, "exports/orders.csv"); defer file.Close() // *storage.File = io.ReadSeekCloser
exists, err := storage.Exists(r, path) // also storage.Missing
if errors.Is(err, fs.ErrNotExist) { return web.Abort(http.StatusNotFound) } // else web.Fail → 500
size, err := storage.Size(r, p); mod, err := storage.LastModified(r, p); mt, err := storage.MimeType(r, p)
meta, err := storage.Stat(r, p) // storage.Metadata{Size, ContentType, LastModified}
path, err := storage.Use("local").Path(r, "imports/orders.csv") // errors.ErrUnsupported on S3/Cloud
```
- `MimeType` comes from name/service, not bytes — not for security. `Path` doesn't create dirs (use `MakeDirectory`); external programs follow symlinks.

**Responses/URLs**:
```go
return web.DiskDownload(storage.From(r), path, "Invoice.pdf") // "" = path's filename; 404 if missing; authorize first
return web.DiskFile(disk, path)                                // inline display
link, err := storage.Use("public").URL(r, "avatars/1.png")     // → https://example.com/storage/avatars/1.png
link, err = storage.TemporaryURL(r, "invoices/1.pdf", 5*time.Minute,
	storage.DownloadAs("Invoice.pdf"), storage.ContentType("application/pdf")) // or storage.InlineAs(...)
upload, err := storage.TemporaryUploadURL(r, "incoming/video.mp4", 5*time.Minute) // upload.URL, upload.Method, upload.Header
upload, err = storage.TemporaryUploadURLWithType(r, "incoming/video.mp4", 5*time.Minute, "video/mp4")
```
Local temp URLs are signed with the app key and served from the disk's mount. Content-Type on direct uploads isn't proof — validate the file.

**Writing/moving**:
```go
err = storage.Use("s3").WriteStream(ctx, "exports/orders.csv", export.Body) // io.Reader; Put holds all in memory
err = storage.Copy(r, "reports/annual.pdf", "archive/annual.pdf")  // also Move
err = local.CopyToDisk(r, "reports/annual.pdf", s3, "")            // "" keeps path; MoveToDisk deletes only after successful copy
err = storage.Delete(r, "avatars/1.png")                           // missing = success
```
**Uploads** (`*web.Upload` on a validated struct; `rule.Required, rule.Image, rule.Max(2048)`):
```go
path, err := form.Avatar.Store(r, storage.Use("public"), "avatars")   // random name + content-based extension
name := fmt.Sprintf("%d.%s", user.ID, form.Avatar.Extension())        // Extension() inspects bytes
_, err = form.Avatar.StoreAs(r, storage.Use("public"), "avatars", name)
```
> **Warning:** never pass the upload's client-supplied `Name` to `StoreAs` (overwrite risk).

**Directories**: `for path, err := range storage.Files(r, "reports") {...}` (iterator), `AllFiles`, `Directories`, `AllDirectories`, `MakeDirectory`, `DirectoryExists`, `DeleteDirectory` (recursive).

**Testing**:
```go
client := tests.New(t, laraveltest.FakeDisk("public")) // no args = default disk; s3 fakes too
client.ActingAs(&user).Upload("/avatar", nil, webtest.File{Field: "avatar", Name: "avatar.png", Content: avatar})
client.Disk("public").AssertExists(fmt.Sprintf("avatars/%d.png", user.ID)) // AssertMissing, AssertContents
```
Faked disks are isolated temp dirs, keep mounts; a faked S3 disk serves at `/<name>`.

Full doc: docs/05-digging-deeper/07-filesystem.md

## HTTP Client

Package `go.laravel.com/httpclient` (built on `net/http`); fakes in `go.laravel.com/httpclienttest`. Every request has a timeout, optional retries, and failures map to errors you return with `web.Fail`. Pass `r` in handlers, `ctx` in jobs/listeners/commands — the context carries the app's client, so global config and test fakes apply.

```go
import ("go.laravel.com/httpclient"; "go.laravel.com/web")

func Show(r *web.Request) *web.Response {
	res, err := httpclient.Get(r, "https://api.github.com/users/taylorotwell")
	if err != nil {
		return web.Fail(err)
	}
	return web.Text(res.Text())
}
```

- Methods: `Get`, `Post`, `Put`, `Patch`, `Delete`, `Head`; any other: `Send(ctx, method, url)`.
- **A 4xx/5xx is NOT an error** — `err` is non-nil only when no response arrived. Use `EnsureSuccessful()`.
- `*httpclient.Response` fields: `Status`, `Header`, `Body`, `URL`. Methods: `Successful()`, `Redirect()`, `Failed()`, `ClientError()`, `ServerError()`, `Text()`, `JSON[T]()`, `EnsureSuccessful()`.
- JSON decoding uses `encoding/json/v2` (exact name match) — give struct fields `json` tags.

```go
user, err := res.JSON[GitHubUser]()
raw, err := res.JSON[map[string]any]()
// 2xx-or-*StatusError + decode in one call: GetJSON/PostJSON/PutJSON/PatchJSON/DeleteJSON
user, err := httpclient.Token(token).GetJSON[GitHubUser](r, "https://api.github.com/user")
```

### Request building (all chainable; each returns a new client)
```go
httpclient.JSON(map[string]string{"name": "Steve"}).Post(r, url)
httpclient.QueryParam("name", "Taylor").QueryParam("page", "2").Get(r, url) // or .Query(url.Values{...})
httpclient.Form(url.Values{"name": {"Sara"}}).Post(r, url)
httpclient.Body([]byte("Remember the milk."), "text/plain").Put(r, url)
httpclient.BodyFile("storage/app/backup.zip", "application/zip").Put(r, url) // streams; relative to base path
httpclient.Attach("report", httpclient.AttachFile("storage/app/reports/q3.pdf")).
	Form(url.Values{"quarter": {"Q3"}}).Post(r, url)                    // multipart
httpclient.AttachData(data, "avatar.png")
httpclient.AttachFile("x.tmp").As("export.csv").WithMime("text/csv")
form.Photo.Attachment() // forward a *web.Upload
httpclient.Headers(map[string]string{"X-Tenant": "acme"}).Header("Idempotency-Key", "user-1234")
httpclient.AcceptJSON() / httpclient.Accept("text/csv")
httpclient.Token("your-token")              // Authorization: Bearer
httpclient.BasicAuth("user", "secret")
httpclient.RedactURL()                      // logs/errors keep only scheme+host (secret-in-path webhooks)
httpclient.URLParameters("owner", "laravel", "repo", "framework").
	Get(r, "https://api.github.com/repos/{owner}/{repo}") // {name} encoded as one segment; {+name} unencoded
```
> **Gotcha:** Forward uploaded files inside the handler, not in a queued job or `r.Background` — uploads are deleted once the response is sent.
> **Gotcha:** Don't `fmt.Sprintf` user input into URLs; use `URLParameters`.

### Reusable clients (store in services)
```go
// services/services.go
func New(env *config.Env, app *laravel.App) Services {
	return Services{
		GitHub: httpclient.BaseURL("https://api.github.com").
			Token(env.String("GITHUB_TOKEN")).AcceptJSON().EnsureSuccessful(),
	}
}
// handler: services.From(r).GitHub.Get(r, "/user")  — relative URLs resolve against BaseURL
```
> **Gotcha:** Start templates from an `httpclient` package function (e.g. `BaseURL`), not `httpclient.New`, or test fakes won't apply. Clients are goroutine-safe.

### Timeouts & retries
- Defaults: 30s whole response, 10s connect, up to 10 redirects, `User-Agent: Laravel-Go/<version>`.
- `Timeout(d)`, `ConnectTimeout(d)`, `TotalTimeout(d)` (caps all attempts + waits). Timeout → `*httpclient.ConnectionError` with `Timeout() == true`.
```go
httpclient.Timeout(2*time.Second).
	Retry(5, 200*time.Millisecond, 400*time.Millisecond, 800*time.Millisecond). // last wait repeats
	TotalTimeout(5*time.Second).Get(r, url)

httpclient.Retry(3, 100*time.Millisecond).
	RetryWhen(func(err error, attempt int) bool { // attempt counts from 1
		_, unreachable := errors.AsType[*httpclient.ConnectionError](err)
		return unreachable
	}).Get(r, url)
```
- `Retry` retries on connection failure or non-2xx. Honors `Retry-After` on 429/503 only if it fits in the timeout/`TotalTimeout`; otherwise returns the error at once.
> **Gotcha:** Retry only idempotent requests (reads, or writes with an idempotency key).

### Errors
| Error | When |
|---|---|
| `*httpclient.ConnectionError` | no response (unreachable, TLS, timeout) |
| `*httpclient.StatusError` | non-2xx with `EnsureSuccessful`/`Retry`; `.Response` holds the response |
| `*httpclient.DecodeError` | `JSON` couldn't decode |
```go
var failed *httpclient.ConnectionError
var status *httpclient.StatusError
switch {
case errors.As(err, &failed) && failed.Timeout(): // ...
case errors.As(err, &status) && status.Response.Status == http.StatusNotFound: // ...
case err != nil:
	return web.Fail(err)
}
```

### Concurrency (via `go.laravel.com/task`)
```go
err := task.Run(r,
	func(ctx context.Context) (err error) { repo, err = httpclient.EnsureSuccessful().Get(ctx, u1); return err },
	func(ctx context.Context) (err error) { rel, err = httpclient.EnsureSuccessful().Get(ctx, u2); return err },
) // one failure cancels the others
responses, err := task.Map(r, orgs, 5, func(ctx context.Context, org string) (*httpclient.Response, error) {
	return httpclient.URLParameters("org", org).Get(ctx, "https://api.github.com/orgs/{org}")
}) // max 5 at once, results in item order
```

### Streaming & SSE
```go
res, err := httpclient.EnsureSuccessful().Stream(r, http.MethodGet, url) // returns *http.Response; close Body
defer res.Body.Close()
storage.Use("local").WriteStream(r, "exports/orders.csv", res.Body)

for event, err := range httpclient.Events(res.Body) { // SSE; event.Data, event.JSON[T]()
	if event.Data == "[DONE]" { return nil }
}
```
- When streaming, timeout applies per read wait, not the whole body. Proxy to browser with `web.StreamEvents(func(send func(web.Event) error) error {...})` and close the upstream body inside that func.

### Global configuration (`bootstrap/app.go`, `laravel.Options.HTTP`)
```go
HTTP: func(client *httpclient.Client) *httpclient.Client {
	return client.Timeout(10 * time.Second).ConnectTimeout(5 * time.Second).UserAgent("Acme/1.0").
		BeforeSending(func(req *http.Request) error { req.Header.Set("X-Tenant", "acme"); return nil }).
		AfterResponse(func(res *httpclient.Response) { slog.Debug("API response", "status", res.Status) })
},
```
- `BeforeSending` runs before each attempt, in order; returning error fails the request. Signing the body? read via `req.GetBody`. `AfterResponse` sees every attempt incl. fakes.
- `Transport(*http.Transport or any http.RoundTripper)` (own connection pool — build once in services), `CheckRedirect(func(*http.Request, []*http.Request) error)`; return `http.ErrUseLastResponse` to not follow.
- Logging: `debug` line per request (method, URL, status, `duration_ms`) — set `LOG_LEVEL=debug`. URLs in logs drop credentials and query string. Traces send W3C `traceparent`.

### Testing (`httpclienttest`)
```go
github := httpclienttest.New(client). // client := tests.New(t); default: empty 200 for everything
	Respond("api.github.com/users/*", httpclienttest.JSON(map[string]string{"login": "taylorotwell"})).
	Respond("api.stripe.com/*", httpclienttest.JSON(map[string]string{"error": "card_declined"}).WithStatus(402)).
	Respond("example.com/health", httpclienttest.Status(503)).
	Respond("*", httpclienttest.Text("Hello World")).
	PreventStrayRequests() // unmatched → httpclient.ErrNotFaked
// .AllowStrayRequests(server.URL + "/*")
httpclienttest.FailedConnection()
httpclienttest.NewSequence(a, b, c).WhenEmpty(ans) // exhausted → ErrNotFaked unless WhenEmpty
httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer { ... })
// .WithStatus / .WithHeader / .WithBody
github.AssertSent(func(req *httpclienttest.Request) bool { return req.Method == http.MethodPost && req.Data()["name"] == "Taylor" })
github.AssertNotSent(fn); github.AssertSentCount(5); github.AssertNothingSent()
github.Sent(); github.Recorded() // pairs request + fake response
```
- `Request`: `Method`, `URL`, `Header`, `HasHeader(name, value)`, `Body`, `Data()`, `JSON[T]()`, `Files`, `HasFile(field, name)`.
> **Gotcha:** Only ONE fake per test app — a second `httpclienttest.New` for the same client fails the test; put all patterns on one fake. First matching pattern wins; fakes skip retry waits. SDKs with their own `http.Client` are not faked.

Full doc: docs/05-digging-deeper/08-http-client.md

## Package Development

A Laravel package is an ordinary Go module with a type implementing `laravel.Package` — i.e. a `Register(app *laravel.Registrar) error` method. Through it the package adds settings, services, routes, views, assets, migrations, commands, etc. Plain SDK modules need none of this.

```shell
go mod init github.com/example/inspire
go get go.laravel.com
```
```go
package inspire

import laravel "go.laravel.com"

type Quotes struct{ all []string }

func New() *Quotes { return &Quotes{} }

func (q *Quotes) Register(app *laravel.Registrar) error {
	// read settings first, then add routes, middleware, views, commands...
	return nil // returning an error stops the app from starting
}
```

### Registrar methods (mirror `laravel.Options`)
| Method | Adds |
|---|---|
| `Env()`, `Config()` | read env / final config (add nothing) |
| `Packages(...)` | child packages (run right after parent, in order; each type runs at most once — duplicates skipped) |
| `Services(v)` | services found via context |
| `Web`, `API`, `Bare` | routes (web group, `/api` group, no prefix/group middleware e.g. webhooks) |
| `Channels` | broadcast channel authorization |
| `Middleware` | global/web/API middleware |
| `Views`, `ViewFuncs` | view namespaces, template functions |
| `Assets` | embedded assets served at `/vendor/<namespace>/` |
| `Migrations`, `Seeders` | for `migrate` / `db:seed` |
| `Commands`, `Jobs`, `Workflows`, `Schedule`, `Listeners`, `Ticks`, `Features` | console, queue, workflows, scheduler, events, ticks, flags |
| `Errors`, `LogHandler` | error report/render, slog handler |
| `CacheStore`, `SessionStore`, `FeatureStore`, `WorkflowStore` | named custom stores (app selects e.g. `CACHE_STORE=vault`) |
| `Mailer`, `QueueConnection`, `NotificationChannels`, `SlackActions`, `SearchEngine` | drivers (`SEARCH_ENGINE` selects engine) |

### Installing
```shell
go get github.com/example/inspire
go work init . ../inspire   # develop locally alongside the app
```
```go
// bootstrap/app.go
Packages: []laravel.Package{inspire.New()},
```
- Packages register in listed order; the app's own options (`Middleware`, `Commands`, `Errors`...) always apply **after** all packages, so the app can override/remove anything.

### Configuration (from `app.Env()`)
```go
func New(configure ...func(cfg *Config)) *Quotes { return &Quotes{configure: configure} }

func (q *Quotes) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		Header: env.Bool("INSPIRE_HEADER", true),
		Quotes: strings.FieldsFunc(env.String("INSPIRE_QUOTES"), func(c rune) bool { return c == '|' }),
	}
	for _, change := range q.configure { change(&cfg) } // code overrides after env
	q.all = slices.Concat(builtIn, cfg.Quotes)
	return nil
}
// app: inspire.New(func(cfg *inspire.Config) { cfg.Quotes = append(cfg.Quotes, "Ship it.") })
```
- Unparseable env value (e.g. `INSPIRE_HEADER=maybe`) → app refuses to start, listing the setting.

### Services & `From`
```go
app.Services(q)
func From(ctx context.Context) *Quotes { return laravel.ServicesOf[*Quotes](ctx) }
// handler: inspire.From(r).Random()
```
> **Gotcha:** Two packages registering the same service type → app won't start. `From` panics if the package isn't listed in `bootstrap.Options`. Jobs can't use values captured in `Register` — they must go through `From(ctx)`.

### Custom registrar builders
```go
func For(app *laravel.Registrar) *Checks { return laravel.Builder[Checks](app) } // mutable *T, new(T) on first call
func From(ctx context.Context) *Checks   { return laravel.ServicesOf[*Checks](ctx) }
// others: health.For(app).Add("queue", func() bool { return true })  (in Register or Options.Register)
```
- After all `Register`/`Options.Register` run, each builder is registered as service `*T`. Only if someone called `Builder[T]` — so call `For(app)` in your own `Register`.

### Routes, channels, middleware
```go
app.Web(func(route *routing.Router, cfg *config.Config) {
	route.Get("/inspire", q.Show).Name("inspire")
	route.Get("/inspire/page", q.Page).Name("inspire.page")
})
app.Channels(func(channel *routing.Channels) {
	channel.PrivateRequest("billing.invoices.{invoice}", b.AuthorizeInvoice)
})
if cfg.Header {
	app.Middleware(func(m *laravel.Middleware) { m.Web.Append(AddInspiration{Quotes: q}) })
}
// app removes it: m.Remove(inspire.AddInspiration{})
```
- Prefix route names, channel patterns, commands, seeders, flags with the package name (package channel patterns match before the app's).

### Views & assets (embed — deployed apps are single binaries)
```go
//go:embed views
var views embed.FS
files, err := fs.Sub(views, "views")
app.Views("inspire", files)          // render: web.View("inspire::quote", data)

//go:embed public
var public embed.FS
files, err = fs.Sub(public, "public")
app.Assets("inspire", files)         // served at /vendor/inspire/<path>
```
```html
<link rel="stylesheet" href="{{vendorAsset "inspire" "inspire.css"}}">
```
- Go code: `view.VendorAsset(r, "inspire", "inspire.css")` → `/vendor/inspire/inspire.css?id=<hash>`.
- Overrides: views at `resources/views/vendor/inspire/quote.html` (`laravel vendor:publish inspire quote`), assets in `public/vendor/inspire/`.
- Vite-built package assets: stable file names (`entryFileNames: 'app.js'`, `assetFileNames: '[name][extname]'`, `codeSplitting: false`, `cssCodeSplit: false`), `base: '/vendor/<namespace>/'`, then **commit `dist`** (apps get only committed files) and embed it.

### Migrations, seeders, commands, jobs, schedule, flags
```go
app.Migrations(migrations.All...)   // run with app's, in name order; name like 2026_11_11_090000_create_invoices_table
app.Seeders(laravel.Seeder{Name: "billing:plans", Run: seedPlans}) // run before app's; app can replace by same name
app.Commands(&ListQuotes{quotes: q}) // app command with same name replaces it
app.Jobs(SendDailyQuote{})           // REQUIRED or dispatching the job errors
app.Schedule(func(ctx context.Context, s *schedule.Schedule) {
	s.Job(SendDailyQuote{}).DailyAt("08:00")
})
app.Features(NewPicker)              // duplicate flag names stop startup
```

### Errors & logging
```go
func (CardDeclined) StatusCode() int { return http.StatusPaymentRequired } // error → 402 instead of 500
app.Errors(web.Errors{
	Ignore:    func(err error) bool { return errors.Is(err, CardDeclined{}) },
	DontFlash: []string{"card.number", "card.cvc"},
	Render:    func(r *web.Request, err error) *web.Response { /* return nil to pass */ },
})
app.LogHandler(func(next slog.Handler) slog.Handler {
	return slog.NewMultiHandler(next, t.Handler(slog.LevelError)) // always pass records on to next
})
```
- App's `Render` runs first; if it returns `nil`, each package's `Render` is tried.

> **Gotcha:** `Register` may be called more than once on the same value — assign (`q.all = ...`), don't append to state from a previous call.

### Testing packages
```go
func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}),
		laraveltest.RefreshDatabase,
	}, with...)
	return laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{inspire.New()},
	}, with...)
}
// per-test: newApp(t, laraveltest.Env(map[string]string{"INSPIRE_HEADER": "off"}))
// options: laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) { ... })
```
- Test startup failures with `laravel.New(laravel.Options{Config: laraveltest.Config(), Env: config.NewEnv(nil), Packages: ...})` and assert `err` (since `laraveltest.New` fails the test). Use `inspire_test` package; build a fresh app per test (parallel-safe).

Full doc: docs/05-digging-deeper/09-packages.md

## Processes

Package `go.laravel.com/process` runs external programs (no shell unless you ask), kills them on timeout or when the context/request ends, and is fakeable via `go.laravel.com/processtest`. Pass `r` in handlers, `ctx` elsewhere.

```go
res, err := process.Run(r, "git", "log", "-1", "--format=%h %s") // args passed verbatim, no shell
if err != nil {
	return web.Fail(err)
}
return web.Text(res.Output)
```
- `*process.Result`: `Command`, `ExitCode` (`-1` if killed), `Output`, `ErrorOutput` (strings; may hold binary → `[]byte(res.Output)`), `Successful()`, `Failed()`, `EnsureSuccessful()`.
- **Non-zero exit is NOT an error** by default. Use `process.EnsureSuccessful().Run(...)` or `res.EnsureSuccessful()`.

| Error | When |
|---|---|
| `*process.StartError` | couldn't start; `errors.Is(err, exec.ErrNotFound)` = not installed |
| `*process.ExitError` | failed with `EnsureSuccessful`; `.Result` |
| `*process.TimeoutError` | killed after timeout; `.Result`, `.Idle` (true if idle timeout) |
| wraps context error | context ended first; `errors.Is(err, context.Canceled)` |

```go
res, err := process.Shell(r, "cat storage/logs/*.log | grep -c ERROR") // sh -c / cmd /C
```
> **Gotcha:** Never build `Shell` commands from user input — pass it to `Run` as an argument.

### Options (each returns a new runner — reusable templates)
```go
importer := process.Dir("scripts").Timeout(2*time.Minute).Env("IMPORT_PATH", "storage/imports")
users, err := importer.Run(ctx, "bash", "import.sh", "users")

process.Dir("frontend")                 // relative to base path (default cwd = base path), or absolute
process.Timeout(10*time.Minute).IdleTimeout(30*time.Second) // default timeout 60s; Timeout(0) = none
process.Env("K", "v").UnsetEnv("AWS_SECRET_ACCESS_KEY")    // inherits app env incl. .env
process.WithoutInheritingEnv().Env("PATH", "/usr/local/bin:/usr/bin:/bin") // untrusted programs; set PATH!
process.Input("Taylor\nAbigail\n").Run(r, "wc", "-l") // stdin; without Input stdin is empty
process.Stdout(c.Stdout()).Stderr(c.Stderr())          // live copy to any io.Writer
process.Stdout(dump).Quietly().Timeout(0).EnsureSuccessful().Run(ctx, "pg_dump", "forge") // Quietly: omit output from Result
```
> **Gotcha:** Processes inherit `.env` secrets such as `APP_KEY` — use `WithoutInheritingEnv` for untrusted programs.

### Starting (background) processes
```go
importing, err := process.Timeout(0).Start(ctx, "bash", "import.sh") // *process.Running; StartShell for shell
for chunk := range importing.Chunks(ctx) { /* partial lines possible; split yourself */ }
res, err := importing.Wait()
// PID(), Done() <-chan, Stop(grace) (*Result, error), Signal(syscall.SIGUSR2) (Unix)

ready, cancel := context.WithTimeout(ctx, 10*time.Second)
defer cancel()
if !server.WaitUntil(ready, func(chunk string) bool { return strings.Contains(chunk, "Listening") }) {
	_, err := server.Stop(time.Second)
	return errors.Join(errors.New("the SSR server didn't start"), err)
}
```
- Process stops when the `Start` context ends (a handler-started process dies with the request). `Stop` sends SIGTERM then kills after grace (Windows: kills immediately). Signals/timeouts reach child processes on Unix. `WaitUntil` sees output from process start; match short text (chunks may split).
- Concurrency: `task.Run(ctx, func(ctx context.Context) error {...}, ...)` — one failure kills the others.

### Testing (`processtest`)
```go
processes := processtest.New(client). // default: empty successful result
	Respond("git rev-parse *", processtest.Result{Output: "a1b2c3\n"}).
	Respond("bash import.sh", processtest.Result{Output: "Importing...\n", ErrorOutput: "No such file\n", ExitCode: 1}).
	Respond("ls *", processtest.NewSequence(processtest.Result{Output: "first\n"}, processtest.Result{Output: "second\n"})).
	Respond("wc -l", processtest.AnswerFunc(func(cmd *process.Command) processtest.Answer {
		return processtest.Result{Output: fmt.Sprintf("%d\n", strings.Count(cmd.Input, "\n"))}
	})).
	Respond("ffmpeg *", processtest.TimedOut(processtest.Result{Output: "frame=120\n"})).
	Respond("convert *", processtest.FailedToStart(exec.ErrNotFound)).
	PreventStrayProcesses() // unmatched → process.ErrNotFaked

processes.AssertRan("git pull"); processes.AssertRanTimes("git pull", 1); processes.AssertNotRan("git push")
processes.AssertRanInOrder("git pull", "bash import.sh"); processes.AssertNothingRan()
processes.AssertRanWhere(func(cmd *process.Command) bool {
	return cmd.Program == "convert" && slices.Equal(cmd.Args, []string{"my photo.png", "thumbnail.png"})
})
processes.Ran()
```
- Patterns match the whole command line (args with spaces are quoted: `convert 'my photo.png' thumbnail.png`). `*process.Command`: `Program`, `Args`, `Script`, `Dir`, `Timeout`, `IdleTimeout`, `Env`, `Input`, `String()`. Sequences exhausted → `process.ErrNotFaked` unless `WhenEmpty`.
> **Gotcha:** Scheduler `Exec`/`Shell` tasks don't use the `process` package, so the fake doesn't cover them.

Full doc: docs/05-digging-deeper/10-processes.md

## Queues

Package `go.laravel.com/queue` (fakes: `go.laravel.com/queuetest`). A job is a struct with `Handle(ctx context.Context) error`; workers run via `laravel queue:work`. One API over `database`, `redis`, `sqs`, `cloud`, `sync`, `discard`. A **connection** is a backend; a **queue** is a named list on it (default `default`). For lossy quick work use `r.Background` instead.

### Configuration
| Env var | Default |
|---|---|
| `QUEUE_CONNECTION` | `database` (`sync` if no `DATABASE_URL`) |
| `DB_QUEUE_CONNECTION`, `DB_QUEUE_TABLE`, `DB_QUEUE` | default DB, `jobs`, `default` |
| `REDIS_QUEUE_CONNECTION`, `REDIS_QUEUE` | `default`, `default` |
| `DB_QUEUE_FAILED_CONNECTION`, `DB_QUEUE_FAILED_TABLE` | default DB, `failed_jobs` |
| SQS: `AWS_DEFAULT_REGION`, `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`/`AWS_SESSION_TOKEN`, `SQS_PREFIX`, `SQS_SUFFIX`, `SQS_QUEUE` (`default`), `AWS_ENDPOINT_URL_SQS`, `SQS_OVERFLOW_ENABLED`, `SQS_OVERFLOW_STORE` | |
| Cloud: `QUEUE_CONNECTION=cloud`, `CLOUD_QUEUE_OVERFLOW_ENABLED`, `CLOUD_QUEUE_OVERFLOW_STORE` | |

- `sync` runs immediately and returns the job's error from dispatch (ignores delays); `discard` drops jobs (`QUEUE_CONNECTION=discard` turns queued work off).
- Tables: `queue.CreateTables(ctx)` (in the default `create_jobs_table` migration) creates `jobs`, `failed_jobs`, `job_batches`, `job_batch_jobs` → run `laravel migrate`. Discard failed jobs: `cfg.Queue.Failed.Discard = true` in `configure`.
- Redis: uses `default` Redis connection (db 0; cache uses db 1). Blocking pop: `redisQueue := cfg.Queue.Connections["redis"]; redisQueue.BlockFor = 5 * time.Second; cfg.Queue.Connections["redis"] = redisQueue`.
- Custom connection:
```go
func configure(cfg *config.Config, env *config.Env) {
	cfg.Queue.Connections["reports"] = config.QueueConnection{
		Driver: "database", Connection: "reporting", Table: "report_jobs", Queue: "reports",
	}
}
```
> **Gotcha:** Laravel doesn't prefix Redis queue keys — separate apps need separate Redis servers/DBs; if `REDIS_URL` names a DB number, cache and queue share it (add a dedicated connection + `REDIS_QUEUE_CONNECTION`). Failed jobs & batches still live in the DB.
> **Gotcha (SQS):** Laravel doesn't create SQS queues. 1 MiB message limit (enable overflow with a shared cache store). Delays > 15 min OK. `.fifo` queues: `OnGroup(...)`, `DeduplicationID(...)` (5-min dedupe window; `Bulk`/multi-job batch with DeduplicationID fails); FIFO has no per-message delays. `SQS_SUFFIX` inserted before `.fifo`.

### Creating jobs
```shell
laravel make:job ProcessPodcast        # jobs/process_podcast.go + adds to jobs.All
laravel make:job store.FulfillOrder    # job in your own package (avoid import cycles)
```
```go
type ProcessPodcast struct{ PodcastID int64 }

func (j ProcessPodcast) Handle(ctx context.Context) error {
	podcast, err := model.Find[models.Podcast](ctx, j.PodcastID)
	if err != nil {
		return err
	}
	return store.ProcessPodcast(ctx, podcast)
}
// jobs/jobs.go
var All = []any{ProcessPodcast{}} // every job (and chain/batch callback) type must be listed
```
- Exported fields are stored as JSON (`json` tags rename; `json:"-"` omits). No request/session/user in `ctx`; log values of the dispatching ctx are carried. Services: `services.From(ctx)`. Need a user? store model; use `auth.WithUser`.
- **Models:** `User models.User \`queue:"model"\`` stores only ID, re-read before `Handle` (also `*models.User`, `[]models.User`; `queue:"model,connection=reporting"`). Relations not stored — `model.Load(ctx, &j.User, "posts")`. Unsaved model fails dispatch.
- Missing row → job deleted silently (INFO log, `queue.MissingModels` outcome; chain stops without `Catch`). `queue.Options{FailWhenMissingModels: true}` → fails with `*queue.MissingModelsError` (but `Failed` method doesn't run).
- **Names:** default is package path + type (`app/jobs.ProcessPodcast`). Renaming/moving orphans queued jobs → add `func (ProcessPodcast) JobName() string { return "podcasts.process" }`. Renamed fields keep old `json` tag; new model fields should be pointer/slice.

### Dispatching
```go
id, err := queue.Dispatch(r, jobs.ProcessPodcast{PodcastID: podcast.ID}) // returns queue.JobID
queue.OnConnection("reports").OnQueue("podcasts").Delay(10*time.Minute).Dispatch(r, job)
queue.DelayUntil(event.StartsAt.Add(-time.Hour)).Dispatch(r, job) // app clock (time-travel aware)
err := queue.DispatchSync(r, job)                // runs now incl. middleware; ignores open tx
ids, err := queue.OnQueue("notifications").Bulk(r, notify) // slice of jobs; partial failure possible
```
- Inside `db.Transaction(r, func(ctx context.Context) error {...})` dispatch with the tx `ctx`: pushed only after the outermost commit, dropped on rollback (also `Bulk`, chains, batches).
- **Unique:** `queue.Options{Unique: true}` or `UniqueFor: time.Hour` + `UniqueID() string`. Duplicates silently ignored across all connections. Batches and `DispatchSync` bypass uniqueness.
- **Debounce:** `queue.Options{DebounceFor: 30 * time.Second, MaxWait: 2 * time.Minute}` + `DebounceID() string`; latest dispatch wins. `sync` doesn't debounce.
> **Gotcha:** Unique, debounce, `MaxErrors`, `queue:restart`, and pause state all use the default **cache** store — it must be shared (`database`/`redis`).

### Retries & timeouts (`JobOptions() queue.Options`)
```go
func (ProcessPodcast) JobOptions() queue.Options {
	return queue.Options{Queue: "podcasts", Tries: 3,
		Backoff: []time.Duration{10 * time.Second, time.Minute}, Timeout: 2 * time.Minute}
}
```
| Option | Default |
|---|---|
| `Queue` | connection default |
| `Tries` (incl. releases) | `1` (no retry!) |
| `Backoff` (last repeats) | no delay |
| `Timeout` per attempt | 60s |
| `RetryFor` (window, replaces Tries) | none |
| `MaxErrors` | governed by Tries |
| `Unique`/`UniqueFor`, `DebounceFor`/`MaxWait`, `FailWhenMissingModels` | off |
- `JobOptions` is read from the queued job at run time → deploys apply to already-queued jobs.
> **Gotcha:** Timeout cancels `ctx` (`*queue.TimeoutError`) but Go can't kill goroutines — pass `ctx` to every query/request.

### Inside a job
```go
attempt := queue.AttemptOf(ctx) // Number() (from 1), ID(), Name(), Connection(), Queue()
return queue.Release(30 * time.Second) // back on queue (counts toward Tries → use RetryFor)
return queue.Delete()                  // drop, no retry
return queue.Fail(err)                 // permanent failure
func (j ProcessPodcast) Failed(ctx context.Context, err error) error { ... } // fresh decoded copy
```
- Returning a `*rate.TooManyAttemptsError` releases the job until the limit allows (fails if past `RetryFor`). Pair `RetryFor: time.Hour, MaxErrors: 3` for self-releasing jobs.

### Job middleware (`queue.Middleware`)
```go
func MailRateLimit(ctx context.Context, next func(ctx context.Context) error) error {
	if _, err := rate.Attempt(ctx, "mail", rate.PerSecond(14)); err != nil {
		return err
	}
	return next(ctx)
}
func SkipUnverifiedUsers(userID int64) queue.Middleware { return func(ctx context.Context, next func(ctx context.Context) error) error { ... } }
func (j SendNewsletter) Middleware() []queue.Middleware {
	return []queue.Middleware{SkipUnverifiedUsers(j.UserID), MailRateLimit} // first wraps the rest
}
```
- Timeout covers middleware + Handle. Middleware runs on `sync`, `DispatchSync`, and test attempts too.

### Chains
```go
_, err = queue.NewChain(jobs.ProcessPodcast{...}, jobs.OptimizePodcast{...}, jobs.ReleasePodcast{...}).
	OnConnection("redis").OnQueue("podcasts"). // optional; Delay/DelayUntil delays the first job
	Catch(jobs.PodcastFailed{PodcastID: podcast.ID}). // struct with Catch(ctx, err) error; list in jobs.All
	Dispatch(r)
chain = chain.Then(jobs.TranscribePodcast{...}) // returns copy
attempt.PrependToChain(next...); attempt.AppendToChain(later...) // from within a job
```
- Next job dispatched only after success; release pauses chain, `Delete()` continues. Callbacks run inline (no retry). Retrying a failed job resumes the chain.
> **Gotcha:** Make chained jobs idempotent — if enqueuing the next job fails the completed job is retried.

### Batches
```go
batchID, err := queue.NewBatch(jobs.ImportCsv{...}, jobs.ImportCsv{...}, queue.NewChain(...)).
	Name("Import CSV").
	Then(jobs.ImportFinished{ImportID: importID}).   // Then(ctx) error — all succeeded
	Catch(jobs.ImportFinished{ImportID: importID}).  // Catch(ctx, err) error — first permanent failure
	// Finally(ctx) error — all done; any callback may also take (ctx, *queue.Batch[, err])
	AllowFailures().                                  // else first failure cancels batch
	Dispatch(r)                                       // returns queue.BatchID
attempt.AddToBatch(job); attempt.CancelBatch()
queue.CancelBatch(ctx, batchID)
batch, ok, err := queue.FindBatch(r, queue.BatchID(r.PathValue("batch"))) // TotalJobs, PendingJobs, FailedJobs, Progress(), Finished(), Cancelled(); JSON adds processed_jobs, progress
```
- Batches can be steps inside chains (cancelled batch stops the outer chain). Batch records always on the default DB. `Finally` may re-run after retries — keep idempotent.
```shell
laravel queue:retry-batch <batch-id>                 # only AllowFailures batches
laravel queue:prune-batches --hours=48 [--unfinished=N] [--cancelled=N]  # default prunes >24h finished
```

### Workers
```shell
laravel queue:work [CONNECTION] --queue=high,default --concurrency=4 --sleep=3 --max-jobs=1000 --max-time=3600 --stop-when-empty
laravel queue:restart                      # on every deploy (workers keep old code)
laravel queue:pause database:emails | emails | --all ; laravel queue:continue ...
npm run dev                                # local: server + worker + scheduler + Vite, auto-restart
```
- `--concurrency` = goroutines per process (best for I/O-bound jobs). SIGTERM: stop claiming, finish in-flight. Set supervisor stop timeout > 2× longest `Timeout`. Crashed worker's jobs reclaimed ~1 min later (counts as an attempt).
- Depth: `sizes, ok, err := queue.From(ctx).Sizes(ctx, "database", "emails")` → `Pending`, `Delayed`, `Reserved`, `Total()`.

### Failed jobs
```shell
laravel queue:failed
laravel queue:retry <id> | all
laravel queue:forget <id>
laravel queue:flush [--hours=48]
laravel queue:clear database --queue=emails [--force]   # deletes pending jobs
```
- Laravel Cloud managed queues keep failed jobs in the dashboard, not `failed_jobs`.

### Events
- `queue.JobProcessed` (every attempt: `Job queue.JobInfo{ID, Name, Connection, Queue, Attempt}`, `Duration`, `Outcome` ∈ `queue.Succeeded|Released|Deleted|Debounced|MissingModels|Retrying|Failed`, `Err`), `queue.JobFailed` (`Job`, `Err`). Register `laravel.Listen(WarnAboutSlowJobs)` in `listeners.All`. Error types: `*queue.TimeoutError`, `*queue.MissingModelsError`, `*queue.PanicError`, `*rate.TooManyAttemptsError`. `sync`/`DispatchSync` emit no events.

### Custom driver
- Implement `queue.Driver` (`Push(ctx, queue, payload []byte, delay) error`, `Reserve(ctx, queues []string) (queue.Reserved, error)`, `Clear(ctx, queue) (int64, error)`) and `queue.Reserved` (`Queue()`, `Payload()`, `Attempts()`, `Renew`, `Delete`, `Release(ctx, delay)` each `(bool, error)` — false = lease lost). Optional: `queue.BulkPusher`, `queue.Sizer`, `queue.Failer`. Uses `queue.Lease`, `queue.Heartbeat`. Must be concurrency-safe.
```go
Register: func(app *laravel.Registrar) error {
	app.QueueConnection("cloudflare", queue.Connection{Driver: cloudflare.New(...), Queue: "emails-queue-id"})
	return nil
},
// contract test: queuetest.TestDriver(t, driver)
```

### Testing
- Tests route ALL jobs to `sync` by default (they execute immediately) unless faked; real queue: `tests.New(t, laraveltest.Queue("database"))` then `client.Command("queue:work --stop-when-empty")`.
```go
queued := queuetest.New(client) // or queuetest.Only(jobs.X{}) / queuetest.Except(jobs.Y{})
queued.AssertPushed[jobs.ProcessPodcast]()
queued.AssertPushedTimes[jobs.ProcessPodcast](1)
queued.AssertPushed(func(job queuetest.Job[jobs.ProcessPodcast]) bool { return job.Job.PodcastID == id && job.Delay == 0 })
queued.AssertNotPushed[T](); queued.AssertNothingPushed(); queued.Pushed[T]()
queued.AssertChained[jobs.ShipOrder](jobs.RecordShipment{}, jobs.UpdateInventory{}); queued.AssertPushedWithoutChain[T]()
queued.AssertBatched(func(batch queue.Batched) bool { ... }); queued.AssertBatchCount(n); queued.AssertNothingBatched()
queued.AssertBatchedJob[jobs.ImportCsv](); queued.AssertBatchedJobTimes[jobs.ImportCsv](3); queued.BatchedJobs[T]()

client.Attempt(jobs.ProcessPodcast{PodcastID: id}).AssertReleasedAfter(30 * time.Second)
// AssertSucceeded, AssertReleased, AssertDeleted, AssertFailed, AssertFailedWith(target), AssertChained(...)
// options: queuetest.Number(3), queuetest.InBatch() → result.AddedToBatch, AssertBatchCancelled()
```
- Fake records after tx commit and round-trips payloads (unstorable job fails the test). Test attempts run once, no retry, no `Failed`.

Full doc: docs/05-digging-deeper/11-queues.md

## Rate Limiting

Throttle routes with `go.laravel.com/middleware` or limit any code with `go.laravel.com/rate`. Counts live in the default cache store; algorithm is a **token bucket** (full burst allowed, then attempts trickle back — 60/min ⇒ ~1 more per second).

> **Gotcha:** `memory` store is per-process (dev/tests only); use `database` or `redis` in production. The `discard` store throttles nothing.

### Throttling routes
```go
route.Post("/messages", messages.Store).Middleware(middleware.ThrottlePerMinute(60))
// also ThrottlePerSecond, ThrottlePerHour, ThrottlePerDay, ThrottlePer(100, 5*time.Minute) → middleware.Throttle
Middleware: func(m *laravel.Middleware, cfg *config.Config) { m.API.Append(middleware.ThrottlePerMinute(60)) },

middleware.ThrottlePerMinute(60).WithBucket("uploads")               // own count for this route
middleware.ThrottlePerMinute(10).WithLimits(rate.PerDay(100))         // must satisfy every limit
middleware.ThrottlePerMinute(1000).WithBucket("signups").Globally()   // one count for all clients
middleware.ThrottlePerMinute(n).WithKey(fmt.Sprintf("team:%d", team.ID)).Handle(r, next) // custom "whose" key
route.Get("/status", status.Show).Without(middleware.Throttle{})      // exclude group throttle
```
- Counted per user ID if logged in, else per IP (trusted-proxy aware). Put the throttle **after** `auth.Via(...)` so request-guard users are identified: `route.Middleware(auth.Via(apitokens.User), middleware.ThrottlePerMinute(60))`.
> **Gotcha:** Routes with the same limit share each client's count unless you use `WithBucket`. A route in several throttled groups is counted by each.
- Per-request limits: write a middleware (`Handle(r *web.Request, next web.Next) *web.Response`) that builds a `Throttle` and calls `.Handle(r, next)`. A bucketed count carries usage over when the limit changes.
- Responses: `X-RateLimit-Limit`, `X-RateLimit-Remaining`; over limit → `429` + `Retry-After` from `*rate.TooManyAttemptsError` (JSON or error page). Custom render:
```go
Errors: web.Errors{Render: func(r *web.Request, err error) *web.Response {
	tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err)
	if !ok || r.ExpectsJSON() {
		return nil
	}
	seconds := max(int(math.Ceil(tooMany.RetryAfter.Seconds())), 1)
	return inertia.Render("Errors/TooManyAttempts", inertia.Props{"seconds": seconds}).WithStatus(429)
}},
```

### Limiting your own code (`rate`)
```go
if _, err := rate.Attempt(r, fmt.Sprintf("messages:%d", user.ID), rate.PerMinute(5)); err != nil {
	return web.Fail(err) // same 429 as Throttle
}
rate.Attempt(r, key, rate.PerMinute(5), rate.PerDay(100)) // each limit needs a different span
rate.Clear(r, key)              // reset (e.g. after successful login)
rate.Check(r, key, limit)       // check without counting
rate.Hit(r, key, limit)         // count only (e.g. on failure)
```
- `rate.Attempt` returns `rate.Quota` (remaining) or `*rate.TooManyAttemptsError`. Limits: `rate.PerSecond`, `rate.PerMinute`, `rate.PerHour`, `rate.PerDay` (`rate.Limit`).
- On forms, convert to a field error: `web.Fail(tooMany.On("email", "Please wait :seconds seconds before signing in again."))`. Built-in login throttling: `auth.AttemptThrottled`.
- Login pattern: call `rate.Attempt` **before** `auth.Attempt` (so concurrent requests count), then `rate.Clear` on success. Key e.g. `"login:" + strings.ToLower(str.ASCII(strings.TrimSpace(email))) + "|" + r.IP()`.

### In queued jobs
```go
func (SendNewsletter) JobOptions() queue.Options { return queue.Options{RetryFor: time.Hour} }
func (j SendNewsletter) Handle(ctx context.Context) error {
	if _, err := rate.Attempt(ctx, "newsletter", rate.PerSecond(14)); err != nil {
		return err // releases the job until allowed (not a failure)
	}
	return nil
}
```
> **Gotcha:** Use `RetryFor` (not `Tries`) for rate-limited jobs; if the next allowed attempt is past `RetryFor`, the job fails immediately. To drop instead, check `errors.AsType[*rate.TooManyAttemptsError]` and `return nil`.

### Testing
- Each test app has a fresh `memory` cache. Use `client.Travel(2 * time.Minute)` instead of sleeping; `AssertTooManyRequests()`, `AssertHeader("X-RateLimit-Remaining", "0")`. Default test IP `192.0.2.1`; `client.WithIP("203.0.113.7")`, `client.ActingAs(&user)`.

Full doc: docs/05-digging-deeper/12-rate-limiting.md

## Task Scheduling

Package `go.laravel.com/schedule`. Schedule lives in code (`commands/schedule.go` → `Options.Schedule`); the server needs one cron entry running `schedule:run` every minute. **All times are UTC.**

```go
func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Call("prune-recent-users", func(ctx context.Context) error { // name used in list/logs/locks
		_, err := db.Table("recent_users").Delete(ctx)
		return err
	}).Daily()
	s.Command("emails:send Taylor --force").DailyAt("08:00")             // app command, new process, shell-like split, no shell
	s.Command("backup:run --disk", config.From(ctx).Filesystems.Default).Daily() // extra args added verbatim
	s.Exec("node", "scripts/report.js").Hourly()
	s.Shell("node scripts/report.js | gzip > storage/report.gz").Daily() // never user input
	s.Job(jobs.SendWeeklyDigest{}).OnConnection("redis").OnQueue("emails").WeeklyOn(time.Monday, "08:00")
}
```
- Task `ctx` carries the app (`services.From(ctx)`, `config.From(ctx)`); the `Schedule` func's ctx too, so schedules can depend on settings. Errors/panics fail the task. Processes run in base dir.
- Prefer `s.Job(...)` for work > a few seconds (a deploy/crash can interrupt in-process functions). Job type must be in `jobs.All`.

### Running
```cron
* * * * * cd /path/to/your-app && ./app schedule:run >> /dev/null 2>&1
```
```shell
laravel schedule:work          # local: run every minute in foreground
laravel schedule:list [-v] [--json]   # next run times in UTC
laravel schedule:clear-cache   # release overlap locks after a crash only
./app schedule:interrupt       # in deploy script: stop in-progress sub-minute repeats
```
- Due tasks run concurrently; `schedule:run` waits for all, exits 1 if any failed. **Missed minutes are not caught up.** Laravel Cloud runs the scheduler for you.

### Frequencies (default: every minute)
`Cron("*/5 8-17 * * MON-FRI")`, `EverySecond()`, `EveryFiveSeconds()`, `EveryTenSeconds()`, `EveryThirtySeconds()`…, `EveryMinute()`, `EveryTwoMinutes()`, `EveryFiveMinutes()`, `EveryFifteenMinutes()`…, `Hourly()`, `HourlyAt(17)`, `EveryTwoHours()`, `EverySixHours()`…, `Daily()`, `DailyAt("13:00")`, `TwiceDaily(1, 13)`, `TwiceDailyAt(1, 13, 15)`, `Weekly()` (Sunday 00:00), `WeeklyOn(time.Monday, "08:00")`, `Monthly()`, `MonthlyOn(4, "15:00")`, `DaysOfMonth(1, 10, 20)`, `TwiceMonthly(1, 16, "13:00")`, `LastDayOfMonth("15:00")`, `Quarterly()`, `QuarterlyOn(4, "14:00")`, `Yearly()`, `YearlyOn(time.June, 1, "17:00")`.
- Day filters: `Weekdays()`, `Weekends()`, `Mondays()`…`Sundays()`, `Days(time.Sunday, time.Wednesday)`, `At("13:00")`.
- Constraints: `Between("08:00", "17:00")`, `UnlessBetween(...)` (inclusive, may cross midnight), `Environments("staging", "production")` (`APP_ENV`), `When(func(ctx context.Context) (bool, error))` (all must be true), `Skip(func(ctx context.Context) (bool, error))`.
```go
// Local time across DST: schedule both UTC hours, filter by local hour
chicago, _ := time.LoadLocation("America/Chicago")
s.Command("reports:send").TwiceDaily(13, 14).When(func(ctx context.Context) (bool, error) {
	return date.Now(ctx).In(chicago).Hour() == 8, nil
})
```

### Overlap, multi-server, ordering
```go
s.UseCache(cache.Use("database"))                       // store for scheduler locks
s.Command("emails:send").EveryMinute().WithoutOverlapping()  // lock expires after 24h
s.Call("prune", fn).EveryMinute().WithoutOverlappingFor(10 * time.Minute)
s.Command("reports:generate").Fridays().At("17:00").OnOneRunner()
s.Job(jobs.SendDigest{Plan: "pro"}).Name("pro-digest").Daily().OnOneRunner()
s.Command("accounts:reconcile").Hourly().Blocking() // later-defined tasks wait for it
```
> **Gotcha:** Locks (`WithoutOverlapping`, `OnOneRunner`, `schedule:interrupt`) need a cache store shared by every process — `memory` won't work (each `schedule:run` is a new process; `schedule:list` warns).
> **Gotcha:** Scheduling the same job type twice with different values needs distinct `Name(...)`, or servers treat them as one and only one runs. `OnOneRunner` doesn't prevent overlap — combine with `WithoutOverlapping`.
- Sub-minute tasks keep `schedule:run` alive for the rest of the minute; overlapping repeats are skipped. For per-process repeating work use ticks (`go.laravel.com/task`) instead.

### Output, hooks, events
```go
s.Command("emails:send").Daily().SendOutputTo("storage/logs/emails.log")   // overwrite; dir must exist
s.Command("emails:send").Daily().AppendOutputTo("storage/logs/emails.log")
s.Command("emails:send").Daily().
	Before(func(ctx context.Context) error { return nil }). // failing Before skips the task
	OnSuccess(func(ctx context.Context, result schedule.Result) error { return nil }).
	OnFailure(func(ctx context.Context, result schedule.Result) error { return nil })
	// After(...) runs either way; result.Succeeded()
```
- `schedule.Result`: `Err`, `ExitCode`, `Duration`, `Output` (file path when output is sent to a file). Output of commands/programs is otherwise discarded.
- Events: `schedule.TaskStarting`, `TaskFinished`, `TaskSkipped`, `TaskFailed` (`e.Result.Task.Name`, `e.Result.Err`); register `laravel.Listen(ReportFailedTask)` in `listeners.All`. Logs via task ctx get a `task=<name>` field.
- Packages: `app.Schedule(func(ctx context.Context, s *schedule.Schedule) {...})` — defined before the app's.

### Testing
- Test the work directly, not the scheduler: name `Call` functions (e.g. `commands.PruneRecentUsers(client.Context())`), `client.Command("emails:send Taylor --force").AssertSuccessful()`, `client.Attempt(jobs.SendWeeklyDigest{}).AssertSucceeded()`; time-travel for date logic.

Full doc: docs/05-digging-deeper/13-scheduling.md

## WebSockets (Reverb)

Laravel ships Reverb, a **local-development** WebSocket server (`laravel reverb:start`) speaking the Pusher protocol, so Echo / `pusher-js` connect without adapters. Production → managed Reverb on Laravel Cloud (change env vars only). See broadcasting for events/channels/Echo.

- Channel types: public; `private-*` (authorize in `routes/channels.go`, return true/false); `presence-*` (return `*broadcast.Member`; Echo `useEchoPresence`); cache channels `cache-*`, `private-cache-*`, `presence-cache-*` (replay last event to new subscribers); client events `client-*` (Echo `whisper`).
- Reverb needs no DB/session: Echo calls `POST /broadcasting/auth`; Laravel signs with `REVERB_APP_SECRET`; the same secret signs publish requests.

### Env configuration
```ini
REVERB_APP_ID=my-app-id          # all three required or reverb:start exits
REVERB_APP_KEY=my-app-key        # exposed to browser as VITE_REVERB_APP_KEY
REVERB_APP_SECRET=my-app-secret  # server only

REVERB_SERVER_HOST=0.0.0.0       # bind address (default 0.0.0.0:8080)
REVERB_SERVER_PORT=8080
REVERB_HOST=localhost            # where app + browsers connect
REVERB_PORT=8080
REVERB_SCHEME=https              # → wss:// for Echo, https:// for publishing
```
> **Gotcha:** `REVERB_SERVER_HOST/PORT` = where Reverb binds; `REVERB_HOST/PORT` = where clients connect. Don't mix them up.

| Variable | Default | Purpose |
|---|---|---|
| `REVERB_SERVER_PATH` | empty | route prefix behind a proxy (e.g. `/reverb`) |
| `REVERB_MAX_REQUEST_SIZE` | `10000` | max HTTP API body bytes (else 413) |
| `REVERB_SERVER_TLS_CERT`, `REVERB_SERVER_TLS_KEY` | — | serve wss/https; key optional if in cert file; relative to base path |
| `REVERB_APP_ALLOWED_ORIGINS` | `*` | comma-separated hostnames, `*` wildcard (`localhost,*.myapp.test`) |
| `REVERB_APP_PING_INTERVAL` | `60` | silent seconds before server ping |
| `REVERB_APP_ACTIVITY_TIMEOUT` | `30` | client ping interval |
| `REVERB_APP_MAX_MESSAGE_SIZE` | `10000` | bytes |
| `REVERB_APP_MAX_CONNECTIONS` | no limit | |
| `REVERB_APP_MAX_CHANNELS_PER_CONNECTION` | `1000` | |
| `REVERB_APP_ACCEPT_CLIENT_EVENTS_FROM` | `members` | `members` / `all` / `none` |
| `REVERB_APP_RATE_LIMITING_ENABLED` | off | + `REVERB_APP_RATE_LIMIT_MAX_ATTEMPTS` (60), `_DECAY_SECONDS` (60), `_TERMINATE` (false) |

- Local TLS: `mkcert -install && mkcert localhost` → `REVERB_SERVER_TLS_CERT=localhost.pem`, `REVERB_SERVER_TLS_KEY=localhost-key.pem`. With a cert set, the port accepts only TLS.
- Allowed-origins entries are hostnames (no scheme/port); `*.myapp.test` rejects `myapp.test` and missing `Origin`.

### Multiple apps on one Reverb
```go
func configure(cfg *config.Config, env *config.Env) {
	admin := config.NewReverbApp(env.Require("ADMIN_REVERB_APP_ID"), env.Require("ADMIN_REVERB_APP_KEY"), env.Require("ADMIN_REVERB_APP_SECRET"))
	admin.AllowedOrigins = []string{"admin.myapp.test"}
	admin.ClientEvents = config.ClientEventsFromNone
	cfg.Reverb.Apps = append(cfg.Reverb.Apps, admin)
}
```

### Running
```shell
laravel reverb:start [--host=127.0.0.1] [--port=9000] [--path=/reverb] [--debug]
```
- Broadcasts go through the queue by default → also run the web server + queue worker (`laravel dev` starts server, worker, Vite).
- `--debug` prints connections, subscriptions, whispers, published events with recipient counts, protocol errors.
- Middleware: app middleware does NOT run in front of Reverb. Add via `m.Reverb.Append(web.MiddlewareFunc(ensureProxied))` in the `Middleware` callback; runs on WebSocket upgrade (`/app/{key}`), publish API (`/apps`), `/up` — once per connection, not per message. No session/user there; `config.From(r)` and services work.

> **Gotcha:** `reverb:start` is single-process, in-memory, non-scalable — not for production.

Full doc: docs/05-digging-deeper/14-websockets.md

## Workflows

Package `go.laravel.com/workflow` (tests: `go.laravel.com/workflowtest`). Durable multi-step processes (days/weeks) written as one Go method. Each advance is a queued job: the worker calls `Handle` **from the top**, replays recorded step results, and runs the first unrecorded step. Sleeps/waits/backoffs suspend the run (no worker held).

```go
type OnboardUser struct {
	UserID int64 `json:"user_id"`
}

func (o OnboardUser) Handle(run *workflow.Run) error {          // or (T, error) → run output
	if err := run.Do("send welcome email", o.sendWelcomeEmail); err != nil {
		return err
	}
	if err := run.Sleep(3 * 24 * time.Hour); err != nil {
		return err
	}
	projects, err := run.Step("count projects", o.countProjects) // func(ctx) (T, error)
	if err != nil || projects > 0 {
		return err
	}
	return run.Do("send tips", o.sendTips)                      // func(ctx) error
}
```

### Setup
- Needs a queue worker on a connection that can delay jobs (`database`, `redis`, `sqs`) — not SQS FIFO; on `sync` a run stops at its first sleep.
```go
// workflows/workflows.go
var All = []any{OnboardUser{}, ApproveExpense{}}
// bootstrap/app.go
return laravel.Options{Jobs: jobs.All, Workflows: workflows.All}
// migration
func createWorkflowTables(ctx context.Context) error { return workflow.CreateTables(ctx) }
```
- Tables: `workflow_runs`, `workflow_steps`, `workflow_waits`, `workflow_resumes`, `workflow_attributes`. Env: `DB_WORKFLOW_CONNECTION`, `WORKFLOW_STORE` (default `database`; tests use `memory` — never in prod). Custom: `app.WorkflowStore("dynamodb", dynamo.NewStore(...))`.
- Fields are JSON-encoded input (use `json` tags, plain data/IDs). Reach services/DB through the step's `ctx`.
- Optional methods: `WorkflowName() string` (stable name; default `app/workflows.Checkout`), `WorkflowOptions() workflow.Options{Queue: "workflows"}`, `Failed(ctx context.Context, err error) error`.

### Starting runs
```go
id, err := workflow.Start(r, workflows.OnboardUser{UserID: user.ID}) // returns workflow.RunID
workflow.OnConnection("redis").OnQueue("workflows").Delay(time.Hour).Start(r, w) // fixed for run's life
workflow.DelayUntil(team.TrialEndsAt).Start(r, w)
started, err := workflow.StartOnce(r, fmt.Sprintf("expenses.%d", id), w) // started.Outcome: StartedNew | StartedExisting | StartedOnCommit; started.ID
workflow.Attribute("tenant", "acme").Attribute("plan", "pro").Start(r, w); run.SetAttribute("phase", "shipping")
workflow.PurgeWhenFinished().Start(r, w)     // delete input/outputs on finish (purged failed runs can't retry)
workflow.ClaimToken(workflows.ChargedFor(order.ID)).Start(r, w) // own token from start (early resumes); *workflow.TokenOwnedError if taken
```
- Inside `db.Transaction` starts wait for commit. Context values (e.g. tenant) restored on every advance. `StartOnce` key released when run completes/fails/cancels.

### Steps
- Each step's value round-trips through JSON (even the first time) — return JSON-safe types. **Step names must be unique per run** (index them in loops: `fmt.Sprintf("send reminder %d", day)`).
- Defaults: 3 tries, backoff 10s then 1m; panic = failed try.
```go
run.Step("charge card", c.chargeCard, workflow.Tries(5),
	workflow.Backoff(10*time.Second, time.Minute, 10*time.Minute), workflow.Timeout(30*time.Second))
return workflow.RetryAfter(wait, errors.New("the CRM is busy")) // or workflow.RetryAt(t, err); still counts as a try
if wait, ok := res.RetryAfter(ctx); ok { ... }                   // httpclient response: 429/503 Retry-After
return Receipt{}, workflow.Fatal(err)                            // fail step now → *workflow.StepFailedError
workflow.CurrentStep(ctx).Key    // stable runID+step name → idempotency key; .Number = try number
projects := run.Go("count projects", o.countProjects); p, err := projects.Wait() // parallel steps
```
- A failed step returns the same `*workflow.StepFailedError` on every advance → write compensation in plain Go (e.g. `run.Do("cancel flight", ...)` after "book hotel" fails).
> **Gotcha:** A crash after a step's work but before save re-runs the step — make steps idempotent (use `CurrentStep(ctx).Key`).

### Rules for `Handle` (deterministic replay)
- All I/O inside steps; branch only on fields and step/sleep/wait results; read time/randomness inside steps (`run.ID()`, `run.StartedAt()` are safe anywhere).
- Unique step/sleep names; wait for each token once; goroutines only via `run.Go`, and `Wait` every task before sleeping or calling `run.NewToken`.
- Suspending ops never return; **deferred funcs in `Handle` still run each advance** — don't defer one-time side effects.
- Deploying changes with runs in flight: adding/removing steps is safe; renaming a step re-runs it; changing a step's return type fails the run unless saved JSON still decodes; big rewrites → new workflow type.

### Sleeping & waiting
```go
run.Sleep(3 * 24 * time.Hour); run.Sleep(time.Hour, workflow.Named("trial grace period")); run.SleepUntil(t)

func DecisionFor(expenseID int64) workflow.Token[Decision] { // typed token shared by both sides
	return workflow.Token[Decision](fmt.Sprintf("expenses.%d.decision", expenseID))
}
decision, err := run.WaitFor(DecisionFor(a.ExpenseID))
decision, decided, err := run.WaitWithin(token, 3*24*time.Hour) // decided=false on timeout
tok := run.NewToken[Decision]()

resumed, err := workflow.Resume(r, workflows.DecisionFor(id), workflows.Approved)
// resumed: workflow.ResumeDelivered | ResumeNotFound (nothing stored) | ResumeOnCommit
run, found, err := workflow.WaitingFor(r, token)
```
- One unfinished run owns a token at a time (second waiter fails). Include record IDs (and `run.ID()` if a page must target that exact run).
> **Gotcha:** Tokens are identifiers, not secrets — protect resume routes with policies or signed URLs. Webhooks arriving before the wait get `ResumeNotFound` → use `ClaimToken` or reply non-2xx so the provider retries.

### Resume / webhook URLs & inboxes
```go
approve, err := workflow.ResumeURL(ctx, token, Approved, workflow.Expires(3*24*time.Hour)) // build inside a step
// GET/POST → 202, 404 if no owner, HEAD resumes nothing, bad signature → 403
callback, err := workflow.WebhookURL(ctx, token) // POST JSON body becomes the value (non-JSON → 400)
workflow.ResumeURL(ctx, token, Approved, workflow.Through("expenses.decided", "expense", a.ExpenseID))
resume, err := workflow.Accept[workflows.Decision](r) // in that route; resume.Value, resume.Outcome

votes := run.Inbox(VotesFor(a.ExpenseID))
vote, ok, err := votes.NextWithin(5 * 24 * time.Hour) // or votes.Next(); values in arrival order
```
- Signed links can be opened by anyone (incl. email link scanners) — put sensitive routes behind `Authenticate`. Inbox URLs add a value per click (count distinct voters). Max 1,000 inbox reads per run.

### Inspecting, cancelling, retrying
```go
info, found, err := workflow.Find(r, workflow.RunID(r.PathValue("run"))) // RunInfo: Status, Steps, Output, Error, Attributes, WaitingFor(), Purged
runs, err := workflow.Runs(r, workflow.Filter{Workflow: "orders.checkout", Status: workflow.Failed,
	Attributes: map[string]string{"tenant": "acme"}, Limit: 10}) // default limit 50; []RunSummary
cancelled, err := workflow.Cancel(ctx, id, "the customer closed their account")
retried, err := workflow.Retry(r, id) // reuses completed steps
// store on model: OnboardingRunID *workflow.RunID `db:"onboarding_run_id"` (uuid / 36-char column)
```
```shell
laravel workflow:list [--status failed] [--name orders.checkout] [--attribute tenant=acme] [--json]
laravel workflow:show ID [--json]
laravel workflow:retry ID
laravel workflow:cancel ID | --attribute tenant=acme --reason "..." [--limit 50] [--force]
laravel workflow:recover       # schedule EveryFiveMinutes — re-queues stranded runs
laravel workflow:prune [--hours 72]  # default >24h finished; schedule Daily
```
- Events: `workflow.RunCompleted`, `workflow.RunFailed` (`e.RunID`, `e.Err`; after `Failed` method), `workflow.RunCancelled` (`Reason`). Tracing spans `workflow <name>` / `step <name>`.

### Custom store
- Implement `workflow.Store` (`Create`, `Claim`, `Record`, `Wait`, `StopWaiting`, `Resume`, `Waiting`, `SetAttributes`, `Renew`, `Release`, `Find`, `Entries`, `List`, `Cancel`, `Retry`, `Overdue`, `Prune`). Lease-guarded writes must return `workflow.ErrLeaseLost` without mutating if the lease is gone. Verify with `workflowtest.StoreContract(t, t.Context(), store)`.

### Testing
- Tests default to `memory` store + `sync` queue.
```go
started := workflowtest.New(client) // fake starts; workflowtest.Only/Except
started.AssertStarted[workflows.OnboardUser]()
started.AssertStarted(func(w workflows.OnboardUser) bool { return w.UserID == 1 })
// AssertStartedTimes, AssertNotStarted, AssertNothingStarted

run := workflowtest.Start(client, workflows.OnboardUser{UserID: user.ID},
	workflowtest.WithStep("charge card", workflows.Receipt{ChargeID: "ch_1"}), // replace step output (0 tries)
	workflowtest.ClaimToken(tok))
run.AssertSleeping()
client.Travel(3 * 24 * time.Hour)
run.Advance().AssertCompleted()
run.AssertWaitingFor(token)
run.Resume(token, workflows.Approved).AssertStepRan("pay out").AssertCompleted()
// AssertCompletedWith, AssertFailed, AssertFailedWith, AssertCancelled, AssertRetrying, AssertStepNotRan, AssertStepTries
```

Full doc: docs/05-digging-deeper/15-workflows.md
