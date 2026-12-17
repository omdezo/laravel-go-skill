package orders

import (
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

type Filters struct {
	Status string `json:"status"`
	Search string `json:"search"`
}

func (f *Filters) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Status, rule.In(models.Statuses...)))
}

type IndexPage struct {
	Filters  Filters
	Statuses []string
	Counts   map[string]int
	All      int
	Orders   *pagination.Paginator[models.Order]
}

type ShowPage struct {
	Order    models.Order
	Statuses []string
}

func Index(r *web.Request) *web.Response {
	filters, err := r.Query[Filters]()
	if err != nil {
		return web.Fail(err)
	}

	orders, err := model.Query[models.Order]().
		With("customer", "product").
		WhereEqIf(filters.Status != "", "status", filters.Status).
		When(filters.Search != "", func(q *model.Builder[models.Order]) *model.Builder[models.Order] {
			return q.WhereLike("number", "%"+filters.Search+"%", false)
		}).
		Latest("placed_at").
		OrderByDesc("id").
		Paginate(r, r.Page(15))
	if err != nil {
		return web.Fail(err)
	}

	counts := map[string]int{}
	all := 0
	for _, status := range models.Statuses {
		n, err := model.Query[models.Order]().WhereEq("status", status).Count(r)
		if err != nil {
			return web.Fail(err)
		}
		counts[status] = n
		all += n
	}

	return web.View("orders.index", IndexPage{
		Filters:  filters,
		Statuses: models.Statuses,
		Counts:   counts,
		All:      all,
		Orders:   orders.WithQueryString(),
	})
}

func Show(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r)
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Load(r, &order, "customer", "product"); err != nil {
		return web.Fail(err)
	}

	return web.View("orders.show", ShowPage{Order: order, Statuses: models.Statuses})
}
