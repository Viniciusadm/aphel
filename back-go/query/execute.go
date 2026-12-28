package query

import (
	"context"
	"crypto/sha256"

	"slices"
	"sync"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
	"aphel/tenant"
)

const (
	countLifetime = 3 * time.Second
	mostCounts    = 512
)

type counted struct {
	total  int
	stored time.Time
}

type countCache struct {
	mutex sync.Mutex
	known map[[sha256.Size]byte]counted
}

var counts = tenant.NewLocal(func() *countCache { return &countCache{known: map[[sha256.Size]byte]counted{}} })

func CountsChanged(ctx context.Context) {
	if cache, err := counts.In(ctx); err == nil {
		cache.mutex.Lock()
		clear(cache.known)
		cache.mutex.Unlock()
	}
}

func List(ctx context.Context, entity *record.Entity, query *Query) (ids []string, total int, err error) {
	plan, err := Prepare(ctx, entity, query)
	if err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	return plan.Run(ctx, db)
}

func Among(ctx context.Context, q database.Querier, entity *record.Entity, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	plan, err := Prepare(ctx, entity, ByID(ids...))
	if err != nil {
		return nil, err
	}
	visible, _, err := plan.run(ctx, q)
	return visible, err
}

func Visible(ctx context.Context, q database.Querier, entity *record.Entity, id string) (bool, error) {
	ids, err := Among(ctx, q, entity, []string{id})
	return len(ids) > 0, err
}

func Unrestricted(ctx context.Context, entity *record.Entity, permission access.Permission) (bool, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return false, err
	}
	visible, err := scope.Visible(permission)
	if err != nil || visible.Reach != access.Organization && !entity.Has(record.Global) {
		return false, nil
	}
	if permission != entity.Read {
		return true, nil
	}
	plan := &Plan{Entity: entity, Scope: scope, Visible: visible}
	err = plan.Constrain(ctx)
	return len(plan.Filter) == 0, err
}

func Reaching(ctx context.Context, entity *record.Entity, permission access.Permission) (*Plan, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := scope.Visible(permission)
	if err != nil {
		return nil, err
	}
	plan := &Plan{Entity: entity, Scope: scope, Visible: visible, Archived: WithArchived}
	return plan, plan.Constrain(ctx)
}

func Allowed(ctx context.Context, entity *record.Entity, permission access.Permission, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, access.Require(ctx, permission)
	}
	plan, err := Reaching(ctx, entity, permission)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], plan.IDs().Add(" AND r.id IN ").AddList(ids))
}

func Allows(ctx context.Context, entity *record.Entity, permission access.Permission, id string) (bool, error) {
	found, err := Allowed(ctx, entity, permission, []string{id})
	if fault.Forbids(err) {
		return false, nil
	}
	return len(found) > 0, err
}

func (p *Plan) constrain(ctx context.Context, pick func(*Constraint) func(context.Context, *Plan) error) error {
	declared, err := module.Extensions[*Constraint](ctx)
	if err != nil {
		return err
	}
	for _, constraint := range declared {
		apply := pick(constraint)
		if apply == nil || !slices.Contains(constraint.Types, p.Entity.Type) {
			continue
		}
		if err := apply(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (p *Plan) Constrain(ctx context.Context) error {
	return p.constrain(ctx, func(constraint *Constraint) func(context.Context, *Plan) error { return constraint.Listing })
}

func (p *Plan) ConstrainSearch(ctx context.Context) error {
	return p.constrain(ctx, func(constraint *Constraint) func(context.Context, *Plan) error { return constraint.Searching })
}

func (p *Plan) Run(ctx context.Context, q database.Querier) (ids []string, total int, err error) {
	ids, complete, err := p.run(ctx, q)
	if err != nil || complete {
		return ids, len(ids), err
	}
	total, err = p.count(ctx, q)
	if len(ids) > 0 {
		total = max(total, p.Offset+len(ids))
	}
	return ids, total, err
}

func (p *Plan) run(ctx context.Context, q database.Querier) (ids []string, complete bool, err error) {
	if err := p.Constrain(ctx); err != nil {
		return nil, false, err
	}
	s := database.NewStatement("SELECT r.id")
	p.from(s)
	p.joinSorts(s)
	p.join(s)
	p.where(s, true)
	p.order(s, true)
	ids, err = database.Select(ctx, q, database.Value[string], s.Add(" LIMIT ? OFFSET ?", p.Limit, p.Offset))
	return ids, p.Offset == 0 && len(ids) < p.Limit, err
}

func (p *Plan) count(ctx context.Context, q database.Querier) (int, error) {
	s := database.NewStatement("SELECT COUNT(*)")
	p.from(s)
	p.join(s)
	p.where(s, true)
	key := sha256.Sum256([]byte(s.String()))
	cache, err := counts.In(ctx)
	if err != nil {
		return 0, err
	}
	cache.mutex.Lock()
	found, ok := cache.known[key]
	cache.mutex.Unlock()
	if ok && time.Since(found.stored) < countLifetime {
		return found.total, nil
	}
	total, err := database.SelectFirst(ctx, q, database.Value[int], s)
	if err != nil {
		return 0, err
	}
	if database.Inside(ctx) != nil {
		return *total, nil
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if len(cache.known) >= mostCounts {
		clear(cache.known)
	}
	cache.known[key] = counted{*total, time.Now()}
	return *total, nil
}
