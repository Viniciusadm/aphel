package duplicates

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/merges"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/tenant"
)

const (
	scanKind    = "duplicates.scan"
	cleanupKind = "duplicates.cleanup"

	scanBatch    = 1000
	cleanupBatch = 500
	flushSize    = 500
	mostMatches  = 10

	eventDismissed = "duplicate.dismissed"
	eventRules     = "duplicate_rules.updated"

	codeNotFound = "duplicate_candidate_not_found"
	codeResolved = "duplicate_candidate_resolved"
)

type status string

const (
	pending   status = "pending"
	dismissed status = "dismissed"
	merged    status = "merged"
)

type setting struct {
	Rule    rule `json:"rule"`
	Enabled bool `json:"enabled"`
}

type summary struct {
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Subtitle  *string      `json:"subtitle"`
	OwnerID   *string      `json:"owner_id"`
	CreatedAt clock.Moment `json:"created_at"`
}

type candidate struct {
	ID         string        `json:"id"`
	RecordType string        `json:"record_type"`
	Record     summary       `json:"record"`
	Duplicate  summary       `json:"duplicate"`
	Rules      []rule        `json:"rules"`
	Status     status        `json:"status"`
	DetectedAt clock.Moment  `json:"detected_at"`
	ResolvedAt *clock.Moment `json:"resolved_at"`
}

func missing() error {
	return fault.New(fault.NotFound, codeNotFound, "duplicate candidate was not found")
}

func resolved() error {
	return fault.New(fault.Conflict, codeResolved, "the duplicate candidate was already resolved")
}

func (k *kind) settings(ctx context.Context) ([]setting, error) {
	stored, err := k.storedRules(ctx)
	if err != nil {
		return nil, err
	}
	found := []setting{}
	for _, one := range k.rules() {
		enabled, known := stored[one]
		found = append(found, setting{one, enabled || !known})
	}
	return found, nil
}

func (k *kind) enabled(ctx context.Context) ([]rule, error) {
	settings, err := k.settings(ctx)
	var found []rule
	for _, known := range settings {
		if known.Enabled {
			found = append(found, known.Rule)
		}
	}
	return found, err
}

func choosable(set *fields.Set, key string) bool {
	known := set.Find(key)
	return !set.Hides(key) && (known == nil || known.Access == fields.Editable)
}

func (k *kind) subtitles(ctx context.Context) ([]string, error) {
	set, err := fields.Visible(ctx, k.Entity)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(k.summaryColumns()), func(column string) bool {
		known := k.stored(column)
		return known == nil || set.Active(known.Key) == nil
	}), nil
}

type listQuery struct {
	RecordType *string `query:"record_type"`
	Status     *string `query:"status"`
}

func list(ctx context.Context, asked *listQuery, page httpapi.Page) ([]candidate, int, error) {
	var problems fault.Problems
	written, wanted := crm.Contact, pending
	if asked.RecordType != nil {
		written = *asked.RecordType
	}
	known, err := findKind(ctx, written)
	if err != nil {
		return nil, 0, err
	}
	if known == nil {
		problems.Check("record_type", notDetected)
	}
	if asked.Status != nil {
		wanted = status(strings.TrimSpace(*asked.Status))
		if !slices.Contains([]status{pending, dismissed, merged}, wanted) {
			problems.Check("status", "must be pending, dismissed or merged")
		}
	}
	if err := problems.Failure("invalid duplicate query"); err != nil {
		return nil, 0, err
	}
	scope, visible, err := seen(ctx, known.Read)
	if err != nil {
		return nil, 0, err
	}
	subtitles, err := known.subtitles(ctx)
	if err != nil {
		return nil, 0, err
	}
	return known.list(ctx, wanted, scope, visible, subtitles, page)
}

func get(ctx context.Context, written string) (*kind, *candidate, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, nil, missing()
	}
	stored, err := candidateType(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	known, err := findKind(ctx, stored)
	if err != nil {
		return nil, nil, err
	}
	if known == nil {
		return nil, nil, missing()
	}
	if err := access.Require(ctx, known.Read); err != nil {
		return nil, nil, err
	}
	subtitles, err := known.subtitles(ctx)
	if err != nil {
		return nil, nil, err
	}
	found, err := known.candidate(ctx, id, subtitles)
	if err != nil {
		return nil, nil, err
	}
	if found == nil {
		return nil, nil, missing()
	}
	reached, err := known.visible(ctx, known.Read, []string{found.Record.ID, found.Duplicate.ID}, found.Status == merged)
	if err == nil && len(reached) < 2 {
		err = missing()
	}
	return known, found, err
}

func dismiss(ctx context.Context, written string) (*candidate, error) {
	known, found, err := get(ctx, written)
	if err != nil {
		return nil, err
	}
	if err := access.Require(ctx, known.Update); err != nil {
		return nil, err
	}
	if found.Status != pending {
		return nil, resolved()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	at := clock.Moment{Time: clock.Now()}
	subject := known.Ref(found.Record.ID)
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		done, err := markDismissed(ctx, tx, found.ID, scope.UserID, at.Time)
		if err != nil {
			return err
		}
		if !done {
			return resolved()
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &subject, Type: eventDismissed,
			Payload: map[string]any{"candidate_id": found.ID, "record_id": found.Record.ID, "duplicate_id": found.Duplicate.ID},
			Changes: []change.Field{{Field: "status", Old: pending, New: dismissed}},
		})
	})
	found.Status, found.ResolvedAt = dismissed, &at
	return found, err
}

type rulesView struct {
	RecordType string    `json:"record_type"`
	Rules      []setting `json:"rules"`
}

