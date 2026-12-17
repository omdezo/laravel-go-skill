package dashboard

import (
	"cmp"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/charts"
	"app/models"
)

const window = 30

type Metric struct {
	Label  string
	Value  string
	Change float64
	Hint   string
}

type TopProduct struct {
	Product models.Product
	Units   int64
	Revenue int64
	Share   float64
}

type Page struct {
	Metrics     []Metric
	Revenue     charts.BarChart
	Statuses    []charts.Segment
	OrderCount  int
	Radius      float64
	TopProducts []TopProduct
	Recent      []models.Order
	LowStock    []models.Product
}

func Show(r *web.Request) *web.Response {
	now := date.Now(r)
	since := now.AddDate(0, 0, -2*window)

	orders, err := model.Query[models.Order]().WhereGe("placed_at", since).Get(r)
	if err != nil {
		return web.Fail(err)
	}

	current, previous := split(orders, now.AddDate(0, 0, -window))

	newCustomers, err := countCustomersSince(r, now.AddDate(0, 0, -window), now)
	if err != nil {
		return web.Fail(err)
	}
	priorCustomers, err := countCustomersSince(r, since, now.AddDate(0, 0, -window))
	if err != nil {
		return web.Fail(err)
	}

	top, err := topProducts(r, current)
	if err != nil {
		return web.Fail(err)
	}

	recent, err := model.Query[models.Order]().With("customer", "product").Latest("placed_at").Limit(8).Get(r)
	if err != nil {
		return web.Fail(err)
	}

	lowStock, err := model.Query[models.Product]().WhereLt("stock", models.LowStock).OrderBy("stock").Limit(5).Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.View("dashboard", Page{
		Metrics:     metrics(current, previous, newCustomers, priorCustomers),
		Revenue:     charts.Bars(dailyRevenue(current, now), 760, 330),
		Statuses:    charts.Donut(statusCounts(current), models.StatusTone),
		OrderCount:  len(current),
		Radius:      charts.Radius(),
		TopProducts: top,
		Recent:      recent,
		LowStock:    lowStock,
	})
}

func split(orders []models.Order, boundary time.Time) (current, previous []models.Order) {
	for _, o := range orders {
		if o.PlacedAt.Before(boundary) {
			previous = append(previous, o)
		} else {
			current = append(current, o)
		}
	}

	return current, previous
}

func countCustomersSince(r *web.Request, from, to time.Time) (int, error) {
	return model.Query[models.Customer]().WhereGe("created_at", from).WhereLt("created_at", to).Count(r)
}

func metrics(current, previous []models.Order, customers, priorCustomers int) []Metric {
	revenue, prevRevenue := revenueOf(current), revenueOf(previous)
	paid, prevPaid := paidCount(current), paidCount(previous)

	return []Metric{
		{Label: "Revenue", Value: money(revenue), Change: change(revenue, prevRevenue), Hint: "Paid and shipped, last 30 days"},
		{Label: "Orders", Value: itoa(int64(len(current))), Change: change(int64(len(current)), int64(len(previous))), Hint: "All statuses, last 30 days"},
		{Label: "Avg. order value", Value: money(safeDiv(revenue, paid)), Change: change(safeDiv(revenue, paid), safeDiv(prevRevenue, prevPaid)), Hint: "Revenue per paid order"},
		{Label: "New customers", Value: itoa(int64(customers)), Change: change(int64(customers), int64(priorCustomers)), Hint: "Signed up in the last 30 days"},
	}
}

func dailyRevenue(orders []models.Order, now time.Time) []charts.Point {
	byDay := map[string]int64{}
	for _, o := range orders {
		if o.CountsAsRevenue() {
			byDay[o.PlacedAt.Format(time.DateOnly)] += o.TotalCents / 100
		}
	}

	points := make([]charts.Point, 0, window)
	for day := window - 1; day >= 0; day-- {
		d := now.AddDate(0, 0, -day)
		points = append(points, charts.Point{Label: d.Format("Jan 2"), Value: byDay[d.Format(time.DateOnly)]})
	}

	return points
}

func statusCounts(orders []models.Order) []charts.Point {
	counts := map[string]int64{}
	for _, o := range orders {
		counts[o.Status]++
	}

	points := make([]charts.Point, 0, len(models.Statuses))
	for _, s := range models.Statuses {
		if counts[s] > 0 {
			points = append(points, charts.Point{Label: s, Value: counts[s]})
		}
	}

	return points
}

func topProducts(r *web.Request, orders []models.Order) ([]TopProduct, error) {
	totals := map[int64]*TopProduct{}
	for _, o := range orders {
		if !o.CountsAsRevenue() {
			continue
		}
		t, ok := totals[o.ProductID]
		if !ok {
			t = &TopProduct{}
			totals[o.ProductID] = t
		}
		t.Units += o.Quantity
		t.Revenue += o.TotalCents
	}

	ids := make([]int64, 0, len(totals))
	for id := range totals {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b int64) int { return cmp.Compare(totals[b].Revenue, totals[a].Revenue) })
	ids = ids[:min(5, len(ids))]

	products, err := model.FindMany[models.Product](r, ids)
	if err != nil {
		return nil, err
	}

	top := make([]TopProduct, 0, len(ids))
	for _, id := range ids {
		for _, p := range products {
			if p.ID == id {
				t := *totals[id]
				t.Product = p
				t.Share = 100 * float64(t.Revenue) / float64(max(totals[ids[0]].Revenue, 1))
				top = append(top, t)
			}
		}
	}

	return top, nil
}
