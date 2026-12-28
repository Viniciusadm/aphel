package pricing

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	catalog "aphel/contracts/catalog_items"
	"aphel/contracts/configuration"
	lines "aphel/contracts/line_items"
	"aphel/contracts/money"
	"aphel/database"
	"aphel/module"
	"aphel/payload"
	"aphel/portable"
)

const (
	listsKey  = "price_lists"
	limitsKey = "discount_limits"
)

type packageItem struct {
	_           payload.Strict
	Code        string  `json:"product_code"`
	UnitPrice   string  `json:"unit_price"`
	MinQuantity *string `json:"min_quantity,omitempty"`
}

type packageList struct {
	_           payload.Strict
	Key         string        `json:"key"`
	Name        string        `json:"name"`
	Description *string       `json:"description,omitempty"`
	Currency    string        `json:"currency"`
	ValidFrom   *string       `json:"valid_from,omitempty"`
	ValidTo     *string       `json:"valid_to,omitempty"`
	Active      bool          `json:"is_active,default"`
	Default     bool          `json:"is_default,default"`
	Items       []packageItem `json:"items,default"`
}

func (l *packageList) Defaults() { l.Active, l.Items = true, []packageItem{} }

type packageLimit struct {
	_       payload.Strict
	Role    string  `json:"role"`
	Percent *string `json:"max_discount_percent"`
}

var listSection = &portable.Section[[]packageList]{Name: listsKey, Place: 60, Read: exportedLists, Check: checkLists, Steps: listSteps}

var limitSection = &portable.Section[[]packageLimit]{Name: limitsKey, Place: 70, Read: exportedLimits, Check: checkLimits, Steps: limitSteps}

type codedEntry struct {
	entry
	code *string
}

func codedEntries(ctx context.Context, list string) ([]codedEntry, error) {
	entries, err := entriesOf(ctx, list, nil)
	if err != nil {
		return nil, err
	}
	references, err := catalog.ReferencesOf(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(entries))
	for index, known := range entries {
		ids[index] = known.productID
	}
	codes, err := references.Codes(ctx, ids)
	var coded []codedEntry
	for _, known := range entries {
		if code, found := codes[known.productID]; found {
			coded = append(coded, codedEntry{known, code})
		}
	}
	return coded, err
}

func dayText(day *clock.Day) *string {
	if day == nil {
		return nil
	}
	return new(day.String())
}

func exportedLists(ctx context.Context) (any, error) {
	lists, err := openLists(ctx)
	if err != nil || len(lists) == 0 {
		return nil, err
	}
	exported := make([]packageList, len(lists))
	for index := range lists {
		list := &lists[index]
		entries, err := codedEntries(ctx, list.ID)
		if err != nil {
			return nil, err
		}
		written := packageList{
			Key: list.Key, Name: list.Name, Description: list.Description, Currency: list.Currency, ValidFrom: dayText(list.ValidFrom), ValidTo: dayText(list.ValidTo),
			Active: list.Active, Default: list.Default, Items: []packageItem{},
		}
		for _, known := range entries {
			if known.code == nil {
				continue
			}
			item := packageItem{Code: *known.code, UnitPrice: lines.Money(known.unitPrice)}
			if minimum := known.minQuantity.String(); minimum != "1" {
				item.MinQuantity = &minimum
			}
			written.Items = append(written.Items, item)
		}
		exported[index] = written
	}
	return exported, nil
}

func checkLists(_ context.Context, _ *configuration.Package, content []packageList, issues *portable.Issues) error {
	if len(content) > mostLists {
		issues.Add("", "too_many_price_lists", fmt.Sprintf("a package can have at most %d price lists", mostLists))
	}
	keys, defaults := map[string]bool{}, map[string]bool{}
	for index := range content {
		list, path := &content[index], strconv.Itoa(index)
		issues.Key(list.Key, path+".key", keys)
		if length := utf8.RuneCountInString(strings.TrimSpace(list.Name)); length == 0 || length > longestName {
			issues.Add(path+".name", "invalid_name", fmt.Sprintf("must have between 1 and %d characters", longestName))
		}
		if list.Description != nil && utf8.RuneCountInString(*list.Description) > longestDescription {
			issues.Add(path+".description", "invalid_description", fmt.Sprintf("must have at most %d characters", longestDescription))
		}
		code, valid := money.Code(list.Currency)
		if !valid {
			issues.Add(path+".currency", "invalid_currency", currencyProblem)
		} else if list.Default && defaults[code] {
			issues.Add(path+".is_default", "duplicated_default", "another price list is already the default of "+code)
		} else if list.Default {
			defaults[code] = true
		}
		list.checkPeriod(path, issues)
		list.checkItems(path, issues)
	}
	return nil
}

