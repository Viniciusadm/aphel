package privacy

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
)

const (
	policyCreated  = "retention_policy.created"
	policyUpdated  = "retention_policy.updated"
	policyDeleted  = "retention_policy.deleted"
	policyEnabled  = "retention_policy.enabled"
	policyDisabled = "retention_policy.disabled"
	runRequested   = "retention_run.requested"

	mostPolicies     = 50
	fewestThreshold  = 1
	mostThreshold    = 36_500
	longestName      = 140
	previewStaysGood = time.Hour
)

type action string

const (
	archiveInactive     action = "archive_inactive"
	purgeArchived       action = "purge_archived"
	purgeAuditLogs      action = "purge_audit_logs"
	purgeSecurityEvents action = "purge_security_events"
	purgeDomainEvents   action = "purge_domain_events"
	purgeOrphanFiles    action = "purge_orphan_files"
)

var actions = []action{archiveInactive, purgeArchived, purgeAuditLogs, purgeSecurityEvents, purgeDomainEvents, purgeOrphanFiles}

func (a action) aboutRecords() bool { return a == archiveInactive || a == purgeArchived }

type policy struct {
	ID             string        `db:"id,key"`
	Name           string        `db:"name"`
	Action         action        `db:"action,fixed"`
	RecordType     *string       `db:"record_type,fixed"`
	ThresholdDays  uint32        `db:"threshold_days"`
	Enabled        bool          `db:"is_enabled"`
	PreviewedCount *int64        `db:"previewed_count"`
	PreviewedAt    *clock.Moment `db:"previewed_at"`
	LastRunAt      *clock.Moment `db:"last_run_at,fixed"`
	CreatedBy      *string       `db:"created_by,fixed"`
	CreatedByName  *string       `db:"created_by_name" read:"(SELECT display_name FROM users WHERE users.id = retention_policies.created_by)"`
	CreatedAt      clock.Moment  `db:"created_at,fixed"`
	UpdatedAt      clock.Moment  `db:"updated_at"`
}

type shownPolicy struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	Action         action        `json:"action"`
	RecordType     *string       `json:"record_type"`
	ThresholdDays  uint32        `json:"threshold_days"`
	Enabled        bool          `json:"is_enabled"`
	PreviewedCount *int64        `json:"previewed_count"`
	PreviewedAt    *clock.Moment `json:"previewed_at"`
	Fresh          bool          `json:"preview_fresh"`
	LastRunAt      *clock.Moment `json:"last_run_at"`
	CreatedBy      *user         `json:"created_by"`
	CreatedAt      clock.Moment  `json:"created_at"`
	UpdatedAt      clock.Moment  `json:"updated_at"`
}

type sentPolicy struct {
	Name          string  `json:"name"`
	Action        string  `json:"action"`
	RecordType    *string `json:"record_type"`
	ThresholdDays uint32  `json:"threshold_days"`
}

type changedPolicy struct {
	Name          *string `json:"name"`
	ThresholdDays *uint32 `json:"threshold_days"`
}

type preview struct {
	Affected    int64        `json:"affected"`
	ThresholdAt clock.Moment `json:"threshold_at"`
	PreviewedAt clock.Moment `json:"previewed_at"`
}

func missingPolicy() error {
	return fault.New(fault.NotFound, codePolicyNotFound, "retention policy was not found")
}

func previewRequired() error {
	return fault.New(fault.Conflict, codePreviewRequired, "preview the policy (less than an hour ago and after its last change) before enabling or running it")
}

func (p *policy) ref() *change.Ref { return &change.Ref{Type: policyType, ID: p.ID} }

func (p *policy) fresh(now time.Time) bool {
	return p.PreviewedAt != nil && !p.PreviewedAt.Before(p.UpdatedAt.Time) && now.Sub(p.PreviewedAt.Time) <= previewStaysGood
}

func (p *policy) threshold(now time.Time) time.Time { return now.AddDate(0, 0, -int(p.ThresholdDays)) }

