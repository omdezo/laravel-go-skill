# Utilities

Covers dates and time (`date` package + stdlib `time`), the lottery (`lottery`) for odds-based code paths, and string/number helpers (`str`, `number`). Read this when handling timestamps, calendar dates, relative times, sampling a fraction of requests, slugs/plurals/truncation, random IDs, or formatting counts and money.

## Dates and Time

Dates are stdlib `time` values; package `go.laravel.com/date` adds a testable clock and helpers.

| Type | Use |
| --- | --- |
| `time.Time` | A moment + location (`date.Now` returns one) |
| `time.Duration` | Lengths of time (cache TTL, job delay, config) |
| `date.Date` | Calendar date, no time of day |

**Current time** — always `date.Now(ctx)` (handler: `r`), never `time.Now`, so tests can move the clock. `date.Today` → `date.Date` in server location (usually UTC); `date.TodayIn(r, loc)` for a user's location.

**Timezones** — no app-wide timezone setting; server location (usually UTC). Calculate/store in UTC, display with `t.In(loc)`. IANA tz database is embedded in the binary (`time.LoadLocation("America/Chicago")` works anywhere).

**Formatting**: `now.Format("January 2, 2006")`, `"Jan 2, 15:04"`, `time.DateOnly`, `time.RFC3339`. Views:

```html
{{date .CreatedAt}}                                   {{/* October 5, 2026 */}}
{{date "Jan 2, 15:04" "America/Chicago" .CreatedAt}}
{{forHumans .CreatedAt}}                              {{/* 3 minutes ago */}}
```

**Arithmetic**:

```go
now.Add(2*time.Hour); now.AddDate(0, 0, 7)        // AddDate for days (DST-safe)
date.AddMonths(t, 1); date.AddYears(t, 1)        // clamp to month end (Jan 31 + 1 = Feb 28)
date.StartOfDay(t); date.EndOfDay(t); date.StartOfWeek(t) // Monday
date.FirstOfMonth(t); date.LastOfMonth(t); now.Truncate(time.Minute)
```

Gotcha: `AddDate(0,1,0)` overflows into the next month; use `date.AddMonths`.