func (l *packageList) checkPeriod(path string, issues *portable.Issues) {
	from, starts := dayOf(l.ValidFrom)
	to, ends := dayOf(l.ValidTo)
	if !starts {
		issues.Add(path+".valid_from", "invalid_date", dateProblem)
	}
	if !ends {
		issues.Add(path+".valid_to", "invalid_date", dateProblem)
	}
	if from != nil && to != nil && from.After(to.Time) {
		issues.Add(path+".valid_to", "invalid_period", periodProblem)
	}
}

func (l *packageList) checkItems(path string, issues *portable.Issues) {
	if len(l.Items) > mostItems {
		issues.Add(path+".items", "too_many_items", fmt.Sprintf("a price list can have at most %d items", mostItems))
	}
	tiers := map[string]bool{}
	for position, item := range l.Items {
		at, code := fmt.Sprintf("%s.items.%d.", path, position), strings.TrimSpace(item.Code)
		if code == "" {
			issues.Add(at+"product_code", "invalid_product_code", required)
		}
		if _, valid := lines.ParseMoney(item.UnitPrice); !valid {
			issues.Add(at+"unit_price", "invalid_price", moneyProblem)
		}
		quantity, valid := minimumOf(item.minimum())
		tier := code + "\n" + quantity.String()
		switch {
		case !valid:
			issues.Add(at+"min_quantity", "invalid_quantity", "must be a number greater than zero")
		case tiers[tier]:
			issues.Add(at+"min_quantity", "duplicated_tier", repeatedTier)
		}
		tiers[tier] = tiers[tier] || valid
	}
}

func (i *packageItem) minimum() string {
	if i.MinQuantity == nil {
		return ""
	}
	return *i.MinQuantity
}

type listPlanner struct {
	existing map[string]*List
	products map[string]string
	incoming map[string]bool
	author   string
	at       time.Time
}

func plannerOf(ctx context.Context, whole *configuration.Package, content []packageList, at time.Time) (*listPlanner, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	p := &listPlanner{products: map[string]string{}, incoming: map[string]bool{}, author: scope.UserID, at: at}
	var keys, codes []string
	for _, list := range content {
		keys = append(keys, list.Key)
		for _, item := range list.Items {
			codes = append(codes, strings.TrimSpace(item.Code))
		}
	}
	if p.existing, err = listsByKey(ctx, keys); err != nil {
		return nil, err
	}
	references, err := catalog.ReferencesOf(ctx)
	if err != nil {
		return nil, err
	}
	found, err := references.ByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	for _, known := range found {
		p.products[known.Code] = known.ID
	}
	return p, p.packageCurrencies(ctx, whole)
}

func (p *listPlanner) packageCurrencies(ctx context.Context, whole *configuration.Package) error {
	_, enabled, err := module.Provider[money.Rates](ctx)
	if err != nil || !enabled {
		return err
	}
	codes, issue := configuration.ParseSection[[]string](whole.Section("currencies"))
	if issue != nil {
		return nil
	}
	for _, written := range codes {
		if code, valid := money.Code(written); valid {
			p.incoming[code] = true
		}
	}
	return nil
}

func (p *listPlanner) entries(written []packageItem) (entries []entry, signed, missing []string) {
	signed = []string{}
	for position, item := range written {
		code := strings.TrimSpace(item.Code)
		price, priced := lines.ParseMoney(item.UnitPrice)
		quantity, counted := minimumOf(item.minimum())
		if !priced || !counted {
			continue
		}
		product, found := p.products[code]
		if !found {
			missing = append(missing, code)
			continue
		}
		signed = append(signed, signature(code, quantity, price))
		entries = append(entries, entry{clock.NewID(), product, quantity, price, position})
	}
	slices.Sort(signed)
	return entries, slices.Compact(signed), missing
}

func (p *listPlanner) proposed(written *packageList) *List {
	list := newList(p.author, "", p.at)
	if existing := p.existing[written.Key]; existing != nil {
		*list = *existing
	}
	list.Key, list.Name, list.Description = written.Key, strings.TrimSpace(written.Name), optional(written.Description)
	list.Currency, _ = money.Code(written.Currency)
	list.ValidFrom, _ = dayOf(written.ValidFrom)
	list.ValidTo, _ = dayOf(written.ValidTo)
	list.Active, list.Default = written.Active, written.Default && list.AppliesTo == Everyone
	list.UpdatedAt = clock.Moment{Time: p.at}
	return list
}

func (l *List) portable(items []string) configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: l.Name}, {Name: "description", Value: l.Description}, {Name: "currency", Value: l.Currency},
		{Name: "valid_from", Value: l.ValidFrom}, {Name: "valid_to", Value: l.ValidTo}, {Name: "is_active", Value: l.Active},
		{Name: "is_default", Value: l.Default}, {Name: "items", Value: items},
	}
}

func signedEntries(ctx context.Context, list string) ([]string, error) {
	coded, err := codedEntries(ctx, list)
	signed := []string{}
	for _, known := range coded {
		code := known.productID
		if known.code != nil {
			code = *known.code
		}
		signed = append(signed, signature(code, known.minQuantity, known.unitPrice))
	}
	slices.Sort(signed)
	return slices.Compact(signed), err
}

