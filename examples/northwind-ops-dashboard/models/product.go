package models

import (
	"time"

	"go.laravel.com/model"
)

type Product struct {
	model.Model

	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	SKU        string    `json:"sku" db:"sku"`
	Category   string    `json:"category"`
	PriceCents int64     `json:"price_cents"`
	Stock      int64     `json:"stock"`
	Active     bool      `json:"active"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

const LowStock = 10

func (p Product) IsLowStock() bool {
	return p.Stock < LowStock
}
