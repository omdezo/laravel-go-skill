# Communication

Covers sending email (`mail`), multi-channel notifications (`notification`), Slack Block Kit messages and interactive actions (`slack`), and text messages (`sms`, Telnyx), plus their test fakes (`mailtest`, `notificationtest`, `slacktest`, `smstest`). Read this before writing mailables, notifications, Slack integrations, or SMS code.

## Mail

Package `go.laravel.com/mail`. A mailable is a type with `Build() mail.Message`; delivered via Resend, SES, or your own transport.

**Env**:

| Variable | Default |
| --- | --- |
| `MAIL_MAILER` | `log` (sends nothing; logs sender/recipients/subject/text at info, HTML at debug) |
| `MAIL_FROM_ADDRESS`, `MAIL_FROM_NAME` | `hello@example.com`, `APP_NAME` |
| `MAIL_QUEUE_CONNECTION`, `MAIL_QUEUE` | default queue connection/queue |
| `MAIL_LOGO_URL` | none (header shows `APP_NAME`); use PNG 64px tall, ≤400px wide (no SVG in Gmail/Outlook) |

Mailers: `resend` (`RESEND_API_KEY`), `ses` (`AWS_DEFAULT_REGION`, optional `SES_CONFIGURATION_SET`; creds from `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`/`AWS_SESSION_TOKEN`, `AWS_PROFILE`, or IAM role; SES only sends from verified addresses), `log`, `failover` (tries `resend` then `ses`). Custom failover order:

```go
func configure(cfg *config.Config, env *config.Env) { cfg.Mail.Failover = []string{"ses", "resend"} }
```

Pick a mailer per send: `mail.Use("ses").To(customer).Send(r, mails.OrderShipped{Order: order})`.

Extra mailer (`bootstrap/app.go` `Register`): `app.Mailer("marketing", &resend.Transport{Key: app.Env().String("RESEND_MARKETING_KEY")})`.

Resend-only options (`go.laravel.com/mail/resend`): `Options: []mail.TransportOption{resend.Template{ID: "welcome", Variables: map[string]any{...}}}` (no View/HTML/Text — fails on SES), `resend.Topic{ID: "product-updates"}`.

**Mailable**:

```go
type OrderShipped struct{ Order models.Order }

func (m OrderShipped) Build() mail.Message {
	return mail.Message{
		Subject: fmt.Sprintf("Order #%d has shipped", m.Order.ID),
		View:    "mails.order-shipped", // resources/views/mails/order-shipped.html
		Data:    m,
	}
}
```

`mail.Message` fields: `From`, `ReplyTo`, `To`, `CC`, `BCC`, `Subject`, `View`, `Data`, `TextView`, `HTML`, `Text`, `Attachments`, `Inline`, `Headers`, `Tags`, `Options`. `mail.Message` is itself a mailable (one-offs). `Build` gets no ctx — build URLs in the view (`route`, `url`).

**Views** (`html/template`):

```html
{{template "mail::layout" .}}
{{define "content"}}
<h1>Your order shipped</h1>
{{template "mail::panel" (render "delivery" .)}}
{{template "mail::button" (dict "Label" "Track your order" "URL" (route "orders.show" "order" .Order.ID))}}
{{end}}
{{define "delivery"}}<strong>Estimated delivery</strong><br>{{.Order.ETA}}{{end}}
```

- Components: `mail::button` (`"Secondary" true`, `"Align" "center"|"right"`), `mail::panel`, `mail::table`, `mail::subcopy`, `mail::header`, `mail::footer`. Layout blocks: `content`, `subcopy`, `header`, `footer`, `head`.
- Views render without a request: `route`, `url`, `config` work (URLs from `APP_URL`); `old`, `csrfField`, `session` fail the render.
- Text body auto-generated (second render with `isText` true). Own text: `.txt` view + `TextView`, rendered by `text/template` (no escaping). Or `Text`.
- Custom base layout: a view that renders `mail::layout` and defines blocks; emails then `{{template "mails.base" .}}`. Head CSS can't recolor components (inline styles).
- Copy components: `laravel vendor:publish mail button` (no name = all) → `resources/views/vendor/mail/`. Keep the `{{if isText}}` branch.
- Outlook conditionals: `{{mso ...}}` (html/template strips comments; literal strings only).
- Preview: `email, err := mail.Render(r, mails.OrderShipped{...}); return web.HTML(email.HTML)`.

**Sending**:

```go
mail.To(customer).Queue(r, mails.OrderShipped{Order: order})   // preferred in handlers
mail.To(customer).Send(ctx, mails.OrderShipped{Order: order})  // immediate, no retry
mail.Queue(r, mails.InvoicePaid{...})                          // mailable names own recipients
mail.To(user).CC(mail.Addr("sales@example.com")).BCC(mail.Addr("audit@example.com"))
mail.To(customer).Delay(10*time.Minute).OnConnection("redis").OnQueue("mail").Queue(r, m)
r.Background(func(ctx context.Context) error { return mail.To(c).Send(ctx, m) }) // no worker, no retry
```

