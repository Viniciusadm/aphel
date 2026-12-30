package pricing

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	catalog "aphel/contracts/catalog_items"
	"aphel/contracts/configuration"
	"aphel/contracts/money"
	"aphel/contracts/organizations"
	"aphel/contracts/segments"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
	"aphel/query"
	"aphel/tenant"
)

const (
	listKind = "pricing.price_list"

	eventCreated  = "price_list.created"
	eventUpdated  = "price_list.updated"
	eventDeleted  = "price_list.deleted"
	eventReplaced = "price_list.items_replaced"

	codeKeyTaken = "price_list_key_taken"

	mostLists          = 500
	mostCompanies      = 500
	mostItems          = 5000
	longestName        = 140
	longestDescription = 2000

	currencyProblem = "must be an ISO 4217 code with three letters"
	dateProblem     = "must be a date in the YYYY-MM-DD format"
	periodProblem   = "must be on or after valid_from"
	required        = "is required"
)

type Reach string

const (
	Everyone      Reach = "all"
	OneSegment    Reach = "segment"
	SomeCompanies Reach = "organizations"
)

func (Reach) Choices() []string { return []string{"all", "segment", "organizations"} }

type List struct {
	ID          string       `json:"id"`
	Key         string       `json:"key"`
	Name        string       `json:"name"`
	Description *string      `json:"description"`
	Currency    string       `json:"currency"`
	AppliesTo   Reach        `json:"applies_to"`
	SegmentID   *string      `json:"segment_id"`
	CompanyIDs  []string     `json:"company_ids"`
	ValidFrom   *clock.Day   `json:"valid_from"`
	ValidTo     *clock.Day   `json:"valid_to"`
	Active      bool         `json:"is_active"`
	Default     bool         `json:"is_default"`
	Items       int          `json:"item_count"`
	CreatedBy   *string      `json:"created_by"`
	CreatedAt   clock.Moment `json:"created_at"`
	UpdatedAt   clock.Moment `json:"updated_at"`
}

type listRequest struct {
	Key         *string                  `json:"key"`
	Name        *string                  `json:"name"`
	Description payload.Optional[string] `json:"description"`
	Currency    *string                  `json:"currency"`
	AppliesTo   *Reach                   `json:"applies_to"`
	SegmentID   payload.Optional[string] `json:"segment_id"`
	CompanyIDs  *[]string                `json:"company_ids"`
	ValidFrom   payload.Optional[string] `json:"valid_from"`
	ValidTo     payload.Optional[string] `json:"valid_to"`
	Active      *bool                    `json:"is_active"`
	Default     *bool                    `json:"is_default"`
}

func listMissing() error {
	return fault.New(fault.NotFound, "price_list_not_found", "price list was not found")
}

func (l *List) validOn(day clock.Day) bool {
	return l.Active && (l.ValidFrom == nil || !l.ValidFrom.After(day.Time)) && (l.ValidTo == nil || !l.ValidTo.Before(day.Time))
}

func (l *List) snapshot() map[string]any {
	return map[string]any{
		"key": l.Key, "name": l.Name, "description": l.Description, "currency": l.Currency, "applies_to": l.AppliesTo, "segment_id": l.SegmentID,
		"company_ids": l.CompanyIDs, "valid_from": l.ValidFrom, "valid_to": l.ValidTo, "is_active": l.Active, "is_default": l.Default,
	}
}

func allowed(ctx context.Context, permission access.Permission) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return scope, scope.RequireOrganization(permission)
}

func listOf(ctx context.Context, written string, permission access.Permission) (*List, error) {
	if _, err := allowed(ctx, permission); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, listMissing()
	}
	found, err := findList(ctx, id)
	if err == nil && found == nil {
		err = listMissing()
	}
	return found, err
}

func optional(written *string) *string {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil
	}
	return new(strings.TrimSpace(*written))
}

func bounded(key string, written *string, longest int, problems *fault.Problems) *string {
	text := optional(written)
	if text != nil && utf8.RuneCountInString(*text) > longest {
		problems.Check(key, fmt.Sprintf("must have at most %d characters", longest))
		return nil
	}
	return text
}

func dayOf(written *string) (*clock.Day, bool) {
	text := optional(written)
	if text == nil {
		return nil, true
	}
	day, valid := clock.ParseDay(*text)
	if !valid {
		return nil, false
	}
	return &day, true
}

