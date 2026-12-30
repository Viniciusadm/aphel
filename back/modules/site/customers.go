package site

import (
	"context"
	"errors"
	"strings"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/tenant"
)

const (
	sessionDays       = 30
	touchMinutes      = 5
	shortestPassword  = 8
	longestPassword   = 200
	longestName       = 200
	longestAgent      = 255
	identifierTrials  = 10
	closedDomain      = "closed.invalid"
	customerCreated   = "site.customer.created"
	customerUpdated   = "site.customer.updated"
	customerDeleted   = "site.customer.deleted"
	customerActorKind = "site_customer"
)

type tokenPurpose string

const (
	verifying tokenPurpose = "verify"
	resetting tokenPurpose = "reset"
	magic     tokenPurpose = "magic"
	inviting  tokenPurpose = "invite"
)

func (p tokenPurpose) lifetime() time.Duration {
	return map[tokenPurpose]time.Duration{verifying: 72 * time.Hour, resetting: time.Hour, magic: 20 * time.Minute, inviting: 168 * time.Hour}[p]
}

var errEmailTaken = errors.New("email taken")

type invalidSignUp struct{ field string }

func (i *invalidSignUp) Error() string { return "invalid " + i.field }

func normalEmail(written string) string {
	email := asciiLower(strings.TrimSpace(written))
	if !strings.Contains(email, "@") || strings.HasPrefix(email, "@") || strings.HasSuffix(email, "@") {
		return ""
	}
	return email
}

func asciiLower(written string) string {
	return strings.Map(func(letter rune) rune {
		if letter >= 'A' && letter <= 'Z' {
			return letter + 'a' - 'A'
		}
		return letter
	}, written)
}

func validPassword(password string) bool {
	length := len([]rune(password))
	return length >= shortestPassword && length <= longestPassword
}

func cleanName(written string) string {
	name := []rune(strings.Join(strings.Fields(written), " "))
	return string(name[:min(len(name), longestName)])
}

func asCustomer(ctx context.Context, id string) context.Context {
	return access.With(ctx, access.System().ActingAs(customerActorKind, id))
}

func announceCustomer(ctx context.Context, tx *database.Tx, id, event string, changes ...change.Field) error {
	shown := make([]object, len(changes))
	for index, changed := range changes {
		shown[index] = object{"field": changed.Field, "old": changed.Old, "new": changed.New}
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: site.CustomerType, ID: id}, Type: event, Payload: object{"changes": shown}, Changes: changes,
	})
}

func signUp(ctx context.Context, name, email string, password *string) (*site.Customer, error) {
	customer := &site.Customer{ID: clock.NewID(), Name: cleanName(name), Email: normalEmail(email)}
	if customer.Name == "" {
		return nil, &invalidSignUp{"name"}
	}
	if customer.Email == "" {
		return nil, &invalidSignUp{"email"}
	}
	var hash *string
	if password != nil {
		if !validPassword(*password) {
			return nil, &invalidSignUp{"password"}
		}
		hashed := auth.HashPassword(*password)
		hash = &hashed
	}
	if known, err := accountOf(ctx, customer.Email); err != nil || known != nil {
		return nil, errors.Join(err, taken(known != nil))
	}
	err := inTransaction(asCustomer(ctx, customer.ID), func(ctx context.Context, tx *database.Tx) error {
		if err := insertCustomer(ctx, tx, customer, hash); err != nil {
			return errors.Join(err, taken(database.Duplicated(err)))
		}
		return announceCustomer(ctx, tx, customer.ID, customerCreated, change.Field{Field: "name", New: customer.Name}, change.Field{Field: "email", New: customer.Email})
	})
	if err != nil {
		return nil, err
	}
	return customer, nil
}

func taken(known bool) error {
	if known {
		return errEmailTaken
	}
	return nil
}

func inTransaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return work(ctx, tx) })
}

func authenticate(ctx context.Context, email, password string) (*site.Customer, error) {
	if email = normalEmail(email); email == "" {
		return nil, nil
	}
	known, err := accountOf(ctx, email)
	if err != nil {
		return nil, err
	}
	if known == nil {
		auth.HashPassword(password)
		return nil, nil
	}
	if known.hash == "" || !auth.VerifyPassword(password, known.hash) {
		return nil, nil
	}
	return &known.Customer, nil
}

func authenticateAny(ctx context.Context, people []string, password string) (*site.Customer, error) {
	candidates, err := accountsOfPeople(ctx, people, identifierTrials)
	if err != nil {
		return nil, err
	}
	var found *site.Customer
	for slot := range identifierTrials {
		if slot >= len(candidates) {
			auth.HashPassword(password)
		} else if auth.VerifyPassword(password, candidates[slot].hash) && found == nil {
			found = &candidates[slot].Customer
		}
	}
	return found, nil
}

func startSession(ctx context.Context, customer string, ip *string, agent string) (string, error) {
	token, digest := auth.IssueToken()
	var kept *string
	if agent != "" {
		letters := []rune(agent)
		agent = string(letters[:min(len(letters), longestAgent)])
		kept = &agent
	}
	return token, insertSession(ctx, customer, digest, ip, kept)
}

func currentCustomer(ctx context.Context, token string) (*site.Customer, error) {
	session, err := sessionOf(ctx, auth.TokenDigest(token))
	if err != nil || session == nil {
		return nil, err
	}
	if session.stale {
		if err := extendSession(ctx, session.session); err != nil {
			return nil, err
		}
	}
	return &session.Customer, nil
}

func issueToken(ctx context.Context, customer string, purpose tokenPurpose) (string, error) {
	token, digest := auth.IssueToken()
	return token, replaceToken(ctx, customer, purpose, digest)
}

func redeem(ctx context.Context, token string, purposes ...tokenPurpose) (string, error) {
	for _, purpose := range purposes {
		if customer, err := redeemToken(ctx, auth.TokenDigest(token), purpose); err != nil || customer != "" {
			return customer, err
		}
	}
	return "", nil
}

func redeemable(ctx context.Context, token string, purposes ...tokenPurpose) (bool, error) {
	for _, purpose := range purposes {
		if known, err := tokenKnown(ctx, auth.TokenDigest(token), purpose); err != nil || known {
			return known, err
		}
	}
	return false, nil
}

func setPassword(ctx context.Context, customer, password string) error {
	hash := auth.HashPassword(password)
	return inTransaction(asCustomer(ctx, customer), func(ctx context.Context, tx *database.Tx) error {
		if err := storePassword(ctx, tx, customer, hash); err != nil {
			return err
		}
		return announceCustomer(ctx, tx, customer, customerUpdated, change.Redacted("password"))
	})
}

func renameCustomer(ctx context.Context, customer *site.Customer, written string) error {
	name := cleanName(written)
	if name == "" || name == customer.Name {
		return nil
	}
	return inTransaction(asCustomer(ctx, customer.ID), func(ctx context.Context, tx *database.Tx) error {
		if err := storeName(ctx, tx, customer.ID, name); err != nil {
			return err
		}
		return announceCustomer(ctx, tx, customer.ID, customerUpdated, change.Field{Field: "name", Old: customer.Name, New: name})
	})
}

func closeCustomer(ctx context.Context, id string) (closed bool, err error) {
	return closed, inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		found, err := closeAccount(ctx, tx, id)
		if err != nil || found == nil {
			return err
		}
		closed = true
		return announceCustomer(ctx, tx, id, customerDeleted, change.Field{Field: "email", Old: found.Email}, change.Field{Field: "name", Old: found.Name})
	})
}

func endSession(ctx context.Context, token string) error {
	return revokeSession(ctx, auth.TokenDigest(token))
}
