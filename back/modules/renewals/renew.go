package renewals

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	lines "aphel/contracts/line_items"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/native"
	"aphel/period"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
	"aphel/text"

	"github.com/shopspring/decimal"
)

const (
	scanJob      = "renewals.scan"
	renewalEvent = "deal.renewal_created"
	mostDue      = 500
	duePage      = 100
)

type scan struct {
	today           time.Time
	created, failed int
}

func scanDue(ctx context.Context, _ jobs.Reserved) error {
	chosen, err := enabled(ctx)
	if err != nil || len(chosen) == 0 {
		return err
	}
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return err
	}
	running := &scan{today: period.LocalDay(clock.Now(), zone)}
	for index := range chosen {
		one := &chosen[index]
		if one.UpdatedBy == nil {
			slog.WarnContext(ctx, "renewal settings without an author were skipped", "pipeline_id", one.PipelineID)
			continue
		}
		scope, err := app.LoadScope(ctx, *one.UpdatedBy)
		if err != nil {
			return err
		}
		if scope == nil {
			slog.WarnContext(ctx, "the author of the renewal settings is no longer an active user", "pipeline_id", one.PipelineID)
			continue
		}
		if err := running.pipeline(access.With(ctx, scope), one); err != nil {
			return err
		}
	}
	if running.created > 0 || running.failed > 0 {
		slog.InfoContext(ctx, "deal renewals processed", "created", running.created, "failed", running.failed)
	}
	return nil
}

func (s *scan) pipeline(ctx context.Context, chosen *settings) error {
	reader, err := reader(ctx)
	if err != nil {
		return err
	}
	due, err := dueDeals(ctx, reader, chosen, s.today)
	if err != nil {
		return err
	}
	for _, id := range due {
		switch created, err := chosen.renew(ctx, reader, id); {
		case err != nil:
			s.failed++
			slog.WarnContext(ctx, "could not create the renewal of a deal", "deal_id", id, "error", err)
		case created:
			s.created++
		}
	}
	return nil
}

func reader(ctx context.Context) (deals.RenewalReader, error) {
	return module.Require[deals.RenewalReader](ctx, "deal_renewal_reader_unavailable", "deal renewals are not enabled")
}

func dueDeals(ctx context.Context, reader deals.RenewalReader, chosen *settings, today time.Time) ([]string, error) {
	wanted := deals.RenewalsDue{PipelineID: chosen.PipelineID, Today: today, DaysBefore: int(chosen.DaysBefore)}
	var due []string
	for len(due) < mostDue {
		page, err := reader.Due(ctx, wanted)
		if err != nil || len(page) == 0 {
			return due, err
		}
		wanted.After = &page[len(page)-1]
		ids := make([]string, len(page))
		for index := range page {
			ids[index] = page[index].ID
		}
		known, err := processed(ctx, ids)
		if err != nil {
			return nil, err
		}
		due = append(due, slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(known, id) })...)
		if len(page) < duePage {
			break
		}
	}
	return due[:min(len(due), mostDue)], nil
}

type original struct {
	id          string
	title       string
	currency    string
	amount      *decimal.Decimal
	contractEnd *time.Time
	contactID   *string
	companyID   *string
	ownerID     *string
	source      *string
}

func readOriginal(ctx context.Context, id string) (*original, error) {
	owner, err := native.EntityOf(ctx, crm.Deal)
	if err != nil {
		return nil, err
	}
	found, err := records.Load(ctx, owner, id)
	if err != nil {
		return nil, err
	}
	title, currency := written(found, "title"), written(found, "currency")
	if title == nil || currency == nil {
		return nil, fault.New(fault.Forbidden, "", "the original deal fields are not readable")
	}
	source := &original{
		id: id, title: *title, currency: *currency, contactID: written(found, "contact_id"), companyID: written(found, "company_id"), ownerID: written(found, "owner_id"),
		source: written(found, "source"),
	}
	if amount := found["amount"]; amount != nil {
		value, err := decimal.NewFromString(fmt.Sprint(amount))
		if err != nil {
			return nil, err
		}
		source.amount = &value
	}
	if end := written(found, "contract_end"); end != nil {
		if day, valid := clock.ParseDay(*end); valid {
			source.contractEnd = &day.Time
		}
	}
	return source, nil
}

func written(values record.Values, key string) *string {
	if known, isText := values[key].(string); isText {
		return &known
	}
	return nil
}