func currencyEnabled(ctx context.Context, code string) (bool, error) {
	profile, err := organization.Find(ctx)
	if err != nil || profile != nil && profile.Currency == code {
		return err == nil, err
	}
	rates, enabled, err := module.Provider[money.Rates](ctx)
	if err != nil || !enabled {
		return false, err
	}
	return rates.Enabled(ctx, code)
}

type listEdit struct {
	*listRequest
	list     *List
	problems *fault.Problems
}

func (e *listEdit) apply(ctx context.Context) error {
	if e.Name != nil {
		name := bounded("name", e.Name, longestName, e.problems)
		if e.list.Name = ""; name != nil {
			e.list.Name = *name
		} else if !e.problems.On("name") || strings.TrimSpace(*e.Name) == "" {
			e.problems.Check("name", required)
		}
	}
	if e.Description.Set {
		e.list.Description = bounded("description", e.Description.Value, longestDescription, e.problems)
	}
	for _, step := range []func(context.Context) error{e.key, e.currency, e.segment, e.companies} {
		if err := step(ctx); err != nil {
			return err
		}
	}
	e.period()
	if e.Active != nil {
		e.list.Active = *e.Active
	}
	if e.Default != nil {
		e.list.Default = *e.Default
	}
	if e.list.Default && e.list.AppliesTo != Everyone {
		e.problems.Check("is_default", "only a price list that applies to all organizations can be the default of its currency")
	}
	return nil
}

func (e *listEdit) key(ctx context.Context) error {
	key := optional(e.Key)
	if key == nil || *key == e.list.Key {
		return nil
	}
	if !configuration.ValidKey(*key) {
		e.problems.Check("key", "must start with a lowercase letter and use only lowercase letters, digits and underscores")
		return nil
	}
	taken, err := keyTaken(ctx, *key)
	if err == nil && taken {
		err = fault.New(fault.Conflict, codeKeyTaken, "another price list already uses this key")
	}
	e.list.Key = *key
	return err
}

func (e *listEdit) currency(ctx context.Context) error {
	if e.Currency != nil {
		code, valid := money.Code(*e.Currency)
		if !valid {
			e.problems.Check("currency", currencyProblem)
		} else if enabled, err := currencyEnabled(ctx, code); err != nil {
			return err
		} else if !enabled {
			e.problems.Check("currency", code+" is not one of the enabled currencies")
		} else {
			e.list.Currency = code
		}
	}
	if e.AppliesTo != nil {
		e.list.AppliesTo = *e.AppliesTo
	}
	return nil
}

func (e *listEdit) segment(ctx context.Context) error {
	if e.SegmentID.Set {
		e.list.SegmentID = nil
		if written := optional(e.SegmentID.Value); written != nil {
			id, valid := clock.ParseID(*written)
			target, found, err := "", false, error(nil)
			if valid {
				target, found, err = segments.Target(ctx, id)
			}
			switch {
			case err != nil:
				return err
			case !valid:
				e.problems.Check("segment_id", "must be a record id")
			case !found:
				e.problems.Check("segment_id", "is not a segment of the organization")
			case target != organizations.Record:
				e.problems.Check("segment_id", "must be a segment of organizations")
			default:
				e.list.SegmentID = &id
			}
		}
	}
	if e.list.AppliesTo != OneSegment {
		e.list.SegmentID = nil
	} else if e.list.SegmentID == nil {
		e.problems.Check("segment_id", "is required when the price list applies to a segment")
	}
	return nil
}

