package profile

import (
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

type ProfileForm struct {
	Name  string `json:"name"`
	Email string `json:"email" transform:"lowercase"`

	user *models.User
}

func (f *ProfileForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Email, rule.Required, rule.Email, model.Unique[models.User]().Ignore(f.user)),
	)
}

func Edit(r *web.Request) *web.Response {
	return web.View("profile.edit", models.CurrentUser(r))
}

func Update(r *web.Request) *web.Response {
	user := models.CurrentUser(r)

	form := ProfileForm{user: user}
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}

	user.Name, user.Email = form.Name, form.Email
	if err := model.Save(r, user); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("profile.edit").With("status", "Profile saved.")
}
