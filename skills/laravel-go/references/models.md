# Models

Covers the ORM (`go.laravel.com/model`): declaring model structs, querying, route binding, create/update/delete, hooks and events; relationships via `model:"..."` struct tags, eager loading, join rows and polymorphism; model factories (`go.laravel.com/factory`) for tests and seeders; and full-text/semantic search (`go.laravel.com/search`). Read this before writing any model, relationship, factory, or search code. Raw SQL, the `db.Table` builder, schema, migrations and pagination internals are in `database.md` (model queries share the builder's clauses).

Universal rule: every `model.*` function takes a `context.Context` first (pass the request `r` in handlers, the tx `ctx` inside `db.Transaction`). Nothing is lazy-loaded: relationship fields are empty until you load them.

---

## Models

### Declaring

```go
// models/post.go
package models

import (
	"time"
	"go.laravel.com/model"
)

type Post struct {
	model.Model // tracks connection + loaded relationships; adds no columns/JSON

	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Title       string     `json:"title"`
	Body        *string    `json:"body"`                  // nullable -> pointer
	Votes       int64      `json:"votes" db:",default"`   // DB default applies when zero
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`            // auto-set on Create
	UpdatedAt   time.Time  `json:"updated_at"`            // auto-refreshed on updates

	User *User `json:"user,omitzero" model:"belongs_to"` // relationship, not a column
}
```

- Table = snake_case plural of struct (`BlogPost`->`blog_posts`, `Category`->`categories`); override `func (Person) TableName() string { return "members" }`.
- Column = snake_case field (`GitHubToken`->`git_hub_token`!); override `db:"is_admin"`; skip `db:"-"`.
- Without `model.Model` it still works, but loaded-ness is only "non-nil" and `model.Is` compares keys only.
- Primary keys: integer -> DB assigned; `uuid.UUID` -> v7 generated when zero (tag `db:",default"` to let DB assign); `string` + `db:",uuid"` -> v7 string; `string` + `db:",ulid"` -> 26-char ULID; plain string/custom -> must set yourself. Preset values are preserved.
- Field types: ints, floats, `numeric.Decimal`, `bool`, `string`/custom string (enums), `[]byte`, `time.Time`, `date.Date`, `uuid.UUID` (std `uuid`), `netip.Addr`, `db.JSON[T]`, `db.Vector`, `crypt.Encrypted[T]` (`go.laravel.com/crypt`), any `driver.Valuer`+`sql.Scanner`. Embedded structs map inline.
- `db:",default"`: zero value omitted from INSERT and DB value read back. Combine `db:"state,default"`. To write an explicit zero to a defaulted column use a pointer (`Active *bool`).
- Timestamps: preserved if you set them before Create. Model `Update`/`Increment`/`Decrement` (incl. query versions) maintain `updated_at`; raw `db.Table` does not.
- Enums: `type Plan string` + consts; works in `WhereEq("plan", models.Pro)` and `db.Values`.
- JSON: `Preferences db.JSON[Preferences]`; read `user.Preferences.V`; in `db.Values` pass the value directly (no `db.NewJSON` needed); nested update `model.Update(r, &user, db.Values{"preferences->theme": "dark"})`; filter `WhereEq("preferences->theme", "dark")`.
- Multi-column values: `Total Money \`db:",embed"\`` -> `total_amount`, `total_currency`; `db:"refund,embed"` -> `refund_*`; anonymous embed = no prefix. `WhereEq("total", order.Total)` matches all sub-columns; sub-columns usable by name (`WhereGt("total_amount", 1000)`). JSON nests as object.

### Retrieving

```go
posts, err := model.Query[models.Post]().WhereGt("votes", 100).WhereNotNull("published_at").Latest("published_at").Get(r) // []Post, never nil
post, err := model.Find[models.Post](r, id)                    // *db.NotFoundError -> 404
posts, err = model.Query[models.Post]().OrderBy("title").FindMany(r, ids) // skips missing
post, err = model.Query[models.Post]().WhereGt("votes", 100).First(r)
post, err = model.Query[models.Post]().WhereEq("slug", slug).Sole(r)       // *db.MultipleRowsError if >1
ids := model.Keys(users)
titles, err := model.Query[models.Post]().OrderBy("title").Pluck[string](r, "title")
title, err := model.Query[models.Post]().WhereEq("id", 1).Value[string](r, "title")
n, err := q.Count(r); ok, err := q.Exists(r); s, err := q.Sum[int64](r, "votes"); a, err := q.Avg[*float64](r, "votes"); m, err := q.Max[*int64](r, "votes")
```

