package filling

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/aifields"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/party"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/modules/ai/gateway"
	parties "aphel/party"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
	"aphel/text"
)

const (
	codeNotConfigured = "ai_fields_not_configured"
	codeNoRecord      = "ai_fields_record_not_found"

	onCreation  = "created"
	byHand      = "manual"
	byOperation = "operation"
	runDone     = "done"
	runFailed   = "failed"
)

type command struct {
	Type        string   `json:"record_type"`
	RecordID    string   `json:"record_id"`
	Trigger     string   `json:"trigger"`
	Overwrite   bool     `json:"overwrite"`
	Text        *string  `json:"text"`
	Files       []string `json:"file_ids,default"`
	RequestedBy *string  `json:"requested_by"`
}

func (c *command) ref() change.Ref { return change.Ref{Type: c.Type, ID: c.RecordID} }

type filling struct {
	*command
	entity  *record.Entity
	set     *fields.Set
	locale  string
	task    string
	targets []target
	values  record.Values
	input   string
	files   []ai.Content
	run     string
}

func blank(value any) bool {
	written, textual := value.(string)
	if pointed, isPointer := value.(*string); isPointer {
		written, textual = "", true
		if pointed != nil {
			written = *pointed
		}
	}
	return value == nil || textual && strings.TrimSpace(written) == ""
}

func ready(ctx context.Context, task string) error {
	models, err := ai.FindGateway(ctx)
	routed := false
	if err == nil {
		if routed, err = models.Routed(ctx, task); err != nil {
			return err
		}
	}
	if !routed {
		return fault.New(fault.Unavailable, codeNotConfigured, `AI is not set up for filling fields; route the task "Preencher campos com IA" in Settings › AI`)
	}
	return nil
}

func open(ctx context.Context, kind string) (*filling, []Rule, error) {
	rules, err := enabledRules(ctx, kind)
	if err != nil || len(rules) == 0 {
		return nil, nil, err
	}
	task, err := aifields.TaskOf(ctx, kind)
	if err != nil {
		return nil, nil, err
	}
	if err := ready(ctx, task); err != nil {
		return nil, nil, err
	}
	entity, set, err := fieldsOf(ctx, kind)
	return &filling{entity: entity, set: set, locale: localeOf(ctx), task: task}, rules, err
}

func (f *filling) read(ctx context.Context) error {
	values, err := records.Load(ctx, f.entity, f.RecordID)
	if err != nil {
		return err
	}
	if values == nil {
		return fault.New(fault.NotFound, codeNoRecord, "record not found")
	}
	f.values = values
	contents, names, err := readFiles(ctx, f.ref(), f.Files)
	if err != nil {
		return err
	}
	input := value(written(f.Text))
	if input == "" {
		input = strings.Join(textsOf(values, append([]string{f.entity.Title}, f.entity.FreeText...)), "\n\n")
	}
	f.files, f.input = contents, text.Truncate(strings.TrimSpace(input), longestText)
	if names != nil {
		f.input = strings.TrimSpace(f.input + "\n\n[files: " + strings.Join(names, ", ") + "]")
	}
	return nil
}

func (f *filling) aim(ctx context.Context, rules []Rule) error {
	eligible := slices.DeleteFunc(rules, func(rule Rule) bool { return !f.Overwrite && !blank(f.values[rule.Field]) })
	if len(eligible) == 0 {
		return nil
	}
	found, err := targetsOf(ctx, f.set, eligible, f.locale)
	if err != nil {
		return err
	}
	for _, known := range found {
		reach, err := aifields.ReachOf(ctx, f.Type, f.values, known.rule.Field)
		if err != nil {
			return err
		}
		if reach.Narrowed {
			known.choices = slices.DeleteFunc(known.choices, func(offered choice) bool { return !slices.Contains(reach.Only, offered.ID) })
		}
		if !reach.Skip && (!reach.Narrowed || len(known.choices) > 0) {
			f.targets = append(f.targets, known)
		}
	}
	return nil
}

func (f *filling) request(examples map[string][]Example) (*ai.Request, error) {
	content, err := promptFor(f.targets, examples, f.input)
	if err != nil {
		return nil, err
	}
	if f.files != nil {
		content += filesNote
	}
	message := ai.Says(ai.User, content)
	message.Content = append(message.Content, f.files...)
	cold := float32(0)
	return &ai.Request{
		System: systemPrompt(f.entity.Plural("en"), gateway.LanguageOf(f.locale)), Messages: []ai.Message{message},
		MaxTokens: answerTokens, Temperature: &cold, Output: schemaOf(f.targets),
	}, nil
}

func (f *filling) ask(ctx context.Context, tier *ai.Tier, request *ai.Request) (*ai.Outcome, error) {
	models, err := ai.FindGateway(ctx)
	if err != nil {
		return nil, err
	}
	options := ai.Options{Task: f.task, Tier: tier}
	if f.command != nil {
		subject := f.ref()
		options.Record, options.Correlation = &subject, f.run
	}
	return models.Complete(ctx, options, *request)
}

