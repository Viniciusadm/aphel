package desk

import (
	"context"
	"net/http"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

func Text(values record.Values, key string) string {
	written, _ := values[key].(string)
	return strings.TrimSpace(written)
}

func ID(values record.Values, key string) string {
	id, valid := clock.ParseID(Text(values, key))
	if !valid {
		return ""
	}
	return id
}

func OrNil(written string) any {
	if written = strings.TrimSpace(written); written == "" {
		return nil
	}
	return written
}

func Pointer(written string) *string {
	if written == "" {
		return nil
	}
	return &written
}

func Load(ctx context.Context, kind, id string) (record.Values, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled || id == "" {
		return nil, err
	}
	return records.Load(ctx, entity, id)
}

func LoadAll(ctx context.Context, kind string, ids []string) ([]record.Values, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled || len(ids) == 0 {
		return nil, err
	}
	return records.Listed(ctx, entity, ids)
}

func entityOf(ctx context.Context, kind string) (*record.Entity, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err == nil && !enabled {
		err = module.Disabled()
	}
	return entity, err
}

func Change(ctx context.Context, kind, id string, values record.Values) error {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return err
	}
	input, err := records.InputFrom(values)
	if err != nil {
		return err
	}
	return records.Update(ctx, entity, id, input)
}

func Make(ctx context.Context, kind string, values record.Values) (string, error) {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return "", err
	}
	input, err := records.InputFrom(values)
	if err != nil {
		return "", err
	}
	return records.Create(ctx, entity, input)
}

func AsSystem(ctx context.Context) context.Context { return access.With(ctx, access.System()) }

func ActingFor(ctx context.Context, service string) (context.Context, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return access.With(ctx, access.System().ActingAs(service, scope.UserID)), nil
}

func Running(ctx context.Context, trigger string) (context.Context, error) {
	execution, err := change.ModuleExecution(ctx, "tickets", trigger, nil)
	if err != nil {
		return nil, err
	}
	return execution.Within(ctx), nil
}

func Missing(code, message string) error { return fault.New(fault.NotFound, code, message) }

func Refused(code, message, field, problem string) error {
	return &fault.Error{Kind: fault.Validation, Code: code, Message: message, Fields: []fault.Violation{{Field: field, Message: problem}}}
}

func Named(ctx context.Context, kind, id, code, message string) (record.Values, error) {
	known, valid := clock.ParseID(id)
	if !valid {
		return nil, Missing(code, message)
	}
	found, err := Load(ctx, kind, known)
	if err == nil && found == nil {
		err = Missing(code, message)
	}
	return found, err
}

func Saving(ctx context.Context, save func(ctx context.Context, tx *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, save)
}

func MakeIn(ctx context.Context, tx *database.Tx, kind string, values record.Values) (string, error) {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return "", err
	}
	input, err := records.InputFrom(values)
	if err != nil {
		return "", err
	}
	made, err := records.CreateIn(ctx, tx, entity, input)
	if err != nil {
		return "", err
	}
	return made.Record.ID, nil
}

func ChangeIn(ctx context.Context, tx *database.Tx, kind, id string, values record.Values) error {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return err
	}
	return records.UpdateIn(ctx, tx, entity, id, values)
}

func Answered[I, O any](handle func(ctx context.Context, id string, input *I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(handle(r.Context(), r.PathValue("id"), &input))
	}
}

func Shown[O any](handle func(ctx context.Context, id string) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(handle(r.Context(), r.PathValue("id")))
	}
}
