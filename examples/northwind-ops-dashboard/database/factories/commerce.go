package factories

import (
	"strings"
	"time"

	"go.laravel.com/factory"
	"go.laravel.com/str"

	"app/models"
)

var Customer = factory.New(func(fake *factory.Faker) models.Customer {
	return models.Customer{
		Name:      fake.Name(),
		Email:     fake.Unique().Email(),
		Company:   fake.Company(),
		City:      fake.City(),
		Country:   fake.Country(),
		CreatedAt: fake.Past(120 * 24 * time.Hour),
	}
})

var Product = factory.New(func(fake *factory.Faker) models.Product {
	return models.Product{
		Name:       str.Headline(fake.Words(2)),
		SKU:        strings.ToUpper(fake.Alphanumeric(8)),
		Category:   fake.Pick("Hardware", "Software", "Services", "Accessories"),
		PriceCents: int64(fake.Number(900, 49900)),
		Stock:      int64(fake.Number(0, 400)),
		Active:     true,
	}
})

var Order = factory.New(func(fake *factory.Faker) models.Order {
	quantity := int64(fake.Number(1, 5))

	return models.Order{
		Number:     "NW-" + strings.ToUpper(fake.Alphanumeric(8)),
		Quantity:   quantity,
		TotalCents: quantity * int64(fake.Number(900, 49900)),
		Status:     fake.Pick(models.Statuses...),
		PlacedAt:   fake.Past(90 * 24 * time.Hour),
	}
})