func rules(ctx context.Context, written string) (*rulesView, error) {
	known, err := requireKind(ctx, written)
	if err != nil {
		return nil, err
	}
	if err := access.Require(ctx, known.Read); err != nil {
		return nil, err
	}
	settings, err := known.settings(ctx)
	return &rulesView{written, settings}, err
}

type rulesRequest struct {
	RecordType string          `json:"record_type"`
	Rules      map[string]bool `json:"rules"`
}

func (r *rulesRequest) updates(known *kind) (updates []setting, err error) {
	var problems fault.Problems
	for _, key := range slices.Sorted(maps.Keys(r.Rules)) {
		if one := rule(strings.TrimSpace(key)); slices.Contains(known.rules(), one) {
			updates = append(updates, setting{one, r.Rules[key]})
			continue
		}
		problems.Check("rules."+key, "is not a duplicate rule of this record type")
	}
	return updates, problems.Failure("invalid duplicate rules")
}

func saveRules(ctx context.Context, sent rulesRequest) (*rulesView, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	known, err := requireKind(ctx, sent.RecordType)
	if err != nil {
		return nil, err
	}
	updates, err := sent.updates(known)
	if err != nil {
		return nil, err
	}
	current, err := known.settings(ctx)
	if err != nil {
		return nil, err
	}
	var changes []change.Field
	for _, update := range updates {
		for _, old := range current {
			if old.Rule == update.Rule && old.Enabled != update.Enabled {
				changes = append(changes, change.Field{Field: known.Type + "." + string(update.Rule), Old: old.Enabled, New: update.Enabled})
			}
		}
	}
	if len(changes) == 0 {
		return &rulesView{sent.RecordType, current}, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, update := range updates {
			if err := saveRule(ctx, tx, known.Type, update); err != nil {
				return err
			}
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: "organization", ID: nobody}, Type: eventRules,
			Payload: map[string]any{"record_type": known.Type, "rules": updates}, Changes: changes,
		})
	})
	if err != nil {
		return nil, err
	}
	return rules(ctx, sent.RecordType)
}

func (k *kind) matches(ctx context.Context, wanted *fingerprint, restrict func(*database.Statement)) ([]merges.Duplicate, []match, error) {
	enabled, err := k.enabled(ctx)
	if err != nil || len(enabled) == 0 {
		return nil, nil, err
	}
	probable, err := k.probable(ctx, wanted, enabled, restrict)
	if err != nil {
		return nil, nil, err
	}
	var shown []merges.Duplicate
	var found []match
	for _, other := range probable {
		matched := k.matched(wanted, other, enabled)
		if len(matched) == 0 || other.id == wanted.id {
			continue
		}
		keys := make([]string, len(matched))
		for index, one := range matched {
			keys[index] = string(one)
		}
		shown = append(shown, merges.Duplicate{RecordID: other.id, Title: other.name, Rules: keys})
		found = append(found, match{ordered(wanted.id, other.id), matched})
	}
	return shown, found, nil
}

func check(ctx context.Context, sent probe) ([]merges.Duplicate, error) {
	known, err := requireKind(ctx, sent.RecordType)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if !scope.Has(known.Create) {
		if err := scope.Require(known.Update); err != nil {
			return nil, err
		}
	}
	found := []merges.Duplicate{}
	if !scope.Has(known.Read) {
		return found, nil
	}
	visible, err := scope.Visible(known.Read)
	if err != nil {
		return nil, err
	}
	shown, _, err := known.matches(ctx, sent.fingerprint(known), func(s *database.Statement) { known.Restrict(s, scope, visible, "r") })
	return append(found, shown[:min(len(shown), mostMatches)]...), err
}

type detector struct{}

func (detector) Detect(ctx context.Context, kind, id string) []merges.Duplicate {
	found, err := detect(ctx, kind, id)
	if err != nil {
		slog.WarnContext(ctx, "duplicate check after creation failed", "error", err)
		return nil
	}
	return found
}

func (detector) Survivor(ctx context.Context, kind, written string) (string, error) {
	known, err := findKind(ctx, kind)
	if err != nil || known == nil {
		return "", err
	}
	if err := access.Require(ctx, known.Read); err != nil {
		return "", err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return "", nil
	}
	return mergedInto(ctx, known.Type, id)
}

func detect(ctx context.Context, written, id string) ([]merges.Duplicate, error) {
	known, err := findKind(ctx, written)
	if err != nil || known == nil {
		return nil, err
	}
	wanted, err := known.fingerprints(ctx, []string{id})
	if err != nil || len(wanted) == 0 {
		return nil, err
	}
	shown, found, err := known.matches(ctx, wanted[0], nil)
	if err != nil || len(shown) == 0 {
		return nil, err
	}
	if err := known.keep(ctx, found[:min(len(found), mostMatches)]); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil || !scope.Has(known.Read) {
		return nil, err
	}
	ids := make([]string, len(shown))
	for index := range shown {
		ids[index] = shown[index].RecordID
	}
	reached, err := known.visible(ctx, known.Read, ids, false)
	if err != nil {
		return nil, err
	}
	shown = slices.DeleteFunc(shown, func(one merges.Duplicate) bool { return !slices.Contains(reached, one.RecordID) })
	return shown[:min(len(shown), mostMatches)], nil
}

func (k *kind) keep(ctx context.Context, found []match) error {
	if len(found) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return k.upsert(ctx, tx, found, clock.Now()) })
}

func requestScan(ctx context.Context) error {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := markQueued(ctx, tx, scope.UserID); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: scanKind, Payload: struct{}{}, UniqueKey: scanKind, MaxAttempts: 3})
		return err
	})
}
