# Database

Covers connecting to PostgreSQL/MySQL/MariaDB/SQLite, raw SQL (`db` package), the query builder (`db.Table`), pagination, the schema builder, migrations, seeders, and Redis. Read this before writing any SQL, schema/migration, seeder, paginated endpoint, or Redis code in a Laravel for Go app. Model-level APIs (`model.Query`, relationships, factories, search) live in `models.md`.

Core imports: `go.laravel.com/db`, `go.laravel.com/schema`, `go.laravel.com/pagination`, `go.laravel.com/redis`, `go.laravel.com/config`, drivers `go.laravel.com/db/postgres|mysql|sqlite`.

Universal rule: every query function takes a `context.Context` first. In a handler pass the request `r` (it is a context); elsewhere pass the `ctx` you received. The context carries the app, the connection, and any open transaction.

---

## Database (connections, raw SQL, transactions)

### Configuration

```ini
DATABASE_URL=postgres://postgres@127.0.0.1/laravel   # default for new apps
DATABASE_URL=sqlite:storage/database.sqlite          # relative to base path; sqlite:///abs/path for absolute
DB_CONNECTION=sqlite         # make a named connection the default (ignored by tests)
DB_MAX_CONNECTIONS=25        # default pool size is 10
DB_TIME_PRECISION=0          # 0..6 fractional-second digits, default 6 (microseconds)
DB_READ_HOSTS=replica-1.internal,replica-2.internal:5433
DB_WRITE_URL=postgres://app:secret@writer.db.internal/app
DB_STICKY=false              # default: reads after a write go to primary
LOG_LEVEL=debug              # logs every query (SQL + duration, no bound values)
```

- Driver is chosen by URL scheme: `postgres://`, `mysql://`, `mariadb://`, `sqlite:`. Use `mariadb://` for MariaDB (not `mysql://`) so the builder writes MariaDB-compatible SQL.
- Drivers must be listed in `bootstrap/app.go`; an unhandled scheme makes the app stop at startup naming the missing driver.

```go
import (
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
)

func Options() laravel.Options {
	return laravel.Options{
		Drivers: []db.Driver{postgres.Driver}, // mysql.Driver (MySQL+MariaDB), sqlite.Driver
	}
}
```

- SQLite driver is pure Go (no cgo). Laravel creates the file on first use if its directory exists, and turns on foreign keys.
- Driver options go in the URL query: Postgres uses `psql` params (`sslmode`, `connect_timeout`); MySQL uses go-sql-driver params (`tls`, `timeout`). Percent-encode passwords (`p@ss` -> `p%40ss`).
- Connections open lazily on first query; an unreachable DB doesn't block startup.

Named connections, init statements, time precision, short-lived passwords (in the `configure` func of `bootstrap/app.go`):

```go
import "go.laravel.com/config"

func configure(cfg *config.Config, env *config.Env) {
	cfg.Database.Connections = map[string]config.Connection{
		"reporting": {URL: env.String("REPORTING_DATABASE_URL"), MaxConnections: 20},
		"legacy":    {URL: env.String("LEGACY_DATABASE_URL"), TimePrecision: time.Second},
	}
	cfg.Database.Init = []string{"set search_path to app, public"} // per new pooled conn; also config.Connection.Init

	cfg.Database.Password = func(ctx context.Context, req config.PasswordRequest) (string, error) {
		return fetchPassword(ctx, req.Host, req.Port, req.Username) // RDS IAM token, secrets manager...
	}
}
```

- `config.Connection` fields seen in docs: `URL`, `MaxConnections`, `TimePrecision`, `Init`, `Password`, `WriteURL`, `ReadHosts`, `Sticky` (`config.NeverSticky`).
- Empty URL on a named connection -> every query on it errors.
- `Password` callback runs only when a physical connection opens; errors wrap as `db.ErrPassword`. Each writer/replica host gets its own `config.PasswordRequest`. SQLite rejects a `Password` callback. For MySQL IAM: `?tls=true&allowCleartextPasswords=true`.
- Time: Laravel truncates `time.Time` to the connection precision before writing (never rounds into the future). Column `.Precision(n)` must be >= connection precision. Changing `DB_TIME_PRECISION` later needs a migration with `.Precision(n).Change()`.

### Running queries

```go
user, err := db.SelectOne[userSummary](r, "select id, name from users where id = ?", id) // *db.NotFoundError -> 404
users, err := db.Select[models.User](ctx, "select * from users where email_verified_at is not null") // empty slice if none
emails, err := db.Select[string](ctx, "select email from users where name like ?", "T%")
count, err := db.SelectOne[int64](ctx, "select count(*) from users")

res, err := db.Exec(ctx, "update users set votes = 100 where name = ?", "Taylor") // sql.Result
n, err := res.RowsAffected()

_, err = db.Unprepared(ctx, `create table a (...); create index ...;`) // multi-statement, NO binding
err = db.SelectSets(ctx, []any{&users, &orders}, "call customer_summary(?)", 42) // MySQL/MariaDB multi result sets
```

