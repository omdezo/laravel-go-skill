package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestGuestsAreSentToTheLoginPage(t *testing.T) {
	client := tests.New(t)

	client.Get("/dashboard").AssertRedirect("/login")
	client.Get("/login").AssertOK().AssertSee("Welcome back")
}

func TestUsersCanLogIn(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).
		AssertRedirect("/dashboard").
		AssertAuthenticatedAs(&user)
}

func TestWrongPasswordsAreRejected(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"wrong"}}).
		AssertInvalid("email").
		AssertGuest()
}

func TestUsersCanLogOut(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertRedirect("/dashboard")
	client.Post("/logout", nil).AssertRedirect("/login").AssertGuest()
}
