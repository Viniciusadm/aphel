package email

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/reference_cleanup"
	"aphel/database"
	"aphel/fault"
	"aphel/mailtext"
	"aphel/module"
	"aphel/payload"
)

const (
	canRead    access.Permission = "emails.read"
	canSend    access.Permission = "emails.send"
	canProtect access.Permission = "privacy.manage"

	codeNoTemplate  = "email_template_not_found"
	codeKeyTaken    = "email_template_key_taken"
	invalidTemplate = "invalid e-mail template"

	templateType   = "email.email_template"
	templateTarget = "email.template"

	ofOrganization = "organization"
	personal       = "personal"

	longestTemplateName = 200
	longestSubject      = 998
	longestTemplate     = 512 * 1024
	longestKeyBase      = 56
	mostKeyAttempts     = 50

	badRecordType = "must be contact, company, deal or a custom object"
)

type Template struct {
	ID         string       `json:"id" db:"id,key"`
	Key        string       `json:"key" db:"key,audit"`
	Name       string       `json:"name" db:"name,audit"`
	Scope      string       `json:"scope" db:"scope,fixed,audit"`
	OwnerID    *string      `json:"owner_id" db:"owner_id,fixed"`
	OwnerKey   string       `json:"-" db:"owner_key,fixed"`
	RecordType *string      `json:"record_type" db:"record_type,audit"`
	Subject    string       `json:"subject" db:"subject,audit"`
	HTML       string       `json:"body_html" db:"body_html,audit"`
	CreatedBy  *string      `json:"-" db:"created_by,fixed"`
	UpdatedBy  *string      `json:"-" db:"updated_by"`
	CreatedAt  clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt  clock.Moment `json:"updated_at" db:"updated_at"`
}

type NewTemplate struct {
	Key        *string `json:"key"`
	Name       string  `json:"name"`
	Scope      *string `json:"scope"`
	RecordType *string `json:"record_type"`
	Subject    string  `json:"subject,default"`
	HTML       string  `json:"body_html,default"`
}

type TemplateChanges struct {
	Key        *string                  `json:"key"`
	Name       *string                  `json:"name"`
	RecordType payload.Optional[string] `json:"record_type"`
	Subject    *string                  `json:"subject"`
	HTML       *string                  `json:"body_html"`
}

func noTemplate() error {
	return fault.New(fault.NotFound, codeNoTemplate, "e-mail template was not found")
}

func keyTaken(key string) error {
	return fault.Newf(fault.Conflict, codeKeyTaken, "there is already an e-mail template with the key %s", key)
}

func isEmailRecord(ctx context.Context, kind string) (bool, error) {
	if slices.Contains([]string{crm.Contact, crm.Company, crm.Deal}, kind) {
		return true, nil
	}
	app, err := module.From(ctx)
	return err == nil && app.Custom(kind), err
}

func tidyTemplateName(written string, problems *fault.Problems) string {
	name := strings.Join(strings.Fields(written), " ")
	if name == "" {
		problems.Check("name", "must not be empty")
	} else if utf8.RuneCountInString(name) > longestTemplateName {
		problems.Check("name", fmt.Sprintf("must have at most %d characters", longestTemplateName))
	}
	return name
}

var oneLine = strings.NewReplacer("\r", " ", "\n", " ")

func tidySubject(written string, problems *fault.Problems) string {
	subject := strings.TrimSpace(oneLine.Replace(written))
	if utf8.RuneCountInString(subject) > longestSubject {
		problems.Check("subject", fmt.Sprintf("must have at most %d characters", longestSubject))
	}
	return subject
}

func tidyBody(written string, problems *fault.Problems) string {
	if len(written) > longestTemplate {
		problems.Check("body_html", fmt.Sprintf("must have at most %d bytes", longestTemplate))
	}
	return mailtext.Sanitize(written)
}

func trimmed(written *string) string {
	if written == nil {
		return ""
	}
	return strings.TrimSpace(*written)
}

func tidyRecordType(ctx context.Context, written *string, problems *fault.Problems) (*string, error) {
	kind := trimmed(written)
	if kind == "" {
		return nil, nil
	}
	accepted, err := isEmailRecord(ctx, kind)
	if err == nil && !accepted {
		problems.Check("record_type", badRecordType)
	}
	return &kind, err
}

func requireReader(ctx context.Context) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil || scope.Has(access.SettingsManage) {
		return scope, err
	}
	return scope, scope.Require(canSend)
}

func requireWriter(ctx context.Context, reach string) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if reach == ofOrganization {
		return scope, scope.Require(access.SettingsManage)
	}
	return scope, scope.Require(canSend)
}

func listTemplates(ctx context.Context, reach, kind *string) ([]Template, error) {
	scope, err := requireReader(ctx)
	if err != nil {
		return nil, err
	}
	wanted := cmp.Or(trimmed(reach), "all")
	if !slices.Contains([]string{"all", ofOrganization, personal}, wanted) {
		return nil, fault.Field("invalid template filter", "scope", "must be all, organization or personal")
	}
	return templatesFor(ctx, wanted, scope.UserID, trimmed(kind))
}

