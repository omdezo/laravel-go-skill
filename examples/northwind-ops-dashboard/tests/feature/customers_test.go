package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestCustomersCanBeSearched(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	client.Create(factories.Customer, func(c *models.Customer) { c.Name = "Ada Lovelace" })
	client.Create(factories.Customer, func(c *models.Customer) { c.Name = "Alan Turing" })

	client.ActingAs(&user).Get("/customers?search=lovelace").
		AssertOK().
		AssertSee("Ada Lovelace").
		AssertDontSee("Alan Turing")
}

func TestCustomersCanBeCreated(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Post("/customers", url.Values{
		"name": {"Grace Hopper"}, "email": {"GRACE@navy.mil"}, "company": {"US Navy"}, "city": {"Arlington"}, "country": {"USA"},
	}).AssertSessionHas("status", "Customer created.")

	client.AssertDatabaseHas("customers", db.Values{"name": "Grace Hopper", "email": "grace@navy.mil"})
}

func TestCustomerInputIsValidated(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	existing := client.Create(factories.Customer)

	client.ActingAs(&user).Post("/customers", url.Values{"email": {existing.Email}}).
		AssertInvalid("name", "email", "company", "city", "country").
		AssertInvalidMessage("email", "already been taken")
}

func TestCustomersCanBeUpdatedKeepingTheirEmail(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	customer := client.Create(factories.Customer)

	client.ActingAs(&user).Put(client.Route("customers.update", &customer), url.Values{
		"name": {"New Name"}, "email": {customer.Email}, "company": {"Acme"}, "city": {"Oslo"}, "country": {"Norway"},
	}).AssertValid().AssertRedirect(client.Route("customers.show", &customer))

	client.Refresh(&customer)
	if customer.Name != "New Name" || customer.City != "Oslo" {
		t.Fatalf("customer was not updated: %+v", customer)
	}
}

func TestCustomersCanBeDeleted(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	customer := client.Create(factories.Customer)

	client.ActingAs(&user).Delete(client.Route("customers.destroy", &customer)).AssertRedirect("/customers")
	client.AssertModelMissing(&customer)
}
