package validation_rules

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/records"
	"aphel/tenant"
)

const noRecord = "00000000-0000-0000-0000-000000000000"

type CreateRequest struct {
	RecordType string  `json:"record_type"`
	Key        *string `json:"key"`
	Name       string  `json:"name"`
	Expression string  `json:"expression,default"`
	Message    string  `json:"message"`
	Field      *string `json:"field"`
	Timing     *string `json:"applies_on"`
	Limit      *Limit  `json:"creation_limit"`
	Active     *bool   `json:"is_active"`
}

type UpdateRequest struct {
	Name       *string                  `json:"name"`
	Expression *string                  `json:"expression"`
	Message    *string                  `json:"message"`
	Field      payload.Optional[string] `json:"field"`
	Timing     *string                  `json:"applies_on"`
	Limit      payload.Optional[Limit]  `json:"creation_limit"`
	Active     *bool                    `json:"is_active"`
}

type OrderRequest struct {
	RecordType string   `json:"record_type"`
	IDs        []string `json:"ids"`
}

func list(ctx context.Context, recordType string) ([]Rule, error) {
	if _, err := managing(ctx); err != nil {
		return nil, err
	}
	found, err := stored(ctx, recordType)
	return append([]Rule{}, found...), err
}

func show(ctx context.Context, written string) (*Rule, error) {
	if _, err := managing(ctx); err != nil {
		return nil, err
	}
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, notFound()
	}
	rule, err := ruleByID(ctx, id)
	if err == nil && rule == nil {
		err = notFound()
	}
	return rule, err
}

func timing(written *string, problems *fault.Problems) Timing {
	if written == nil || strings.TrimSpace(*written) == "" {
		return Always
	}
	return checkedTiming(*written, Always, problems)
}

func checkedTiming(written string, current Timing, problems *fault.Problems) Timing {
	if known := Timing(strings.TrimSpace(written)); known.known() {
		return known
	}
	problems.Check("applies_on", timingProblem)
	return current
}

func create(ctx context.Context, request CreateRequest) (*Rule, error) {
	scope, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	kind := strings.TrimSpace(request.RecordType)
	if supported, err := validated(ctx, kind); err != nil {
		return nil, err
	} else if !supported {
		return nil, fault.Field(invalidRule, "record_type", kindProblem)
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	existing, err := stored(ctx, entity.Type)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	if len(existing) >= mostRules {
		problems.Check("record_type", fmt.Sprintf("can have at most %d validation rules", mostRules))
	}
	rule := &Rule{ID: clock.NewID(), RecordType: entity.Type, Active: request.Active == nil || *request.Active, CreatedBy: &scope.UserID, UpdatedBy: &scope.UserID}
	if rule.Key, err = chosenKey(ctx, &request, &problems); err != nil {
		return nil, err
	}
	rule.Timing = timing(request.Timing, &problems)
	rule.Name, rule.Expression, rule.Message = strings.TrimSpace(request.Name), strings.TrimSpace(request.Expression), strings.TrimSpace(request.Message)
	rule.Field = filled(request.Field)
	rule.limit(request.Limit)
	for index := range existing {
		rule.Position = max(rule.Position, existing[index].Position+1)
	}
	found, err := rule.examine(ctx)
	if err != nil {
		return nil, err
	}
	if err := append(problems, found...).Failure(invalidRule); err != nil {
		return nil, err
	}
	rules.Touch(rule, clock.Now(), true)
	return rule, save(ctx, rule, "created", changesBetween(nil, rule), rules.Insert)
}

func chosenKey(ctx context.Context, request *CreateRequest, problems *fault.Problems) (string, error) {
	given := filled(request.Key)
	if given == nil {
		return freeKey(ctx, request.Name)
	}
	if !configuration.ValidKey(*given) {
		problems.Check("key", configuration.KeyShape)
		return *given, nil
	}
	taken, err := keysLike(ctx, *given)
	if err == nil && slices.Contains(taken, *given) {
		problems.Check("key", "is already used by another rule")
	}
	return *given, err
}

func save(ctx context.Context, rule *Rule, verb string, changes []change.Field, write func(context.Context, database.Querier, *Rule) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := write(ctx, tx, rule); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: ruleKind, ID: rule.ID}, Type: ruleKind + "." + verb, Changes: changes,
			Payload: map[string]any{"changes": append([]change.Field{}, changes...), "rule": rule.summary()},
		})
	})
}

func update(ctx context.Context, id string, expected *time.Time, request UpdateRequest) (*Rule, error) {
	scope, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	current, err := show(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	rule := *current
	var problems fault.Problems
	for target, written := range map[*string]*string{&rule.Name: request.Name, &rule.Expression: request.Expression, &rule.Message: request.Message} {
		if written != nil {
			*target = strings.TrimSpace(*written)
		}
	}
	if request.Field.Set {
		rule.Field = filled(request.Field.Value)
	}
	if request.Timing != nil {
		rule.Timing = checkedTiming(*request.Timing, rule.Timing, &problems)
	}
	if request.Limit.Set {
		rule.limit(request.Limit.Value)
	}
	if request.Active != nil {
		rule.Active = *request.Active
	}
	found, err := rule.examine(ctx)
	if err != nil {
		return nil, err
	}
	if err := append(problems, found...).Failure(invalidRule); err != nil {
		return nil, err
	}
	changes := changesBetween(current, &rule)
	if len(changes) == 0 {
		return current, nil
	}
	rule.UpdatedBy = &scope.UserID
	rules.Touch(&rule, clock.Now(), false)
	return &rule, save(ctx, &rule, "updated", changes, rules.Update)
}

func remove(ctx context.Context, id string) error {
	rule, err := show(ctx, id)
	if err != nil {
		return err
	}
	return save(ctx, rule, "deleted", changesBetween(rule, nil), rules.Delete)
}

func reorder(ctx context.Context, request OrderRequest) ([]Rule, error) {
	if _, err := managing(ctx); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(strings.TrimSpace(request.RecordType))
	if err != nil {
		return nil, err
	}
	existing, err := stored(ctx, entity.Type)
	if err != nil {
		return nil, err
	}
	ordered, changes, err := arrange(existing, request.IDs)
	if err != nil || len(changes) == 0 {
		return existing, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	payload := records.ChangesPayload(changes).(map[string]any)
	payload["record_type"] = entity.Type
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := place(ctx, tx, ordered); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: ruleKind, ID: noRecord}, Type: ruleKind + ".reordered", Payload: payload, Changes: changes})
	})
	if err != nil {
		return nil, err
	}
	return stored(ctx, entity.Type)
}

func arrange(existing []Rule, written []string) (ordered []string, changes []change.Field, err error) {
	for position, text := range written {
		id, ok := clock.ParseID(text)
		place := slices.IndexFunc(existing, func(rule Rule) bool { return rule.ID == id })
		if !ok || place < 0 || slices.Contains(ordered, id) {
			return nil, nil, fault.Field(invalidRule, "ids", "must list the rules of the record type once each")
		}
		ordered = append(ordered, id)
		if rule := &existing[place]; rule.Position != position {
			changes = append(changes, change.Field{Field: rule.Key + ".position", Old: rule.Position, New: position})
		}
	}
	if len(ordered) != len(existing) {
		return nil, nil, fault.Field(invalidRule, "ids", "must list every rule of the record type")
	}
	return ordered, changes, nil
}
