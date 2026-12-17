package dashboard

import (
	"strconv"

	"go.laravel.com/number"

	"app/models"
)

func revenueOf(orders []models.Order) int64 {
	var total int64
	for _, o := range orders {
		if o.CountsAsRevenue() {
			total += o.TotalCents
		}
	}

	return total
}

func paidCount(orders []models.Order) int64 {
	var n int64
	for _, o := range orders {
		if o.CountsAsRevenue() {
			n++
		}
	}

	return n
}

func change(current, previous int64) float64 {
	if previous == 0 {
		return 0
	}

	return 100 * float64(current-previous) / float64(previous)
}

func safeDiv(a, b int64) int64 {
	if b == 0 {
		return 0
	}

	return a / b
}

func money(cents int64) string {
	return number.Cents(cents, "USD")
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
