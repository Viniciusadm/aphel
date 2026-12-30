package email

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"aphel/change"
	"aphel/contracts/crm"
	contract "aphel/contracts/email"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/mailtext"
	"aphel/module"
	"aphel/record"
	"aphel/records"
)

const (
	recordPrefix = "record"
	userPrefix   = "user"
)

var variableShape = regexp.MustCompile(`\{\{\s*([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)\s*\}\}`)

type Variable struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	RecordType string `json:"record_type"`
}

type variables map[string]string

func (v variables) addRecord(prefix string, data map[string]any, set *fields.Set) {
	custom, _ := data["custom_fields"].(map[string]any)
	for index := range set.Fields {
		known := &set.Fields[index]
		if !known.Usable() {
			continue
		}
		value := data[known.Key]
		if value == nil {
			value = custom[known.Key]
		}
		if text, written := textOf(value); written {
			v[prefix+"."+known.Key] = text
		}
	}
}

func textOf(value any) (string, bool) {
	switch value := value.(type) {
	case string:
		return value, true
	case bool:
		return strconv.FormatBool(value), true
	case json.Number:
		return value.String(), true
	case []any:
		var parts []string
		for _, item := range value {
			if text, written := textOf(item); written {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, ", "), len(parts) > 0
	case map[string]any:
		for _, key := range []string{"name", "display_name", "label"} {
			if named, present := value[key]; present {
				return textOf(named)
			}
		}
	}
	return "", false
}

func (v variables) render(written string, escape bool, missing map[string]bool) string {
	return variableShape.ReplaceAllStringFunc(written, func(found string) string {
		key := variableShape.FindStringSubmatch(found)[1]
		value, known := v[key]
		if !known {
			missing[key] = true
		}
		if escape {
			return mailtext.Escape(value)
		}
		return value
	})
}

func (v variables) email(subject, html string) *contract.Rendered {
	missing := map[string]bool{}
	rendered := &contract.Rendered{Subject: strings.TrimSpace(oneLine.Replace(v.render(subject, false, missing)))}
	rendered.HTML = mailtext.Sanitize(v.render(html, true, missing))
	rendered.Text = mailtext.FromHTML(rendered.HTML)
	rendered.Missing = append([]string{}, slices.Sorted(maps.Keys(missing))...)
	return rendered
}

func readableSet(ctx context.Context, kind string) (*record.Entity, *fields.Set, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, nil, err
	}
	set, err := fields.Visible(ctx, entity)
	return entity, set, err
}

func (v variables) read(ctx context.Context, subject change.Ref, prefixes ...string) (*record.Entity, map[string]any, error) {
	entity, set, err := readableSet(ctx, subject.Type)
	if err != nil {
		return nil, nil, err
	}
	stored, err := records.Load(ctx, entity, subject.ID)
	if err != nil || stored == nil {
		return entity, nil, err
	}
	written, err := json.Marshal(stored)
	if err != nil {
		return nil, nil, err
	}
	var data map[string]any
	reader := json.NewDecoder(bytes.NewReader(written))
	reader.UseNumber()
	if err := reader.Decode(&data); err != nil {
		return nil, nil, err
	}
	for _, prefix := range prefixes {
		v.addRecord(prefix, data, set)
	}
	return entity, data, nil
}

func variablesOf(ctx context.Context, senderID string, subject *change.Ref) (variables, error) {
	known := variables{}
	name, address, err := senderOf(ctx, senderID)
	if err != nil {
		return nil, err
	}
	if address != "" {
		known[userPrefix+".display_name"], known[userPrefix+".email"] = name, address
	}
	if subject == nil {
		return known, nil
	}
	entity, data, err := known.read(ctx, *subject, subject.Type, recordPrefix)
	if err != nil || data == nil {
		return known, err
	}
	for _, related := range entity.Related {
		id, _ := data[related.Column].(string)
		linked, err := files.ParseRecord(related.Type, id)
		if err != nil {
			continue
		}
		if _, _, err := known.read(ctx, linked, linked.Type); err != nil {
			return nil, err
		}
	}
	return known, nil
}

func listVariables(ctx context.Context, written *string) ([]Variable, error) {
	if _, err := requireReader(ctx); err != nil {
		return nil, err
	}
	kinds := []string{crm.Contact, crm.Company, crm.Deal}
	if kind := trimmed(written); kind != "" {
		accepted, err := isEmailRecord(ctx, kind)
		if err != nil {
			return nil, err
		}
		if !accepted {
			return nil, fault.Field("invalid record type", "record_type", badRecordType)
		}
		kinds = []string{kind}
		if entity, _, err := readableSet(ctx, kind); err == nil {
			for _, related := range entity.Related {
				kinds = append(kinds, related.Type)
			}
		}
	}
	shown := []Variable{}
	for _, kind := range kinds {
		_, set, err := readableSet(ctx, kind)
		if err != nil {
			slog.Debug("skipping e-mail template variables", "record_type", kind, "error", err)
			continue
		}
		for index := range set.Fields {
			if known := &set.Fields[index]; known.Usable() {
				shown = append(shown, Variable{kind + "." + known.Key, known.Label, kind})
			}
		}
	}
	return append(shown, Variable{userPrefix + ".display_name", "Nome do remetente", userPrefix}, Variable{userPrefix + ".email", "E-mail do remetente", userPrefix}), nil
}

func preview(ctx context.Context, wanted *contract.Preview) (*contract.Rendered, error) {
	scope, err := requireReader(ctx)
	if err != nil {
		return nil, err
	}
	var subject, html string
	if wanted.TemplateID != nil {
		template, err := visibleTemplate(ctx, *wanted.TemplateID)
		if err != nil {
			return nil, err
		}
		subject, html = template.Subject, template.HTML
	}
	if wanted.Subject != nil {
		subject = *wanted.Subject
	}
	if wanted.HTML != nil {
		html = *wanted.HTML
	}
	if wanted.Record != nil {
		checked, err := files.ParseRecord(wanted.Record.Type, wanted.Record.ID)
		if err != nil {
			return nil, err
		}
		if err := files.RequireReadable(ctx, checked); err != nil {
			return nil, err
		}
		wanted.Record = &checked
	}
	known, err := variablesOf(ctx, scope.UserID, wanted.Record)
	if err != nil {
		return nil, err
	}
	return known.email(subject, html), nil
}
