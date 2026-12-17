package feature_test

import (
	"testing"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestTheDashboardShowsStoreMetrics(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	customer := client.Create(factories.Customer)
	product := client.Create(factories.Product, func(p *models.Product) { p.Name = "Atlas Desk"; p.PriceCents = 50000 })

	client.Create(factories.Order, func(o *models.Order) {
		o.CustomerID, o.ProductID = customer.ID, product.ID
		o.Quantity, o.TotalCents, o.Status = 2, 100000, models.StatusPaid
		o.PlacedAt = client.Now()
	})

	client.ActingAs(&user).Get("/dashboard").
		AssertOK().
		AssertViewIs("dashboard").
		AssertViewHas("Metrics.0.Value", "$1,000.00").
		AssertViewHas("OrderCount", 1).
		AssertViewHas("TopProducts.0.Product.Name", "Atlas Desk").
		AssertSee(customer.Name)
}

func TestTheDashboardRendersWithNoOrders(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/dashboard").AssertOK().AssertSee("No sales yet.")
}