- Always `?` placeholders (Postgres rewrites to `$1,$2` - that's what errors/logs show).
- `db.SelectInto` / `db.SelectOneInto` take a pointer destination.
- WARNING: never interpolate user input into `db.Unprepared`.

Binding: string, numbers, bool, `time.Time`, `[]byte`, pointers (nil pointer -> `NULL`).

```go
users, err := db.Select[models.User](ctx, "select * from users where role in (?)", db.In(roles))
res, err := db.Exec(ctx, "insert into users (name, email) values ?", db.Rows(users, "name", "email"))
```

- `db.In` with an empty slice returns an error without running (`in ()` is invalid) - check first. A slice without `db.In` binds as one value (drivers refuse).
- `db.Rows(items, cols...)`: items are structs or `db.Values`; put its `?` directly after `values` with no parentheses. Param limits: 65,535 (Postgres/MySQL), 32,766 (SQLite) - chunk big slices.

### Mapping rows to structs

- Field -> snake_case column (`CreatedAt`->`created_at`, `UserID`->`user_id`). `db:"col"` renames, `db:"-"` skips. Nullable columns need pointer fields.
- Gotcha: `GitHubLogin` maps to `git_hub_login` - tag it. `db` and `json` tags are separate; JSON responses need both.
- Extra columns are ignored; `NULL` into non-pointer is an error. For model / query-builder `select *` reads, a field with no column is an error (`db: subscribers has no column git_hub_login for Subscriber.GitHubLogin`).
- Embedded structs (e.g. a shared `Timestamps` struct) map as if declared inline.

```go
type Subscriber struct {
	ID          int64      `json:"id"`
	Email       string     `json:"email" db:"email_address"`
	Nickname    *string    `json:"nickname"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	Unread      int        `json:"unread" db:"-"`
}
```

### Inserted IDs

```go
id, err := db.SelectOne[int64](ctx, "insert into users (name) values (?) returning id", "Taylor") // PG, SQLite, MariaDB
res, err := db.Exec(ctx, "insert into users (name) values (?)", "Taylor"); id, err := res.LastInsertId() // MySQL/MariaDB/SQLite
```

MySQL has no `returning`. Query builder `InsertGetID` works everywhere; `InsertReturning`/`UpdateReturning`/`DeleteReturning` (PG, SQLite; MariaDB for insert/delete).

### Special types

```go
type User struct {
	Roles       db.JSON[[]string]     `json:"roles"`
	Preferences *db.JSON[Preferences] `json:"preferences"` // pointer = nullable
}
p := db.NewJSON(Preferences{Theme: "dark"}) // value lives in .V ; JSON-encodes as the inner value
theme := user.Preferences.V.Theme
```

- Custom types: implement `driver.Valuer` (`Value() (driver.Value, error)`) + `sql.Scanner` (`Scan(src any) error`); `Scan` must accept both `string` and `[]byte`.
- Enums: `type Status string` with constants binds/scans as string, no methods needed.
- `uuid.UUID` (std lib `uuid`, e.g. `uuid.NewV7()`) and `netip.Addr` are stored as text on all DBs. Any type with `MarshalText`/`UnmarshalText` also stores as text.
- `date.Date` (`go.laravel.com/date`) for calendar dates; `time.Time` for moments. All `time.Time` written and read in UTC. Use `date.Now(ctx)` for "now".
- Money: `numeric.Decimal` (`go.laravel.com/numeric`): `numeric.MustParse("4.99")`, `numeric.Parse`, `.Add/.Sub/.Mul` exact, `.Div/.Round` round half away from zero; compare with `Cmp`/`Equal`, never `==`. JSON-encodes as a string. SQLite stores decimal fractions as floats (~15 digits) - use text column for high precision there.

### Streaming

```go
for s, err := range db.Cursor[Subscriber](ctx, "select * from subscribers order by id") {
	if err != nil { return err }
}
```

Cursor holds a pool connection until the loop ends; keep slow work out. To update while iterating use builder `LazyByID`.

### Errors

- Failed query -> `*db.QueryError` (`web.Fail` -> 500; message has SQL but not bound values).
- `db.IsNotFound(err)` matches `*db.NotFoundError` and `sql.ErrNoRows`. `db.IsUniqueViolation(err)`.
- `db.FailureOf(err)` returns: `db.UniqueViolation`, `db.ForeignKeyViolation`, `db.CheckViolation`, `db.Deadlock`, `db.LockTimeout`, `db.ConnectionFailure`, `db.MissingDatabase`, `db.LostConnection`, `db.InvalidValue`.

```go
_, err = db.Exec(r, "insert into subscribers (email_address) values (?)", form.Email)
if db.IsUniqueViolation(err) {
	return web.Invalid("email", "That email address is already subscribed.")
}
```

### Transactions

```go
err := db.Transaction(ctx, func(ctx context.Context) error { // commit on nil, rollback on error/panic
	_, err := db.Exec(ctx, "update accounts set balance = balance - ? where id = ?", amount, from)
	return err
})
order, err := db.TransactionValue(r, func(ctx context.Context) (models.Order, error) { return createOrder(ctx, form) })
err = db.TransactionWithAttempts(ctx, 3, fn) // retries on deadlock / lock timeout only
// also db.TransactionValueWithAttempts
```

- Use the inner `ctx`! Everything run with it joins: raw SQL, builder, model writes + hooks, factories, `Unique`/`Exists` validation rules, DB cache store on same DB.
- Nested `db.Transaction` = savepoint (inner failure rolls back only inner).
- `db.InTransaction(ctx)` reports whether in a tx. Error returned unchanged (`*db.NotFoundError` still 404s).
- Gotchas:
  - Goroutine querying after tx returns -> `db.ErrTransactionEnded`; use `db.Outside(ctx)` for work that must escape the tx or survive rollback (on SQLite such writes wait for the tx lock).
  - Query inside a `db.Cursor` loop in a tx -> `db.ErrCursorOpen`; `Select` first.
  - MySQL/MariaDB implicitly commit on DDL - keep schema changes out of transactions.
  - Goroutines inside a tx must use `db.Concurrent(ctx)`; otherwise `db.ErrSavepointOpen` while another goroutine's nested tx is open. Inside a nested tx, use the inner func's ctx (outer ctx -> same error). `task.Run` etc. give each func a `db.Concurrent` ctx for you.

```go
return db.AfterCommit(ctx, func(ctx context.Context) error { return store.SendReceipt(ctx, email, total) })
```

`AfterCommit`: runs immediately if no tx; discarded on rollback; waits for outermost commit. Failure is reported as `*db.AfterCommitError` and `Transaction` returns nil; later held funcs skip. In-memory only - use queued jobs for durability (jobs/events dispatched with a tx ctx wait for commit automatically).

Observe outcome: `observer, ok := db.ObserveTransaction(ctx)` (`(nil,false)` outside tx) -> `observer.Wait(ctx)` returns `db.TransactionCommitted | db.TransactionRolledBack | db.TransactionUnknown`; also `observer.Outcome()`, `observer.Done()`. Wait from `laravel.Background(db.Outside(ctx), ...)`; never inside the observed tx.

Manual:

```go
tx, err := db.From(ctx).Begin(ctx)
if err != nil { return err }
defer tx.Rollback(ctx)            // no-op after commit
_, err = tx.Exec(ctx, "insert ...")
sp, err := tx.Begin(ctx)          // savepoint
_ = sp.Rollback(ctx)
return tx.Commit(ctx)
```

Builder/models join only with `tx.Context(ctx)`. `tx.Observe()` for an observer.

### Multiple databases

```go
reporting := db.Connection(r, "reporting")   // panics on unknown name
totals, err := db.Select[regionTotal](reporting, "select region, sum(total) as total from sales group by region")

