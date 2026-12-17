package orderstatuses

import (
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

type StatusForm struct {
	Status string `json:"status"`
}

func (f *StatusForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Status, rule.Required, rule.In(models.Statuses...)))
}

func Update(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r)
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[StatusForm]()
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Update(r, &order, map[string]any{"status": form.Status}); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("orders.show", &order).With("status", "Order marked as "+form.Status+".")
}
