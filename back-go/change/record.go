package change

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/counts"
	"aphel/database"
	"aphel/jobs"
	"aphel/payload"
)

const (
	longestIP     = 45
	longestReason = 500
	redacted      = "[redacted]"
)

type Ref struct {
	Type string `json:"record_type"`
	ID   string `json:"record_id"`
}

type Field struct {
	Field string `json:"field"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

func Redacted(field string) Field { return Field{field, redacted, redacted} }

type Mutation struct {
	Record  *Ref
	Type    string
	Payload any
	Changes []Field
}

type pending struct {
	events []any
	audits []any
}

type pendingKey struct{}

func Record(ctx context.Context, tx *database.Tx, mutation Mutation) error {
	if err := Publish(ctx, tx, mutation); err != nil {
		return err
	}
	return Audit(ctx, tx, mutation)
}

func Publish(ctx context.Context, tx *database.Tx, mutation Mutation) error {
	author, known, err := authorship(ctx)
	if err != nil {
		return err
	}
	payload := mutation.Payload
	if payload == nil {
		payload = struct{}{}
	}
	written, err := documents(payload, known)
	if err != nil {
		return err
	}
	kind, id := mutation.Record.columns()
	var origin Origin
	var originKind *string
	if known.Origin != nil {
		origin, originKind = *known.Origin, &known.Origin.Kind
	}
	batch := collect(tx)
	batch.events = append(batch.events, clock.NewID(), mutation.Type, kind, id, author.Kind, author.ID,
		written[0], written[1], written[2], originKind, origin.ID, clock.Now())
	return nil
}

func Audit(ctx context.Context, tx *database.Tx, mutation Mutation) error {
	author, known, err := authorship(ctx)
	if err != nil {
		return err
	}
	written, err := documents(append([]Field{}, mutation.Changes...), known)
	if err != nil {
		return err
	}
	kind, id := mutation.Record.columns()
	batch := collect(tx)
	batch.audits = append(batch.audits, clock.NewID(), mutation.Type, kind, id, author.Kind, author.ID,
		written[0], written[1], written[2], shortened(known.IP, longestIP), shortened(known.Reason, longestReason), clock.Now())
	return nil
}

func authorship(ctx context.Context) (Actor, Circumstances, error) {
	known := From(ctx)
	if known.Execution != nil && known.Execution.ExecutorKind == pluginActor {
		return Actor{pluginActor, &known.Execution.Executor}, known, nil
	}
	if known.Author != nil {
		return *known.Author, known, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return Actor{}, known, err
	}
	return ActorOf(scope), known, nil
}

func documents(content any, known Circumstances) ([3]*string, error) {
	first, err := database.JSON(content)
	if err != nil {
		return [3]*string{}, err
	}
	execution, err := database.OptionalJSON(known.Execution)
	if err != nil {
		return [3]*string{}, err
	}
	causation, err := database.OptionalJSON(known.Causation)
	return [3]*string{&first, execution, causation}, err
}

func (r *Ref) columns() (kind, id *string) {
	if r == nil {
		return nil, nil
	}
	return &r.Type, &r.ID
}

func shortened(value *string, longest int) *string {
	if value == nil {
		return nil
	}
	characters := []rune(*value)
	cut := string(characters[:min(len(characters), longest)])
	return &cut
}

func collect(tx *database.Tx) *pending {
	return database.Attached(tx, pendingKey{}, func() *pending {
		created := &pending{}
		tx.BeforeCommit(created.write)
		return created
	})
}

func (p *pending) Mark() func() {
	events, audits := len(p.events), len(p.audits)
	return func() { p.events, p.audits = p.events[:events], p.audits[:audits] }
}

func (p *pending) write(ctx context.Context, tx *database.Tx) error {
	if len(p.events) > 0 {
		if err := insert(ctx, tx, "domain_events", "payload, execution, causation, origin_type, origin_id", "event_type", p.events); err != nil {
			return err
		}
		tx.AfterCommit(counts.Changed)
		tx.AfterCommit(jobs.RequestDispatch)
	}
	if len(p.audits) > 0 {
		return insert(ctx, tx, "audit_logs", "changes, execution, causation, ip, reason", "action", p.audits)
	}
	return nil
}

const columnCount = 12

func insert(ctx context.Context, tx *database.Tx, table, details, action string, arguments []any) error {
	row := "(" + database.Marks(columnCount) + ")"
	rows := strings.TrimSuffix(strings.Repeat(row+", ", len(arguments)/columnCount), ", ")
	_, err := database.Exec(ctx, tx, "INSERT INTO "+table+" (id, "+action+", record_type, record_id, actor_type, actor_id, "+details+", occurred_at) VALUES "+rows, arguments...)
	return err
}

func Between(before, after any) ([]Field, error) {
	old, err := members(before)
	if err != nil {
		return nil, err
	}
	updated, err := members(after)
	if err != nil {
		return nil, err
	}
	var names []string
	for name := range old {
		names = append(names, name)
	}
	for name := range updated {
		if _, repeated := old[name]; !repeated {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var changes []Field
	for _, name := range names {
		if !reflect.DeepEqual(old[name], updated[name]) {
			changes = append(changes, Field{name, old[name], updated[name]})
		}
	}
	return changes, nil
}

func members(value any) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	written, err := payload.Encode(value)
	if err != nil {
		return nil, err
	}
	var read map[string]any
	return read, json.Unmarshal(written, &read)
}