- Model queries always select every column; for column subsets use `db.Table`, for related counts use `WithCount`/aggregates.
- Conditions = builder's: `Where`, `WhereEq/Ne/Lt/Le/Gt/Ge`, `WhereIn/NotIn` (slice or subquery; empty slice matches none), `WhereBetween`, `WhereNull/NotNull`, `WhereLike(col, pat, caseSensitive)`, `WhereColumn`, `WherePast/Future`, `WhereToday/BeforeToday/AfterToday`, `OrWhere*`, `WhereRaw` (skips column validation), `Join(...)` with table-prefixed columns.
- Grouping: `WhereGroup(func(q *model.Builder[models.Post]) *model.Builder[models.Post] { return q.WhereGt("votes", 100).OrWhereEq("user_id", user.ID) })`.
- GOTCHA: unknown column names PANIC at build time (`model: Post has no column "vots": its columns are ...`). Allowlist user-supplied sort/filter columns.
- Subqueries: `banned := model.Query[models.User]().WhereEq("banned", true).Select("id")` -> `WhereIn("user_id", banned)`; `WhereGt("votes", db.Table("posts").SelectRaw("avg(votes)"))`.
- Builders are immutable; store and derive.
- Pagination: `Paginate(r, r.Page(15))`, `SimplePaginate`, `CursorPaginate` (see database.md).
- Scopes: `func Published(q *model.Builder[Post]) *model.Builder[Post]` -> `.Scope(models.Published)`; parameterized: return a scope func. `When(cond, func(q *model.Builder[T]) *model.Builder[T] {...})`, `WhereContainsIf(cond, col, v)`.
- Chunking: `for posts, err := range q.ChunkByID(ctx, 100)` (safe to mutate), `LazyByID(ctx, 100)`, `ChunkByIDDesc`, `LazyByIDDesc`, `Chunk` (offset; read-only). These support eager loading; `Cursor` does not and holds the cursor open.
- Ordering: `OrderBy`, `OrderByDesc`, `Latest()/Oldest()` (`created_at` default), `OrderBySub/OrderBySubDesc(dbTableSubq)`, `InOrderOf("priority", models.Urgent, models.High)` (others last).
- `model.Is(a, b *T)` compares PK + connection (false if nil, zero ID, or one lacks connection).

### Route binding

```go
route.Get("/posts/{post}", posts.Show).Name("posts.show")
post, err := model.FromRoute[models.Post](r)            // param = snake_case type name ({blog_post} for BlogPost)
post, err = model.FromRoute[models.Post](r, "article")  // other param name
post, err = model.FromRouteBy[models.Post](r, "post", "slug")
post, err = model.Query[models.Post]().Scope(models.Published).FromRoute(r) // scoped; 404 if not matching
post, err = model.Related[models.Post](&user).FromRoute(r) // nested /users/{user}/posts/{post}
func (Post) RouteKeyName() string { return "slug" }    // default key for all routes + URL generation
route.Get("/blog/{post:slug}", posts.Show)              // per-route key
return web.RedirectRoute("posts.show", &post)
```

`FromRoute` parses into the `ID` field's type; parse failure or no row -> `*db.NotFoundError` (404). Prefer it over `model.Find` with raw strings. Custom key types implementing `encoding.TextUnmarshaler` are parseable.

### Creating

```go
post := models.Post{Title: "My first post", UserID: user.ID}
if err := model.Create(r, &post); err != nil { return web.Fail(err) } // fills ID, timestamps, defaults
err = model.CreateMany(r, posts)                 // one tx, hooks+events, IDs filled; all-or-nothing
err = model.InsertMany(ctx, rows)                // bulk, no IDs back, NO hooks/events
tag, created, err := model.FirstOrCreate[models.Tag](r, db.Values{"slug": s}, db.Values{"name": n}) // 2nd arg may be nil
tag, created, err = model.UpdateOrCreate[models.Tag](r, db.Values{"slug": s}, db.Values{"name": n})
_, err = model.Upsert(ctx, products, []string{"sku"}, "name", "price") // unique index required; no IDs, no hooks
billing := model.Replicate(shipping)             // zeroed ID, timestamps, relationships
```

- `db.IsUniqueViolation(err)` for friendly duplicate errors. Unique index on lookup columns makes `FirstOrCreate` race-safe.
- SECURITY: never validate request input directly into a model struct (mass-assignment of `votes`/`is_admin`); validate into a form struct (`r.Validate[StorePost]()`) and copy allowed fields.
- `Upsert` with no update columns updates every non-identifying column except `id`, `created_at`.

### Updating / deleting