func (p *policy) shown() shownPolicy {
	return shownPolicy{
		ID: p.ID, Name: p.Name, Action: p.Action, RecordType: p.RecordType, ThresholdDays: p.ThresholdDays, Enabled: p.Enabled,
		PreviewedCount: p.PreviewedCount, PreviewedAt: p.PreviewedAt, Fresh: p.fresh(clock.Now()), LastRunAt: p.LastRunAt,
		CreatedBy: userOf(p.CreatedBy, p.CreatedByName), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func (p *policy) summary() map[string]any {
	return map[string]any{"name": p.Name, "action": p.Action, "record_type": p.RecordType, "threshold_days": p.ThresholdDays, "is_enabled": p.Enabled}
}

func (p *policy) check(ctx context.Context) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	var problems fault.Problems
	if p.Name == "" || utf8.RuneCountInString(p.Name) > longestName {
		problems.Check("name", fmt.Sprintf("must have between 1 and %d characters", longestName))
	}
	switch {
	case p.Action.aboutRecords():
		if p.RecordType == nil || !kept(registry.Find(*p.RecordType)) {
			problems.Check("record_type", "must be a record type that can be archived and deleted for this action")
		}
	case p.RecordType != nil:
		problems.Check("record_type", "is not accepted for this action")
	}
	if p.ThresholdDays < fewestThreshold || p.ThresholdDays > mostThreshold {
		problems.Check("threshold_days", fmt.Sprintf("must be between %d and %d", fewestThreshold, mostThreshold))
	}
	return problems.Failure("invalid retention policy")
}

func kept(entity *record.Entity) bool { return retainable(entity) && entity.Handler != nil }

func (p *policy) entity(ctx context.Context) (*record.Entity, error) {
	if p.RecordType == nil {
		return nil, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return registry.Require(*p.RecordType)
}

func listPolicies(ctx context.Context) ([]shownPolicy, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, err
	}
	found, err := everyPolicy(ctx)
	shown := make([]shownPolicy, len(found))
	for index := range found {
		shown[index] = found[index].shown()
	}
	return shown, err
}

func loadPolicy(ctx context.Context, written string) (*policy, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missingPolicy()
	}
	found, err := findPolicy(ctx, id)
	if err == nil && found == nil {
		err = missingPolicy()
	}
	return found, err
}

func reloadedPolicy(ctx context.Context, id string) (*shownPolicy, error) {
	found, err := findPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, missingPolicy()
	}
	shown := found.shown()
	return &shown, nil
}

func createPolicy(ctx context.Context, sent *sentPolicy) (*shownPolicy, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.PrivacyManage); err != nil {
		return nil, err
	}
	if !slices.Contains(actions, action(sent.Action)) {
		return nil, fault.Field("invalid retention policy", "action",
			"must be archive_inactive, purge_archived, purge_audit_logs, purge_security_events, purge_domain_events or purge_orphan_files")
	}
	now := clock.Moment{Time: clock.Now()}
	added := &policy{ID: clock.NewID(), Name: strings.TrimSpace(sent.Name), Action: action(sent.Action), ThresholdDays: sent.ThresholdDays, CreatedBy: &scope.UserID, CreatedAt: now, UpdatedAt: now}
	if kind := httpapi.Trimmed(sent.RecordType); kind != "" {
		added.RecordType = &kind
	}
	if err := added.check(ctx); err != nil {
		return nil, err
	}
	count, err := countPolicies(ctx)
	if err != nil {
		return nil, err
	}
	if count >= mostPolicies {
		return nil, fault.Newf(fault.Validation, codePolicyLimit, "an organization can have at most %d retention policies", mostPolicies)
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := policies.Insert(ctx, tx, added); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Record: added.ref(), Type: policyCreated, Payload: added.summary(), Changes: []change.Field{{Field: "policy", New: added.summary()}}})
	})
	if err != nil {
		return nil, err
	}
	return reloadedPolicy(ctx, added.ID)
}

