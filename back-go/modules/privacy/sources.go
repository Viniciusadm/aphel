package privacy

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/privacy"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/redaction"
)

const (
	longestKey  = 64
	longestItem = 200

	sourceType   = "privacy.source"
	sourceErased = "privacy_request.source_erased"
)

var sourceKey = regexp.MustCompile(`^[a-z0-9_.-]+$`)

func available(ctx context.Context) (found []*contract.Source, err error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, owner := range app.Modules() {
		for _, extension := range owner.Extensions {
			source, ok := extension.(*contract.Source)
			if !ok {
				continue
			}
			if len(source.Key) > longestKey || !sourceKey.MatchString(source.Key) || known[source.Key] {
				return nil, invalidSource("invalid or duplicate privacy source")
			}
			known[source.Key] = true
			usable := true
			if source.Available != nil {
				if usable, err = source.Available(ctx); err != nil {
					return nil, err
				}
			}
			if usable {
				found = append(found, source)
			}
		}
	}
	return found, nil
}

func shownSources(ctx context.Context) ([]shownSource, error) {
	sources, err := available(ctx)
	shown := make([]shownSource, len(sources))
	for index, source := range sources {
		shown[index] = shownSource{source.Key, source.Labels}
	}
	return shown, err
}

func searchSource(ctx context.Context, source *contract.Source, subject *redaction.Subject, refs []change.Ref) ([]shownItem, error) {
	if source.Search == nil {
		return nil, nil
	}
	found, err := source.Search(ctx, subject, refs, mostFound)
	if err != nil {
		return nil, err
	}
	shown := make([]shownItem, len(found))
	for index, item := range found {
		if len(found) > mostFound || item.Target.Source != source.Key || item.Target.ID == "" || len(item.Target.ID) > longestItem {
			return nil, invalidSource("privacy source returned invalid discovery items")
		}
		shown[index] = shownItem{Source: item.Target.Source, ID: item.Target.ID, Title: item.Title, Excerpt: item.Excerpt, Reason: item.Reason, Metadata: item.Metadata}
		if item.Record != nil {
			shown[index].Record = &shownRef{item.Record.Type, item.Record.ID}
		}
	}
	return shown, nil
}

func identity(id string) bool {
	return id != "" && len(id) <= longestItem && !strings.ContainsFunc(id, unicode.IsControl)
}

func compareRefs(a, b change.Ref) int {
	if order := strings.Compare(a.Type, b.Type); order != 0 {
		return order
	}
	return strings.Compare(a.ID, b.ID)
}

func compareItems(a, b contract.Target) int {
	if order := strings.Compare(a.Source, b.Source); order != 0 {
		return order
	}
	return strings.Compare(a.ID, b.ID)
}

func (t *targets) tidy() {
	slices.SortFunc(t.records, compareRefs)
	slices.SortFunc(t.items, compareItems)
	t.records, t.items = slices.Compact(t.records), slices.Compact(t.items)
}

