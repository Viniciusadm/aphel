package organizations

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"aphel/access"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/fields"
	"aphel/module"
	"aphel/native"
	"aphel/organization"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	mostCompanies = 1000
	companyField  = "company_id"
	amountField   = "amount_base"
	unnamed       = "\U0010FFFF"
)

type node struct {
	ID         string  `json:"id"`
	ParentID   *string `json:"parent_id"`
	Depth      int     `json:"depth"`
	Accessible bool    `json:"accessible"`
	Name       *string `json:"name"`
	Owner      any     `json:"owner"`
	Archived   bool    `json:"archived"`
	Branches   int     `json:"subsidiaries"`
	Contacts   *int64  `json:"contacts_count"`
	OpenDeals  *int64  `json:"open_deals_count"`
	OpenAmount *string `json:"open_deals_amount"`
}

type group struct {
	CompanyID string  `json:"company_id"`
	RootID    string  `json:"root_id"`
	MaxDepth  int     `json:"max_depth"`
	Truncated bool    `json:"truncated"`
	Currency  *string `json:"currency"`
	Nodes     []node  `json:"nodes"`
}

type totals struct {
	CompanyID  string  `json:"company_id"`
	Companies  int     `json:"companies_count"`
	Currency   *string `json:"currency"`
	Contacts   *int64  `json:"contacts_count"`
	OpenDeals  *int64  `json:"open_deals_count"`
	OpenAmount *string `json:"open_deals_amount"`
	WonDeals   *int64  `json:"won_deals_count"`
	WonAmount  *string `json:"won_amount"`
}

func visibleCompany(ctx context.Context, written string) (string, error) {
	found, err := native.Visible(ctx, kind, written)
	if err == nil && found == nil {
		err = missing()
	}
	if err != nil {
		return "", err
	}
	return found["id"].(string), nil
}

type measured struct {
	counts, amounts map[string]*decimal.Decimal
}

func (m *measured) of(company string) (count *int64, amount *string) {
	if m == nil {
		return nil, nil
	}
	return whole(m.counts[company]), deals.RevenueMoney(m.amount(company))
}

func (m *measured) amount(company string) *decimal.Decimal {
	if m.amounts == nil {
		return nil
	}
	return cmp.Or(m.amounts[company], &decimal.Zero)
}

func whole(value *decimal.Decimal) *int64 {
	count := cmp.Or(value, &decimal.Zero).IntPart()
	return &count
}

func measure(ctx context.Context, recordType, company, status string, byCompany bool) (*measured, error) {
	counted, enabled, err := module.EnabledEntity(ctx, recordType)
	if err != nil || !enabled || access.Require(ctx, counted.Read) != nil {
		return nil, err
	}
	conditions, metrics := []query.Filter{*query.Where(companyField, query.InGroup, company)}, []query.Metric{{Function: query.Count}}
	if status != "" {
		conditions = append(conditions, *query.Where("status", "eq", status))
		set, err := fields.Visible(ctx, counted)
		if err != nil {
			return nil, err
		}
		if !set.Hides(amountField) {
			field := amountField
			metrics = append(metrics, query.Metric{Function: query.Sum, Field: &field})
		}
	}
	wanted := &query.Aggregate{Type: recordType, Filter: query.And(conditions...), Metrics: &metrics}
	if byCompany {
		most := uint32(mostCompanies)
		wanted.Groups, wanted.Limit = []query.GroupBy{{Field: companyField}}, &most
	}
	result, err := query.RunAggregate(ctx, wanted)
	if err != nil {
		return nil, err
	}
	found := &measured{counts: map[string]*decimal.Decimal{}}
	if len(metrics) > 1 {
		found.amounts = map[string]*decimal.Decimal{}
	}
	if !byCompany {
		found.add(company, result.Totals.Values)
		return found, nil
	}
	for _, row := range result.Rows {
		if len(row.Groups) > 0 && row.Groups[0].Value != nil {
			found.add(*row.Groups[0].Value, row.Values)
		}
	}
	return found, nil
}

func (m *measured) add(company string, values []*decimal.Decimal) {
	if m.counts[company] = values[0]; m.amounts != nil {
		m.amounts[company] = values[1]
	}
}