```go
err := model.Update(r, &post, db.Values{"title": form.Title}) // only listed cols + updated_at; reloads; no-op if unchanged
err = model.Update(r, user, db.Values{"name": form.Name, "bio": form.Bio}) // validation.Sometimes fields omitted when absent
err = model.Save(r, &post)                        // writes all cols except id/created_at; zero ID -> error
err = model.Increment(r, &post, "votes", 1); err = model.Decrement(r, &post, "votes", 1)
err = model.Update(r, &post, db.Values{"rating": db.Raw("rating * ?", 1.1)})
n, err := model.Query[models.Post]().WhereEq("user_id", id).WhereNull("published_at").Update(r, db.Values{"published_at": date.Now(r)})
n, err = model.Query[models.Post]().WhereNotNull("published_at").Increment(r, "votes", 1)
err = model.Refresh(r, &post)                     // reload in place incl. loaded relations
stored, err := model.Fresh(r, &post)              // new copy, no relations
err = model.Delete(r, &post)                      // *db.NotFoundError if already gone
deleted, err := model.Destroy[models.Post](r, ids...) // loads + deletes in tx, runs hooks/events
deleted, err = model.Query[models.Post]().WhereNull("published_at").Delete(r) // no hooks/events
```

- `model.Update` returns `*db.NotFoundError` if row gone. `Sometimes` in `db.Values` works with `model.Update`, query `Update`, `model.UpdateJoinRow`, `model.AttachWith`, `model.SyncWith`.
- Query updates/deletes: no hooks/events; can't include joins, `OrderBy`, `Limit`.

### Transactions

```go
err = db.Transaction(r, func(ctx context.Context) error {
	if err := model.Create(ctx, &vote); err != nil { return err }
	return model.Increment(ctx, &post, "votes", 1)
})
```

GOTCHA: passing `r` instead of `ctx` inside the callback runs outside the transaction.

### Serializing

Standard `json` tags. Hide secrets with `json:"-"`. A `crypt.Encrypted` field without `json:"-"` fails to marshal (by design). Use `omitzero` for relationships/aggregates. For different shapes return a dedicated response struct.

### Hooks and events

```go
func (a *Article) Creating(ctx context.Context) error { a.Slug = slug(a.Title); return nil }
func (a *Article) Updating(ctx context.Context, values db.Values) error { // model holds OLD values; read new from values
	if a.Locked { return ErrLocked }
	if title, ok := values["title"].(string); ok { values["slug"] = slug(title) }
	return nil
}
func (a *Article) Deleting(ctx context.Context) error { ... }
```

Hooks are pointer-receiver methods, run in the write's transaction, error aborts. Map errors to HTTP status via `errors.Is` or a `StatusCode() int` method.

```go
func SendWelcomeEmail(ctx context.Context, e model.Created[models.User]) error { /* e.Model.Email */ return nil }
// listeners/listeners.go
var All = []laravel.Listener{laravel.Listen(SendWelcomeEmail)}
func Notify(ctx context.Context, e model.Updated[models.User]) error {
	change, ok := e.Changed("email") // change.Old, change.New; also e.Changes
	...
}
```

- Events: `model.Created[M]`, `model.Updated[M]`, `model.Deleted[M]`. In a tx, listeners wait for commit and skip on rollback; `laravel.ListenAtDispatch` runs inside the tx.
- Mute events: `event.Muted(ctx)` (hooks still run).

| Write | Hook | Event |
| --- | --- | --- |
| `Create`, `CreateMany`, `CreateRelated`, `CreateManyRelated` | Creating | Created |
| `FirstOrCreate` | Creating on insert | Created on insert |
| `UpdateOrCreate` | Creating/Updating | Created/Updated |
| `Update`, `Save`, `Increment`, `Decrement` | Updating | Updated |
| `Delete`, `Destroy` | Deleting | Deleted each |
| `Upsert`, `InsertMany`, query `Update`/`Delete` | none | none |

Testing: `client := tests.New(t)`, `client.Create(factories.User)`, `client.ActingAs(&user).Delete(...)`, `client.AssertModelMissing(&post)`. Assert against returned IDs, not hard-coded `1`.

Full doc: docs/07-models/01-models.md

---

## Model Relationships

A relationship is a field with a `model:"kind[,options]"` tag. Name = snake_case field (`Comments`->`comments`). Misspelled names PANIC listing valid ones. Never lazy-loaded.

| Tag | Field type |
| --- | --- |
| `model:"has_one"` | `*Profile` |
| `model:"has_many"` | `[]Comment` |
| `model:"belongs_to"` | `*User` |
| `model:"belongs_to_many"` | `[]Tag` (or join-row element type) |
| `model:"has_one_through,through=car.owner"` | `*Owner` |
| `model:"has_many_through,through=environments.deployments"` | `[]Deployment` |
| `model:"morph_to"` | interface (e.g. `Commentable`) |
| `model:"morph_one,name=imageable"` | `*Image` |
| `model:"morph_many,name=commentable"` | `[]Comment` |
| `model:"morph_to_many,name=taggable"` | `[]Tag` |
| `model:"morphed_by_many,name=taggable"` | `[]Post` |