func getTemplate(ctx context.Context, id string) (*Template, error) {
	if _, err := requireReader(ctx); err != nil {
		return nil, err
	}
	return visibleTemplate(ctx, id)
}

func visibleTemplate(ctx context.Context, written string) (*Template, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, noTemplate()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := findTemplate(ctx, id)
	if err == nil && (found == nil || found.Scope != ofOrganization && found.OwnerKey != scope.UserID) {
		err = noTemplate()
	}
	if err != nil {
		return nil, err
	}
	return found, nil
}

func (t *Template) announce(ctx context.Context, tx *database.Tx, verb string, changes []change.Field) error {
	return announce(ctx, tx, "email_template."+verb, map[string]any{"template_id": t.ID, "key": t.Key, "scope": t.Scope, "owner_id": t.OwnerID},
		&change.Ref{Type: templateType, ID: t.ID}, changes)
}

func createTemplate(ctx context.Context, request NewTemplate) (*Template, error) {
	reach := cmp.Or(trimmed(request.Scope), personal)
	if reach != ofOrganization && reach != personal {
		return nil, fault.Field(invalidTemplate, "scope", "must be organization or personal")
	}
	scope, err := requireWriter(ctx, reach)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	added := &Template{ID: clock.NewID(), Scope: reach, Key: trimmed(request.Key), CreatedBy: &scope.UserID, UpdatedBy: &scope.UserID}
	added.Name = tidyTemplateName(request.Name, &problems)
	added.Subject = tidySubject(request.Subject, &problems)
	added.HTML = tidyBody(request.HTML, &problems)
	if added.RecordType, err = tidyRecordType(ctx, request.RecordType, &problems); err != nil {
		return nil, err
	}
	if added.Key != "" && !configuration.ValidKey(added.Key) {
		problems.Check("key", configuration.KeyShape)
	}
	if err := problems.Failure(invalidTemplate); err != nil {
		return nil, err
	}
	if reach == personal {
		added.OwnerID, added.OwnerKey = &scope.UserID, scope.UserID
	}
	if err := added.chooseKey(ctx); err != nil {
		return nil, err
	}
	templates.Touch(added, clock.Now(), true)
	return added, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := templates.Insert(ctx, tx, added); err != nil {
			return err
		}
		return added.announce(ctx, tx, "created", templates.Changes(nil, added))
	})
}

func (t *Template) chooseKey(ctx context.Context) error {
	base, explicit := t.Key, t.Key != ""
	if !explicit {
		base = firstRunes(configuration.KeyFromName(t.Name), longestKeyBase)
	}
	used, err := similarKeys(ctx, t.OwnerKey, base)
	if err != nil {
		return err
	}
	if explicit {
		if slices.Contains(used, base) {
			return keyTaken(base)
		}
		return nil
	}
	t.Key = base
	for attempt := 2; slices.Contains(used, t.Key); attempt++ {
		if t.Key = fmt.Sprintf("%s_%d", base, attempt); attempt > mostKeyAttempts {
			t.Key = base + "_" + strings.ReplaceAll(clock.NewID(), "-", "")[:6]
			break
		}
	}
	return nil
}

func updateTemplate(ctx context.Context, id string, request TemplateChanges) (*Template, error) {
	current, err := visibleTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	scope, err := requireWriter(ctx, current.Scope)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	updated := *current
	if request.Name != nil {
		updated.Name = tidyTemplateName(*request.Name, &problems)
	}
	if request.Subject != nil {
		updated.Subject = tidySubject(*request.Subject, &problems)
	}
	if request.HTML != nil {
		updated.HTML = tidyBody(*request.HTML, &problems)
	}
	if request.RecordType.Set {
		if updated.RecordType, err = tidyRecordType(ctx, request.RecordType.Value, &problems); err != nil {
			return nil, err
		}
	}
	if request.Key != nil {
		if updated.Key = trimmed(request.Key); !configuration.ValidKey(updated.Key) {
			problems.Check("key", configuration.KeyShape)
		}
	}
	if err := problems.Failure(invalidTemplate); err != nil {
		return nil, err
	}
	if updated.Key != current.Key {
		used, err := similarKeys(ctx, current.OwnerKey, updated.Key)
		if err == nil && slices.Contains(used, updated.Key) {
			err = keyTaken(updated.Key)
		}
		if err != nil {
			return nil, err
		}
	}
	changes := templates.Changes(current, &updated)
	if len(changes) == 0 {
		return current, nil
	}
	updated.UpdatedBy = &scope.UserID
	templates.Touch(&updated, clock.Now(), false)
	return &updated, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := templates.Update(ctx, tx, &updated); err != nil {
			return err
		}
		return updated.announce(ctx, tx, "updated", changes)
	})
}

func deleteTemplate(ctx context.Context, id string) error {
	current, err := visibleTemplate(ctx, id)
	if err != nil {
		return err
	}
	if _, err := requireWriter(ctx, current.Scope); err != nil {
		return err
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := templates.Delete(ctx, tx, current); err != nil {
			return err
		}
		if err := cleanup.Removed(ctx, tx, templateTarget, current.ID); err != nil {
			return err
		}
		return current.announce(ctx, tx, "deleted", templates.Changes(current, nil))
	})
}