func groupTotals(ctx context.Context, written string) (*totals, error) {
	company, err := visibleCompany(ctx, written)
	if err != nil {
		return nil, err
	}
	readable, err := readableIn(ctx, company)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	result := &totals{CompanyID: company, Companies: len(readable.visible), Currency: &profile.Currency}
	people, err := measure(ctx, crm.Contact, company, "", false)
	if err != nil {
		return nil, err
	}
	open, err := measure(ctx, crm.Deal, company, "open", false)
	if err != nil {
		return nil, err
	}
	won, err := measure(ctx, crm.Deal, company, "won", false)
	if err != nil {
		return nil, err
	}
	result.Contacts, _ = people.of(company)
	result.OpenDeals, result.OpenAmount = open.of(company)
	result.WonDeals, result.WonAmount = won.of(company)
	return result, nil
}

type reading struct {
	members   []member
	visible   []string
	truncated bool
}

func readableIn(ctx context.Context, root string) (*reading, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	members, err := subtree(ctx, db, root)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(members))
	for index := range members {
		ids[index] = members[index].id
	}
	entity, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	visible, err := query.Among(ctx, db, entity, ids)
	return &reading{members: members, visible: visible}, err
}

func (r *reading) keepReachable() {
	parents := make(map[string]*string, len(r.members))
	for _, known := range r.members {
		parents[known.id] = known.parent
	}
	kept := map[string]bool{}
	for _, id := range r.visible {
		for current := &id; current != nil && !kept[*current]; current = parents[*current] {
			kept[*current] = true
		}
	}
	r.members = slices.DeleteFunc(r.members, func(known member) bool { return !kept[known.id] })
}

func (r *reading) depthFirst(names map[string]string) []member {
	children, present := map[string][]member{}, map[string]bool{}
	for _, known := range r.members {
		present[known.id] = true
	}
	for _, known := range r.members {
		above := ""
		if known.parent != nil && present[*known.parent] {
			above = *known.parent
		}
		children[above] = append(children[above], known)
	}
	label := func(id string) string {
		if name, known := names[id]; known {
			return strings.ToLower(name)
		}
		return unnamed
	}
	ordered := make([]member, 0, len(r.members))
	var visit func(above string)
	visit = func(above string) {
		slices.SortFunc(children[above], func(left, right member) int {
			return cmp.Or(cmp.Compare(label(left.id), label(right.id)), cmp.Compare(left.id, right.id))
		})
		for _, child := range children[above] {
			ordered = append(ordered, child)
			visit(child.id)
		}
	}
	visit("")
	return ordered
}

func hierarchyOf(ctx context.Context, written string) (*group, error) {
	company, err := visibleCompany(ctx, written)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	root, err := rootOf(ctx, db, company)
	if err != nil {
		return nil, err
	}
	found, err := readableIn(ctx, root)
	if err != nil {
		return nil, err
	}
	found.limit()
	found.keepReachable()
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	nodes, err := found.nodes(ctx, root)
	return &group{company, root, deepest, found.truncated, &profile.Currency, nodes}, err
}

func (r *reading) limit() {
	if len(r.members) <= mostCompanies {
		return
	}
	left := map[string]bool{}
	for _, known := range r.members[mostCompanies:] {
		left[known.id] = true
	}
	r.members, r.truncated = r.members[:mostCompanies], true
	r.visible = slices.DeleteFunc(r.visible, func(id string) bool { return left[id] })
}

func (r *reading) nodes(ctx context.Context, root string) ([]node, error) {
	entity, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	details, err := records.Identities(ctx, entity, r.visible)
	if err != nil {
		return nil, err
	}
	people, err := measure(ctx, crm.Contact, root, "", true)
	if err != nil {
		return nil, err
	}
	open, err := measure(ctx, crm.Deal, root, "open", true)
	if err != nil {
		return nil, err
	}
	names, branches := map[string]string{}, map[string]int{}
	for _, id := range slices.Sorted(maps.Keys(details)) {
		names[id], _ = details[id][nameField].(string)
	}
	for _, known := range r.members {
		if known.parent != nil {
			branches[*known.parent]++
		}
	}
	nodes := make([]node, 0, len(r.members))
	for _, known := range r.depthFirst(names) {
		one := node{ID: known.id, ParentID: known.parent, Depth: known.depth, Branches: branches[known.id]}
		if values := details[known.id]; values != nil {
			one.describe(values)
			one.Contacts, _ = people.of(known.id)
			one.OpenDeals, one.OpenAmount = open.of(known.id)
		}
		nodes = append(nodes, one)
	}
	return nodes, nil
}

func (n *node) describe(values record.Values) {
	name, _ := values[nameField].(string)
	n.Accessible, n.Name, n.Owner, n.Archived = true, &name, values["owner"], values["archived_at"] != nil
}