Options:
- has_one/has_many: FK default `{parent_type_snake}_id`; `foreign_key=author_email,local_key=email`.
- belongs_to: FK default `{relationship}_id` (`User`->`user_id`); nullable FK -> pointer key field (`EditorID *int64`); `foreign_key=...,owner_key=...`.
- belongs_to_many: `table` (default both type names snake, alphabetical, `_`-joined: `post_tag`), `parent_column` (`post_id`), `related_column` (`tag_id`). Give join table `table.Unique("post_id", "tag_id")`.
- `of_many=latest|oldest|max:col|min:col` on `has_one`, `morph_one`, `has_one_through` (ties -> larger/smaller ID; NULL never picked). Conditions in `HasWhere`/`WithWhere` apply AFTER picking; use `scope` to filter before picking.
- through: `through=first.second` (each `has_one/has_many/morph_one/morph_many` without `of_many`); no key options; READ-ONLY (create via intermediate: `model.CreateRelated(r, &environment, &deployment, "deployments")`). Can filter by intermediate cols (`WhereEq("environments.name", "production")`).
- `scope=MethodName`: method on related model `func (Post) Published(q *model.Builder[Post]) *model.Builder[Post]`. All kinds except `morph_to`. Writes through filtered relations don't set scope columns (set them yourself; `AttachWith` for join cols). `Detach/Sync/Toggle/UpdateJoinRow` affect only scoped rows. belongs_to_many scope may filter join cols (`q.WhereEq("role_user.level", "admin")`).

### Querying related / filtering

```go
drafts, err := model.Related[models.Post](user).WhereNull("published_at").Latest().Get(r) // name optional if unambiguous
count, err := model.Related[models.Post](user, "published_posts").Count(r)
tags, err := model.Related[models.Tag](&post).OrderBy("name").Get(r) // through join table
model.Query[models.User]().Has("posts") / DoesntHave("posts") / Has("posts.comments")
model.Query[models.User]().WhereRelation("posts", "votes", ">", 10) / WhereRelationEq("posts.tags", "name", "go")
model.Query[models.User]().HasWhere("posts", func(q *model.Builder[models.Post]) *model.Builder[models.Post] { return q.WhereGt("votes", 10) })
model.Query[models.Post]().WhereBelongsTo(&user, "user").OrWhereBelongsTo(&user, "editor")
model.Query[models.User]().HasCount("posts", ">=", 3) / HasCountWhere("posts", ">=", 3, fn)
model.Query[models.User]().OrderByCountDesc("posts").OrderBy("name").Limit(10) // also OrderByCount
```

- GOTCHA: in `model.Related`, `OrWhere` escapes the parent constraint and matches other users' rows - wrap ORs in `WhereGroup`.
- Negations: `DoesntHaveWhere`, `WhereDoesntHaveRelation`, `WhereDoesntHaveRelationEq`. Or-forms: `OrHas`, `OrDoesntHave`, `OrWhereRelation`, `OrWhereRelationEq`, `OrWhereDoesntHaveRelation(Eq)`, `OrHasWhere`, `OrDoesntHaveWhere`.
- `HasCount` ops: `= <> < <= > >=`; if zero satisfies (e.g. `< 3`) users with none are included.
- `model.Related` works for all kinds except `morph_to`.

### Eager loading

```go
posts, err := model.Query[models.Post]().With("user", "comments.user").Latest().Get(r) // 1 query per relation level
users, err := model.Query[models.User]().WithWhere("posts", func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
	return q.WhereNotNull("published_at").Latest("published_at").Limit(3) // limit is PER parent; always order
}).Get(r)
model.Query[models.User]().WithRequired("posts") / WithRequiredWhere("posts", fn) // drop parents without matches
```

- `With` works with `Get`, `First`, `Find`, `Sole`, `ChunkByID`, `LazyByID`, paginators. Dotted `WithWhere("posts.comments", fn)` constrains only the last level.
- Counts: field `CommentsCount *int \`json:"comments_count,omitzero" model:"count"\`` + `WithCount("comments")` / `WithCountWhere("comments", fn)`.
- Aggregates: fields tagged `model:"sum=posts.votes"`, `"avg=..."`, `"min=..."`, `"max=posts.published_at"`, `"exists=posts"` + `WithSum("posts","votes")`, `WithAvg`, `WithMin`, `WithMax`, `WithExists("posts")`. Missing field -> panic naming the tag. Prefer pointer types + `omitzero`.
- Existing models: `model.Load(r, &user, "posts.comments", "profile")`, `model.LoadMany(r, users, ...)`, `model.LoadWhere(r, &user, "posts", fn)`, `model.LoadManyWhere`, `model.LoadMissing`, `model.LoadManyMissing` (keep already loaded), `model.LoadCount(r, &user, "posts")`, `model.LoadSum(r, &user, "posts", "votes")`, `LoadAvg`, `LoadMin`, `LoadMax`, `LoadExists`.
- `post.RelationLoaded("editor")` distinguishes "not loaded" from "nil". Counts don't mark the relation loaded. After changing `editor_id`, `LoadMissing` keeps the stale editor - use `Load`/`Refresh`/`Associate`.
- WARNING: `post.User.Name` without `With("user")` -> nil pointer PANIC; ranging an unloaded `has_many` silently yields nothing.

