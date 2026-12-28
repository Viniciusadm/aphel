package deals

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/choices"
	"aphel/clock"
	"aphel/contracts/crm"
	lines "aphel/contracts/line_items"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/record"
	"aphel/table"

	"github.com/shopspring/decimal"
)

const (
	memberAdded   = "deal.member_added"
	memberUpdated = "deal.member_updated"
	memberRemoved = "deal.member_removed"

	mostMembers    = 50
	creditDecimals = 2
	invalidMember  = "invalid deal member"
)

var fullCredit = decimal.NewFromInt(100)

var roles = &choices.List{
	Path: "/deal-member-roles", Param: "role_id", Type: "deals.deal_member_role", Event: "deal_member_role", Code: "deal_member_role", Label: "deal member role",
	Most: 50, Longest: 140, Read: crm.ReadDeals, Manage: "settings.manage", Reference: "deals.member_role", Table: table.New[choices.Choice]("deal_member_roles"),
}

type roleRef struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}

type member struct {
	ID        string       `json:"id"`
	DealID    string       `json:"deal_id"`
	User      files.User   `json:"user"`
	Active    bool         `json:"user_active"`
	Role      *roleRef     `json:"role"`
	Credit    credit       `json:"credit_percent"`
	AddedBy   *string      `json:"added_by"`
	CreatedAt clock.Moment `json:"created_at"`
	UpdatedAt clock.Moment `json:"updated_at"`
}

type credit struct{ decimal.Decimal }

func (c credit) String() string { return c.StringFixed(creditDecimals) }

func (c credit) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }

type teamOwner struct {
	files.User
	Credit credit `json:"credit_percent"`
}

type team struct {
	DealID    string     `json:"deal_id"`
	Owner     *teamOwner `json:"owner"`
	Allocated credit     `json:"allocated_percent"`
	Remaining credit     `json:"remaining_percent"`
	Members   []member   `json:"members"`
}

type addMemberRequest struct {
	_      payload.Strict
	UserID string  `json:"user_id"`
	RoleID *string `json:"role_id"`
	Credit any     `json:"credit_percent,default"`
}

type updateMemberRequest struct {
	_      payload.Strict
	RoleID payload.Optional[string] `json:"role_id"`
	Credit any                      `json:"credit_percent,default"`
}

func allocated(members []member, except string) decimal.Decimal {
	total := decimal.Zero
	for index := range members {
		if members[index].ID != except {
			total = total.Add(members[index].Credit.Decimal)
		}
	}
	return total
}

func newTeam(deal record.Values, members []member) *team {
	built := &team{DealID: deal["id"].(string), Members: members}
	built.Allocated.Decimal = allocated(members, "")
	built.Remaining.Decimal = decimal.Max(fullCredit.Sub(built.Allocated.Decimal), decimal.Zero)
	owner, _ := deal["owner"].(map[string]any)
	if owner == nil {
		return built
	}
	built.Owner = &teamOwner{User: files.User{ID: written(owner, "id"), Name: written(owner, "display_name")}, Credit: built.Remaining}
	for index := range members {
		if members[index].User.ID == built.Owner.ID {
			built.Owner.Credit.Decimal = built.Owner.Credit.Add(members[index].Credit.Decimal)
		}
	}
	return built
}

func parseCredit(value any, problems *fault.Problems) *credit {
	text := strings.TrimSpace(lines.InputText(value))
	if text == "" {
		return nil
	}
	number, err := decimal.NewFromString(text)
	if err != nil || strings.ContainsAny(text, "eE") || number.IsNegative() || number.GreaterThan(fullCredit) || !number.Equal(number.Truncate(creditDecimals)) {
		problems.Check("credit_percent", "must be a number between 0 and 100 with at most 2 decimal places")
		return nil
	}
	return &credit{number}
}

func (m *member) facts() map[string]any {
	if m == nil {
		return map[string]any{}
	}
	facts := map[string]any{"member.user_id": m.User.ID, "member.credit_percent": m.Credit.String()}
	if m.Role != nil {
		facts["member.role"] = m.Role.Key
	}
	return facts
}

func memberChanges(before, after *member) (changes []change.Field) {
	old, now := before.facts(), after.facts()
	for _, key := range []string{"member.user_id", "member.role", "member.credit_percent"} {
		if old[key] != now[key] {
			changes = append(changes, change.Field{Field: key, Old: old[key], New: now[key]})
		}
	}
	return changes
}

func (m *member) record(ctx context.Context, tx *database.Tx, event string, changes []change.Field) error {
	written := map[string]any{
		"member_id": m.ID, "user_id": m.User.ID, "user_name": m.User.Name, "role_id": nil, "role_key": nil, "role_name": nil,
		"credit_percent": m.Credit.String(), "changes": changes,
	}
	if m.Role != nil {
		written["role_id"], written["role_key"], written["role_name"] = m.Role.ID, m.Role.Key, m.Role.Name
	}
	return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: kind, ID: m.DealID}, Type: event, Payload: written, Changes: changes})
}

func creditExceeded(others decimal.Decimal) error {
	available := credit{decimal.Max(fullCredit.Sub(others), decimal.Zero)}
	return &fault.Error{
		Kind: fault.Validation, Code: "deal_credit_exceeds_total", Message: fmt.Sprintf("the credit of the members cannot exceed 100%%; at most %s is available", available.String()),
		Details: map[string]any{"allocated_percent": credit{others}.String(), "available_percent": available.String()},
	}
}