func (f *filling) note(ctx context.Context, examples map[string][]Example) {
	var uses []aiknowledge.Use
	for _, known := range f.targets {
		for index := range examples[known.rule.Field] {
			example := &examples[known.rule.Field][index]
			uses = append(uses, aiknowledge.Use{Kind: aiknowledge.Example, ID: example.ID, Title: value(example.CorrectLabel)})
		}
	}
	log, found, err := module.Provider[aiknowledge.Log](ctx)
	if err == nil && found && uses != nil {
		err = log.Used(ctx, f.ref(), f.task, uses)
	}
	if err != nil {
		slog.WarnContext(ctx, "could not note the examples the AI used", "error", err)
	}
}

func (f *filling) keepRun(ctx context.Context, model *string, failure error) error {
	made := &run{ID: f.run, Type: f.Type, RecordID: f.RecordID, Trigger: f.Trigger, Input: f.input, Model: model, Status: runDone, RequestedBy: f.RequestedBy}
	if failure != nil {
		reason := text.Truncate(failure.Error(), longestRationale)
		made.Status, made.Error = runFailed, &reason
	}
	return keepRun(ctx, made)
}

func (f *filling) answers(ctx context.Context) (map[string]answer, string, error) {
	examples := similarExamples(ctx, f.Type, f.targets, f.input)
	f.note(ctx, examples)
	request, err := f.request(examples)
	if err != nil {
		return nil, "", err
	}
	first, err := f.ask(ctx, nil, request)
	if err != nil {
		if failure := f.keepRun(ctx, nil, err); failure != nil {
			return nil, "", failure
		}
		return nil, "", err
	}
	answers := answersOf(first, f.targets)
	if unsure(f.targets, answers) {
		strong := ai.Strong
		if second, err := f.ask(ctx, &strong, request); err != nil {
			slog.InfoContext(ctx, "AI fields could not escalate to the strong tier", "error", err)
		} else {
			improve(answers, answersOf(second, f.targets))
		}
	}
	return answers, first.Model, f.keepRun(ctx, &first.Model, nil)
}

func identify(ctx context.Context, known *target, value any) (id, problem string, err error) {
	given, _ := value.(map[string]any)
	scheme, _ := given["scheme"].(string)
	raw, _ := given["value"].(string)
	if raw = strings.TrimSpace(raw); raw == "" || !slices.Contains(known.schemes, scheme) {
		return "", "no identifier in the text", nil
	}
	lookup := parties.Lookup{Values: []string{raw}, Types: []string{known.about}, WithoutArchived: true}
	switch scheme {
	case emailScheme:
		lookup.Kind = party.Email
	case phoneScheme:
		lookup.Kind = party.Phone
	default:
		if lookup.Scheme = scheme; parties.NormalizeIdentifier(scheme, raw) == "" {
			return "", "the identifier in the text is not valid", nil
		}
	}
	matches, err := parties.Find(ctx, lookup)
	if err != nil {
		return "", "", err
	}
	var ids []string
	for _, match := range matches {
		ids = append(ids, match.Record.ID)
	}
	switch ids = slices.Compact(ids); len(ids) {
	case 0:
		return "", "no record has this identifier", nil
	case 1:
		return ids[0], "", nil
	}
	return "", "more than one record has this identifier", nil
}

func extracted(kind field.Type, value any) any {
	written, textual := value.(string)
	if !textual {
		switch value.(type) {
		case int64, uint64, float64:
			number, err := payload.Encode(value)
			if err != nil {
				return nil
			}
			written = string(number)
		}
	}
	written = strings.TrimSpace(written)
	switch {
	case written == "":
		return nil
	case kind == field.Number:
		number, err := strconv.ParseFloat(strings.ReplaceAll(written, ",", "."), 64)
		if err != nil {
			return nil
		}
		return number
	}
	return written
}

func (f *filling) decide(ctx context.Context, known *target, given answer, at clock.Exact) (*decision, error) {
	made := &decision{
		ID: clock.NewID(), Run: f.run, Type: f.Type, RecordID: f.RecordID, Field: known.rule.Field, Kind: known.rule.Kind,
		Confidence: given.confidence, Threshold: known.rule.Threshold, Rationale: given.rationale, Model: given.model, CallID: &given.call, CreatedAt: at,
	}
	switch {
	case given.value == nil:
	case known.rule.Kind == aifields.Classify:
		if id, _ := given.value.(string); known.choice(id) != nil {
			made.Value = id
		}
	case known.rule.Kind == aifields.Extract:
		made.Value = extracted(known.kind, given.value)
	default:
		id, problem, err := identify(ctx, known, given.value)
		if err != nil {
			return nil, err
		}
		if problem == "" {
			made.Value = id
		} else {
			made.explain("(" + problem + ")")
		}
	}
	switch {
	case made.Value == nil && known.rule.Kind != aifields.Classify:
		made.Status = notFound
	case made.Value != nil && given.confidence >= known.rule.Threshold:
		made.Status = applied
	default:
		made.Status = proposed
	}
	if made.Value != nil {
		made.ValueLabel = known.labelFor(ctx, made.Value)
	}
	return made, nil
}