### Writing related models

```go
err := model.CreateRelated(r, &post, &comment)            // sets post_id; name optional ("comments")
err = model.CreateRelated(r, &post, &tag)                 // belongs_to_many: inserts tag + join row in one tx
err = model.CreateManyRelated(r, &post, tags)             // all-or-nothing
model.Relate(&post, &comment)                             // sets FK in memory only (not for join tables)
model.Associate(&post, r.User[models.User](), "user")     // belongs_to: sets user_id + post.User; then Create/Save
```

Join rows (belongs_to_many):

```go
err := model.Attach(r, &post, tag)                     // duplicate -> fails on unique index
changes, err := model.AttachMissing(r, &post, a, b)    // changes.Attached
removed, err := model.Detach(r, &post, tag)
err = model.AttachTo(r, &post, "tags", tag.ID)          // by name/IDs; also AttachMissingTo, DetachFrom
changes, err = model.Sync(r, &post, "tags", form.TagIDs) // empty list detaches all; tx
changes, err = model.Toggle(r, &post, "tags", ids)
err = model.AttachWith(r, &user, map[int64]db.Values{roleID: {"level": "admin"}}, "roles")
changes, err = model.SyncWith(r, &user, "roles", map[int64]db.Values{owner.ID: {"level": "owner"}})
changes, err = model.AttachMissingWith(r, &user, map[*models.Role]db.Values{&editor: {"level": "member"}})
err = model.UpdateJoinRow(r, &user, owner, db.Values{"level": "member"}) // no-op if not linked
```

`model.Changes` fields: `Attached`, `Detached`, `Updated`. Validate IDs with `rule.Each(model.Exists[models.Tag]())`.

Join-row models:

```go
type Membership struct { Level string `json:"level"`; CreatedAt time.Time `json:"created_at"`; UpdatedAt time.Time `json:"updated_at"` }
type UserRole struct { Role; Join Membership `json:"join" model:"join"` }
// on User: Roles []UserRole `json:"roles,omitzero" model:"belongs_to_many"`
for _, role := range user.Roles { fmt.Println(role.Name, role.Join.Level) } // pass role.Role to funcs/writes
roles, err := model.Related[models.UserRole](&user, "roles").Latest("role_user.created_at").Paginate(r, r.Page(15))
```

- Join-row `CreatedAt/UpdatedAt` enable join timestamps; plain `[]Role` writes leave them alone.
- Prefix join columns with table (`role_user.level`) in `Related`, `WithWhere`, `WithCountWhere`, `HasWhere`, `DoesntHaveWhere`. Join-table column names are NOT validated (fail at DB).

### Polymorphic

```go
table.Morphs("commentable") // commentable_type (string) + commentable_id (bigint) + index; UUIDMorphs/ULIDMorphs/Nullable*
type Commentable interface{ commentable() }       // unexported method
type Comment struct {
	model.Model
	ID              int64       `json:"id"`
	CommentableType string      `json:"commentable_type"`
	CommentableID   int64       `json:"commentable_id"`
	Commentable     Commentable `json:"commentable,omitzero" model:"morph_to"`
}
func (*Post) commentable() {}
func (Video) MorphName() string { return "clip" } // default morph name = snake_case type ("post", "blog_post")
// bootstrap/app.go
Morphs: []any{models.Post{}, models.Video{}},
// parent side
Comments []Comment `json:"comments,omitzero" model:"morph_many,name=commentable"`
```

- GOTCHA: renaming a Go type changes its morph name -> add `MorphName()` to keep stored values. Every `morph_to` target must be in `Options.Morphs`, else reading the row errors.
- Load with `With("commentable")` then type-switch (`case *models.Post:`). One query per type. Deleted parent -> nil. Nested: `WithWhere("commentable", func(q *model.Builder[models.Post]) *model.Builder[models.Post] { return q.With("user") })` once per type; `With("commentable.user")` PANICS. `WithCount("commentable")` panics.
- Filter: `Has("commentable")`, `HasWhere("commentable", func(q *model.Builder[models.Post]) ...)` (limits to that type) + `OrHasWhere` for other types, `WhereBelongsTo(&post)`, `WhereEq("commentable_type", model.MorphName[models.Video]())`.
- Write: `model.CreateRelated(r, &post, &comment)` sets both columns; `model.Associate(&comment, &video)`; `owner, err := model.FindMorph[models.Imageable](r, typ, id)` (404 if unknown type/row).
- Many-to-many: `taggables` table (`ForeignID("tag_id")`, `Morphs("taggable")`, unique on all three); `Tags []Tag \`model:"morph_to_many,name=taggable"\``; on Tag `Posts []Post \`model:"morphed_by_many,name=taggable"\``. Default table = plural of name; override `table`, `related_column` / `parent_column`. No interface or `Morphs` entry needed. Attach/Sync/etc. write the type column.

