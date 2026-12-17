package seeders

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
)

var All = []laravel.Seeder{
	{Name: "database", Run: database, WithoutEvents: true},
}

var catalog = []struct {
	Name     string
	Category string
	Price    int64
}{
	{"Atlas Standing Desk", "Hardware", 64900},
	{"Orbit Monitor Arm", "Hardware", 12900},
	{"Nimbus Mechanical Keyboard", "Accessories", 15900},
	{"Drift Wireless Mouse", "Accessories", 5900},
	{"Pulse Noise-Cancelling Headset", "Accessories", 22900},
	{"Beacon 4K Webcam", "Hardware", 18900},
	{"Harbor USB-C Dock", "Hardware", 24900},
	{"Ledger Accounting Suite", "Software", 39900},
	{"Compass CRM Seat", "Software", 4900},
	{"Relay Team Chat Seat", "Software", 1200},
	{"Vault Backup Plan", "Software", 9900},
	{"Onboarding Workshop", "Services", 120000},
	{"Priority Support Plan", "Services", 49900},
	{"Ergo Chair Pro", "Hardware", 89900},
	{"Spark Desk Lamp", "Accessories", 7900},
	{"Summit Laptop Stand", "Accessories", 6900},
}

func database(ctx context.Context) error {
	if _, err := factories.User.Create(ctx, func(user *models.User) {
		user.Name = "Avery Admin"
		user.Email = "admin@example.com"
	}); err != nil {
		return err
	}

	products := make([]models.Product, 0, len(catalog))
	for i, item := range catalog {
		product, err := factories.Product.Create(ctx, func(p *models.Product) {
			p.Name = item.Name
			p.Category = item.Category
			p.PriceCents = item.Price
			p.SKU = fmt.Sprintf("NW-%04d", 1001+i)
		})
		if err != nil {
			return err
		}
		products = append(products, product)
	}

	customers, err := factories.Customer.CreateMany(ctx, 120)
	if err != nil {
		return err
	}

	return seedOrders(ctx, customers, products)
}

func seedOrders(ctx context.Context, customers []models.Customer, products []models.Product) error {
	now := date.Now(ctx)
	rng := rand.New(rand.NewPCG(7, 42))
	orders := make([]models.Order, 0, 1400)

	for day := 89; day >= 0; day-- {
		growth := 1 + float64(89-day)/60
		count := int(float64(6+rng.IntN(8)) * growth)

		for range count {
			product := products[rng.IntN(len(products))]
			quantity := int64(1 + rng.IntN(4))

			orders = append(orders, models.Order{
				Number:     fmt.Sprintf("NW-%06d", 100001+len(orders)),
				CustomerID: customers[rng.IntN(len(customers))].ID,
				ProductID:  product.ID,
				Quantity:   quantity,
				TotalCents: quantity * product.PriceCents,
				Status:     pickStatus(rng, day),
				PlacedAt:   now.AddDate(0, 0, -day).Add(-time.Duration(rng.IntN(86400)) * time.Second),
			})
		}
	}

	for start := 0; start < len(orders); start += 200 {
		end := min(start+200, len(orders))
		if err := model.InsertMany(ctx, orders[start:end]); err != nil {
			return err
		}
	}

	return nil
}

func pickStatus(rng *rand.Rand, day int) string {
	roll := rng.IntN(100)

	switch {
	case day < 3 && roll < 45:
		return models.StatusPending
	case roll < 6:
		return models.StatusRefunded
	case roll < 10:
		return models.StatusCancelled
	case day > 7 || roll < 50:
		return models.StatusShipped
	default:
		return models.StatusPaid
	}
}