if db.From(ctx).Dialect() == db.Postgres { query = "... ilike ?" } // db.Postgres, db.MySQL, db.MariaDB, db.SQLite

conn, err := db.Open(db.Config{URL: customer.DatabaseURL, MaxConnections: 5}, postgres.Driver)
ctx = conn.Context(ctx)   // reuse *db.DB (it's a pool); Close() when done; db.Config also has Listener
```

Open per-tenant DBs once and cache them (e.g. a map behind a mutex in a service), not per request. Raw SQL is never translated between engines.

### Read/write replicas

- Selects outside a tx go to a random replica unless `LockForUpdate`/`SharedLock`. Writes and all tx queries -> primary (`DB_WRITE_URL` if set else `DATABASE_URL`).
- Replica entries may be host-only (inherit creds/db/options from `DATABASE_URL`) or full URLs; all must use same driver. Named conns: `WriteURL`, `ReadHosts`.
- Sticky: after a write, later reads in the same request/job/command use primary. `db.Writer(r)` forces one query to primary; `db.ReadFromWriter(r)` for rest of request.
- Cross-request: `m.Web.Append(middleware.PreventStaleDatabaseReads{})` (`go.laravel.com/middleware`) - 2s window per session after a write on default connection; `{Window: 5 * time.Second}`. Must run after session starts, on both writing and reading routes.

### Listening / database/sql / testing

```go
QueryListener: func(ctx context.Context, q db.ExecutedQuery) { // in laravel.Options
	if q.Duration > 500*time.Millisecond { slog.WarnContext(ctx, "slow query", "sql", q.SQL, "connection", q.Connection) }
},
```

`ExecutedQuery` fields: `SQL`, `Duration`, `Dialect`, `Connection`. Runs after every successful query (incl. begin/commit/savepoints), synchronously - keep it fast.

- `db.From(ctx)` returns `*db.DB` with `ExecContext/QueryContext/QueryRowContext/PrepareContext` (e.g. for sqlc: `queries.New(db.From(r))`); inside a tx it is the tx. Uses driver-native placeholders (`$1` on PG). Missing row is `sql.ErrNoRows` (not 404) - return `web.Abort(http.StatusNotFound)` yourself.
- `.Pool()` returns underlying `*sql.DB`: skips listeners, never joins a tx.
- Tests: `laraveltest.RefreshDatabase` in `tests/tests.go` - per-test DB like `laravel_test_1`, migrated, test wrapped in a rolled-back tx; use `client.Context()`. Tests ignore `DB_CONNECTION`; run against another DB with `DATABASE_URL=mysql://root@127.0.0.1/laravel go test ./...`.

Full doc: docs/06-database/01-database.md

---

## Query Builder

`db.Table("posts")` returns an immutable `*db.Query`; each clause returns a new query (safe to store/reuse). Nothing runs until a method taking `ctx`. Row type goes in brackets on the terminal method. Model queries share these clauses.

```go
posts, err := db.Table("posts").
	WhereGt("votes", 100).
	WhereNotNull("published_at").
	OrderByDesc("votes").
	Limit(10).
	Get[Post](r)
```

### Retrieving

| Method | Returns |
| --- | --- |
| `Get[T](ctx)` | `[]T` |
| `First[T](ctx)` | `T`; none -> `*db.NotFoundError` |
| `Find[T](ctx, id)` | row by `id`; none -> `*db.NotFoundError` |
| `Sole[T](ctx)` | only row; none -> NotFound, several -> `*db.MultipleRowsError` |
| `Value[V](ctx, column)` | one column of first row |
| `Pluck[V](ctx, column)` | `[]V` |
| `Exists(ctx)` | bool |

Pointer-destination variants: `GetInto`, `FirstInto`, `FindInto`, `SoleInto`. Nullable: `Value[*string]`.
Gotcha: pass `Find` an int from `r.PathInt`, not `r.PathValue` string - Postgres rejects text like `hello` for int -> 500 instead of 404.

Aggregates: `Count(ctx)`, `CountDistinct(ctx, col)` -> `int`; `Sum[T]`, `Avg[T]`, `Min[T]`, `Max[T]` `(ctx, col)`. `Sum` returns 0 on no rows but `Avg/Min/Max` read NULL -> use pointer type (`Max[*int64]`). Sum decimals into `numeric.Decimal`.