- Recipients: anything with `MailAddress() mail.Address`; literals `mail.Addr(email, name...)`.
- Both render & validate before returning (errors at call site).
- Queued mail: rendered at queue time (content frozen), encrypted with app key; 3 tries (10s, then 1 min); permanent rejections fail immediately (`laravel queue:failed`). Waits for transaction commit. For data-as-of-send, dispatch your own job that calls `Send`.
- Gotcha: `Send` inside a transaction delivers immediately — wrap in `db.AfterCommit`.

**Attachments** (total ≤ 25 MiB): `mail.AttachData(bytes, name)`, `AttachUpload(upload, name)`, `AttachFile(path)` (relative to base path), `AttachDisk(disk, name)`, `AttachFS(fsys, name)`, `AttachURL(url)`; chain `.As("x.pdf").WithMime("application/pdf")`. File/Disk/FS/URL are read at send time (must still exist for queued jobs); `Queue` errors on `AttachFS`. `AttachUpload` reads immediately, sniffs content type. Inline: `Inline: map[string]mail.Attachment{"logo": mail.AttachFile(...)}` + `<img src="cid:logo">`.

**Tracing**: spans `mail.render`, `mail.send` (no addresses/subjects); `mail sent` debug log.

**Custom transport** — any type with `Send(ctx context.Context, email *mail.Email) error`; `email.MIME(ctx)` for raw MIME. Register `app.Mailer("postmark", mails.Postmark{Token: app.Env().String("POSTMARK_TOKEN")})`, select with `MAIL_MAILER=postmark`. Same name as built-in replaces it. A 4xx from `EnsureSuccessful` (except 408/409/429) fails queued mail without retry. Custom options: type with `TransportOption() string` (JSON-encodable); read with `stream, ok, err := email.Option[MessageStream]()`.

**Testing** (`go.laravel.com/mailtest`):

```go
emails := mailtest.New(client)
emails.AssertQueued(func(m mails.OrderShipped, email mail.QueuedEmail) bool {
	return m.Order.ID == 42 && email.HasTo("taylor@laravel.com")
})
emails.AssertSent(func(m mails.OrderShipped, email *mail.Email) bool { return email.HasCC("...") })
```

Methods: `AssertSent[T]`, `AssertQueued[T]`, `AssertSentTimes[T](n)`, `AssertQueuedTimes[T](n)`, `AssertNotSent[T]()`, `AssertNothingSent()`, `Sent[T]()`, `Queued[T]()`, `Emails()`, `QueuedEmails()`. `mail.QueuedEmail` adds `Connection`, `Queue`, `Delay` (empty = default). No worker needed.

Full doc: docs/09-communication/01-mail.md

## Notifications

Package `go.laravel.com/notification`. One type describes an event; its `Messages(notifiable)` builds per-channel messages.

```go
type InvoicePaid struct{ Invoice models.Invoice }

func (n InvoicePaid) Messages(user *models.User) (notification.Messages, error) {
	return notification.Messages{
		Mail: mails.InvoicePaidEmail{Name: user.Name, InvoiceID: n.Invoice.ID}, // auto-addressed
		Channels: []any{
			sms.Text{Body: fmt.Sprintf("Invoice #%d is paid. Thanks!", n.Invoice.ID)}, // optional From
			// slack.Message{...}, package-channel messages
		},
	}, nil
}
```

- The `Messages` arg type decides who can receive it (separate type for `*models.Team`).
- `Messages` gets **no ctx**: can't query DB or build route URLs — pass URLs/data as fields (e.g. `urls.Route(r, "invoices.show", "invoice", invoice.ID)`). Error → nothing sent.
- Per-user channel choice: just omit messages inside `Messages`.

**Notifiables** implement per channel: `MailAddress() mail.Address`, `SMSNumber() string`, `SlackRoute() slack.Route`. Zero value → channel skipped silently. Missing method for a built channel → **panic** naming the interface (e.g. `sms.Notifiable`).

**Sending**:

```go
notification.Queue(r, notifications.InvoicePaid{Invoice: invoice}, &customer)
notification.Send(ctx, n, a, b)
notification.SendAll(ctx, notifications.WeeklySummary{Report: report}, teams) // / QueueAll for slices
notification.OnQueue("notifications").Delay(5*time.Minute).Queue(r, n, &customer) // also OnConnection
```

