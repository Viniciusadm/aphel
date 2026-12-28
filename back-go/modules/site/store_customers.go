package site

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/tenant"
)

const (
	customersTable = "site_customers"
	sessionsTable  = "site_customer_sessions"
	tokensTable    = "site_customer_tokens"

	customerColumns = "SELECT id, email, name, email_verified_at IS NOT NULL, person_id, COALESCE(password_hash, '') FROM " + customersTable + " WHERE "
	liveToken       = " FROM " + tokensTable + " WHERE token_hash = ? AND purpose = ? AND used_at IS NULL AND expires_at > NOW(6)"
)

type account struct {
	site.Customer
	hash string
}

func scanAccount(row database.Row) (found account, err error) {
	return found, row.Scan(&found.ID, &found.Email, &found.Name, &found.Verified, &found.PersonID, &found.hash)
}

func accountOf(ctx context.Context, email string) (*account, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scanAccount, customerColumns+"email = ? AND deleted_at IS NULL", email)
}

func accountsOfPeople(ctx context.Context, people []string, most int) ([]account, error) {
	if len(people) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scanAccount, customerColumns+"person_id IN ("+database.Marks(len(people))+") AND password_hash IS NOT NULL AND deleted_at IS NULL "+
		"ORDER BY last_login_at DESC, created_at DESC, id LIMIT ?", append(database.Arguments(people), most)...)
}

type exportedCustomer struct {
	ID        string  `json:"id"`
	Email     string  `json:"email"`
	Name      string  `json:"name"`
	Verified  *string `json:"email_verified_at"`
	LastLogin *string `json:"last_login_at"`
	CreatedAt string  `json:"created_at"`
}

func exportCustomers(ctx context.Context, ids []string) ([]exportedCustomer, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found exportedCustomer, err error) {
		var verified, last *time.Time
		var created time.Time
		err = row.Scan(&found.ID, &found.Email, &found.Name, &verified, &last, &created)
		found.Verified, found.LastLogin, found.CreatedAt = offsetText(verified), offsetText(last), clock.Offset(created)
		return found, err
	}, "SELECT id, email, name, email_verified_at, last_login_at, created_at FROM "+customersTable+" WHERE id IN ("+database.Marks(len(ids))+") AND deleted_at IS NULL ORDER BY id", database.Arguments(ids)...)
}

func offsetText(moment *time.Time) *string {
	if moment == nil {
		return nil
	}
	text := clock.Offset(*moment)
	return &text
}

func insertCustomer(ctx context.Context, tx *database.Tx, customer *site.Customer, hash *string) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO "+customersTable+" (id, email, name, password_hash) VALUES (?, ?, ?, ?)", customer.ID, customer.Email, customer.Name, hash)
	return err
}

func insertSession(ctx context.Context, customer, digest string, ip, agent *string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, db, "INSERT INTO "+sessionsTable+" (id, customer_id, token_hash, ip, user_agent, expires_at) VALUES (?, ?, ?, ?, ?, NOW(6) + INTERVAL ? DAY)",
		clock.NewID(), customer, digest, ip, agent, sessionDays); err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE "+customersTable+" SET last_login_at = NOW(6) WHERE id = ?", customer)
	return err
}

type liveSession struct {
	account
	session string
	stale   bool
}

func sessionOf(ctx context.Context, digest string) (*liveSession, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found liveSession, err error) {
		return found, row.Scan(&found.ID, &found.Email, &found.Name, &found.Verified, &found.PersonID, &found.session, &found.stale)
	}, "SELECT c.id, c.email, c.name, c.email_verified_at IS NOT NULL, c.person_id, s.id, s.last_seen_at < NOW(6) - INTERVAL ? MINUTE FROM "+sessionsTable+" s JOIN "+customersTable+
		" c ON c.id = s.customer_id WHERE s.token_hash = ? AND s.revoked_at IS NULL AND s.expires_at > NOW(6) AND c.deleted_at IS NULL", touchMinutes, digest)
}

func execute(ctx context.Context, statement string, arguments ...any) error {
	db, err := tenant.DB(ctx)
	if err == nil {
		_, err = database.Exec(ctx, db, statement, arguments...)
	}
	return err
}

func extendSession(ctx context.Context, id string) error {
	return execute(ctx, "UPDATE "+sessionsTable+" SET last_seen_at = NOW(6), expires_at = NOW(6) + INTERVAL ? DAY WHERE id = ?", sessionDays, id)
}