func memberMissing() error {
	return fault.New(fault.NotFound, "deal_member_not_found", "deal member was not found")
}

func showTeam(ctx context.Context, id string) (*team, error) {
	deal, err := visible(ctx, id)
	if err != nil {
		return nil, err
	}
	members, err := membersOf(ctx, deal["id"].(string))
	if err != nil {
		return nil, err
	}
	return newTeam(deal, members), nil
}

func requestedRole(ctx context.Context, written *string, problems *fault.Problems) (*roleRef, error) {
	if httpapi.Trimmed(written) == "" {
		return nil, nil
	}
	if id, valid := clock.ParseID(*written); valid {
		found, err := roles.ByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if found != nil && found.Active {
			return &roleRef{found.ID, found.Key, found.Name}, nil
		}
	}
	problems.Check("role_id", "must be an active deal member role")
	return nil, nil
}

func requestedUser(ctx context.Context, written string, problems *fault.Problems) (user files.User, err error) {
	id, valid := clock.ParseID(written)
	if !valid {
		problems.Check("user_id", "must be a valid user id")
		return user, nil
	}
	known, err := ownerNames(ctx, id)
	if err == nil && (len(known) == 0 || !known[0].active) {
		problems.Check("user_id", notMember)
		return user, nil
	}
	if err != nil {
		return user, err
	}
	return files.User{ID: id, Name: known[0].name}, nil
}

func addMember(ctx context.Context, id string, request addMemberRequest) (*member, error) {
	deal, err := changeable(ctx, id)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	user, err := requestedUser(ctx, request.UserID, &problems)
	if err != nil {
		return nil, err
	}
	role, err := requestedRole(ctx, request.RoleID, &problems)
	if err != nil {
		return nil, err
	}
	share := parseCredit(request.Credit, &problems)
	if err := problems.Failure(invalidMember); err != nil {
		return nil, err
	}
	if share == nil {
		share = &credit{}
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Moment{Time: clock.Now()}
	added := &member{ID: clock.NewID(), DealID: deal, User: user, Active: true, Role: role, Credit: *share, AddedBy: &scope.UserID, CreatedAt: now, UpdatedAt: now}
	return added, inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		members, err := lockTeam(ctx, tx, deal)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(members, func(known member) bool { return known.User.ID == user.ID }) {
			return fault.New(fault.Conflict, "deal_member_exists", "the user is already a member of this deal")
		}
		if len(members) >= mostMembers {
			return fault.New(fault.Validation, "deal_members_limit_reached", fmt.Sprintf("a deal can have at most %d members", mostMembers))
		}
		if others := allocated(members, ""); others.Add(share.Decimal).GreaterThan(fullCredit) {
			return creditExceeded(others)
		}
		if err := insertMember(ctx, tx, added); err != nil {
			return err
		}
		return added.record(ctx, tx, memberAdded, memberChanges(nil, added))
	})
}

func lockedMember(ctx context.Context, tx *database.Tx, deal, id string) (*member, []member, error) {
	members, err := lockTeam(ctx, tx, deal)
	if err != nil {
		return nil, nil, err
	}
	at := slices.IndexFunc(members, func(known member) bool { return known.ID == id })
	if at < 0 {
		return nil, nil, memberMissing()
	}
	return &members[at], members, nil
}

func updateMember(ctx context.Context, id, written string, expected *time.Time, request updateMemberRequest) (*member, error) {
	deal, err := changeable(ctx, id)
	if err != nil {
		return nil, err
	}
	memberID, valid := clock.ParseID(written)
	if !valid {
		return nil, memberMissing()
	}
	var problems fault.Problems
	role, err := requestedRole(ctx, request.RoleID.Value, &problems)
	if err != nil {
		return nil, err
	}
	share := parseCredit(request.Credit, &problems)
	if err := problems.Failure(invalidMember); err != nil {
		return nil, err
	}
	var next member
	return &next, inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, members, err := lockedMember(ctx, tx, deal, memberID)
		if err != nil {
			return err
		}
		if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
			return err
		}
		next = *current
		if request.RoleID.Set {
			next.Role = role
		}
		if share != nil {
			next.Credit = *share
		}
		changes := memberChanges(current, &next)
		if len(changes) == 0 {
			return nil
		}
		others := allocated(members, memberID)
		if next.Credit.GreaterThan(current.Credit.Decimal) && others.Add(next.Credit.Decimal).GreaterThan(fullCredit) {
			return creditExceeded(others)
		}
		next.UpdatedAt = clock.Moment{Time: clock.Now()}
		if err := saveMember(ctx, tx, &next); err != nil {
			return err
		}
		return next.record(ctx, tx, memberUpdated, changes)
	})
}

func removeMember(ctx context.Context, id, written string) error {
	deal, err := changeable(ctx, id)
	if err != nil {
		return err
	}
	memberID, valid := clock.ParseID(written)
	if !valid {
		return memberMissing()
	}
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, _, err := lockedMember(ctx, tx, deal, memberID)
		if err != nil {
			return err
		}
		if err := deleteMember(ctx, tx, current); err != nil {
			return err
		}
		return current.record(ctx, tx, memberRemoved, memberChanges(current, nil))
	})
}
