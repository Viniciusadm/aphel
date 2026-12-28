package automations

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/modules/automations/flow"
	"aphel/payload"
	"aphel/secrets"
	"aphel/tenant"
)

const (
	recordType = "automations.automation"

	codeNotFound = "automation_not_found"
	codeKeyTaken = "automation_key_taken"
	codeInvalid  = "invalid_automation"
	codeLimit    = "automation_limit_reached"

	invalidKey = "must start with a letter and have up to 64 lowercase letters, digits or '_'"

	mostAutomations    = 200
	longestName        = 140
	longestDescription = 1000
	statsDays          = 30
)

type Status string

const (
	draft  Status = "draft"
	active Status = "active"
	paused Status = "paused"
)

func (Status) Choices() []string { return []string{string(draft), string(active), string(paused)} }

type Automation struct {
	ID          string                 `db:"id,key" json:"id"`
	Key         string                 `db:"key,fixed,audit" json:"key"`
	Name        string                 `db:"name,audit" json:"name"`
	Description *string                `db:"description,audit" json:"description"`
	RecordType  string                 `db:"record_type,fixed,audit" json:"record_type"`
	Trigger     automation.TriggerSpec `db:"trigger,audit" json:"trigger"`
	Definition  flow.Definition        `db:"definition,audit" json:"definition"`
	Status      Status                 `db:"status,audit" json:"status"`
	Version     int                    `db:"version,audit" json:"version"`
	CreatedBy   *string                `db:"created_by,fixed" json:"created_by"`
	UpdatedBy   *string                `db:"updated_by" json:"updated_by"`
	CreatedAt   clock.Moment           `db:"created_at" json:"created_at"`
	UpdatedAt   clock.Moment           `db:"updated_at" json:"updated_at"`
}

type stats struct {
	LastRunAt *string `json:"last_run_at"`
	Runs      int     `json:"runs_30d"`
	Failed    int     `json:"failed_30d"`
	Waiting   int     `json:"waiting"`
}

type summary struct {
	Automation
	Stats stats `json:"stats"`
}

type listQuery struct {
	Status     *Status `query:"status"`
	RecordType *string `query:"record_type"`
	Search     *string `query:"search"`
}