func (e *listEdit) companies(ctx context.Context) error {
	if e.CompanyIDs != nil {
		ids := []string{}
		for index, written := range *e.CompanyIDs {
			if id, valid := clock.ParseID(strings.TrimSpace(written)); !valid {
				e.problems.Check(fmt.Sprintf("company_ids.%d", index), "must be a company id")
			} else if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if len(ids) > mostCompanies {
			e.problems.Check("company_ids", fmt.Sprintf("a price list can name at most %d organizations", mostCompanies))
		}
		known, err := visibleCompanies(ctx, ids)
		if err != nil {
			return err
		}
		if known < len(ids) {
			e.problems.Check("company_ids", "must only list organizations of the organization")
		}
		slices.Sort(ids)
		e.list.CompanyIDs = ids
	}
	if e.list.AppliesTo != SomeCompanies {
		e.list.CompanyIDs = []string{}
	} else if len(e.list.CompanyIDs) == 0 {
		e.problems.Check("company_ids", "must list at least one company when the price list applies to organizations")
	}
	return nil
}

func visibleCompanies(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	entity, enabled, err := module.EnabledEntity(ctx, organizations.Record)
	if err != nil || !enabled {
		return 0, err
	}
	found, err := query.Allowed(ctx, entity, entity.Read, ids)
	if fault.Forbids(err) {
		return 0, nil
	}
	return len(found), err
}

func (e *listEdit) period() {
	for _, limit := range []struct {
		key     string
		written payload.Optional[string]
		target  **clock.Day
	}{{"valid_from", e.ValidFrom, &e.list.ValidFrom}, {"valid_to", e.ValidTo, &e.list.ValidTo}} {
		if !limit.written.Set {
			continue
		}
		day, valid := dayOf(limit.written.Value)
		if *limit.target = day; !valid {
			e.problems.Check(limit.key, dateProblem)
		}
	}
	if from, to := e.list.ValidFrom, e.list.ValidTo; from != nil && to != nil && from.After(to.Time) {
		e.problems.Check("valid_to", periodProblem)
	}
}

func freeKey(ctx context.Context, name string) (string, error) {
	base := configuration.KeyFromName(name)
	used, err := keysLike(ctx, base)
	if err != nil {
		return "", err
	}
	key := base
	for suffix := 2; slices.Contains(used, key); suffix++ {
		key = fmt.Sprintf("%s_%d", base, suffix)
	}
	return key, nil
}

func newList(author, currency string, at time.Time) *List {
	return &List{
		ID: clock.NewID(), Currency: currency, AppliesTo: Everyone, CompanyIDs: []string{}, Active: true, CreatedBy: &author,
		CreatedAt: clock.Moment{Time: at}, UpdatedAt: clock.Moment{Time: at},
	}
}

func createList(ctx context.Context, request *listRequest) (*List, error) {
	scope, err := allowed(ctx, catalog.Update)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	total, err := countLists(ctx, &listFilter{})
	if err != nil {
		return nil, err
	}
	if total >= mostLists {
		problems.Check("name", fmt.Sprintf("an organization can have at most %d price lists", mostLists))
	}
	if request.Name == nil {
		request.Name = new(string)
	}
	list := newList(scope.UserID, profile.Currency, clock.Now())
	if err := (&listEdit{request, list, &problems}).apply(ctx); err != nil {
		return nil, err
	}
	fields.SortProblems(problems)
	if err := problems.Failure("invalid price list"); err != nil {
		return nil, err
	}
	if list.Key == "" {
		if list.Key, err = freeKey(ctx, list.Name); err != nil {
			return nil, err
		}
	}
	return list, saveList(ctx, eventCreated, nil, list, insertList)
}

func updateList(ctx context.Context, id string, expected *time.Time, request *listRequest) (*List, error) {
	current, err := listOf(ctx, id, catalog.Update)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	var problems fault.Problems
	next := *current
	if err := (&listEdit{request, &next, &problems}).apply(ctx); err != nil {
		return nil, err
	}
	fields.SortProblems(problems)
	if err := problems.Failure("invalid price list"); err != nil {
		return nil, err
	}
	next.UpdatedAt = clock.Moment{Time: clock.Now()}
	return &next, saveList(ctx, eventUpdated, current, &next, changeList)
}

func saveList(ctx context.Context, event string, before, after *List, write func(context.Context, *database.Tx, *List) error) error {
	var previous any
	if before != nil {
		previous = before.snapshot()
	}
	changes, err := change.Between(previous, after.snapshot())
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		*after = *before
		return nil
	}
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if after.Default {
			if err := clearDefault(ctx, tx, after); err != nil {
				return err
			}
		}
		if err := write(ctx, tx, after); err != nil {
			return err
		}
		if err := placeCompanies(ctx, tx, after); err != nil {
			return err
		}
		return announceList(ctx, tx, event, after, changes)
	})
}

func inTransaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func announceList(ctx context.Context, tx *database.Tx, event string, list *List, changes []change.Field) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: listKind, ID: list.ID}, Type: event, Changes: changes,
		Payload: map[string]any{
			"key": list.Key, "name": list.Name, "currency": list.Currency, "applies_to": list.AppliesTo,
			"is_active": list.Active, "is_default": list.Default, "changes": changes,
		},
	})
}

func removeList(ctx context.Context, id string) error {
	list, err := listOf(ctx, id, catalog.Update)
	if err != nil {
		return err
	}
	changes, err := change.Between(list.snapshot(), nil)
	if err != nil {
		return err
	}
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := deleteList(ctx, tx, list.ID); err != nil {
			return err
		}
		return announceList(ctx, tx, eventDeleted, list, changes)
	})
}
