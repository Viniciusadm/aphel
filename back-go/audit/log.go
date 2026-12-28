package audit

import (
	"context"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const (
	longestActor  = 64
	millisecond   = "2006-01-02T15:04:05.000Z"
	serviceActor  = "service"
	userActor     = "user"
	oneRecordOnly = "without audit.read, ask for the history of one record (record_type and record_id)"
)

var knownActors = []string{userActor, "system", "api_token", "automation", "plugin"}

type parameters struct {
	RecordType *string `query:"record_type"`
	RecordID   *string `query:"record_id"`
	Actor      *string `query:"actor"`
	From       *string `query:"from"`
	To         *string `query:"to"`
}

type filter struct {
	recordType string
	recordID   string
	actor      string
	period     httpapi.Period
}

type actor struct {
	Type  string  `json:"type"`
	Kind  string  `json:"kind"`
	ID    *string `json:"id"`
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

type entry struct {
	ID         string            `json:"id"`
	Actor      actor             `json:"actor"`
	Action     string            `json:"action"`
	RecordType *string           `json:"record_type"`
	RecordID   *string           `json:"record_id"`
	Changes    []change.Field    `json:"changes"`
	IP         *string           `json:"ip"`
	Reason     *string           `json:"reason"`
	CausedBy   *change.Causation `json:"caused_by"`
	Execution  *change.Execution `json:"execution"`
	OccurredAt string            `json:"occurred_at"`
}

func Mount(r *httpapi.Group) {
	r.Get("/audit-logs", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		written, err := httpapi.Query[parameters](r)
		if err != nil {
			return err
		}
		found, total, err := list(r.Context(), written, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
}

func list(ctx context.Context, written parameters, page httpapi.Page) ([]entry, int, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	records, err := module.Registry(ctx)
	if err != nil {
		return nil, 0, err
	}
	chosen, problems := written.filter()
	if denied := scope.Require(access.AuditRead); denied != nil {
		readable, err := chosen.readable(ctx, records)
		if err != nil {
			return nil, 0, err
		}
		if !readable {
			return nil, 0, denied
		}
	}
	if err := problems.Failure("invalid audit log filters"); err != nil {
		return nil, 0, err
	}
	found, total, err := chosen.find(ctx, page)
	if err != nil {
		return nil, 0, err
	}
	return found, total, mask(ctx, scope, records, found)
}

func (q parameters) filter() (filter, fault.Problems) {
	var problems fault.Problems
	chosen := filter{recordType: httpapi.Trimmed(q.RecordType), recordID: httpapi.Trimmed(q.RecordID), actor: httpapi.Trimmed(q.Actor)}
	if chosen.recordType != "" && !record.ValidType(chosen.recordType) {
		problems.Check("record_type", "must be lowercase letters, digits or underscores")
		chosen.recordType = ""
	}
	if chosen.recordID != "" {
		id, valid := clock.ParseID(chosen.recordID)
		if chosen.recordID = id; !valid {
			problems.Check("record_id", "must be a UUID")
			chosen.recordID = ""
		}
	}
	if utf8.RuneCountInString(chosen.actor) > longestActor {
		problems.Check("actor", "must have at most 64 characters")
	}
	chosen.period = httpapi.ParsePeriod(q.From, q.To, "must be an RFC 3339 date and time", &problems)
	return chosen, problems
}

func (f filter) readable(ctx context.Context, records *record.Registry) (bool, error) {
	if f.recordType == "" || f.recordID == "" {
		return false, nil
	}
	entity := records.Find(f.recordType)
	if entity == nil {
		return false, nil
	}
	return query.Allows(ctx, entity, entity.Read, f.recordID)
}

func (f filter) apply(statement *database.Statement) *database.Statement {
	statement.Add(" WHERE TRUE")
	for _, known := range [][2]string{{"a.record_type", f.recordType}, {"a.record_id", f.recordID}, {"a.actor_id", f.actor}} {
		if known[1] != "" {
			statement.Add(" AND "+known[0]+" = ?", known[1])
		}
	}
	return statement.AddPeriod("a.occurred_at", f.period.From, f.period.To)
}

func (f filter) find(ctx context.Context, page httpapi.Page) ([]entry, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], f.apply(database.NewStatement("SELECT COUNT(*) FROM audit_logs a")))
	if err != nil {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, scan, f.apply(database.NewStatement(
		"SELECT a.id, a.action, a.record_type, a.record_id, a.actor_type, a.actor_id, a.changes, a.ip, a.reason, a.causation, a.execution, a.occurred_at, u.display_name, u.email "+
			"FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_id AND a.actor_type = 'user'")).
		Add(" ORDER BY a.occurred_at DESC, a.id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func scan(row database.Row) (found entry, err error) {
	var changes database.Stored[[]change.Field]
	var causation database.Stored[*change.Causation]
	var execution database.Stored[*change.Execution]
	var occurred time.Time
	err = row.Scan(&found.ID, &found.Action, &found.RecordType, &found.RecordID, &found.Actor.Kind, &found.Actor.ID, &changes, &found.IP, &found.Reason,
		&causation, &execution, &occurred, &found.Actor.Name, &found.Actor.Email)
	found.Actor.Type = serviceActor
	if slices.Contains(knownActors, found.Actor.Kind) {
		found.Actor.Type = found.Actor.Kind
	}
	if found.RecordType == nil || found.RecordID == nil {
		found.RecordType, found.RecordID = nil, nil
	}
	found.Changes, found.CausedBy, found.Execution = append([]change.Field{}, changes.Value...), causation.Value, execution.Value
	found.OccurredAt = occurred.UTC().Format(millisecond)
	return found, err
}

func mask(ctx context.Context, scope *access.Scope, records *record.Registry, found []entry) error {
	policies := map[string]*fields.Policy{}
	for index := range found {
		kind := found[index].RecordType
		if kind == nil {
			continue
		}
		policy, known := policies[*kind]
		if entity := records.Find(*kind); !known && entity != nil {
			var err error
			if policy, err = fields.PolicyFor(ctx, scope, entity); err != nil {
				return err
			}
			policies[*kind] = policy
		}
		if policy != nil && policy.Restricts() {
			policy.MaskChanges(found[index].Changes)
		}
	}
	return nil
}
