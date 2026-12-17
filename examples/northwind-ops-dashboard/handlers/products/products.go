package products

import (
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

var Categories = []string{"Hardware", "Software", "Services", "Accessories"}

type Filters struct {
	Category string `json:"category"`
	Search   string `json:"search"`
}

func (f *Filters) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Category, rule.In(Categories...)))
}

type IndexPage struct {
	Filters    Filters
	Categories []string
	Products   *pagination.Paginator[models.Product]
}

type FormPage struct {
	Product    models.Product
	Price      string
	Categories []string
	Editing    bool
}

type ProductForm struct {
	Name     string  `json:"name"`
	SKU      string  `json:"sku" transform:"uppercase"`
	Category string  `json:"category"`
	Price    float64 `json:"price"`
	Stock    int64   `json:"stock"`
	Active   bool    `json:"active"`

	ignore *models.Product
}

func (f *ProductForm) Rules() validation.Rules {
	unique := model.Unique[models.Product]("sku")
	if f.ignore != nil {
		unique = unique.Ignore(f.ignore)
	}

	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.SKU, rule.Required, rule.Max(32), unique),
		rule.Field(&f.Category, rule.Required, rule.In(Categories...)),
		rule.Field(&f.Price, rule.Required, rule.Min(0.0), rule.Max(1000000.0)),
		rule.Field(&f.Stock, rule.Min(int64(0))),
	)
}

func (f ProductForm) apply(p *models.Product) {
	p.Name, p.SKU, p.Category, p.Stock, p.Active = f.Name, f.SKU, f.Category, f.Stock, f.Active
	p.PriceCents = int64(f.Price*100 + 0.5)
}

func Index(r *web.Request) *web.Response {
	filters, err := r.Query[Filters]()
	if err != nil {
		return web.Fail(err)
	}

	products, err := model.Query[models.Product]().
		When(filters.Category != "", func(q *model.Builder[models.Product]) *model.Builder[models.Product] {
			return q.WhereEq("category", filters.Category)
		}).
		When(filters.Search != "", func(q *model.Builder[models.Product]) *model.Builder[models.Product] {
			return q.WhereGroup(func(q *model.Builder[models.Product]) *model.Builder[models.Product] {
				return q.WhereLike("name", "%"+filters.Search+"%", false).OrWhereLike("sku", "%"+filters.Search+"%", false)
			})
		}).
		OrderBy("name").
		OrderBy("id").
		Paginate(r, r.Page(10))
	if err != nil {
		return web.Fail(err)
	}

	return web.View("products.index", IndexPage{Filters: filters, Categories: Categories, Products: products.WithQueryString()})
}

func Create(r *web.Request) *web.Response {
	return web.View("products.form", FormPage{Product: models.Product{Active: true}, Categories: Categories})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[ProductForm]()
	if err != nil {
		return web.Fail(err)
	}

	var product models.Product
	form.apply(&product)
	if err := model.Create(r, &product); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("products.index").With("status", "Product created.")
}

func Edit(r *web.Request) *web.Response {
	product, err := model.FromRoute[models.Product](r)
	if err != nil {
		return web.Fail(err)
	}

	return web.View("products.form", FormPage{Product: product, Price: dollars(product.PriceCents), Categories: Categories, Editing: true})
}

func Update(r *web.Request) *web.Response {
	product, err := model.FromRoute[models.Product](r)
	if err != nil {
		return web.Fail(err)
	}

	form := ProductForm{ignore: &product}
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}

	form.apply(&product)
	if err := model.Save(r, &product); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("products.index").With("status", "Product updated.")
}

func Destroy(r *web.Request) *web.Response {
	product, err := model.FromRoute[models.Product](r)
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &product); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("products.index").With("status", "Product deleted.")
}
