package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCustomersTable(ctx context.Context) error {
	return schema.Create(ctx, "customers", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email").Unique()
		table.String("company")
		table.String("city")
		table.String("country")
		table.Timestamps()
	})
}

func createProductsTable(ctx context.Context) error {
	return schema.Create(ctx, "products", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("sku").Unique()
		table.String("category").Index()
		table.BigInteger("price_cents")
		table.BigInteger("stock")
		table.Boolean("active").Default(true)
		table.Timestamps()
	})
}

func createOrdersTable(ctx context.Context) error {
	return schema.Create(ctx, "orders", func(table *schema.Blueprint) {
		table.ID()
		table.String("number").Unique()
		table.ForeignID("customer_id").Constrained().CascadeOnDelete()
		table.ForeignID("product_id").Constrained().CascadeOnDelete()
		table.BigInteger("quantity")
		table.BigInteger("total_cents")
		table.String("status").Index()
		table.Timestamp("placed_at").Index()
		table.Timestamps()
	})
}