func revokeSession(ctx context.Context, digest string) error {
	return execute(ctx, "UPDATE "+sessionsTable+" SET revoked_at = NOW(6) WHERE token_hash = ?", digest)
}

func replaceToken(ctx context.Context, customer string, purpose tokenPurpose, digest string) error {
	if err := execute(ctx, "UPDATE "+tokensTable+" SET used_at = NOW(6) WHERE customer_id = ? AND purpose = ? AND used_at IS NULL", customer, purpose); err != nil {
		return err
	}
	return execute(ctx, "INSERT INTO "+tokensTable+" (id, customer_id, purpose, token_hash, expires_at) VALUES (?, ?, ?, ?, NOW(6) + INTERVAL ? MINUTE)",
		clock.NewID(), customer, purpose, digest, int(purpose.lifetime()/time.Minute))
}

func tokenKnown(ctx context.Context, digest string, purpose tokenPurpose) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT customer_id"+liveToken, digest, purpose)
}

func redeemToken(ctx context.Context, digest string, purpose tokenPurpose) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	var customer string
	return customer, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		found, err := database.First(ctx, tx, database.Value[string], "SELECT customer_id"+liveToken+" FOR UPDATE", digest, purpose)
		if err != nil || found == nil {
			return err
		}
		customer = *found
		_, err = database.Exec(ctx, tx, "UPDATE "+tokensTable+" SET used_at = NOW(6) WHERE token_hash = ?", digest)
		return err
	})
}

func markVerified(ctx context.Context, customer string) error {
	return execute(ctx, "UPDATE "+customersTable+" SET email_verified_at = COALESCE(email_verified_at, NOW(6)), updated_at = NOW(6) WHERE id = ?", customer)
}

func revokeSessions(ctx context.Context, tx *database.Tx, customer string) error {
	_, err := database.Exec(ctx, tx, "UPDATE "+sessionsTable+" SET revoked_at = NOW(6) WHERE customer_id = ? AND revoked_at IS NULL", customer)
	return err
}

func storePassword(ctx context.Context, tx *database.Tx, customer, hash string) error {
	if _, err := database.Exec(ctx, tx, "UPDATE "+customersTable+" SET password_hash = ?, updated_at = NOW(6) WHERE id = ?", hash, customer); err != nil {
		return err
	}
	return revokeSessions(ctx, tx, customer)
}

func storeName(ctx context.Context, tx *database.Tx, customer, name string) error {
	_, err := database.Exec(ctx, tx, "UPDATE "+customersTable+" SET name = ?, updated_at = NOW(6) WHERE id = ?", name, customer)
	return err
}

func closeAccount(ctx context.Context, tx *database.Tx, customer string) (*account, error) {
	found, err := database.First(ctx, tx, scanAccount, customerColumns+"id = ? AND deleted_at IS NULL FOR UPDATE", customer)
	if err != nil || found == nil {
		return nil, err
	}
	if _, err := database.Exec(ctx, tx, "UPDATE "+customersTable+" SET email = ?, name = '', password_hash = NULL, deleted_at = NOW(6), updated_at = NOW(6) WHERE id = ?",
		customer+"@"+closedDomain, customer); err != nil {
		return nil, err
	}
	if err := revokeSessions(ctx, tx, customer); err != nil {
		return nil, err
	}
	_, err = database.Exec(ctx, tx, "DELETE FROM "+tokensTable+" WHERE customer_id = ?", customer)
	return found, err
}

func verifiedCustomer(ctx context.Context, id string) (*account, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scanAccount, customerColumns+"id = ? AND deleted_at IS NULL AND email_verified_at IS NOT NULL", id)
}

func linkPerson(ctx context.Context, q database.Querier, customer, person string) error {
	_, err := database.Exec(ctx, q, "UPDATE "+customersTable+" SET person_id = ? WHERE id = ? AND person_id IS NULL", person, customer)
	return err
}

func movePerson(ctx context.Context, tx *database.Tx, from, to string) (int64, error) {
	return database.Exec(ctx, tx, "UPDATE "+customersTable+" SET person_id = ? WHERE person_id = ?", to, from)
}

func forgetPerson(ctx context.Context, person string) error {
	return execute(ctx, "UPDATE "+customersTable+" SET person_id = NULL WHERE person_id = ?", person)
}
