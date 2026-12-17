package models

import (
	"time"

	"go.laravel.com/model"
)

const (
	StatusPending   = "pending"
	StatusPaid      = "paid"
	StatusShipped   = "shipped"
	StatusRefunded  = "refunded"
	StatusCancelled = "cancelled"
)

var Statuses = []string{StatusPending, StatusPaid, StatusShipped, StatusRefunded, StatusCancelled}

type Order struct {
	model.Model

	ID         int64     `json:"id"`
	Number     string    `json:"number"`
	CustomerID int64     `json:"customer_id"`
	ProductID  int64     `json:"product_id"`
	Quantity   int64     `json:"quantity"`
	TotalCents int64     `json:"total_cents"`
	Status     string    `json:"status"`
	PlacedAt   time.Time `json:"placed_at"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`

	Customer *Customer `json:"customer,omitzero" model:"belongs_to"`
	Product  *Product  `json:"product,omitzero" model:"belongs_to"`
}

func (o Order) CountsAsRevenue() bool {
	return o.Status == StatusPaid || o.Status == StatusShipped
}

func StatusTone(status string) string {
	switch status {
	case StatusPaid:
		return "green"
	case StatusShipped:
		return "blue"
	case StatusPending:
		return "amber"
	case StatusRefunded:
		return "violet"
	default:
		return "gray"
	}
}
