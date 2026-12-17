package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/customers"
	"app/handlers/dashboard"
	"app/handlers/orders"
	"app/handlers/orderstatuses"
	"app/handlers/passwords"
	"app/handlers/products"
	"app/handlers/profile"
	"app/handlers/sessions"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Redirect("/", "/dashboard")

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store).Name("login.store")
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", sessions.Destroy).Name("logout")

		route.Get("/dashboard", dashboard.Show).Name("dashboard")

		route.Resource("customers", routing.Resource{
			Index:   customers.Index,
			Create:  customers.Create,
			Store:   customers.Store,
			Show:    customers.Show,
			Edit:    customers.Edit,
			Update:  customers.Update,
			Destroy: customers.Destroy,
		})

		route.Resource("products", routing.Resource{
			Index:   products.Index,
			Create:  products.Create,
			Store:   products.Store,
			Edit:    products.Edit,
			Update:  products.Update,
			Destroy: products.Destroy,
		})

		route.Resource("orders", routing.Resource{
			Index: orders.Index,
			Show:  orders.Show,
		})
		route.Put("/orders/{order}/status", orderstatuses.Update).Name("orders.status.update")

		route.Get("/profile", profile.Edit).Name("profile.edit")
		route.Put("/profile", profile.Update).Name("profile.update")
		route.Put("/profile/password", passwords.Update).Name("password.update")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