func (t *targets) of(source string) []string {
	ids := []string{}
	for _, item := range t.items {
		if item.Source == source {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

func (t *targets) confirmed(ctx context.Context) (*targets, error) {
	sources, err := available(ctx)
	if err != nil {
		return nil, err
	}
	invalid := func(problem string) error { return fault.Field("invalid privacy targets", "targets.items", problem) }
	var wanted []string
	for _, item := range t.items {
		if !identity(item.ID) {
			return nil, invalid("invalid source item identity")
		}
		wanted = append(wanted, item.Source)
	}
	confirmed := &targets{records: slices.Clone(t.records)}
	slices.Sort(wanted)
	for _, key := range slices.Compact(wanted) {
		index := slices.IndexFunc(sources, func(source *contract.Source) bool { return source.Key == key })
		if index < 0 {
			return nil, invalid("the source is not available")
		}
		if err := confirmed.confirm(ctx, sources[index], t.of(key)); err != nil {
			return nil, err
		}
	}
	confirmed.tidy()
	return confirmed, nil
}

func (t *targets) confirm(ctx context.Context, source *contract.Source, asked []string) error {
	if source.Existing == nil {
		return nil
	}
	existing, err := source.Existing(ctx, asked)
	if err != nil {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	for _, id := range existing {
		if !slices.Contains(asked, id) {
			return invalidSource("privacy source returned an unrequested identity")
		}
		if source.EntityType == "" {
			t.items = append(t.items, contract.Target{Source: source.Key, ID: id})
			continue
		}
		subject, err := files.ParseRecord(source.EntityType, id)
		if err != nil {
			return err
		}
		entity, err := registry.Require(source.EntityType)
		if err != nil {
			return err
		}
		if !personal(entity) {
			return invalidSource("privacy source entity does not declare personal data")
		}
		t.records = append(t.records, subject)
	}
	return nil
}

func snapshotOf(ctx context.Context, source *contract.Source, wanted *targets) (*contract.Snapshot, error) {
	if source.Snapshot == nil {
		return &contract.Snapshot{}, nil
	}
	return source.Snapshot(ctx, wanted.records, wanted.of(source.Key))
}

func markerOf(source *contract.Source) change.Ref {
	sum := sha256.Sum256([]byte(source.Key))
	return change.Ref{Type: sourceType, ID: uuid.UUID(sum[:16]).String()}
}

type erasedSource struct {
	key      string
	affected int
	keys     []string
}

func (s *stored) eraseSource(ctx context.Context, tx *database.Tx, source *contract.Source, redacted *redaction.Redaction) (*erasedSource, error) {
	var outcome contract.Erased
	var err error
	if source.Erase != nil {
		outcome, err = source.Erase(ctx, tx, &contract.Request{
			ID: s.ID, Action: s.Kind, Records: s.Targets.records, Items: s.Targets.of(source.Key), Redaction: redacted, At: clock.Now(),
		})
		if err != nil {
			slog.WarnContext(ctx, "privacy source erasure failed", "source", source.Key, "error", err)
			return nil, err
		}
	}
	mentions := 0
	if source.Redact != nil {
		if mentions, err = source.Redact(ctx, tx, redacted); err != nil {
			return nil, err
		}
	}
	return &erasedSource{source.Key, outcome.Affected + mentions, outcome.StorageKeys}, change.Record(ctx, tx, change.Mutation{
		Record: s.ref(), Type: sourceErased, Payload: map[string]any{"source": source.Key, "affected": outcome.Affected, "mentions": mentions},
		Changes: []change.Field{{Field: "source", New: source.Key}, {Field: "affected", New: outcome.Affected}},
	})
}

func (s *stored) eraseSources(ctx context.Context, sources []*contract.Source, redacted *redaction.Redaction, sum *report) error {
	for _, item := range s.Targets.items {
		if !slices.ContainsFunc(sources, func(source *contract.Source) bool { return source.Key == item.Source }) {
			return invalidSource("a requested privacy source is unavailable")
		}
	}
	var outcomes []*erasedSource
	skipped := 0
	err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, source := range sources {
			claimed, err := s.claim(ctx, tx, markerOf(source))
			if err != nil {
				return err
			}
			if !claimed {
				skipped++
				continue
			}
			outcome, err := s.eraseSource(ctx, tx, source, redacted)
			if err != nil {
				return err
			}
			outcomes = append(outcomes, outcome)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sum.Skipped += skipped
	var keys []string
	for _, outcome := range outcomes {
		sum.SourceItems[outcome.key] += outcome.affected
		keys = append(keys, outcome.keys...)
	}
	slices.Sort(keys)
	removed, err := removeStored(ctx, slices.Compact(keys))
	sum.Files += removed
	return err
}

func (s *stored) runExternal(ctx context.Context, sum *report) (map[string]any, error) {
	sources, err := module.Extensions[contract.SubjectSource](ctx)
	if err != nil {
		return nil, err
	}
	sections := map[string]any{}
	for _, source := range sources {
		for _, outcome := range source(ctx, &contract.SubjectRequest{ID: s.ID, Action: s.Kind, Records: s.Targets.records}) {
			if outcome.Err != nil {
				slog.WarnContext(ctx, "an external source of a privacy request could not be processed", "source", outcome.Source, "error", outcome.Err)
				sum.Errors++
				continue
			}
			sum.ExternalItems += affectedIn(outcome.Data)
			sections[outcome.Source] = outcome.Data
		}
	}
	return sections, nil
}
