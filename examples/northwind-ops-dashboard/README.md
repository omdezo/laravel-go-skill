# Northwind Ops — a Laravel for Go dashboard

An admin dashboard for a small store, built with [Laravel for Go](https://laravel.com/go/docs) and **nothing but Go**: server-rendered `html/template` views, charts computed in Go and drawn as inline SVG, plain CSS, and SQLite. No Node, no React, no build step.

![Dashboard](docs/dashboard.png)

## Features

- **Dashboard** — revenue, orders, average order value and new customers with change vs the previous 30 days; daily revenue bar chart; order-status donut; recent orders; top products; low-stock alerts.
- **Orders** — status tabs with counts, search by number, pagination, detail page, status updates.
- **Customers** — search, pagination, create / edit / delete, lifetime value and order history.
- **Products** — category filter, search, create / edit / delete, prices stored as integer cents.
- **Auth & settings** — session login with throttling and "remember me", logout, profile and password change (signs out other devices).
- Validation errors and old input on every form, CSRF protection, custom error pages, light and dark mode.

## Run it

Requires Go 1.27+.

```shell
cp .env.example .env
go run . key:generate
go run . migrate -n
go run . db:seed -n        # demo data: 120 customers, 16 products, ~1,400 orders
go run . serve
```

Open http://127.0.0.1:8000 and log in as **admin@example.com** / **password**.

Reset the demo data at any time with `go run . migrate:fresh -n && go run . db:seed -n`.

## Test

```shell
go test ./...
```

Each test gets its own in-memory SQLite database.

## Where things live

| Path | What it holds |
| --- | --- |
| `routes/web.go` | Guest routes (login) and authenticated resource routes |
| `handlers/` | One package per resource: `dashboard`, `orders`, `orderstatuses`, `customers`, `products`, `profile`, `passwords`, `sessions` |
| `models/` | `User`, `Customer`, `Product`, `Order` |
| `charts/` | Bar and donut geometry computed in Go |
| `database/` | Migrations, factories, and the demo seeder |
| `resources/views/` | Layout, components, pages, error pages |
| `public/css/app.css` | The whole stylesheet |
| `tests/feature/` | HTTP feature tests |

To use PostgreSQL instead, swap `sqlite.Driver` for `postgres.Driver` in `bootstrap/app.go`, run `go mod tidy`, and point `DATABASE_URL` at your database.
