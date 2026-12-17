package customers

import (
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

type Filters struct {
	Search string `json:"search"`
}

type IndexPage struct {
	Filters   Filters
	Customers *pagination.Paginator[models.Customer]
	Total     int
}

type FormPage struct {
	Customer models.Customer
	Editing  bool
}

type ShowPage struct {
	Customer   models.Customer
	Orders     []models.Order
	Lifetime   int64
	OrderCount int
}

type CustomerForm struct {
	Name    string `json:"name"`
	Email   string `json:"email" transform:"lowercase"`
	Company string `json:"company"`
	City    string `json:"city"`
	Country string `json:"country"`

	ignore *models.Customer
}

func (f *CustomerForm) Rules() validation.Rules {
	unique := model.Unique[models.Customer]()
	if f.ignore != nil {
		unique = unique.Ignore(f.ignore)
	}

	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Email, rule.Required, rule.Email, unique),
		rule.Field(&f.Company, rule.Required, rule.Max(120)),
		rule.Field(&f.City, rule.Required, rule.Max(80)),
		rule.Field(&f.Country, rule.Required, rule.Max(80)),
	)
}

func Index(r *web.Request) *web.Response {
	filters, err := r.Query[Filters]()
	if err != nil {
		return web.Fail(err)
	}

	customers, err := model.Query[models.Customer]().
		When(filters.Search != "", func(q *model.Builder[models.Customer]) *model.Builder[models.Customer] {
			return q.WhereGroup(func(q *model.Builder[models.Customer]) *model.Builder[models.Customer] {
				return q.WhereLike("name", "%"+filters.Search+"%", false).
					OrWhereLike("email", "%"+filters.Search+"%", false).
					OrWhereLike("company", "%"+filters.Search+"%", false)
			})
		}).
		OrderBy("name").
		OrderBy("id").
		Paginate(r, r.Page(12))
	if err != nil {
		return web.Fail(err)
	}

	total, err := model.Query[models.Customer]().Count(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.View("customers.index", IndexPage{Filters: filters, Customers: customers.WithQueryString(), Total: total})
}

func Create(r *web.Request) *web.Response {
	return web.View("customers.form", FormPage{})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[CustomerForm]()
	if err != nil {
		return web.Fail(err)
	}

	customer := models.Customer{Name: form.Name, Email: form.Email, Company: form.Company, City: form.City, Country: form.Country}
	if err := model.Create(r, &customer); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("customers.show", &customer).With("status", "Customer created.")
}

func Show(r *web.Request) *web.Response {
	customer, err := model.FromRoute[models.Customer](r)
	if err != nil {
		return web.Fail(err)
	}

	orders, err := model.Query[models.Order]().WhereBelongsTo(&customer).With("product").Latest("placed_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	var lifetime int64
	for _, o := range orders {
		if o.CountsAsRevenue() {
			lifetime += o.TotalCents
		}
	}

	return web.View("customers.show", ShowPage{Customer: customer, Orders: orders, Lifetime: lifetime, OrderCount: len(orders)})
}

func Edit(r *web.Request) *web.Response {
	customer, err := model.FromRoute[models.Customer](r)
	if err != nil {
		return web.Fail(err)
	}

	return web.View("customers.form", FormPage{Customer: customer, Editing: true})
}

func Update(r *web.Request) *web.Response {
	customer, err := model.FromRoute[models.Customer](r)
	if err != nil {
		return web.Fail(err)
	}

	form := CustomerForm{ignore: &customer}
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}

	customer.Name, customer.Email, customer.Company, customer.City, customer.Country = form.Name, form.Email, form.Company, form.City, form.Country
	if err := model.Save(r, &customer); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("customers.show", &customer).With("status", "Customer updated.")
}

func Destroy(r *web.Request) *web.Response {
	customer, err := model.FromRoute[models.Customer](r)
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &customer); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("customers.index").With("status", "Customer deleted.")
}