Chunking/streaming (Go iterators):

```go
for users, err := range q.ChunkByID[User](ctx, 100, "id") { ... }   // safe to update/delete rows in loop
for user, err := range db.Table("users").LazyByIDDesc[User](ctx, 500, "id") { ... }
```

Also `ChunkByIDDesc`, `LazyByID`. `Chunk(ctx, size)` uses limit/offset (needs `OrderBy`, don't change matching rows). `Cursor` streams one query holding the connection (in a tx, inner queries fail with `db.ErrCursorOpen`).

### Select

`Select("id", "users.name as author")` (additive), `Distinct()`, `SelectRaw("sum(total) as lifetime_total")`, `SelectSub(subq, "posts_count")`. Names are quoted, so `Select("count(*)")` reads a column literally named that. WARNING: allowlist user-supplied column names.

### Conditions

`Where(col, op, val)`, `WhereEq/Ne/Lt/Le/Gt/Ge(col, val)` + `OrWhere...` variants. Allowed ops: `= <> != < <= > >= like "not like"`; anything else fails at run time. Values are always bound.

- `WhereColumn("updated_at", ">", "created_at")` compares columns.
- `WhereLike(col, pattern, caseSensitive bool)`, `WhereNotLike`, `OrWhereLike`, `OrWhereNotLike` - portable (`like` is case-insensitive on MySQL/SQLite but not PG).
- `WhereContains(col, text)` - case-insensitive substring, treats `%`/`_` literally (search boxes).
- `WhereNull`, `WhereNotNull`; `Where("x", "=", nil)` -> `is null`.
- `WhereDistinctFrom(col, v)` (includes NULLs unlike `<>`), `WhereNotDistinctFrom` (NULL = NULL).
- `WhereRaw("email ~* ?", pattern)`, `OrWhereRaw`.
- Grouping: `and` binds before `or`. Use `WhereGroup(func(q *db.Query) *db.Query { return q.WhereEq("featured", true).OrWhereGe("votes", 50) })`, `OrWhereGroup`. Put `OrWhere` inside a group when other conditions exist.
- Lists: `WhereIn(col, slice|subquery)`, `WhereNotIn` (empty slice: In matches none, NotIn matches all), `WhereBetween(col, a, b)` inclusive.
- Subqueries: build with `db.Table` without running. `WhereIn("user_id", following)`, `WhereEq("total", largestSubq)`, `WhereSub(subq, "=", "Pro")`, `WhereExists(subq)`, `WhereNotExists`, `OrderBySub`, `OrderBySubDesc`. Correlate with `WhereColumn("plans.id", "=", "users.plan_id")`.
- JSON: `->` paths and `[n]`: `WhereEq("options->languages[0]", "en")`. Compare with the JSON type (SQLite: `"3"` won't match `3`). `WhereJSONContains(col, v|[]v)`, `WhereJSONDoesntContain`, `WhereJSONContainsKey`, `WhereJSONDoesntContainKey`, `WhereJSONLength(col, op, n)`. Select a path with alias: `Select("name", "options->language as language")`.
- Dates: `WhereDate/WhereTime(col, op, string|time.Time)`, `WhereYear/WhereMonth/WhereDay(col, op, n)` - wrap column in a function (no index use; prefer `WhereBetween` on big tables). `WherePast`, `WhereFuture`, `WhereNowOrPast`, `WhereNowOrFuture`, `WhereToday`, `WhereBeforeToday`, `WhereAfterToday`, `WhereTodayOrBefore`, `WhereTodayOrAfter` - UTC clock from ctx; NULLs never match. For user timezone use a `date.TodayIn(ctx, loc)` range.
- Full-text (PG, MySQL, MariaDB; needs `table.FullText(cols...)` index on exactly those cols):

```go
search := db.FullText{Columns: []string{"title", "body"}, Terms: params.Q} // Mode, Language ("english" default)
posts, err := db.Table("posts").WhereFullText(search).OrderByRelevance(search).Limit(10).Get[Post](r)
```

Modes: `db.NaturalLanguage` (default), `db.WebSearch` (PG), `db.Phrase` (PG), `db.Boolean` (MySQL/MariaDB), `db.Expanded` (MySQL/MariaDB). Wrong-DB mode fails. WARNING: `db.Boolean` errors on input like `C++` / emails - only for app-written terms. MySQL/MariaDB can't search uncommitted rows (tests!) - seed with `laraveltest.SeedOnce`.
- Vectors (PG+pgvector, MariaDB 11.7+): store `db.Vector(embedding)` (a `[]float32`); `WhereVectorSimilarTo(col, embedding, minSimilarity)` (0..1, orders closest first); `OrderByVectorDistance(col, vec)` + `Limit`. Dimensions must match column.

### Ordering, grouping, limits

`OrderBy`, `OrderByDesc`, `Latest()`/`Oldest()` (default `created_at`, or pass column), `InOrderOf("status", "escalated", "open")`, `InRandomOrder()`, `Reorder()`, `OrderByRaw`, `OrderByDirection(col, dir)` with `dir, err := db.ParseDirection(s)` (bad input -> 400). `GroupBy`, `Having("count(*)", ">", 10)` (repeat the expression, PG disallows aliases), `OrHaving`, `HavingRaw`. `Limit`, `Offset`, `ForPage(page, perPage)`, `LimitPer("post_id")` (limit per group), `WithoutLimit()`. Sort by non-NULL columns.

### Conditional, scopes, joins, unions, raw

```go
q.WhereContainsIf(filters.Title != "", "title", filters.Title).
  WhereEqIf(filters.Votes.Present, "votes", filters.Votes.Value) // validation.Sometimes[int]
db.Table("posts").Scope(published)          // func(q *db.Query) *db.Query
db.Table("orders as o").Join("users as u", "u.id", "=", "o.user_id").LeftJoin("refunds as r", "r.order_id", "=", "o.id")
q.LeftJoinOn("refunds as r", func(q *db.Query) *db.Query { return q.WhereColumn("r.order_id", "=", "o.id").WhereEq("r.status", "approved") })
db.Table("users").JoinSub(latest, "latest", "latest.user_id", "=", "users.id")
db.TableSub(totals, "totals").WhereGt("spent", 1000)
q.Union(other) / q.UnionAll(other)
db.Table("posts").WhereGt("votes", db.Raw("downvotes * ?", 2))
```

Also `RightJoin`, `JoinOn`, `RightJoinOn`, `CrossJoin`, `LeftJoinSub`. Left-joined columns -> pointer fields. Union: same column count; first query's order/limit apply. `When(...)` (models) for multiple conditional clauses. WARNING: raw SQL is verbatim - pass input only as `?` args; lists via `db.In`.

### Writes

The builder does NOT set `created_at`/`updated_at` - set them (e.g. `date.Now(r)`) or use `model.Create`.

```go
err := db.Table("users").Insert(ctx, db.Values{"name": "Taylor", "email": "taylor@example.com"})
err = db.Table("subscribers").Insert(ctx, rows...)               // []db.Values, same columns
id, err := db.Table("posts").InsertGetID(r, db.Values{...})        // MySQL: id must be auto-increment
n, err := db.Table("users").InsertOrIgnore(ctx, db.Values{...}, db.Values{...})
n, err = db.Table("archived_users").InsertUsing(ctx, []string{"user_id", "email"}, subq)
_, err = db.Table("flights").Upsert(ctx, []db.Values{...}, []string{"departure", "destination"}, []string{"price"}) // nil = update all non-unique cols
_, err = db.Table("page_views").UpsertSet(ctx, []db.Values{{"path": "/", "views": 1}}, []string{"path"},
	db.Values{"views": db.Raw("page_views.views + ?", db.Excluded("views"))})
_, err = db.Table("users").WhereEq("id", 1).Update(ctx, db.Values{"votes": db.Raw("votes + ?", 1), "options->theme": "dark"})
_, err = q.Increment(ctx, "votes", 5); _, err = q.Decrement(ctx, "balance", numeric.MustParse("25.00"))
err = db.Table("users").UpdateOrInsert(ctx, db.Values{"email": e}, db.Values{"name": "Taylor"}) // not atomic; prefer Upsert
_, err = db.Table("users").WhereLt("votes", 10).Delete(ctx)
err = db.Table("sessions").Truncate(ctx)   // fails on FK-referenced tables in PG/MySQL
```

- Chunk large inserts: `slices.Chunk(rows, 1000)`. Upsert key columns need a unique index.
- `Update` values may be `validation.Sometimes` (omitted when absent).
- Updates/deletes can't have joins/group/order/limit (error) - filter with `WhereIn("id", db.Table(...))`.

### Connections, locking, debugging

- `db.Connection(ctx, "reporting")`, `db.Writer(r)`; inside `db.Transaction` use its ctx.
- `LockForUpdate()`, `SharedLock()` (always on writer; no-op on SQLite), `SkipLocked()`, `NoWait()` (-> `db.LockTimeout`; MySQL 8.0+, MariaDB 10.6+; both imply for-update lock).
- `sql, args, err := q.ToSQL(ctx)` to inspect without running.

Full doc: docs/06-database/02-queries.md

---

## Pagination

`r.Page(perPage)` reads `?page=` (or the cursor); `Paginate` on builder (row type in brackets) or model query (no brackets). Always order the query.

```go
subscribers, err := db.Table("subscribers").OrderBy("email").Paginate[Subscriber](r, r.Page(15)) // *pagination.Paginator[Subscriber]
posts, err := model.Query[models.Post]().WhereNotNull("published_at").Latest("published_at").Paginate(r, r.Page(15))
s, err := db.Table("subscribers").OrderBy("id").SimplePaginate[Subscriber](r, r.Page(15)) // no count query
c, err := model.Query[models.Post]().Latest().Latest("id").CursorPaginate(r, r.Page(15))  // keyset
return web.JSON(posts)
```

- `Paginate` runs an extra count query; `SimplePaginate` skips it (prev/next only).
- `CursorPaginate`: no offset scans, no duplicate rows on inserts; order by a unique column combo (e.g. timestamp + id); no order -> pages by `id`; ordered columns can't be NULL; only prev/next links. Recommended for feeds/infinite scroll/large tables.
- Model paginate eager-loads `With` relations. `posts.Map(func(p models.Post) PostSummary {...})` transforms items, keeps links.

Methods (all paginators): `Items()`, `PerPage()`, `HasMorePages()`, `PreviousPageURL()`, `NextPageURL()` (`""` at ends), `Map(fn)`, `WithQueryString()`, `Appends(url.Values)`, `WithPath(path)`. Offset paginators: `CurrentPage()`, `URL(page)`. `Paginator`: `Total()`, `LastPage()`, `Links()`, `OnEachSide(n)`. `CursorPaginator`: `PreviousCursor()`, `NextCursor()`, `OnFirstPage()`.

- Gotcha: page URLs drop other query params by default -> `WithQueryString()` or `Appends(url.Values{"search": {q}})` (omits empty values). These return NEW paginators - return what they give back.
- Multiple lists on one page: `r.PageNamed("users", 15)` + `WithQueryString()` on each.
- Page from body: `page := r.Page(15); page.Number = search.Page` (cursor: `pagination.ParseCursor` -> `page.Cursor`).
- No request (command/test): `Paginate(ctx, pagination.Page{Number: 2, Size: 15})` (URLs start from `/` without `URL`).
- Manual: `pagination.New(items, total, page)`; `page.Size`, `page.Offset()`.

JSON: `current_page, data, first_page_url, from, last_page, last_page_url, links[{url,label,page,active}], next_page_url, path, per_page, prev_page_url, to, total`. Links: first 2, 3 each side, last 2, gaps `{url:null,label:"..."}`. Simple omits `last_page, last_page_url, links, total` and adds `current_page_url`. Cursor: `data, path, per_page, next_cursor, next_page_url, prev_cursor, prev_page_url`.

Views: `return web.View("posts.index", posts)` then `{{range .Items}}...{{end}}{{template "pagination::links" .}}` (numbered, Tailwind; nothing if one page) or `{{template "pagination::simple" .}}` (works with all kinds). Custom: range `.Links` with `.URL .Label .Page .Active`. Customize: `laravel vendor:publish pagination` -> `resources/views/vendor/pagination/link.html`. Gotcha: `resources/css/app.css` needs the `@source inline("flex items-center justify-between gap-1 rounded-md border ...")` line or links render unstyled.

Inertia: pass as prop; labels contain HTML entities (`&laquo; Previous`) -> render with `dangerouslySetInnerHTML`. Infinite scroll:

```go
"posts": inertia.Scroll(func(ctx context.Context) (any, error) {
	return model.Query[models.Post]().Latest("id").CursorPaginate(ctx, r.Page(15))
}),
```

Prefer a func over a pre-fetched paginator so other props' queries are skipped on scroll requests. Frontend `<InfiniteScroll data="posts">` (`manual`, `next`, `loading` props).

Full doc: docs/06-database/03-pagination.md

---

## Schema Builder

`go.laravel.com/schema`. Each function runs immediately and returns an error - check each one. In migrations `ctx` is the migration's transaction.

```go
return schema.Create(ctx, "posts", func(table *schema.Blueprint) {
	table.ID()
	table.ForeignID("user_id").Constrained().CascadeOnDelete()
	table.String("title")
	table.String("slug").Unique()
	table.Text("body").Nullable()
	table.Timestamp("published_at").Nullable()
	table.Timestamps()
	table.Index("user_id", "published_at")
})
schema.Alter(ctx, "users", func(table *schema.Blueprint) { table.Integer("votes").Default(0); table.RenameColumn("bio", "about"); table.DropColumn("legacy_flags") })
schema.Rename(ctx, "articles", "posts")   // doesn't rename indexes/FKs
schema.Drop(ctx, "t") / schema.DropIfExists(ctx, "t")
```

SQLite: Laravel rebuilds the table for changes it can't do in place (change/drop column, add FK).
Table options (Create): `Temporary()`, `Engine("InnoDB")`, `Charset`, `Collation`, `Comment` (also in Alter).

### Column types -> Go types

| Method | Go type |
| --- | --- |
| `ID()`, `Increments`/`BigIncrements`/`MediumIncrements`/`SmallIncrements`/`TinyIncrements`, `Integer`/`BigInteger`/`MediumInteger`/`SmallInteger`/`TinyInteger`, `ForeignID` | `int64` (or smaller int) |
| `Float`, `Double` | `float64` |
| `Decimal(name, total, places)` | `numeric.Decimal` |
| `Boolean` | `bool` |
| `Char`, `String` (255; `.Length(n)`), `TinyText`/`Text`/`MediumText`/`LongText`, `Enum(name, vals...)`, `Set(name, vals...)` (MySQL/MariaDB), `ULID`, `MACAddress` | `string` |
| `UUID`, `ForeignUUID` | `uuid.UUID` |
| `IPAddress` | `netip.Addr` |
| `JSON`, `JSONB` (PG only distinguishes) | `db.JSON[T]`, `string`, `[]byte` |
| `Date` | `date.Date` or `time.Time` |
| `DateTime` (wall clock, no TZ), `Timestamp` (UTC moment), `TimestampTZ`, `Timestamps()`, `TimestampsTZ()`, `SoftDeletes()` (`deleted_at`), `SoftDeletesTZ()` | `time.Time` |
| `Time`, `TimeTZ` | `string` |
| `Year` | `int64` |
| `Binary` | `[]byte` |
| `Vector(name, dims)` | `db.Vector` |

Also `ForeignULID`, `Geometry`, `Geography` (PG needs PostGIS), `Morphs`/`UUIDMorphs`/`ULIDMorphs` (+ `Nullable` forms; `{name}_type` + `{name}_id` + index), `RememberToken()`. `Timestamps()` columns are nullable. Nullable -> pointer field.

Modifiers (columns are NOT NULL by default): `.Nullable()`, `.Default(v)`, `.UseCurrent()`, `.UseCurrentOnUpdate()` (MySQL/MariaDB), `.StoredAs(expr)`, `.VirtualAs(expr)` (PG 18+), `.Unsigned()`, `.AutoIncrement()`, `.StartingValue(1000)`, `.Length(n)`, `.Precision(n)`, `.Comment(t)`, `.Charset`, `.Collation`, `.After(col)`, `.First()`, `.Invisible()`, `.Instant()`, `.Lock(schema.LockNone|schema.LockShared)`, `.Primary()`, `.Unique()`, `.Index()`, `.FullText()`, `.SpatialIndex()`. Group-after: `table.After("password", func(table *schema.Blueprint) {...})`.

- Defaults: string/number/bool literals or `db.Raw("(current_date)")` (MySQL requires parens for expressions). Model field tag `db:",default"` lets the DB default apply.
- Change: redefine + `.Change()`; replaces whole definition (re-add `.Nullable()` etc. or it becomes NOT NULL). PG cast: `table.Date("birthday").Change().Using("birthday::date")`.
- Drop helpers: `DropColumn(names...)` (drops its indexes too), `DropTimestamps`, `DropSoftDeletes`, `DropRememberToken`, `DropMorphs`.

### Indexes, FKs, checks

- `Primary/Unique/Index/FullText/SpatialIndex(cols...)`, `VectorIndex(col)`. Auto name `{table}_{columns}_{kind}` (e.g. `users_email_unique`); `.Name("...")`, `.Algorithm("gin")`, `.Language("simple")` (PG full-text), `.Online()` (PG concurrent build; needs `NoTransaction` migration).
- Drop by name: `DropUnique`, `DropIndex`, `DropFullText`, `DropSpatialIndex`, `DropVectorIndex`, `DropPrimary()`, `RenameIndex(old, new)`.
- FKs: `ForeignID("user_id").Constrained()` infers `users.id`. `References("users")` / `References("teams", "uuid")`, `Foreign("order_number").References("orders", "number")`. Gotcha: chain column modifiers (`.Nullable()`) BEFORE `Constrained`/`References` (they return the FK). Actions: `CascadeOnDelete/Update`, `RestrictOnDelete/Update`, `NullOnDelete/Update`, `NoActionOnDelete/Update`, `.Deferrable()`. Name `{table}_{columns}_foreign`; `DropForeign(name)`, `DropConstrainedForeignID(col)`.
- `schema.WithoutForeignKeyConstraints(ctx, func(ctx context.Context) error {...})` - use inner ctx; PG only defers `.Deferrable()` FKs; SQLite checks before commit.
- Checks: `table.Check("products_price_check", "price >= 0")` (no bound args), `table.DropCheck(name)`.
- Vectors: `schema.EnsureVectorExtension(ctx)` (installs pgvector; no-op on MariaDB), `table.Vector("embedding", 1536).Index()`. MariaDB: one vector index per table, column NOT NULL.
- Large tables: PG `.Online()`; MySQL/MariaDB `.Instant()` and `.Lock(schema.LockNone)` - statement fails rather than copy/lock.

Inspection: `HasTable`, `HasColumn`, `HasColumns`, `HasView`, `HasIndex(ctx, table, nameOrColumns...)`, `HasUnique`, `Tables`, `Views`, `Columns`, `Indexes`, `ForeignKeys`, `Types` (PG) - all `(ctx, ...)`.

Full doc: docs/06-database/04-schema.md

---

## Migrations

Forward-only Go functions `func(ctx context.Context) error` in `database/migrations`, registered in `All`, compiled into the binary. There is NO down/rollback.

```shell
laravel make:migration create_posts_table          # creates table w/ id + timestamps, appends to All
laravel make:migration add_slug_to_posts_table     # empty schema.Alter of posts (table after _to_/_from_/_in_)
laravel make:migration add_featured_flag --table=posts   # or --create=posts
laravel migrate                  # runs pending in NAME order
laravel migrate:status           # ran / pending / "pending, out of order" / "ran, not registered"
laravel migrate:fresh [--seed | --seeder=posts]   # drops EVERY table/view (and PG types, sequences...)
laravel migrate --database reporting
./app migrate --force            # production / deploy (binary, not `laravel`)
laravel schema:dump [--prune] [--database x] [--path p] [--without-migration-data]
```

```go
// database/migrations/migrations.go
var All = []db.Migration{
	{Name: "0001_01_01_000001_create_cache_table", Run: cache.CreateTables},
	{Name: "2026_11_10_120000_create_posts_table", Run: createPostsTable},
	{Name: "2026_11_10_160000_index_posts_slug", Run: indexPostsSlug, NoTransaction: true},
}
// bootstrap/app.go
return laravel.Options{Migrations: migrations.All, Schema: schema.Dumps}
```

- Each migration + its `migrations` row run in one transaction (ctx). PG/SQLite roll back cleanly; MySQL/MariaDB auto-commit DDL -> keep one table change per migration.
- Framework table helpers: `cache.CreateTables`, `feature.CreateTable`, `queue.CreateTables`, `session.CreateTable`, `workflow.CreateTables`.
- Never edit/rename a migration that ran in shared/prod (edited won't rerun; renamed runs again). Locally: edit + `migrate:fresh`.
- `NoTransaction: true`: ctx carries the pool; each statement commits; failure reruns whole migration -> make idempotent (`if exists`).
- Multi-DB SQL: `switch db.From(ctx).Dialect() { case db.Postgres, db.SQLite: ... case db.MySQL, db.MariaDB: ... }`.
- `migrate`/`migrate:fresh` offer to create a missing DB (PG/MySQL/MariaDB); `--force` creates without asking.
- Production prompt when `APP_ENV` is `production` or unset; no TTY without `--force` -> fails. Concurrent `migrate` is safe (DB lock). Laravel Cloud: put `./app migrate --force` in deploy commands.
- Duplicate names -> refuses to run. Files not in `All` -> `migrate:status` warns, not run. Each connection keeps its own `migrations` table.
- Packages: `app.Migrations(migrations.All...)` in `Register(app *laravel.Registrar)`.
- Squashing writes `database/schema/<connection>-schema.sql` (`default-schema.sql`); loaded when `migrations` table is empty, then newer migrations run. `--schema-path`, `--schema-only` on migrate. Rebuild binary after dumping (embedded via `schema.Dumps`). Requires `pg_dump/psql`, `mysqldump/mysql`, or `sqlite3` on the machine (incl. CI/prod). Different test DB driver -> define a `testing` connection, `DB_CONNECTION=testing` in `.env.testing`, dump with `--database=testing`.
- Tests: `laraveltest.RefreshDatabase` migrates and caches the test DB, rebuilding when code/schema changes.

Full doc: docs/06-database/05-migrations.md

---

## Seeding

```go
// database/seeders/seeders.go
var All = []laravel.Seeder{
	{Name: "users", Run: users},
	{Name: "roles", Run: roles, WithoutEvents: true},
	{Name: "posts", Run: posts},
}
func users(ctx context.Context) error {
	_, err := factories.User.Create(ctx, func(user *models.User) { user.Name = "Test User"; user.Email = "test@example.com" })
	return err
}
// bootstrap/app.go: laravel.Options{Seeders: seeders.All}
```

```shell
laravel db:seed            # all, in list order
laravel db:seed posts      # one by name
laravel db:seed --database reporting
./app db:seed roles --force   # production
laravel migrate:fresh --seed | --seeder posts
```

- Whole `db:seed` run = one transaction (rollback all on failure; MySQL/MariaDB DDL like TRUNCATE commits early). `ctx` reaches app (`config.From(ctx)`, `storage.From(ctx)`).
- `laravel.CallSeeder(ctx, "posts")` runs a dependency; each seeder runs at most once per run. Package seeders run before yours.
- Mute model events: `WithoutEvents: true` or `event.Muted(ctx)` (`go.laravel.com/event`); hooks still run. Pass `event.Muted(ctx)` to `CallSeeder` to mute callees.
- Big volumes: factory `InsertMany` instead of `CreateMany`. Use `Recycle(users, posts)` to reuse rows.
- Re-runnable seeders: `model.FirstOrCreate[models.User](ctx, db.Values{"email": ...}, db.Values{...})` (returns 3 values), `model.UpdateOrCreate`, `model.Upsert`, `InsertOrIgnore`. Rows the app needs to function belong in migrations.
- FK ordering pain: `schema.WithoutForeignKeyConstraints`.

Full doc: docs/06-database/06-seeding.md

---

## Redis

`go.laravel.com/redis` wraps a go-redis client per named connection (also Valkey).

| Connection | URL | DB |
| --- | --- | --- |
| `default` | `REDIS_URL` or `redis://127.0.0.1:6379` | `REDIS_DB` or 0 |
| `cache` | same | `REDIS_CACHE_DB` or 1 |

- Schemes: `redis://`, `rediss://` (TLS), `unix:///run/redis.sock`. A DB in the URL applies to both connections. Percent-encode passwords. Timeouts 5s connect / 5s read; override via query `?read_timeout=10s&pool_size=20`.
- WARNING: no key prefix (queue keys like `queues:{default}`) - separate prod/staging with `REDIS_DB`/`REDIS_CACHE_DB` or workers run each other's jobs.

```go
cfg.Redis.Connections["reports"] = config.RedisConnection{URL: env.String("REDIS_REPORTS_URL", "redis://reports.internal:6379"), DB: 2}
cfg.Redis.Connections["sessions"] = config.RedisConnection{Cluster: []string{"redis://10.0.0.1:6379", "redis://10.0.0.2:6379"}}
```

Cluster: DB must be 0; multi-key ops need same hash slot (`{user:42}:name`).

```go
views, err := redis.From(r).Incr(r, fmt.Sprintf("post:%d:views", id)).Result()
name, err := redis.From(r).Get(r, "user:42:name").Result()
if errors.Is(err, redis.Nil) { name = "Guest" }                 // missing key
err = redis.From(r).Set(r, key, data, 10*time.Minute).Err()      // 0 = no expiry
b, err := redis.From(r).Get(r, "avatar:42").Bytes()              // also Int, Bool...
info, err := redis.From(r).Do(r, "CLIENT", "INFO").Text()        // Text, Int64, Slice...
reports := redis.Connection(r, "reports")                       // panics on unknown name
```

- Clients are shared pools - look up where needed, don't store on structs, don't close. Connect lazily on first command.
- Values are strings: JSON-encode structs yourself (`encoding/json/v2`) or use the cache.
- Pipelines: `redis.From(ctx).Pipelined(ctx, func(pipe redis.Pipeliner) error {...})`; atomic `TxPipelined` (MULTI/EXEC; read `*redis.IntCmd` `.Val()` after). Can't branch mid-tx -> Lua:

```go
var countVisit = redis.NewScript(`local c = redis.call("incr", KEYS[1]) ... return c`)
counter, err := countVisit.Run(r, redis.From(r), []string{"first-counter", "second-counter"}).Int64()
```

- Pub/Sub: `Publish(ctx, "orders", message)`; `sub := redis.From(ctx).Subscribe(ctx, "orders"); defer sub.Close(); messages := sub.Channel()` then `select` on `ctx.Done()` / `messages` (fields `Channel`, `Pattern`, `Payload`); `PSubscribe(ctx, "users.*")`. Run subscribers in console commands. Messages during reconnect are lost - use queues for guaranteed delivery.
- Blocking: `BLPop(ctx, 5*time.Second, "uploads").Result()` (`redis.Nil` on timeout); ignores response timeout, stops on ctx end.
- Lost connections: auto-reconnect and retry up to 3x INCLUDING writes -> prefer idempotent writes (`SET` over `INCR`).
- Runtime connections: `redis.Manager(ctx).Add("team:"+slug, config.RedisConnection{URL: u})`; same settings reuse client; `redis.Manager(ctx).Remove(name)` closes it. Earlier clients keep the old server.

Full doc: docs/06-database/07-redis.md
