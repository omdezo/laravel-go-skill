<div align="center">

# Laravel Go Skill

**Teach your AI coding agent [Laravel for Go](https://laravel.com/go/docs), the new full-stack Go framework from Laravel.**

The complete official docs, dense cheat-sheets, and patterns checked against the real `go.laravel.com` module. Works with Claude Code and any agent that reads `SKILL.md`.

![Laravel for Go](https://img.shields.io/badge/Laravel_for_Go-v0.4-FF2D20?logo=laravel&logoColor=white)
![Go 1.27+](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)
![Claude Code skill](https://img.shields.io/badge/Claude_Code-skill-D97757)
![Docs](https://img.shields.io/badge/docs-68_pages-blue)
![License: MIT](https://img.shields.io/badge/license-MIT-green)

</div>

---

Laravel for Go is new, so models don't know it yet. Left alone, an agent will happily write **PHP Laravel** or **Gin**/**Echo** code that doesn't compile. This skill gives it the real API and makes it check the docs before it writes code.

## What's inside

```
skills/laravel-go/
├── SKILL.md          # the playbook: mental model, core patterns, top 20 gotchas, workflow
├── references/       # 11 cheat-sheets, one per docs section (~350 KB, code-first)
└── docs/             # all 68 official pages + the upgrade guide, organized by section
examples/
└── northwind-ops-dashboard/   # a full admin dashboard built with the skill (Go-only, 16 tests)
```

| Section | Covers |
| --- | --- |
| Getting started | install, CLI, every `.env` key, layout, deployment |
| Architecture | request lifecycle, services, the context |
| The basics | routing, handlers, middleware, requests, validation, responses, sessions, CSRF, errors, logging, tracing |
| Frontend | Go `html/template` views and helpers, Inertia (React/Vue/Svelte), head metadata, Vite |
| Digging deeper | queues, events, cache, scheduling, workflows, broadcasting, WebSockets, storage, HTTP client, rate limiting, feature flags… |
| Database and models | query builder, pagination, migrations, seeding, Redis, models, relationships, factories, search |
| Security | auth, authorization, verification, encryption, hashing, password reset, social login |
| Communication | mail, notifications, Slack, SMS |
| Testing | HTTP tests, database assertions, fakes, time travel |

## Install

**Claude Code (plugin)**

```shell
/plugin marketplace add omdezo/laravel-go-skill
/plugin install laravel-go@laravel-go-skill
```

**Claude Code (manual)** — for all projects, or just one:

```shell
git clone --depth 1 https://github.com/omdezo/laravel-go-skill
cp -r laravel-go-skill/skills/laravel-go ~/.claude/skills/        # every project
cp -r laravel-go-skill/skills/laravel-go your-app/.claude/skills/  # one project
```

**Other agents** (Codex, Cursor, Gemini CLI…): copy `skills/laravel-go` into `.agents/skills/`, or point your `AGENTS.md` at `skills/laravel-go/SKILL.md`.

The skill loads automatically when your code imports `go.laravel.com` or you mention Laravel Go.

## Example: a dashboard in pure Go

![Northwind Ops dashboard](assets/dashboard.png)

[`examples/northwind-ops-dashboard`](examples/northwind-ops-dashboard) is a complete store admin built with this skill:
- KPIs with change vs the previous 30 days
- SVG charts computed in Go, so the page needs no JavaScript
- orders, customers and products with full create/edit/delete, search, filters and pagination
- login, settings and password change
- 16 feature tests

It uses only Go, `html/template` and plain CSS, with no Node build step.

```shell
cd examples/northwind-ops-dashboard
cp .env.example .env && go run . key:generate
go run . migrate -n && go run . db:seed -n && go run . serve
# http://127.0.0.1:8000  ·  admin@example.com / password
```

## Keep the docs fresh

```shell
python3 scripts/update-docs.py   # re-downloads every page from laravel.com/go/docs
```

## Credits

The documentation is © Laravel Holdings Inc. and MIT licensed (see [NOTICE](NOTICE.md)). This is a community project, not affiliated with Laravel. Skill and example code: [MIT](LICENSE).
