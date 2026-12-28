package proposals

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
)

const (
	codeDealMissing  = "deal_not_found"
	codeQuoteMissing = "quote_not_found"
	codeInvalidInput = "proposal_invalid_request"

	generated = "proposal.generated"
)

type document struct {
	ID           string       `json:"id" db:"id,key"`
	DealID       string       `json:"deal_id" db:"deal_id"`
	TemplateID   *string      `json:"template_id" db:"template_id"`
	TemplateName string       `json:"template_name" db:"template_name"`
	Number       uint32       `json:"number" db:"number"`
	FileID       string       `json:"file_id" db:"file_id"`
	FileName     string       `json:"file_name" db:"file_name"`
	FileSize     int64        `json:"file_size" db:"file_size"`
	By           *string      `json:"generated_by" db:"generated_by"`
	ByName       *string      `json:"generated_by_name" db:"generated_by_name"`
	ActorType    string       `json:"-" db:"actor_type"`
	CreatedAt    clock.Moment `json:"created_at" db:"created_at"`
}

type choice struct{ id, key string }

type generation struct {
	TemplateID *string `json:"template_id"`
	QuoteID    *string `json:"quote_id"`
}

type operationInput struct {
	DealID      string  `json:"deal_id"`
	TemplateKey *string `json:"template_key"`
	generation
}

type preview struct {
	Body       *string `json:"body"`
	TemplateID *string `json:"template_id"`
	DealID     *string `json:"deal_id"`
	QuoteID    *string `json:"quote_id"`
}

type previewed struct {
	Blocks []rendered `json:"blocks"`
	Issues []issue    `json:"issues"`
	Sample bool       `json:"sample"`
}

func dealMissing() error { return fault.New(fault.NotFound, codeDealMissing, "deal not found") }

func quoteMissing() error {
	return fault.New(fault.NotFound, codeQuoteMissing, "quote not found for this deal")
}

func optionalID(written *string, name string) (string, error) {
	given := tidy(written)
	if given == nil {
		return "", nil
	}
	id, valid := clock.ParseID(*given)
	if !valid {
		refused := fault.Field("invalid identifier", name, "must be a valid id")
		refused.Code = codeInvalidInput
		return "", refused
	}
	return id, nil
}

func (p *preview) source(ctx context.Context) (body, name string, err error) {
	template, err := optionalID(p.TemplateID, "template_id")
	if err != nil {
		return "", "", err
	}
	switch {
	case p.Body != nil:
		return *p.Body, "", access.Require(ctx, manage)
	case template != "":
		found, err := visibleTemplate(ctx, template, true)
		if err != nil {
			return "", "", err
		}
		return found.Body, found.Name, nil
	}
	return "", "", fault.New(fault.Validation, codeInvalidInput, "send body or template_id")
}

func previewTemplate(ctx context.Context, asked preview) (*previewed, error) {
	deal, err := optionalID(asked.DealID, "deal_id")
	if err != nil {
		return nil, err
	}
	quote, err := optionalID(asked.QuoteID, "quote_id")
	if err != nil {
		return nil, err
	}
	body, name, err := asked.source(ctx)
	if err != nil {
		return nil, err
	}
	if deal != "" || quote != "" {
		if err := access.Require(ctx, crm.ReadDeals); err != nil {
			return nil, err
		}
	}
	known, err := variables(ctx)
	if err != nil {
		return nil, err
	}
	data, err := gather(ctx, name, deal, quote)
	if err != nil {
		return nil, err
	}
	template := parse(body)
	return &previewed{Blocks: data.render(template, known), Issues: template.check(known), Sample: data.sample}, nil
}

func (c choice) template(ctx context.Context) (found *template, err error) {
	switch {
	case c.id != "":
		found, err = requireTemplate(ctx, c.id)
	case c.key != "":
		if found, err = templateBy(ctx, "template_key", c.key); err == nil && found == nil {
			err = templateMissing()
		}
	default:
		if found, err = defaultTemplate(ctx); err == nil && found == nil {
			err = fault.New(fault.Validation, codeRequired, "choose a template: there is no active template")
		}
	}
	if err == nil && !found.Active {
		err = fault.New(fault.Validation, codeInactive, "the proposal template is inactive")
	}
	return found, err
}