- `Queue` renders everything up front; one job per notifiable × channel (independent retries). Mail jobs use `MAIL_QUEUE_*`, SMS `SMS_QUEUE_*`, Slack/package channels the default queue.
- `Queue` waits for transaction commit; `Send` doesn't — queue inside transactions.
- On-demand: `notification.Routes{"mail": mail.Addr(...), "sms": "+1555...", "slack": slack.Route{Channel: "C0123ABCDEF"}}`; notification's `Messages(ops notification.Routes)`.

**Package channels** — add the package's message type to `Channels`; notifiable implements its interface (e.g. `DiscordWebhookURL() string`). Writing one:

```go
var Channel = notification.NewChannel("discord", Notifiable.DiscordWebhookURL, send)
func send(ctx context.Context, webhookURL string, message Message) error { ... }
```

Route/message types must round-trip JSON. Optional `Validate() error` on message runs at build time. Errors with `Permanent() bool` returning true stop retries. Keep channel name stable (stored in queued jobs). Register: package `app.NotificationChannels(Channel)`, or app options `NotificationChannels: []notification.Channel{discord.Channel}`. Duplicate name/message type → app fails to start.

**Testing** (`go.laravel.com/notificationtest`):

```go
sent := notificationtest.New(client)
sent.AssertSentTo(&customer, func(paid notificationtest.Sent[notifications.InvoicePaid]) bool {
	email, ok := paid.Mailable[mails.InvoicePaidEmail]()
	text, ok2 := paid.Message[sms.Text]()
	return paid.Queued && paid.Mail != nil && ok && ok2 && email.Name == "Taylor" && text.Body != ""
})
sent.AssertSentTo[notifications.InvoicePaid](&customer)
```

Methods: `AssertSent[T]`, `AssertSentTo[T](n, match...)`, `AssertNotSentTo[T](n)`, `AssertSentTimes[T](count)`, `AssertNotSent[T]()`, `AssertNothingSent()`, `Sent[T]()`. Fake still builds/renders/validates. While active, mail/SMS fakes don't see notification messages.

Full doc: docs/09-communication/02-notifications.md

## Slack

Package `go.laravel.com/slack`. Block Kit messages via notifications; interactive buttons/menus run queued actions.