type createRequest struct {
	Key         *string `json:"key"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	RecordType  string  `json:"record_type"`
	Trigger     any     `json:"trigger"`
	Definition  any     `json:"definition,default"`
}

func (r *createRequest) Defaults() { r.Definition = map[string]any{"steps": []any{}} }

type updateRequest struct {
	Name        *string                  `json:"name"`
	Description payload.Optional[string] `json:"description"`
	Trigger     *any                     `json:"trigger"`
	Definition  *any                     `json:"definition"`
}

func missing() error { return fault.New(fault.NotFound, codeNotFound, "automation not found") }

func invalid(problems fault.Problems) error {
	if len(problems) == 0 {
		return nil
	}
	return &fault.Error{Kind: fault.Validation, Code: codeInvalid, Message: "invalid automation", Fields: problems}
}

func malformed(field string, err error) error {
	return invalid(fault.Problems{{Field: field, Message: "is invalid: " + err.Error()}})
}

func get(ctx context.Context, written string) (*Automation, error) {
	if err := access.Require(ctx, automation.Manage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing()
	}
	found, err := findAutomation(ctx, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func list(ctx context.Context, wanted listQuery, page httpapi.Page) ([]summary, int, error) {
	if err := access.Require(ctx, automation.Manage); err != nil {
		return nil, 0, err
	}
	found, total, err := findPage(ctx, wanted, page)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, len(found))
	for index := range found {
		ids[index] = found[index].ID
	}
	known, err := statsOf(ctx, ids, clock.Now().AddDate(0, 0, -statsDays))
	shown := make([]summary, len(found))
	for index := range found {
		shown[index] = summary{found[index], known[found[index].ID]}
	}
	return shown, total, err
}

func tidyDescription(written *string) *string {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil
	}
	tidy := strings.TrimSpace(*written)
	return &tidy
}

func (a *Automation) textProblems() (problems fault.Problems) {
	if length := utf8.RuneCountInString(a.Name); length == 0 || length > longestName {
		problems.Check("name", fmt.Sprintf("must have 1 to %d characters", longestName))
	}
	if a.Description != nil && utf8.RuneCountInString(*a.Description) > longestDescription {
		problems.Check("description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
	return problems
}

func chooseKey(ctx context.Context, wanted *string, name string, problems *fault.Problems) (string, error) {
	key := httpapi.Trimmed(wanted)
	if key == "" {
		return unusedKey(ctx, keyFrom(name))
	}
	if !validKey.MatchString(key) {
		problems.Check("key", invalidKey)
		return "", nil
	}
	taken, err := keyTaken(ctx, key)
	if err == nil && taken {
		err = fault.New(fault.Conflict, codeKeyTaken, "another automation already uses this key")
	}
	return key, err
}

func create(ctx context.Context, request createRequest) (*Automation, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(automation.Manage); err != nil {
		return nil, err
	}
	if total, err := countAutomations(ctx); err != nil {
		return nil, err
	} else if total >= mostAutomations {
		return nil, fault.Newf(fault.Conflict, codeLimit, "an organization can have at most %d automations", mostAutomations)
	}
	now := clock.Moment{Time: clock.Now()}
	added := &Automation{
		ID: clock.NewID(), Name: strings.TrimSpace(request.Name), Description: tidyDescription(request.Description),
		RecordType: strings.TrimSpace(request.RecordType), Status: draft, CreatedBy: &scope.UserID, UpdatedBy: &scope.UserID, CreatedAt: now, UpdatedAt: now,
	}
	problems := added.textProblems()
	if added.Key, err = chooseKey(ctx, request.Key, added.Name, &problems); err != nil {
		return nil, err
	}
	if err := added.read(&request.Trigger, &request.Definition); err != nil {
		return nil, err
	}
	refused, err := validate(ctx, added, false)
	if err != nil {
		return nil, err
	}
	if err := invalid(append(problems, refused...)); err != nil {
		return nil, err
	}
	hidden, err := extractSecrets(ctx, &added.Definition, nil)
	if err != nil {
		return nil, err
	}
	return added, added.save(ctx, "created", automationRows.Changes(nil, added), func(tx *database.Tx) error {
		if err := automationRows.Insert(ctx, tx, added); err != nil {
			return err
		}
		return storeSecrets(ctx, tx, added.ID, hidden)
	})
}

func (a *Automation) read(trigger, definition *any) error {
	if trigger != nil {
		parsed, err := automation.ParseTrigger(*trigger)
		if err != nil {
			return malformed("trigger", err)
		}
		a.Trigger = *parsed
	}
	if definition != nil {
		parsed, err := flow.Parse(*definition)
		if err != nil {
			return malformed("definition", err)
		}
		a.Definition = *parsed
	}
	return nil
}

func update(ctx context.Context, id string, request updateRequest, expected *time.Time) (*Automation, error) {
	current, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	updated, err := current.edited(ctx)
	if err != nil {
		return nil, err
	}
	if request.Name != nil {
		updated.Name = strings.TrimSpace(*request.Name)
	}
	if request.Description.Set {
		updated.Description = tidyDescription(request.Description.Value)
	}
	if err := updated.read(request.Trigger, request.Definition); err != nil {
		return nil, err
	}
	refused, err := validate(ctx, updated, false)
	if err != nil {
		return nil, err
	}
	if err := invalid(append(updated.textProblems(), refused...)); err != nil {
		return nil, err
	}
	hidden, err := extractSecrets(ctx, &updated.Definition, &current.Definition)
	if err != nil {
		return nil, err
	}
	changes := automationRows.Changes(current, updated)
	if len(changes) == 0 && len(hidden) == 0 {
		return current, nil
	}
	return updated, updated.save(ctx, "updated", changes, func(tx *database.Tx) error {
		if err := automationRows.Update(ctx, tx, updated); err != nil {
			return err
		}
		return storeSecrets(ctx, tx, updated.ID, hidden)
	})
}

func (a *Automation) edited(ctx context.Context) (*Automation, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	edited := *a
	edited.UpdatedBy, edited.UpdatedAt = &scope.UserID, clock.Moment{Time: clock.Now()}
	return &edited, nil
}

func remove(ctx context.Context, id string) error {
	current, err := get(ctx, id)
	if err != nil {
		return err
	}
	return current.save(ctx, "deleted", automationRows.Changes(current, nil), func(tx *database.Tx) error {
		if err := secrets.RemoveOwner(ctx, tx, "automation", current.ID); err != nil {
			return err
		}
		return automationRows.Delete(ctx, tx, current)
	})
}

func (a *Automation) save(ctx context.Context, verb string, changes []change.Field, write func(*database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(tx *database.Tx) error {
		if err := write(tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: recordType, ID: a.ID}, Type: "automation." + verb, Changes: changes,
			Payload: map[string]any{
				"key": a.Key, "name": a.Name, "record_type": a.RecordType, "trigger_type": a.Trigger.Type, "status": a.Status, "version": a.Version,
			},
		})
	})
}