func generateFor(ctx context.Context, written string, asked generation) (*document, error) {
	return asked.run(ctx, written, "")
}

func operate(ctx context.Context, input operationInput) (*document, error) {
	key := ""
	if given := tidy(input.TemplateKey); given != nil {
		key = *given
	}
	return input.run(ctx, input.DealID, key)
}

func (g *generation) run(ctx context.Context, written, key string) (*document, error) {
	if err := access.Require(ctx, generatePermission); err != nil {
		return nil, err
	}
	deal, valid := clock.ParseID(written)
	if !valid {
		return nil, dealMissing()
	}
	template, err := optionalID(g.TemplateID, "template_id")
	if err != nil {
		return nil, err
	}
	quote, err := optionalID(g.QuoteID, "quote_id")
	if err != nil {
		return nil, err
	}
	return generate(ctx, deal, choice{template, key}, quote)
}

func generate(ctx context.Context, deal string, chosen choice, quote string) (*document, error) {
	if err := access.Require(ctx, generatePermission); err != nil {
		return nil, err
	}
	if err := access.Require(ctx, crm.UpdateDeals); err != nil {
		return nil, err
	}
	template, err := chosen.template(ctx)
	if err != nil {
		return nil, err
	}
	data, err := gather(ctx, template.Name, deal, quote)
	if err != nil {
		if quote == "" {
			return nil, err
		}
		_, missing := loadDeal(ctx, deal)
		if missing != nil {
			return nil, missing
		}
		return nil, err
	}
	known, err := variables(ctx)
	if err != nil {
		return nil, err
	}
	made := &proposal{facts: data, template: template, known: known, subject: change.Ref{Type: crm.Deal, ID: deal}}
	if quote != "" {
		made.quoteID = &quote
	}
	if err := write(ctx, made.save); err != nil {
		if made.file != nil {
			files.Discard(ctx, made.file)
		}
		return nil, err
	}
	return &made.document, nil
}

type proposal struct {
	*facts
	template *template
	known    *catalog
	subject  change.Ref
	quoteID  *string
	file     *files.File
	document document
}

func (p *proposal) fileName() string {
	name := "proposta-" + numbered(p.serial)
	if title, _ := p.deal["title"].(string); slug(title) != "" {
		name += "-" + slug(title)
	}
	return name + ".pdf"
}

func (p *proposal) save(ctx context.Context, tx *database.Tx) error {
	var err error
	if p.serial, err = nextNumber(ctx, tx); err != nil {
		return err
	}
	content, err := p.print(ctx, p.render(parse(p.template.Body), p.known))
	if err != nil {
		return err
	}
	if p.file, err = files.Keep(ctx, files.Upload{Name: p.fileName(), Content: content, AttachTo: &p.subject}); err != nil {
		return err
	}
	if _, err := files.Record(ctx, tx, p.file, &p.subject); err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	by, err := author(ctx)
	if err != nil {
		return err
	}
	p.document = document{
		ID: clock.NewID(), DealID: p.subject.ID, TemplateID: &p.template.ID, TemplateName: p.template.Name, Number: p.serial,
		FileID: p.file.ID, FileName: p.file.Name, FileSize: p.file.Size, By: &by, ActorType: change.ActorOf(scope).Kind, CreatedAt: clock.Moment{Time: clock.Now()},
	}
	if p.user != nil {
		p.document.ByName = &p.user.name
	}
	if err := proposals.Insert(ctx, tx, &p.document); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &p.subject,
		Type:   generated,
		Payload: map[string]any{
			"document_id": p.document.ID, "deal_id": p.subject.ID, "number": p.serial, "template_id": p.template.ID, "template_key": p.template.Key,
			"template_name": p.template.Name, "file_id": p.file.ID, "file_name": p.file.Name, "quote_id": p.quoteID,
		},
		Changes: []change.Field{{Field: "proposal_number", New: p.serial}, {Field: "template", New: p.template.Name}, {Field: "file_id", New: p.file.ID}},
	})
}
