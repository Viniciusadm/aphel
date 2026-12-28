package sequences

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/email"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/tenant"
	"aphel/text"
)

const (
	codeNotFound     = "sequence_not_found"
	codeKeyTaken     = "sequence_key_taken"
	longestAutoKey   = 56
	refusedSequence  = "invalid sequence"
	invalidKeyFormat = "must be snake_case: lowercase letters, digits and underscores, starting with a letter (max 64)"
)

type listQuery struct {
	Active *bool   `query:"active" json:"active"`
	Search *string `query:"search" json:"search"`
}

type sequenceRequest struct {
	_           payload.Strict
	Key         *string                  `json:"key"`
	Name        *string                  `json:"name"`
	Description payload.Optional[string] `json:"description"`
	Active      *bool                    `json:"is_active"`
	Opening     *string                  `json:"window_start"`
	Closing     *string                  `json:"window_end"`
	DailyLimit  *uint32                  `json:"daily_limit"`
	Steps       *[]stepRequest           `json:"steps"`
}

type stepMetrics struct {
	Position uint32   `json:"position"`
	StepID   string   `json:"step_id"`
	Kind     stepKind `json:"kind"`
	Executed uint64   `json:"executed"`
	Sent     uint64   `json:"sent"`
	Opened   uint64   `json:"opened"`
	Replied  uint64   `json:"replied"`
	Bounced  uint64   `json:"bounced"`
	Failed   uint64   `json:"failed"`
	Exits    uint64   `json:"exits"`
}

type metrics struct {
	Enrollments counts        `json:"enrollments"`
	Steps       []stepMetrics `json:"steps"`
}

func missing() error { return fault.New(fault.NotFound, codeNotFound, "sequence was not found") }

func readable(ctx context.Context) (access.Visibility, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return access.Visibility{}, err
	}
	if scope.Has(crm.ManageSequences) {
		return access.Visibility{Reach: access.Organization}, nil
	}
	return scope.Visible(crm.ReadSequences)
}