**Env**: `SLACK_BOT_TOKEN` (`xoxb-…`, scope `chat:write`; `chat:write.public` for uninvited public channels; invite with `/invite @YourApp`), `SLACK_SIGNING_SECRET` (interactions), `SLACK_CLIENT_ID`/`SLACK_CLIENT_SECRET` (distributing to customers' workspaces).

**Routes** (`SlackRoute() slack.Route`): `slack.Route{Channel: id}` (prefer IDs `C…`; user ID `U…` DMs with Messages Tab on), `slack.Route{Webhook: url}` (fixed channel; ignores username/icon), `slack.Route{Channel: id, Token: team.SlackBotToken.Value}` (per-workspace token). Empty route → not delivered.

**OAuth install**:

```go
state := rand.Text(); r.Session().Put("slack.state", state)
return web.Redirect(slack.AuthorizeURL(r, state, "chat:write", "incoming-webhook"))
// callback: compare r.Session().Pull[string]("slack.state") with query state (403 if mismatch), 400 if no code
installation, err := slack.Install(r, params.Code)
// installation.Webhook.ChannelID, installation.BotToken  -> store token in *crypt.Encrypted[string]
```

Routes behind `auth.Authenticate{}` in `routes/web.go`. Redirect URL must be HTTPS.

**Messages**:

```go
slack.Message{
	Text: slack.Markdownf("Invoice #%d was paid", id), // fallback text for notifications/screen readers
	Blocks: []slack.Block{
		slack.Header{Text: "Invoice paid"},
		slack.Section{Text: "...", Fields: []slack.Field{{Label: "Amount", Value: amount}},
			Accessory: slack.Image{URL: "...", AltText: "..."}},
		slack.Divider{},
		slack.Actions{Elements: []slack.Element{
			slack.Button{Label: "View invoice", URL: url, Style: slack.Primary},
		}},
		slack.Context{Elements: []slack.ContextElement{slack.Markdown("Sent by Example")}},
	},
}
```

- Blocks: `Header`, `Section` (≤10 fields, one accessory), `Divider`, `Image`, `Actions`, `Context`, `JSONBlock` (raw JSON).
- Escaping: text fields are `slack.Markdown` (sent raw). Go won't assign a `string` var to it — use `slack.Markdownf` (escapes non-Markdown args), `slack.Escape`, `slack.Mention(userID)`, `slack.Link(url, label)`, `slack.Date(t)`. `slack.Markdown("<!here> ...")` only for constants — never user text.
- Button: `Style: slack.Primary | slack.Danger`, `Confirm: &slack.Confirm{Text: "Refund $1,200?"}`, `URL` or `Action`.
- Options: `Thread`, `ReplyBroadcast`, `HideLinkPreviews`, `HideMediaPreviews`, `Username`, `IconEmoji`, `IconURL` (need `chat:write.customize`; webhooks ignore).
- `message.BuilderURL()` → Block Kit Builder preview link.
- Limits checked at build time (50 blocks, 3,000 chars section text, 75 chars button label). Slack errors like `channel_not_found`, `not_in_channel`.

**Interactions**:

```go
// routes/api.go (no CSRF)
route.Handle("POST /slack/interactions", slack.Interactions{})
// bootstrap/app.go options
SlackActions: []slack.Action{actions.Refund{}},
```

Turn on Interactivity, Request URL e.g. `https://example.com/api/slack/interactions`, Socket Mode off. Actions are queued (Slack wants a response in 3s) — run a worker or `QUEUE_CONNECTION=sync` in dev.

```go
type Refund struct{ InvoiceID int64 `json:"invoice_id"` }
func (a Refund) Handle(ctx context.Context, interaction *slack.Interaction) error {
	// look up user by interaction.UserID; CHECK PERMISSION (anyone who sees the message can click)
	return interaction.Update(ctx, slack.Message{Text: "..."}) // or Reply (ephemeral), Delete
}
func (Refund) JobOptions() queue.Options { return queue.Options{Queue: "slack", Tries: 3} }
func (IssueRefund) ActionName() string { return "app/actions.Refund" } // keep old name on rename
```

- Action fields stored as JSON in the message — keep to IDs. Unlisted action types do nothing on click.
- Default action name = package path + type (`app/actions.Refund`); renaming breaks sent buttons without `ActionName`.
- Menus: `slack.Select{Placeholder, Options: []slack.Option{{Label, Action}}}` (≤100), `slack.Overflow` (≤5), `slack.UsersSelect{Placeholder, Action}` → `interaction.SelectedUser`, `slack.ConversationsSelect` → `interaction.SelectedConversation`.
- Responses use response URL (no token); max 5 per click within 30 minutes.

**Testing**: notification fake + `deployed.Message[slack.Message]()`. Actions: `posts := slacktest.New(client)`; call `actions.Refund{...}.Handle(client.Context(), &slack.Interaction{UserID: "U…", ChannelID: "C…"})`; `posts.AssertSent(func(post slack.Post) bool { return post.Response == slack.Replied && post.Message.Text == "..." })` (`slack.Replied`/`Updated`/`Deleted`). For raw JSON, fake the HTTP client and read the `slack.com/api/chat.postMessage` request.

Full doc: docs/09-communication/03-slack.md

## SMS

Package `go.laravel.com/sms`; Telnyx in production, log in dev.

| Variable | Default |
| --- | --- |
| `SMS_SENDER` | `log` (recipient at info, text at debug; `LOG_LEVEL=info,sms=debug`) |
| `SMS_FROM` | none |
| `SMS_QUEUE_CONNECTION`, `SMS_QUEUE` | default queue |

Telnyx: `SMS_SENDER=telnyx`, `TELNYX_KEY`, and `SMS_FROM` and/or `TELNYX_MESSAGING_PROFILE_ID`. `Send` returns on Telnyx acceptance — carrier refusals (e.g. unregistered US 10DLC) show only in the Telnyx portal.

Named senders:

```go
func configure(cfg *config.Config, env *config.Env) {
	cfg.SMS.Senders = map[string]config.Telnyx{
		"alerts": {Key: env.String("TELNYX_ALERTS_KEY"), MessagingProfileID: "...", From: "+15555550150"},
	}
}
sms.Use("alerts").To("+15555550123").Send(ctx, "The deploy finished.")
```

From precedence: message `From` > sender `From` > `SMS_FROM`.

```go
sms.To(customer.Phone).Send(r, text)
sms.To("+15555550123").From("+15555550199").Send(r, "Your order shipped.")
sms.To(n).Delay(5*time.Minute).OnQueue("sms").Queue(r, "Your order shipped.") // also OnConnection
phone, err := sms.Normalize(form.Phone) // E.164 or error
```

- E.164 required (`+` + country code); `sms.To` strips spaces/dashes/dots/parens. National numbers fail.
- Validated before calling Telnyx (invalid number/empty text → error). No truncation: segments of 160 GSM / 70 non-GSM chars, billed each.
- Queued job encrypted with app key (safe for codes), waits for transaction commit, retries use same idempotency key (no double texts).

**Testing** (`go.laravel.com/smstest`): `texts := smstest.New(client)`; `texts.AssertSent(func(message sms.Message) bool { return message.To == "+1…" && strings.Contains(message.Text, "...") })`. `AssertQueued(func(m sms.QueuedMessage) bool)` (adds `Sender`, `Connection`, `Queue`, `Delay`), `AssertSentTimes`, `AssertQueuedTimes`, `AssertNothingSent`, `Sent()`, `Queued()`. Invalid numbers still fail.

Full doc: docs/09-communication/04-sms.md
