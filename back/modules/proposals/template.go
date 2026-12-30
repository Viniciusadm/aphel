package proposals

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/tenant"
)

const (
	codeNotFound = "proposal_template_not_found"
	codeInvalid  = "proposal_template_invalid"
	codeKeyTaken = "proposal_template_key_taken"
	codeRequired = "proposal_template_required"
	codeInactive = "proposal_template_inactive"

	templateCreated = "proposal_template.created"
	templateUpdated = "proposal_template.updated"
	templateDeleted = "proposal_template.deleted"

	longestName        = 160
	longestDescription = 500
	longestBody        = 100_000
	longestBase        = 60
	auditedBody        = 2000
	nobody             = "00000000-0000-0000-0000-000000000000"
)

var keyShape = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type template struct {
	ID          string       `json:"id" db:"id,key"`
	Key         string       `json:"key" db:"template_key,fixed"`
	Name        string       `json:"name" db:"name"`
	Description *string      `json:"description" db:"description"`
	Body        string       `json:"body" db:"body"`
	Active      bool         `json:"is_active" db:"is_active"`
	Default     bool         `json:"is_default" db:"is_default"`
	CreatedBy   *string      `json:"-" db:"created_by,fixed"`
	UpdatedBy   *string      `json:"-" db:"updated_by"`
	CreatedAt   clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt   clock.Moment `json:"updated_at" db:"updated_at"`
}