### Serializing

Loaded relations encode under their `json` name; `omitzero` hides unloaded ones. Loaded-but-missing single relation -> `"editor": null` via `web.JSON`/Inertia (plain `json.Marshal` omits both). Empty loaded has_many -> `[]`. Join rows nest under `"join"`. `morph_to` encodes the model only (read `*_type` column for its kind). Plain `int`/`bool` aggregates always serialize (0/false) - use pointers.

Full doc: docs/07-models/02-model-relationships.md

---

## Model Factories

`go.laravel.com/factory`. One file per model in `database/factories` (package `factories`); no registration.

```go
var User = factory.New(func(fake *factory.Faker) models.User { // *factory.Factory[models.User]
	return models.User{
		Name:            fake.Name(),
		Email:           fake.Unique().Email(),
		EmailVerifiedAt: new(fake.Now()),
		Password:        fake.Password(),
	}
})
func Unverified(_ *factory.Faker, user *models.User) { user.EmailVerifiedAt = nil } // a state

var Post = factory.New(func(fake *factory.Faker) models.Post {
	return models.Post{Title: fake.Sentence()}
}).For(User) // each post gets its own user unless caller supplies one
func Published(fake *factory.Faker, post *models.Post) { post.PublishedAt = new(fake.Now().AddDate(0, 0, -1)) }
func Titled(title string) func(*factory.Faker, *models.Post) { return func(_ *factory.Faker, p *models.Post) { p.Title = title } }
var PublishedPost = Post.State(Published) // methods return new factories
```

- Definitions set columns without DB defaults; omit ID, timestamps, `db:",default"` fields. Add new required columns to factories.
- Inserts go through `model.Create` (hooks, events, timestamps, defaults). Each `Create`/`CreateMany` = one transaction.
- States run after definition in given order (later wins). Use `fake.Now()/Past/Future`, not `time.Now()` (respects test time travel).

Tests (client methods fail the test on error, no err return):

```go
user := client.Create(factories.User)
users := client.CreateMany(3, factories.User.State(factories.Unverified))
taylor := client.Create(factories.User, func(u *models.User) { u.Name = "Taylor" }) // override after states
post := client.Make(factories.Post.State(factories.Published))   // not saved, ID 0, no parents
client.CreateMany(10, factories.User.Sequence(func(_ *factory.Faker, u *models.User, i int) { ... }))
client.InsertMany(...)
```

Seeders (take ctx, return error; rows join seeder tx; shared faker per `db:seed` run):

```go
_, err := factories.User.Has(3, factories.Post).CreateMany(ctx, 10)
_, err = factories.User.Create(ctx, func(u *models.User) { ... })
err = factories.Comment.Recycle(users, posts).InsertMany(ctx, 10_000)
```

Pass `event.Muted(ctx)` to skip model events (e.g. welcome emails).

Relationships (relationship inferred; ambiguous -> panic listing names; pass snake_case name last):

```go
factories.User.Has(3, factories.Post.State(factories.Published))   // user.Posts populated in result
factories.User.Has(3, factories.Post.Has(2, factories.Comment))    // nested trees
factories.User.HasOne(factories.Profile)
factories.Post.For(user) / .For(factories.User.State(factories.Unverified)) / .For(user, "author")
factories.Comment.For(video)                                       // morph_to sets type column
factories.Post.Has(3, factories.Tag)                               // belongs_to_many creates + join rows
factories.Post.Attach(tags...) / .AttachTo("tags", ids...)
factories.Post.HasWith(2, factories.Tag, func(i int) db.Values { return db.Values{"pinned": i == 0} })
factories.Post.AttachWith(map[*models.Tag]db.Values{&tags[0]: {"pinned": true}})
factories.Comment.Recycle(user)                                    // reuse for every For of that type, incl. nested; slices pick randomly
var Admin = User.AfterCreating(func(ctx context.Context, user *models.User) error { ... }) // in create tx; error rolls back
```

- `For(model)` panics if model ID is zero. A later `For` on the same relation replaces the factory's own.
- `InsertMany`: batched, sets timestamps, skips hooks/events/`AfterCreating`; can't create parents -> supply via `Recycle`, `For(model)`, or a state setting the FK, else error before writing.

