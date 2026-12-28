package site

import (
	"context"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/people"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const personPurged = "people.person.purged"

func personWith(ctx context.Context, email string) (string, error) {
	found, _, err := records.Rows(ctx, people.Record, &query.Query{Filter: query.Where("email", query.Eq, strings.ToLower(email)), Limit: 1})
	if err != nil || len(found) == 0 {
		return "", err
	}
	id, _ := found[0]["id"].(string)
	return id, nil
}

func ownerScope(ctx context.Context, owner string) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := app.LoadScope(ctx, owner)
	if err != nil || stored == nil {
		return nil, err
	}
	scope := access.NewFullScope(owner, access.SystemRole)
	scope.TeamIDs, scope.Modules, scope.Extension = stored.TeamIDs, stored.Modules, stored.Extension
	return scope, nil
}

func tryLink(ctx context.Context, id string) error {
	_, settings, err := settingsOf(ctx)
	if err != nil || !settings.LinkPeople {
		return err
	}
	if known, err := enabled(ctx, people.Key); err != nil || !known {
		return err
	}
	customer, err := verifiedCustomer(ctx, id)
	if err != nil || customer == nil || customer.PersonID != nil {
		return err
	}
	person, err := personWith(asCustomer(ctx, id), customer.Email)
	if err != nil {
		return err
	}
	if person != "" {
		db, err := tenant.DB(ctx)
		if err != nil {
			return err
		}
		return linkPerson(ctx, db, id, person)
	}
	if settings.PeopleOwner == nil {
		return nil
	}
	return createPerson(ctx, &customer.Customer, *settings.PeopleOwner)
}

func createPerson(ctx context.Context, customer *site.Customer, owner string) error {
	scope, err := ownerScope(ctx, owner)
	if err != nil {
		return err
	}
	if scope == nil {
		slog.WarnContext(ctx, "the owner of site contacts is not an active user", "owner", owner)
		return nil
	}
	values := record.Values{"email": customer.Email, "owner_id": owner}
	words := strings.Fields(customer.Name)
	values["first_name"] = ""
	if len(words) > 0 {
		values["first_name"] = words[0]
	}
	if len(words) > 1 {
		values["last_name"] = strings.Join(words[1:], " ")
	}
	circumstances := change.From(ctx)
	circumstances.IP = nil
	return inTransaction(change.With(access.With(ctx, scope), circumstances), func(ctx context.Context, tx *database.Tx) error {
		created, err := people.CreateIn(ctx, tx, &records.Input{Values: values, Custom: record.Values{}})
		if err != nil {
			return err
		}
		return linkPerson(ctx, tx, customer.ID, created.Record.ID)
	})
}

func linkToPerson(ctx context.Context, customer string) {
	if err := tryLink(ctx, customer); err != nil {
		slog.WarnContext(ctx, "could not link the site customer to a person", "error", err, "customer_id", customer)
	}
}

type personMerges struct{}

func (personMerges) Move(ctx context.Context, tx *database.Tx, kind, from, to string) (map[string]int64, error) {
	if kind != people.Record {
		return nil, nil
	}
	moved, err := movePerson(ctx, tx, from, to)
	if err != nil || moved == 0 {
		return nil, err
	}
	return map[string]int64{customersTable: moved}, nil
}