func (p *listPlanner) currencyKnown(ctx context.Context, existing *List, currency string) (bool, error) {
	if existing != nil && existing.Currency == currency || p.incoming[currency] {
		return true, nil
	}
	return currencyEnabled(ctx, currency)
}

func (p *listPlanner) step(ctx context.Context, written *packageList) (portable.Step, error) {
	existing, list := p.existing[written.Key], p.proposed(written)
	entries, signed, missing := p.entries(written.Items)
	known, err := p.currencyKnown(ctx, existing, list.Currency)
	if err != nil {
		return portable.Step{}, err
	}
	changes, replaces := configuration.Diff(nil, list.portable(signed)), true
	if existing != nil {
		current, err := signedEntries(ctx, existing.ID)
		if err != nil {
			return portable.Step{}, err
		}
		changes, replaces = configuration.Diff(existing.portable(current), list.portable(signed)), !slices.Equal(current, signed)
	}
	item := configuration.NewItem(listsKey, "price_list", written.Key, list.Name)
	switch {
	case !known:
		item = item.Conflicting(changes, "currency_not_enabled", list.Currency+" is not enabled for the organization", false)
	case len(missing) > 0:
		item = item.Conflicting(changes, "products_not_found", "no product uses the codes "+strings.Join(missing, ", ")+"; their prices are skipped", true)
	case existing == nil:
		item = item.Created(changes)
	default:
		item = item.Compared(changes)
	}
	return portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
		if err := storePortable(ctx, tx, list, existing == nil); err != nil {
			return err
		}
		run.Applied.Resolve(listKind, list.Key, list.ID)
		if !replaces {
			return nil
		}
		return storeEntries(ctx, tx, list.ID, entries)
	}}, nil
}

func storePortable(ctx context.Context, tx *database.Tx, list *List, created bool) error {
	if list.Default {
		if err := clearDefault(ctx, tx, list); err != nil {
			return err
		}
	}
	if created {
		return insertList(ctx, tx, list)
	}
	return changeList(ctx, tx, list)
}

func listSteps(ctx context.Context, whole *configuration.Package, content []packageList, at time.Time) ([]portable.Step, error) {
	planner, err := plannerOf(ctx, whole, content, at)
	if err != nil {
		return nil, err
	}
	steps := make([]portable.Step, len(content))
	for index := range content {
		if steps[index], err = planner.step(ctx, &content[index]); err != nil {
			return nil, err
		}
	}
	return steps, nil
}

func exportedLimits(ctx context.Context) (any, error) {
	stored, err := storedLimits(ctx)
	var exported []packageLimit
	for _, known := range stored {
		if known.Percent != nil {
			exported = append(exported, packageLimit{Role: known.RoleKey, Percent: known.Percent})
		}
	}
	if len(exported) == 0 {
		return nil, err
	}
	return exported, err
}

func checkLimits(_ context.Context, _ *configuration.Package, content []packageLimit, issues *portable.Issues) error {
	roles := map[string]bool{}
	for index, limit := range content {
		path := strconv.Itoa(index)
		if strings.TrimSpace(limit.Role) == "" {
			issues.Add(path+".role", "invalid_role", required)
		} else if roles[limit.Role] {
			issues.Add(path+".role", "duplicated_role", repeated)
		}
		roles[limit.Role] = true
		if limit.Percent == nil {
			continue
		}
		if _, valid := percentOf(*limit.Percent); !valid {
			issues.Add(path+".max_discount_percent", "invalid_percent", percentProblem)
		}
	}
	return nil
}

func limitSteps(ctx context.Context, _ *configuration.Package, content []packageLimit, at time.Time) ([]portable.Step, error) {
	stored, err := storedLimits(ctx)
	if err != nil {
		return nil, err
	}
	steps := make([]portable.Step, len(content))
	for index, limit := range content {
		item := configuration.NewItem(limitsKey, "discount_limit", limit.Role, limit.Role)
		place := slices.IndexFunc(stored, func(known Limit) bool { return known.RoleKey == limit.Role })
		if place < 0 {
			steps[index].Item = item.Conflicting(nil, "role_not_found", "the organization has no role with the key "+limit.Role, false)
			continue
		}
		role := stored[place]
		var changes []configuration.Change
		proposed := limitValue(limit.Percent)
		if !same(role.Percent, proposed) {
			changes = []configuration.Change{{Property: "max_discount_percent", Current: role.Percent, Proposed: proposed}}
		}
		role.Percent = proposed
		steps[index] = portable.Step{Item: item.Compared(changes), Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			return saveLimit(ctx, tx, &role, at)
		}}
	}
	return steps, nil
}

func limitValue(written *string) *string {
	if written == nil {
		return nil
	}
	percent, valid := percentOf(*written)
	if !valid {
		return nil
	}
	return &percent
}
