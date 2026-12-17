package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestProductsStorePricesInCents(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Post("/products", url.Values{
		"name": {"Desk Lamp"}, "sku": {"lamp-1"}, "category": {"Accessories"}, "price": {"19.99"}, "stock": {"4"}, "active": {"1"},
	}).AssertRedirect("/products")

	client.AssertDatabaseHas("products", db.Values{"sku": "LAMP-1", "price_cents": 1999, "stock": 4, "active": true})
}

func TestProductsRejectUnknownCategories(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Post("/products", url.Values{
		"name": {"Lamp"}, "sku": {"L-2"}, "category": {"Toys"}, "price": {"5"},
	}).AssertInvalid("category")
}

func TestOrdersCanBeFilteredByStatus(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	customer := client.Create(factories.Customer)
	product := client.Create(factories.Product)
	for _, status := range []string{models.StatusPending, models.StatusShipped} {
		client.Create(factories.Order, func(o *models.Order) {
			o.CustomerID, o.ProductID, o.Status, o.Number = customer.ID, product.ID, status, "NW-"+status
		})
	}

	client.ActingAs(&user).Get("/orders?status=pending").
		AssertOK().
		AssertSee("NW-pending").
		AssertDontSee("NW-shipped")
}

func TestOrderStatusCanBeChanged(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	order := client.Create(factories.Order.For(client.Create(factories.Customer)).For(client.Create(factories.Product)), func(o *models.Order) {
		o.Status = models.StatusPending
	})

	client.ActingAs(&user).Put(client.Route("orders.status.update", &order), url.Values{"status": {"shipped"}}).
		AssertValid()
	client.AssertDatabaseHas("orders", db.Values{"id": order.ID, "status": "shipped"})

	client.ActingAs(&user).Put(client.Route("orders.status.update", &order), url.Values{"status": {"lost"}}).
		AssertInvalid("status")
}