**Comparing**: `date.IsPast(r, t)`, `date.IsFuture(r, t)` (take ctx), `date.IsToday(r, t)`, `IsTomorrow`, `IsYesterday`, `IsWeekend`, `IsWeekday` (use t's own location — convert first), `date.IsSameDay(a, b)`, `date.IsBetween(t, start, end)` (inclusive). Use `Equal`, not `==`, for `time.Time`.

**Differences**: `date.DiffInDays(a, b)`, `date.DiffInMonths(a, b)` (calendar-based, negative if b earlier); `finishedAt.Sub(startedAt)` → Duration. `date.ForHumans(r, t)` ("3 minutes ago", "in 4 weeks"), `date.CompactForHumans(r, t)` ("3m ago"), `date.DurationForHumans(d)` ("4 minutes").

**Calendar dates** (`date.Date`):

```go
type Invoice struct {
	DueOn  date.Date  `json:"due_on"`
	PaidOn *date.Date `json:"paid_on"`
}
today := date.TodayIn(r, chicago)
invoice.DueOn.Before(today); invoice.DueOn == today; today.DaysUntil(invoice.DueOn)
invoice.DueOn.AddDays(-3); .AddMonths(n); .AddYears(n)
invoice.DueOn.Format("January 2, 2006"); .String() /* 2026-11-20 */; .ForHumans(r)
date.Of(t.In(chicago))      // time -> date
invoice.DueOn.In(chicago)   // date -> midnight time
```

**Durations**: every Laravel length-of-time param is `time.Duration` (`cache.Put(r, "users:count", count, 10*time.Minute)`). `Until` variants: `queue.DelayUntil`, `urls.TemporarySignedRouteUntil`. Config: `cfg.Session.Lifetime = 2 * time.Hour` (env `SESSION_LIFETIME` in minutes).

**Parsing**: `time.Parse(time.RFC3339, s)`, `time.ParseInLocation(layout, s, loc)` (no offset), `date.Parse("2026-10-05")`, `time.Date(2026, time.October, 5, 14, 30, 0, 0, chicago)`. Request binding: `time.Time` needs an offset timestamp; `date.Date` reads `2026-10-05`. Validation rules `Date`, `DateTime`, `DateFormat`.

**Storing**: `time.Time` ↔ `Timestamps()`/`SoftDeletes()` columns (UTC); `date.Date` ↔ `date` columns; nullable = pointer. Microsecond precision by default (`DB_TIME_PRECISION`). JSON: RFC 3339.

**Testing**: `client.Travel(31 * 24 * time.Hour)`; also `TravelTo`, `Freeze` (see testing reference).

Full doc: docs/10-utilities/01-time.md

## Lottery

Package `go.laravel.com/lottery`. Run code on a fraction of requests.

```go
lottery.Odds(1, 20).Draw(r) // bool; takes ctx so tests can control it
```

- Each `Draw` is independent — for sticky per-user results use a feature flag.
- Session cleanup uses 2/100 by default; change in `configure`: `cfg.Session.Lottery = lottery.Odds(1, 50)`.

**Testing**:

```go
client := tests.New(t, laraveltest.Lottery(lottery.AlwaysWin))
laraveltest.Lottery(lottery.AlwaysLose)
laraveltest.Lottery(lottery.Fix(true, false)) // in order, then random again
```

Applies to every draw in that test's app (session cleanup, feature flags) — per test, parallel-safe. Gotcha: `Fix` order includes the session middleware's cleanup draw and `share` feature draws, so prefer `AlwaysWin`/`AlwaysLose` or `feature.Fake`.

Full doc: docs/10-utilities/02-lottery.md

## Strings and Numbers

Packages `go.laravel.com/str` and `go.laravel.com/number`. Plain functions; lengths count Unicode characters, not bytes. Views have `title`, `round` built in; others must be added as custom view funcs.

**Case**: `str.Snake("UserID")`→`user_id`, `str.Kebab`, `str.Studly`, `str.Camel`, `str.Title`, `str.Headline("first_name")`→`First Name`, `str.UpperFirst`, `str.LowerFirst`, `str.SplitUpper`, `str.Slug("Hello World!")`→`hello-world`, `str.SlugWith(s, "_")`, `str.ASCII("Ünïcödé")`→`Unicode`. Slug keeps accents (`café`) — `str.Slug(str.ASCII(s))` to strip. Upper/lower: use `strings.ToUpper/ToLower`.

**Plurals** (English): `str.Plural("category")`→`categories`, `str.Plural("BlogPost")`→`BlogPosts`, `str.Singular("people")`→`person`, `str.Plural("comment", count)` (unchanged for 1).

**Substrings**: `str.After`, `str.AfterLast`, `str.Before`, `str.BeforeLast`, `str.Between("[a] and [b]", "[", "]")`→`a] and [b`, `str.BetweenFirst`→`a`, `str.Take(s, n)`. Return the whole string when search is absent — use `strings.Cut` to know if found.

**Replacing**: `str.Start(s, "/")`, `str.Finish(s, "/")` (exactly one copy), `str.ReplaceLast`, `str.ReplaceStart`, `str.ReplaceEnd`, `str.Swap(s, map[string]string{...})` (single pass). Replace all/first: `strings.ReplaceAll`, `strings.Replace(s, a, b, 1)`.

**Shortening**: `str.Limit(s, 9)`→`The quick...`, `str.LimitWith(s, 9, " →")`, `str.Words(s, 3)`, `str.WordsWith(s, 3, " >>>")`, `excerpt, ok := str.Excerpt(body, phrase, 40)` (case-insensitive; ok=false if absent), `str.WordWrap(s, 10)`, `str.WordCount(s)`. Ending added only when cut; not counted in limit.

**Padding/masking**: `str.PadStart("42", 5, '0')`, `str.PadEnd`, `str.PadBoth`, `str.Mask("taylor@example.com", '*', 3)`, `str.Mask(card, '*', 0, -4)` (show last 4), `str.Squish`, `str.Deduplicate(s, '/')`, `str.Digits("(555) 123-4567")`. Note rune args (`'0'`, `'*'`).

**Matching**: `str.Resembles("posts/1/edit", "posts/*")` — `*` wildcard, case-sensitive, whole string.

**Random** (crypto/rand): `str.Random(40)`, `str.Password(16)`, `str.UUID()` (v4), `str.UUID7()` (time-sortable, for `uuid` PKs), `str.ULID()` (26 chars). String PKs aren't generated — set `ID: str.UUID7()` before `model.Create`.

**Numbers** (any int/float, English formats, half away from zero): `number.Format(1234567)`→`1,234,567`, `number.Format(1234.567, 2)`, `number.Abbreviate(1_250_000)`→`1.3M`, `number.FileSize(1536)`→`1.5 KB`, `number.Percentage(87.25, 1)`→`87.3%`, `number.Ordinal(22)`→`22nd`.

**Money**: `number.Cents(199950, "USD")`→`$1,999.50`, `number.Currency(19.5, "EUR")`→`€19.50`, `number.Currency(1999.5, "CHF")`→`1,999.50 CHF`. Symbol-first: USD, EUR, GBP, JPY, CAD, AUD; others code-after. Zero-decimal currencies (yen, won) aren't divided by `Cents`. Decimal: `number.Currency(invoice.Total.Round(2).Float64(), "USD")` — warning: round `numeric.Decimal` before `Float64()` (`1.005` otherwise shows `$1.00`).

Full doc: docs/10-utilities/03-strings.md