func (d *decision) explain(note string) {
	explained := text.Truncate(value(d.Rationale)+" "+note, longestRationale)
	d.Rationale = &explained
}

func fill(ctx context.Context, wanted *command) error {
	filling, rules, err := open(ctx, wanted.Type)
	if filling == nil || err != nil {
		return err
	}
	filling.command = wanted
	if err := filling.read(ctx); err != nil || filling.input == "" {
		return err
	}
	if err := filling.aim(ctx, rules); err != nil || len(filling.targets) == 0 {
		return err
	}
	filling.run = clock.NewID()
	answers, model, err := filling.answers(ctx)
	if err != nil {
		return err
	}
	now := clock.ExactAt(clock.Now())
	var decisions []*decision
	for index := range filling.targets {
		known := &filling.targets[index]
		given, answered := answers[known.rule.Field]
		if !answered {
			continue
		}
		made, err := filling.decide(ctx, known, given, now)
		if err != nil {
			return err
		}
		decisions = append(decisions, made)
	}
	filling.apply(ctx, decisions)
	if err := filling.compare(ctx, decisions); err != nil {
		return err
	}
	return filling.keep(ctx, decisions, model)
}

func writeValues(ctx context.Context, subject change.Ref, values record.Values) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	entity, err := registry.Require(subject.Type)
	if err != nil {
		return err
	}
	_, err = records.Rewrite(ctx, entity, subject.ID, values)
	return err
}

func (f *filling) write(ctx context.Context, decisions []*decision) error {
	values := record.Values{}
	parts := make([]string, len(decisions))
	for index, made := range decisions {
		values[made.Field] = made.Value
		parts[index] = made.Field + " " + strconv.Itoa(made.Confidence) + "%"
	}
	reason := text.Truncate("AI fill ("+decisions[0].Model+", call "+*decisions[0].CallID+"): "+strings.Join(parts, ", "), longestRationale)
	return writeValues(change.WithReason(ctx, &reason), f.ref(), values)
}

func (f *filling) apply(ctx context.Context, decisions []*decision) {
	sure := slices.DeleteFunc(slices.Clone(decisions), func(made *decision) bool { return made.Status != applied })
	if len(sure) == 0 || f.write(ctx, sure) == nil {
		return
	}
	for _, made := range sure {
		if err := f.write(ctx, []*decision{made}); err != nil {
			made.Status = proposed
			made.explain("(could not be saved: " + err.Error() + ")")
		}
	}
}

func same(present, value any) bool {
	left, leftText := present.(string)
	right, rightText := value.(string)
	if leftText && rightText {
		return strings.EqualFold(left, right)
	}
	return present == value
}

func (f *filling) compare(ctx context.Context, decisions []*decision) error {
	if !slices.ContainsFunc(decisions, func(made *decision) bool { return made.Status == proposed }) {
		return nil
	}
	current, err := records.Load(ctx, f.entity, f.RecordID)
	if err != nil || current == nil {
		return err
	}
	for _, made := range decisions {
		present := current[made.Field]
		switch {
		case made.Status != proposed:
		case made.Value == nil && !blank(present):
			made.Status = notFound
		case made.Value != nil && same(present, made.Value):
			made.Status = applied
		}
	}
	return nil
}

func (f *filling) keep(ctx context.Context, decisions []*decision, model string) error {
	keys := make([]string, len(decisions))
	shown := make([]map[string]any, len(decisions))
	changes := make([]change.Field, len(decisions))
	for index, made := range decisions {
		keys[index] = made.Field
		shown[index] = map[string]any{"field": made.Field, "status": made.Status, "confidence": made.Confidence, "call_id": made.CallID}
		changes[index] = change.Field{Field: made.Field, New: map[string]any{"value": made.ValueLabel, "confidence": made.Confidence, "status": made.Status, "model": made.Model}}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	subject := f.ref()
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if len(keys) > 0 {
			if err := supersede(ctx, tx, subject, keys); err != nil {
				return err
			}
		}
		for _, made := range decisions {
			if err := keptDecisions.Insert(ctx, tx, made); err != nil {
				return err
			}
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &subject, Type: aifields.Decided, Changes: changes,
			Payload: map[string]any{"run_id": f.run, "trigger": f.Trigger, "model": model, "fields": shown},
		})
	})
}
