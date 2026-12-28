package money

import (
	"cmp"
	"context"
	"time"

	"aphel/access"
	"aphel/clock"
	contract "aphel/contracts/money"
	"aphel/database"
	"aphel/fault"
	"aphel/table"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

const (
	manual      = "manual"
	integration = "integration"
	frankfurter = "frankfurter"
)

type Rate struct {
	ID        string          `json:"id" db:"id,key"`
	Currency  string          `json:"currency" db:"currency,fixed"`
	Effective clock.Day       `json:"effective_date" db:"effective_date"`
	Rate      decimal.Decimal `json:"rate" db:"rate"`
	Source    string          `json:"source" db:"source"`
	Provider  *string         `json:"provider" db:"provider"`
	CreatedBy *string         `json:"created_by" db:"created_by,fixed"`
	CreatedAt clock.Moment    `json:"created_at" db:"created_at"`
	UpdatedAt clock.Moment    `json:"updated_at" db:"updated_at"`
}

var rates = table.New[Rate]("money_exchange_rates")

type enabledCurrency struct {
	code string
	at   clock.Moment
}

type providerSettings struct {
	Provider string        `json:"provider"`
	URL      *string       `json:"url"`
	SyncedAt *clock.Moment `json:"last_synced_at"`
}

func findCurrencies(ctx context.Context) (*contract.Currencies, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found contract.Currencies, err error) {
		return found, row.Scan(&found.Base, &found.Timezone)
	}, "SELECT currency, timezone FROM organization_settings WHERE id = 1")
}

func currenciesOf(ctx context.Context) (*contract.Currencies, error) {
	known, err := findCurrencies(ctx)
	if err == nil && known == nil {
		err = fault.New(fault.NotFound, "", "organization was not found")
	}
	return known, err
}

func today(known *contract.Currencies) clock.Day { return contract.Today(known.Timezone, clock.Now()) }

func enabledCurrencies(ctx context.Context, base string) ([]enabledCurrency, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found enabledCurrency, err error) {
		return found, row.Scan(&found.code, &found.at)
	}, "SELECT currency, enabled_at FROM money_currencies WHERE currency <> ? ORDER BY currency", base)
}

func isEnabled(ctx context.Context, q database.Querier, currency string) (bool, error) {
	found, err := database.First(ctx, q, database.Value[bool],
		"SELECT EXISTS(SELECT 1 FROM money_currencies WHERE currency = ?) OR EXISTS(SELECT 1 FROM organization_settings WHERE id = 1 AND currency = ?)", currency, currency)
	return found != nil && *found, err
}

func enable(ctx context.Context, tx *database.Tx, currency string, by *string, at time.Time) error {
	_, err := database.Exec(ctx, tx, "INSERT IGNORE INTO money_currencies (currency, enabled_by, enabled_at) VALUES (?, ?, ?)", currency, by, at)
	return err
}

func disable(ctx context.Context, tx *database.Tx, currency string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM money_currencies WHERE currency = ?", currency)
	return err
}

func currentRates(ctx context.Context, day clock.Day) (map[string]*Rate, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := rates.Select(ctx, db, "WHERE (currency, effective_date) IN (SELECT currency, MAX(effective_date) FROM money_exchange_rates WHERE effective_date <= ? GROUP BY currency)", day)
	known := make(map[string]*Rate, len(found))
	for index := range found {
		known[found[index].Currency] = &found[index]
	}
	return known, err
}

func rateOn(ctx context.Context, currency string, day clock.Day) (*Rate, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return rates.First(ctx, db, "WHERE currency = ? AND effective_date <= ? ORDER BY effective_date DESC LIMIT 1", currency, day)
}

func rateDated(ctx context.Context, q database.Querier, currency string, day clock.Day, lock string) (*Rate, error) {
	return rates.First(ctx, q, "WHERE currency = ? AND effective_date = ?"+lock, currency, day)
}

func pageOfRates(ctx context.Context, currency string, limit, offset int) (found []Rate, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	where, arguments := "", []any{}
	if currency != "" {
		where, arguments = "WHERE currency = ? ", append(arguments, currency)
	}
	count, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM money_exchange_rates "+where, arguments...)
	if err != nil || *count == 0 {
		return nil, 0, err
	}
	found, err = rates.Select(ctx, db, where+"ORDER BY effective_date DESC, currency, id LIMIT ? OFFSET ?", append(arguments, limit, offset)...)
	return found, *count, err
}

func providerOf(ctx context.Context) (*providerSettings, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (found providerSettings, err error) {
		return found, row.Scan(&found.Provider, &found.URL, &found.SyncedAt)
	}, "SELECT rates_provider, rates_provider_url, last_synced_at FROM money_settings WHERE id = 1")
	return cmp.Or(found, &providerSettings{Provider: manual}), err
}

func saveProvider(ctx context.Context, tx *database.Tx, chosen *providerSettings, by *access.Scope) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO money_settings (id, rates_provider, rates_provider_url, updated_by, updated_at) VALUES (1, ?, ?, ?, ?) AS incoming "+
		"ON DUPLICATE KEY UPDATE rates_provider = incoming.rates_provider, rates_provider_url = incoming.rates_provider_url, updated_by = incoming.updated_by, updated_at = incoming.updated_at",
		chosen.Provider, chosen.URL, by.UserID, clock.Now())
	return err
}

func markSynced(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO money_settings (id, last_synced_at) VALUES (1, ?) AS incoming ON DUPLICATE KEY UPDATE last_synced_at = incoming.last_synced_at", clock.Now())
	return err
}

func lockBase(ctx context.Context, tx *database.Tx) (stored, current *string, err error) {
	if _, err = database.Exec(ctx, tx, "INSERT IGNORE INTO money_settings (id) VALUES (1)"); err != nil {
		return nil, nil, err
	}
	found, err := database.First(ctx, tx, database.Value[*string], "SELECT rates_base FROM money_settings WHERE id = 1 FOR UPDATE")
	if err != nil || found == nil {
		return nil, nil, err
	}
	current, err = database.First(ctx, tx, database.Value[string], "SELECT currency FROM organization_settings WHERE id = 1")
	return *found, current, err
}

func saveBase(ctx context.Context, tx *database.Tx, base string) error {
	_, err := database.Exec(ctx, tx, "UPDATE money_settings SET rates_base = ? WHERE id = 1", base)
	return err
}

func removeRates(ctx context.Context, tx *database.Tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM money_exchange_rates WHERE id IN ("+database.Marks(len(ids))+")", database.Arguments(ids)...)
	return err
}
