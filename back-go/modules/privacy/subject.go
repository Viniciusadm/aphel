package privacy

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/party"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/organization"
	"aphel/record"
	"aphel/records"
	"aphel/redaction"
	"aphel/tenant"
	"aphel/text"
)

const (
	shortestTerm = 3
	longestTerm  = 255
	fewestDigits = 6
	mostDigits   = 15
	usualCountry = "BR"
)

func parseSubject(written string) (*redaction.Subject, error) {
	term := strings.TrimSpace(written)
	switch length := utf8.RuneCountInString(term); {
	case length < shortestTerm:
		return nil, fault.New(fault.Validation, codeInvalidTerm, "the search term must have at least 3 characters")
	case length > longestTerm:
		return nil, fault.New(fault.Validation, codeInvalidTerm, "the search term must have at most 255 characters")
	}
	if strings.Contains(term, "@") {
		email, err := field.NormalizeEmail(term)
		if err != nil {
			email = strings.ToLower(term)
		}
		return &redaction.Subject{Kind: redaction.Email, Email: email}, nil
	}
	digits := text.Digits(term)
	if strings.Trim(term, "0123456789 +()-./") != "" || len(digits) < fewestDigits || len(digits) > mostDigits {
		return &redaction.Subject{Kind: redaction.Text, Text: term}, nil
	}
	subject := &redaction.Subject{Kind: redaction.Document, Digits: digits}
	if phone, err := field.NormalizePhone(term, usualCountry); err == nil {
		subject.Phone = phone
		if strings.HasPrefix(term, "+") || !strings.ContainsAny(term, "./") {
			subject.Kind = redaction.Phone
		}
	}
	return subject, nil
}

func matchOf(subject *redaction.Subject, known *fields.Resolved) (match records.TextMatch, possible bool) {
	if !known.Type.Textual() {
		return match, false
	}
	switch subject.Kind {
	case redaction.Email:
		if known.Type == field.Email {
			return records.TextMatch{Equal: subject.Email}, true
		}
		return records.TextMatch{Contains: []string{subject.Email}}, true
	case redaction.Text:
		return records.TextMatch{Contains: []string{subject.Text}}, true
	}
	return records.TextMatch{Digits: subject.PhoneDigits()}, true
}

func matching(ctx context.Context, entity *record.Entity, known *fields.Resolved, subject *redaction.Subject) ([]string, error) {
	match, possible := matchOf(subject, known)
	if !possible {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if known.Custom() {
		return records.MatchingCustom(ctx, db, entity, known.ID, match, mostFound)
	}
	return records.MatchingColumn(ctx, db, entity, columnOf(known), match, mostFound)
}

func searchRecords(ctx context.Context, entity *record.Entity, subject *redaction.Subject) ([]shownRecord, error) {
	known, err := personalFields(ctx, entity)
	if err != nil {
		return nil, err
	}
	matched := map[string][]string{}
	for _, one := range known {
		ids, err := matching(ctx, entity, one, subject)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if !slices.Contains(matched[id], one.Label) {
				matched[id] = append(matched[id], one.Label)
			}
		}
	}
	ids := slices.Sorted(maps.Keys(matched))
	var found []shownRecord
	for _, id := range ids[:min(len(ids), mostFound)] {
		inspected, err := records.Inspect(ctx, entity, id)
		if err != nil {
			return nil, err
		}
		if inspected == nil {
			continue
		}
		found = append(found, shownRecord{
			RecordType: entity.Type, ID: id, Title: titleOf(entity, inspected), Subtitle: subtitleOf(entity, inspected),
			Matched: matched[id], Archived: inspected.ArchivedAt != nil, Deleted: inspected.DeletedAt != nil,
		})
	}
	return found, nil
}

func textIn(inspected *records.Inspected, key string) (string, bool) {
	value, known := inspected.Values[key]
	if !known {
		value = inspected.Custom[key]
	}
	written, textual := value.(string)
	return written, textual
}

func titleOf(entity *record.Entity, inspected *records.Inspected) string {
	title, _ := textIn(inspected, entity.Title)
	return title
}

func subtitleOf(entity *record.Entity, inspected *records.Inspected) *string {
	points, _ := party.PointsOf(entity)
	for _, column := range points.Every() {
		if written, textual := textIn(inspected, column); textual {
			return &written
		}
	}
	return nil
}

func refsOf(found []shownRecord) []change.Ref {
	refs := make([]change.Ref, len(found))
	for index := range found {
		refs[index] = change.Ref{Type: found[index].RecordType, ID: found[index].ID}
	}
	return refs
}

func search(ctx context.Context, term string) (*findings, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, err
	}
	subject, err := parseSubject(term)
	if err != nil {
		return nil, err
	}
	entities, err := handled(ctx, personal)
	if err != nil {
		return nil, err
	}
	found := &findings{Kind: subject.Kind, Label: subject.Label(), Records: []shownRecord{}, Items: []shownItem{}, Sources: []shownSource{}, Attachments: []shownAttachment{}}
	for _, entity := range entities {
		matched, err := searchRecords(ctx, entity, subject)
		if err != nil {
			return nil, err
		}
		found.Records = append(found.Records, matched...)
	}
	refs := refsOf(found.Records)
	sources, err := available(ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		found.Sources = append(found.Sources, shownSource{source.Key, source.Labels})
		items, err := searchSource(ctx, source, subject, refs)
		if err != nil {
			return nil, err
		}
		found.Items = append(found.Items, items...)
	}
	attached, err := attachmentsOf(ctx, refs)
	if err != nil {
		return nil, err
	}
	found.Attachments = append(found.Attachments, attached...)
	return found, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return change.Audit(ctx, tx, change.Mutation{Record: organization.Ref(), Type: subjectSearched, Changes: []change.Field{
			{Field: "subject_kind", New: subject.Kind},
			{Field: "found", New: map[string]int{"records": len(found.Records), "items": len(found.Items), "attachments": len(found.Attachments)}},
		}})
	})
}