type creation struct {
	Key         *string `json:"key"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Body        string  `json:"body"`
	Active      *bool   `json:"is_active"`
	Default     *bool   `json:"is_default"`
}

type revision struct {
	Name        *string                  `json:"name"`
	Description payload.Optional[string] `json:"description"`
	Body        *string                  `json:"body"`
	Active      *bool                    `json:"is_active"`
	Default     *bool                    `json:"is_default"`
}

func templateMissing() error {
	return fault.New(fault.NotFound, codeNotFound, "proposal template not found")
}

func author(ctx context.Context) (string, error) {
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() {
		return nobody, err
	}
	return scope.UserID, nil
}

func tidy(description *string) *string {
	if description == nil {
		return nil
	}
	written := strings.TrimSpace(*description)
	if written == "" {
		return nil
	}
	return &written
}

func (t *template) problems() (found fault.Problems) {
	if !keyShape.MatchString(t.Key) {
		found.Check("key", "must start with a lowercase letter and contain only lowercase letters, digits and underscores (up to 64)")
	}
	if name := strings.TrimSpace(t.Name); name == "" || utf8.RuneCountInString(name) > longestName {
		found.Check("name", "is required and must have up to 160 characters")
	}
	if t.Description != nil && utf8.RuneCountInString(*t.Description) > longestDescription {
		found.Check("description", "must have up to 500 characters")
	}
	if strings.TrimSpace(t.Body) == "" || utf8.RuneCountInString(t.Body) > longestBody {
		found.Check("body", "is required and must have up to 100000 characters")
	}
	if t.Default && !t.Active {
		found.Check("is_default", "an inactive template cannot be the default")
	}
	return found
}

func (t *template) check(ctx context.Context) error {
	found := t.problems()
	if !found.On("body") {
		known, err := variables(ctx)
		if err != nil {
			return err
		}
		for _, problem := range parse(t.Body).check(known) {
			found.Check("body", problem.String())
		}
	}
	if len(found) == 0 {
		return nil
	}
	refused := fault.Fields("the proposal template is invalid", found...)
	refused.Code = codeInvalid
	return refused
}

func (t *template) same(other *template) bool {
	return t.Key == other.Key && t.Name == other.Name && t.Body == other.Body && t.Active == other.Active && t.Default == other.Default &&
		(t.Description == nil) == (other.Description == nil) && (t.Description == nil || *t.Description == *other.Description)
}

func (t *template) audited() []any {
	if t == nil {
		return make([]any, len(auditedFields)+1)
	}
	body := t.Body
	if letters := []rune(body); len(letters) > auditedBody {
		body = string(letters[:auditedBody]) + "…"
	}
	var description any
	if t.Description != nil {
		description = *t.Description
	}
	return []any{t.Key, t.Name, description, body, t.Active, t.Default, t.ID}
}

var auditedFields = []string{"key", "name", "description", "body", "is_active", "is_default"}

func announce(ctx context.Context, tx *database.Tx, event string, before, after *template) error {
	old, current := before.audited(), after.audited()
	var changes []change.Field
	for index, name := range auditedFields {
		if old[index] != current[index] {
			changes = append(changes, change.Field{Field: name, Old: old[index], New: current[index]})
		}
	}
	subject := after
	if subject == nil {
		subject = before
	}
	last := len(auditedFields)
	return change.Record(ctx, tx, change.Mutation{
		Type: event,
		Payload: map[string]any{
			"template_id": subject.ID, "key": subject.Key, "name": subject.Name, "is_active": subject.Active, "is_default": subject.Default,
		},
		Changes: append(changes, change.Field{Field: "template_id", Old: old[last], New: current[last]}),
	})
}

func freeKey(ctx context.Context, name string) (string, error) {
	base := strings.ReplaceAll(slug(name), "-", "_")
	if base == "" || base[0] <= '9' {
		base = "template_" + base
	}
	base = strings.TrimRight(base, "_")
	base = base[:min(len(base), longestBase)]
	taken, err := keysLike(ctx, base)
	if err != nil {
		return "", err
	}
	key := base
	for suffix := 2; slices.Contains(taken, key); suffix++ {
		key = fmt.Sprintf("%s_%d", base, suffix)
	}
	return key, nil
}

func (t *template) insert(ctx context.Context, tx *database.Tx) error {
	by, err := author(ctx)
	if err != nil {
		return err
	}
	t.ID, t.CreatedBy, t.UpdatedBy = clock.NewID(), &by, &by
	templates.Touch(t, clock.Now(), true)
	if err := addTemplate(ctx, tx, t); err != nil {
		return err
	}
	return announce(ctx, tx, templateCreated, nil, t)
}

func (t *template) update(ctx context.Context, tx *database.Tx, before *template) error {
	by, err := author(ctx)
	if err != nil {
		return err
	}
	t.UpdatedBy = &by
	templates.Touch(t, clock.Now(), false)
	if err := saveTemplate(ctx, tx, t); err != nil {
		return err
	}
	return announce(ctx, tx, templateUpdated, before, t)
}

func createTemplate(ctx context.Context, written creation) (*template, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	made := &template{
		Name: strings.TrimSpace(written.Name), Description: tidy(written.Description), Body: written.Body,
		Active: written.Active == nil || *written.Active, Default: written.Default != nil && *written.Default,
	}
	if key := tidy(written.Key); key != nil {
		made.Key = *key
	} else {
		free, err := freeKey(ctx, written.Name)
		if err != nil {
			return nil, err
		}
		made.Key = free
	}
	if err := made.check(ctx); err != nil {
		return nil, err
	}
	return made, write(ctx, made.insert)
}

func write(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return work(ctx, tx) })
}

func managed(ctx context.Context, written string) (*template, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	return requireTemplate(ctx, written)
}

func requireTemplate(ctx context.Context, written string) (*template, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, templateMissing()
	}
	found, err := templateBy(ctx, "id", id)
	if err == nil && found == nil {
		err = templateMissing()
	}
	return found, err
}

func updateTemplate(ctx context.Context, id string, written revision) (*template, error) {
	current, err := managed(ctx, id)
	if err != nil {
		return nil, err
	}
	changed := *current
	if written.Name != nil {
		changed.Name = strings.TrimSpace(*written.Name)
	}
	if written.Description.Set {
		changed.Description = tidy(written.Description.Value)
	}
	if written.Body != nil {
		changed.Body = *written.Body
	}
	if written.Active != nil {
		changed.Active = *written.Active
		changed.Default = changed.Default && changed.Active
	}
	if written.Default != nil {
		changed.Default = *written.Default
	}
	if changed.same(current) {
		return current, nil
	}
	if err := changed.check(ctx); err != nil {
		return nil, err
	}
	return &changed, write(ctx, func(ctx context.Context, tx *database.Tx) error { return changed.update(ctx, tx, current) })
}

func deleteTemplate(ctx context.Context, id string) error {
	current, err := managed(ctx, id)
	if err != nil {
		return err
	}
	return write(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := templates.Delete(ctx, tx, current); err != nil {
			return err
		}
		return announce(ctx, tx, templateDeleted, current, nil)
	})
}

func seedTemplate(ctx context.Context) error {
	exists, err := anyTemplate(ctx)
	if err != nil || exists {
		return err
	}
	description := "Modelo inicial criado ao habilitar a extensão"
	starter := &template{Key: "proposta_comercial", Name: "Proposta comercial", Description: &description, Body: starterBody, Active: true, Default: true}
	return write(ctx, starter.insert)
}

const starterBody = `# Proposta comercial

{{organization.name}}, {{today}}

À {{company.name}}
A/C {{contact.name}}

## Objeto

Apresentamos a proposta **{{deal.title}}**, preparada por {{owner.name}}.

## Itens

{{items_table}}

## Condições

- Valor total: **{{items.total}}**
- Validade da proposta: 15 dias a partir de {{today}}

---

Atenciosamente,
{{user.name}}
{{organization.name}}
`