func find(ctx context.Context, written string) (*sequence, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing()
	}
	found, err := findSequence(ctx, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func list(ctx context.Context, wanted *listQuery, offset, limit int) (total int, found []sequence, err error) {
	visible, err := readable(ctx)
	if err != nil {
		return 0, nil, err
	}
	if total, found, err = findSequences(ctx, wanted, offset, limit); err != nil {
		return 0, nil, err
	}
	return total, found, countEnrollments(ctx, found, &visible)
}

func get(ctx context.Context, written string) (*sequence, error) {
	visible, err := readable(ctx)
	if err != nil {
		return nil, err
	}
	found, err := find(ctx, written)
	if err != nil {
		return nil, err
	}
	return found.counted(ctx, &visible)
}

func (s *sequence) counted(ctx context.Context, visible *access.Visibility) (*sequence, error) {
	one := []sequence{*s}
	return &one[0], countEnrollments(ctx, one, visible)
}

func measure(ctx context.Context, written string) (*metrics, error) {
	visible, err := readable(ctx)
	if err != nil {
		return nil, err
	}
	found, err := find(ctx, written)
	if err != nil {
		return nil, err
	}
	if found, err = found.counted(ctx, &visible); err != nil {
		return nil, err
	}
	measured, err := measuredSteps(ctx, found.ID, &visible)
	if err != nil {
		return nil, err
	}
	answer := &metrics{found.Enrollments, make([]stepMetrics, len(found.Steps))}
	for index := range found.Steps {
		one := &found.Steps[index]
		answer.Steps[index] = measured[one.Position]
		answer.Steps[index].Position, answer.Steps[index].StepID, answer.Steps[index].Kind = one.Position, one.ID, one.Kind
	}
	return answer, nil
}

func (s *sequence) apply(ctx context.Context, request *sequenceRequest, problems *fault.Problems) error {
	if request.Name != nil {
		if name, valid := nameOf(*request.Name, problems); valid {
			s.Name = name
		}
	}
	if wanted := httpapi.Trimmed(request.Key); wanted != "" {
		if configuration.ValidKey(wanted) {
			s.Key = wanted
		} else {
			report(problems, "key", invalidKeyFormat)
		}
	}
	if request.Description.Set {
		s.Description = nil
		if written := httpapi.Trimmed(request.Description.Value); written != "" {
			s.Description = &written
			if utf8.RuneCountInString(written) > longestDescription {
				report(problems, "description", "must have at most 1000 characters")
			}
		}
	}
	if request.Active != nil {
		s.Active = *request.Active
	}
	s.openBetween(request.Opening, request.Closing, problems)
	if request.DailyLimit != nil {
		s.limitTo(*request.DailyLimit, problems)
	}
	if request.Steps == nil {
		return nil
	}
	templates, err := templateKeys(ctx)
	if err == nil {
		s.Steps = checkSteps(*request.Steps, s.Steps, templates, problems)
	}
	return err
}

func templateKeys(ctx context.Context) (map[string]string, error) {
	reader, found, err := module.Provider[email.AutomationReader](ctx)
	if err != nil || !found {
		return nil, err
	}
	return reader.TemplateKeys(ctx)
}

func (s *sequence) reserveKey(ctx context.Context) error {
	base := s.Key
	if base == "" {
		base = strings.TrimRight(text.Cut(configuration.KeyFromName(s.Name), longestAutoKey), "_")
	}
	taken, err := takenKeys(ctx, base, s.ID)
	switch {
	case err != nil:
		return err
	case s.Key != "" && taken[s.Key]:
		return fault.New(fault.Conflict, codeKeyTaken, "another sequence already uses this key")
	case s.Key != "":
		return nil
	}
	s.Key = base
	for suffix := 2; taken[s.Key]; suffix++ {
		s.Key = base + "_" + strconv.Itoa(suffix)
	}
	return nil
}

func (s *sequence) announce(ctx context.Context, tx *database.Tx, event string, content map[string]any, changes []change.Field) error {
	content["sequence_id"], content["key"] = s.ID, s.Key
	if err := change.Publish(ctx, tx, change.Mutation{Type: event, Payload: content}); err != nil {
		return err
	}
	return change.Audit(ctx, tx, change.Mutation{Record: &change.Ref{Type: sequenceKind, ID: s.ID}, Type: event, Changes: changes})
}

func transact(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func managing(ctx context.Context) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return scope, scope.Require(crm.ManageSequences)
}

func newSequence(author string, at time.Time) *sequence {
	now := clock.Moment{Time: at}
	return &sequence{
		ID: clock.NewID(), Active: true, Opening: usualOpening, Closing: usualClosing, DailyLimit: usualLimit, Steps: []step{},
		CreatedBy: &author, UpdatedBy: &author, CreatedAt: now, UpdatedAt: now,
	}
}

func create(ctx context.Context, request sequenceRequest) (*sequence, error) {
	scope, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	created := newSequence(scope.UserID, clock.Now())
	var problems fault.Problems
	if httpapi.Trimmed(request.Name) == "" {
		report(&problems, "name", "must not be empty")
	}
	if err := created.apply(ctx, &request, &problems); err != nil {
		return nil, err
	}
	if err := problems.Failure(refusedSequence); err != nil {
		return nil, err
	}
	if err := created.reserveKey(ctx); err != nil {
		return nil, err
	}
	changes, err := change.Between(nil, created.snapshot())
	if err != nil {
		return nil, err
	}
	return created, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := insertSequence(ctx, tx, created); err != nil {
			return err
		}
		return created.announce(ctx, tx, "sequence.created", map[string]any{"name": created.Name}, changes)
	})
}

func update(ctx context.Context, written string, request *sequenceRequest, expected *time.Time) (*sequence, error) {
	scope, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	current, err := find(ctx, written)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	var problems fault.Problems
	updated := *current
	if err := updated.apply(ctx, request, &problems); err != nil {
		return nil, err
	}
	if err := problems.Failure(refusedSequence); err != nil {
		return nil, err
	}
	if updated.Key != current.Key {
		if err := updated.reserveKey(ctx); err != nil {
			return nil, err
		}
	}
	changes, err := change.Between(current.snapshot(), updated.snapshot())
	if err != nil {
		return nil, err
	}
	if len(changes) > 0 {
		updated.UpdatedAt, updated.UpdatedBy = clock.Moment{Time: clock.Now()}, &scope.UserID
		if err := transact(ctx, func(ctx context.Context, tx *database.Tx) error {
			if err := updateSequence(ctx, tx, &updated); err != nil {
				return err
			}
			return updated.announce(ctx, tx, "sequence.updated", map[string]any{"changes": changes}, changes)
		}); err != nil {
			return nil, err
		}
	} else {
		updated = *current
	}
	return updated.counted(ctx, &access.Visibility{Reach: access.Organization})
}

func remove(ctx context.Context, written string) error {
	if _, err := managing(ctx); err != nil {
		return err
	}
	current, err := find(ctx, written)
	if err != nil {
		return err
	}
	changes, err := change.Between(current.snapshot(), nil)
	if err != nil {
		return err
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := sequenceTable.Delete(ctx, tx, current); err != nil {
			return err
		}
		return current.announce(ctx, tx, "sequence.deleted", map[string]any{"name": current.Name}, changes)
	})
}