func (s *settings) renew(ctx context.Context, reader deals.RenewalReader, id string) (bool, error) {
	source, err := readOriginal(ctx, id)
	if err != nil {
		return false, err
	}
	items, err := recurring(ctx, id)
	if err != nil {
		return false, err
	}
	existing, err := reader.Existing(ctx, id)
	if err != nil {
		return false, err
	}
	if existing == nil {
		if existing, err = s.create(ctx, reader, source, items); err != nil {
			return false, err
		}
	}
	if !existing.Deleted {
		if err := copyItems(ctx, existing.DealID, items); err != nil {
			return false, err
		}
	}
	return source.finish(ctx, existing.DealID)
}

func recurring(ctx context.Context, id string) ([]lines.Item, error) {
	provider, found, err := module.Provider[lines.Lines](ctx)
	if err != nil || !found {
		return nil, err
	}
	rows, err := provider.Rows(ctx, change.Ref{Type: crm.Deal, ID: id})
	return slices.DeleteFunc(rows, func(row lines.Item) bool { return row.Line.Recurrence == lines.Once }), err
}

func titleOf(prefix, title string) string {
	full := prefix + title
	if cut := text.Cut(full, deals.LongestTitle); cut != full {
		return strings.TrimRight(cut, " \t\r\n")
	}
	return full
}

func (s *settings) creation(source *original, items []lines.Item) deals.RenewalCreation {
	next := deals.RenewalCreation{
		Title: titleOf(s.Prefix, source.title), Amount: source.amount, Currency: source.currency, PipelineID: s.TargetPipelineID, StageID: s.TargetStageID,
		ExpectedClose: source.contractEnd, ContactID: source.contactID, CompanyID: source.companyID, Source: source.source, OriginalID: source.id,
	}
	if len(items) > 0 {
		next.Amount = new(lines.Total(items))
	}
	if s.Owner == originalOwner {
		next.OwnerID = source.ownerID
	}
	if source.contractEnd != nil {
		next.ContractStart = new(source.contractEnd.AddDate(0, 0, 1))
	}
	return next
}

func (s *settings) create(ctx context.Context, reader deals.RenewalReader, source *original, items []lines.Item) (*deals.ExistingRenewal, error) {
	writer, err := module.Require[deals.RenewalWriter](ctx, "deal_renewal_writer_unavailable", "deal renewals are not enabled")
	if err != nil {
		return nil, err
	}
	creation := s.creation(source, items)
	id, refused := writer.CreateRenewal(ctx, creation)
	if refused != nil && creation.OwnerID != nil && len(fault.From(refused).Fields) > 0 {
		creation.OwnerID = nil
		id, refused = writer.CreateRenewal(ctx, creation)
	}
	if refused == nil {
		return &deals.ExistingRenewal{DealID: id}, nil
	}
	existing, err := reader.Existing(ctx, source.id)
	if err == nil && existing == nil {
		err = refused
	}
	return existing, err
}

func copyItems(ctx context.Context, id string, items []lines.Item) error {
	if len(items) == 0 {
		return nil
	}
	provider, found, err := module.Provider[lines.Lines](ctx)
	if err != nil || !found {
		return err
	}
	subject := change.Ref{Type: crm.Deal, ID: id}
	present, err := provider.Rows(ctx, subject)
	if err != nil || len(present) > 0 {
		return err
	}
	copied := make([]lines.Line, len(items))
	for index := range items {
		copied[index] = items[index].Line
	}
	_, err = provider.Replace(ctx, subject, copied)
	return err
}

func (o *original) finish(ctx context.Context, renewal string) (created bool, err error) {
	scope, err := access.From(ctx)
	if err != nil {
		return false, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	var end any
	if o.contractEnd != nil {
		end = o.contractEnd.Format(time.DateOnly)
	}
	return created, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if created, err = markRenewed(ctx, tx, o.id, renewal, clock.Moment{Time: clock.Now()}); err != nil || !created {
			return err
		}
		return change.Record(change.By(ctx, change.Actor{Kind: "system"}), tx, change.Mutation{
			Record: &change.Ref{Type: crm.Deal, ID: renewal}, Type: renewalEvent,
			Payload: map[string]any{
				"original_deal_id": o.id, "original_title": o.title, "renewal_deal_id": renewal, "contract_end": end, "owner_id": o.ownerID, "requested_by": scope.UserID,
			},
		})
	})
}