Faker (`*factory.Faker`): `Name()`, `FirstName()`, `LastName()`, `UserName()`, `Email()` (example.com/org/net), `Word()`, `Words(5)`, `Slug()`, `Sentence()`, `Paragraph()`, `Paragraphs(3)`, `Number(1, 100)` (int), `Decimal(1, 999, 2)` (numeric.Decimal), `Float(0, 5)`, `Boolean(25)`, `Pick(...)`, `Past(d)`, `Future(d)`, `Between(a, b)`, `PastDate(d)`, `FutureDate(d)`, `DateBetween(a, b)` (date.Date), `Company()`, `StreetAddress()`, `City()`, `State()`, `PostalCode()`, `Country()`, `CountryCode()`, `PhoneNumber()`, `URL()`, `IPv4()`, `IPv6()`, `UUID()`, `ULID()`, `Alphanumeric(10)`, `Password()` (bcrypt of `"password"`, hashed once).

- `fake.Unique().X()` - appends a number on repeats; `Unique().Number/Alphanumeric` panic near exhaustion; doesn't know existing DB rows.
- Repeatable: test faker seeded from test name; elsewhere `ctx = factory.WithFaker(ctx, &factory.Faker{Hasher: hash.From(ctx), Seed: 42})`.
- Assert against values returned by factories, not literals.

Full doc: docs/07-models/03-factories.md

---

## Search

`go.laravel.com/search`. Tag model fields, register the model, query with `search.Query[T](terms)`.

```go
type Post struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id" search:"filterable"`
	Title     string    `json:"title" search:"text,weight=3"`
	Body      string    `json:"body" search:"fulltext"`
	Published bool      `json:"published" search:"filterable"`
	CreatedAt time.Time `json:"created_at" search:"filterable,sortable"`
}
// bootstrap/app.go
Searchable: []any{models.Post{}},   // validated at startup (needs >=1 text tag, no unknown tags)
```

| Env | Default | |
| --- | --- | --- |
| `SEARCH_ENGINE` | `database` | `database`, `meilisearch`, `typesense`, `turbopuffer`, `discard` |
| `SEARCH_QUEUE` | `false` | queue index syncs |
| `SEARCH_PREFIX` | none | prefix index names + sync lock keys (`staging_`) |

Engine env: `MEILISEARCH_HOST` (default `http://localhost:7700`), `MEILISEARCH_KEY`; `TYPESENSE_HOST` (`localhost`), `TYPESENSE_PORT` (`8108`), `TYPESENSE_PROTOCOL` (`http`), `TYPESENSE_API_KEY`; `TURBOPUFFER_API_KEY`, `TURBOPUFFER_REGION` (`gcp-us-central1`).

Tags: `text`, `weight=N`, `filterable`, `sortable`; database-engine extras `prefix` (`terms%`, index-friendly) and `fulltext` (needs `table.FullText(col)` on PG/MySQL/MariaDB); dedicated engines treat both as `text`. Text tags only on strings; filterable/sortable on strings, numbers, bools, `time.Time`, text-marshalers. PK always filterable/sortable, never text. Untagged fields never indexed/embedded.