func updatePolicy(ctx context.Context, id string, sent *changedPolicy) (*shownPolicy, error) {
	current, err := loadPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	wanted := *current
	if sent.Name != nil {
		wanted.Name = strings.TrimSpace(*sent.Name)
	}
	if sent.ThresholdDays != nil {
		wanted.ThresholdDays = *sent.ThresholdDays
	}
	if err := wanted.check(ctx); err != nil {
		return nil, err
	}
	if wanted.Name == current.Name && wanted.ThresholdDays == current.ThresholdDays {
		shown := current.shown()
		return &shown, nil
	}
	if wanted.ThresholdDays != current.ThresholdDays {
		wanted.Enabled, wanted.PreviewedAt, wanted.PreviewedCount = false, nil, nil
	}
	wanted.UpdatedAt = clock.Moment{Time: clock.Now()}
	return wanted.save(ctx, change.Mutation{Record: wanted.ref(), Type: policyUpdated, Payload: wanted.summary(), Changes: []change.Field{{Field: "policy", Old: current.summary(), New: wanted.summary()}}})
}

func (p *policy) save(ctx context.Context, mutation change.Mutation) (*shownPolicy, error) {
	err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := policies.Update(ctx, tx, p); err != nil {
			return err
		}
		return change.Record(ctx, tx, mutation)
	})
	if err != nil {
		return nil, err
	}
	return reloadedPolicy(ctx, p.ID)
}

func deletePolicy(ctx context.Context, id string) error {
	found, err := loadPolicy(ctx, id)
	if err != nil {
		return err
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := policies.Delete(ctx, tx, found); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Record: found.ref(), Type: policyDeleted, Payload: found.summary(), Changes: []change.Field{{Field: "policy", Old: found.summary()}}})
	})
}

func previewPolicy(ctx context.Context, id string) (*preview, error) {
	found, err := loadPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	entity, err := found.entity(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	threshold := found.threshold(now)
	affected, err := countCandidates(ctx, found.Action, entity, threshold)
	if err != nil {
		return nil, err
	}
	return &preview{Affected: affected, ThresholdAt: clock.Moment{Time: threshold}, PreviewedAt: clock.Moment{Time: now}}, found.savePreview(ctx, affected, now)
}

func enablePolicy(ctx context.Context, id string, enabled bool) (*shownPolicy, error) {
	found, err := loadPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	if found.Enabled == enabled {
		shown := found.shown()
		return &shown, nil
	}
	if enabled && !found.fresh(clock.Now()) {
		return nil, previewRequired()
	}
	event := policyDisabled
	if enabled {
		event = policyEnabled
	}
	found.Enabled = enabled
	return found.save(ctx, change.Mutation{
		Record: found.ref(), Type: event, Payload: map[string]any{"name": found.Name, "action": found.Action, "previewed_count": found.PreviewedCount},
		Changes: []change.Field{{Field: "is_enabled", Old: !enabled, New: enabled}, {Field: "previewed_count", New: found.PreviewedCount}},
	})
}

func requestRun(ctx context.Context, id string) (*shownRun, error) {
	found, err := loadPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	if !found.fresh(now) {
		return nil, previewRequired()
	}
	added := found.newRun(byHand, &scope.UserID, now)
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := runs.Insert(ctx, tx, added); err != nil {
			return err
		}
		if err := change.Record(ctx, tx, change.Mutation{
			Record: added.ref(), Type: runRequested,
			Payload: map[string]any{"run_id": added.ID, "policy_id": found.ID, "action": found.Action, "previewed_count": found.PreviewedCount},
			Changes: []change.Field{{Field: "policy", New: found.summary()}},
		}); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, added.job())
		return err
	})
	if err != nil {
		return nil, err
	}
	saved, err := findRun(ctx, added.ID)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, fault.New(fault.Internal, "", "the retention run was not stored")
	}
	shown := saved.shown()
	return &shown, nil
}