Engine quirks: database `text` = case-insensitive `%terms%`, ignores weight. Meilisearch/Typesense: whole-word/prefix with typo tolerance (`onara` won't match "Carbonara"). Typesense PK stored as text: no PK sort or `WhereLt/Le/Gt/Ge` on it. Turbopuffer: last word is prefix; `OrderBy/Latest/Oldest` error when terms are non-blank. Meilisearch applies writes asynchronously.

```shell
laravel search:index [Post]          # create indexes / push settings (required for Meilisearch filters/sorts/embedders)
laravel search:delete-index Post     # or index name; idempotent
laravel search:import Post [--fresh] # upsert all SearchIndexed rows in chunks of 500 (regenerates embeddings)
laravel search:flush Post
```

Typesense/Turbopuffer can't change field types: after changing a tagged field's Go type run `search:delete-index`, `search:index`, `search:import`. Missing index -> empty results (check `SEARCH_PREFIX`).

Model hooks:

```go
func (Post) SearchIndex() string { return "articles" }   // index name (default table name)
func (Post) SearchIndexed(q *model.Builder[Post]) *model.Builder[Post] { return q.WhereEq("published", true) } // rows eligible; may With()
func (Post) SearchEmbeddingDimensions() int { return 1536 }
func (p Post) SearchEmbeddingInput() string { return p.Title }
func (Post) SearchNeedsReindex(e model.Updated[Post]) bool { _, ok := e.Changed("title"); return ok }
```

Querying:

```go
posts, err := search.Query[models.Post](params.Q).
	WhereEq("published", true).
	WhereEqIf(params.Category != "", "category", params.Category).
	WhereIn("category", []string{"go", "rust"}).
	When(onlyMine, func(q *search.Builder[models.Post]) *search.Builder[models.Post] { return q.WhereEq("user_id", user.ID).Latest() }).
	With("user").
	Paginate(r, r.Page(15))      // keeps entire query string in links
post, err := search.Query[models.Post]("carbonara").First(r)   // 404 if none
ids, err := search.Query[models.Post]("carbonara").Keys(r)
results, err := search.Query[models.Post](terms).Options(map[string]any{"facets": []string{"user_id"}}).Raw(r) // map[string]any
```

- Filters: `WhereEq/Ne/Lt/Le/Gt/Ge`, `WhereIn/NotIn`, `WhereEqIf`; sort: `OrderBy`, `OrderByDesc`, `Latest`, `Oldest` - only on PK or tagged fields. Default ranking = relevance. Terminals: `Get`, `First`, `Keys`, `Paginate`, `SimplePaginate`, `Raw`.
- Pass typed values (parse query-string numbers/dates first); `time.Time` sent as Unix seconds.
- `Options`/`Raw` error on database engine. Options with same name REPLACE Laravel's (e.g. Meilisearch `filter` replaces all generated filters incl. tenant `team_id` - include them yourself; used for cross-field OR).

Semantic / hybrid:

```go
type Embedder struct{}
func (Embedder) Embed(ctx context.Context, texts []string) ([]db.Vector, error) { ... } // implements search.Embedder
// bootstrap/app.go: SearchEmbedder: services.Embedder{},
posts, err := search.Query[models.Post]("pasta recipes").Semantic().MinSimilarity(0.5).Limit(10).Get(r)
posts, err = search.Query[models.Post](q).Hybrid().Weights(1, 2).Paginate(r, r.Page(15)) // text, semantic weights
```

- Database engine stores vectors in a nullable `embedding` column (`schema.EnsureVectorExtension(ctx)`, `table.Vector("embedding", 1536).Nullable().Index()`; PG pgvector or MariaDB 11.7+); no struct field needed. Dedicated engines store in index (run `search:index` then `search:import`).
- Embeds up to 100 rows per call; default input = non-empty `text`/`prefix`/`fulltext` fields joined by blank lines; blank input clears embedding. Defining `SearchEmbeddingInput` (or `SearchIndexed`) syncs on every update unless `SearchNeedsReindex` is defined.
- Database engine default cutoff 0.4; others none. Turbopuffer: `MinSimilarity` errors. Meilisearch: threshold is ranking score (~0.5 for unrelated). Tune on your data.
- Semantic + `OrderBy/Latest/...` -> error. Semantic/hybrid with empty terms -> error (fall back to text search).
- Engine-side embedding (no Embedder): `TYPESENSE_EMBEDDING_MODEL=ts/all-MiniLM-L12-v2`; `TURBOPUFFER_EMBEDDING_MODEL=openai/text-embedding-3-small` (billed per token - import once); `MEILISEARCH_EMBEDDING_SOURCE=huggingFace|openAi`, `MEILISEARCH_EMBEDDING_MODEL`, `MEILISEARCH_EMBEDDING_API_KEY`, or `MEILISEARCH_EMBEDDER=name` for self-configured. Run `search:index` after setting.

Sync:

- `model.Create/Update/Save/Delete` sync after commit (nothing on rollback). Tag-only models sync on update only when a tagged field changed.
- Sync failure does NOT fail the write: write returns nil, error goes to error reporter. Recover with `search.Sync` (returns errors) or `search:import`.
- `SEARCH_QUEUE=true` (recommended in prod): debounced 5s (max 1m), 10 tries with 1/5/30s backoff, per-row cache locks -> use shared cache (`database`/`redis`). Tune `cfg.Search.DebounceFor`, `cfg.Search.MaxWait` in `Configure`.
- Bulk `db.Table` writes / query writes don't sync: call `search.Sync(r, model.Query[models.Post]().WhereEq("user_id", id))` (model, slice, or query; chunks of 500). After bulk DELETE, pluck IDs first, delete, then `search.Sync(r, []models.Post{{ID: id}, ...})`.
- `search.Muted(ctx)` skips syncing only (other listeners still fire); `event.Muted` skips everything.

Custom engine: implement `search.Engine` (`Upsert`, `Delete`, `Search` -> `search.Hits`, `Flush`, `SyncIndex`, `DeleteIndex`) and register `app.SearchEngine("algolia", algolia.New())` in `Register: func(app *laravel.Registrar) error`; select with `SEARCH_ENGINE=algolia`.

Testing: use `database` engine (`laraveltest.Env(map[string]string{"SEARCH_ENGINE": "database"})` in `tests/tests.go`) or `discard` (no embedder calls). Query with `client.Context()`. Real-engine tests behind `//go:build integration` with a dedicated `SEARCH_PREFIX`; run `go test -tags integration ./...`. MySQL/MariaDB `fulltext` can't see uncommitted test rows -> `laraveltest.SeedOnce`.

Full doc: docs/07-models/04-search.md
