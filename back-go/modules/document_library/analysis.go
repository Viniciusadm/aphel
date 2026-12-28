package document_library

import (
	"context"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/files"
	"aphel/modules/document_library/reading"
	"aphel/party"
	"aphel/pdftext"
	"aphel/query"
	"aphel/records"
	"aphel/text"
)

const (
	byChoice   = "chosen"
	byText     = "text"
	byFileName = "file_name"

	fromUpload    = "upload"
	fromConnector = "connector"
	fromPlugin    = "plugin"
)

type incoming struct {
	fileID, name, checksum string
	size                   int64
	source                 string
	detail                 *string
	path                   string
	owner                  *change.Ref
	kindID                 string
	metadata               reading.Detected
	file                   *files.File
	replaces               bool
}

type analysis struct {
	text        *reading.Text
	kind        *reading.Kind
	matchedBy   *string
	owner       *change.Ref
	identifiers []string
	detected    reading.Detected
}

func today(ctx context.Context) (clock.Day, error) {
	zone, err := query.Zone(ctx)
	if err != nil {
		return clock.Day{}, err
	}
	return clock.DayOf(clock.Now().In(zone)), nil
}

func textIn(name string, content []byte) *reading.Text {
	raw, found := pdftext.Extract(name, content)
	if !found {
		return nil
	}
	return reading.NewText(raw)
}

func (i *incoming) recognize(kinds []reading.Kind, read *reading.Text, named *reading.Named) (*reading.Kind, *string) {
	matched := func(by string) *string { return &by }
	if i.kindID != "" {
		for index := range kinds {
			if kinds[index].ID == i.kindID {
				return &kinds[index], matched(byChoice)
			}
		}
		return nil, matched(byChoice)
	}
	if read != nil {
		if kind := reading.Match(kinds, read); kind != nil {
			return kind, matched(byText)
		}
	}
	if named != nil {
		return named.Kind, matched(byFileName)
	}
	return nil, nil
}

func analyze(ctx context.Context, received *incoming, content []byte) (*analysis, error) {
	kinds, err := everyKind(ctx)
	if err != nil {
		return nil, err
	}
	known, err := reading.Load(ctx)
	if err != nil {
		return nil, err
	}
	found := &analysis{text: textIn(received.name, content), identifiers: []string{}, owner: received.owner}
	named := known.FromName(kinds, received.name)
	found.kind, found.matchedBy = received.recognize(kinds, found.text, named)
	if found.text != nil {
		found.identifiers = known.Identify(found.text.Raw, found.kind != nil && found.kind.ByRoot)
	}
	if named != nil && named.Identifier != "" {
		found.identifiers = append(found.identifiers, named.Identifier)
	}
	if found.owner == nil {
		if found.owner, err = findOwner(ctx, known, received.path, found); err != nil {
			return nil, err
		}
	}
	day, err := today(ctx)
	if err != nil {
		return nil, err
	}
	found.detected = received.metadata.Over(found.values(known, named, day))
	if found.kind != nil && (found.text != nil || found.kind.Validity != reading.FromDocument) {
		found.kind.Expire(&found.detected)
	}
	return found, nil
}

func (a *analysis) values(known *reading.Vocabulary, named *reading.Named, day clock.Day) reading.Detected {
	if a.kind == nil {
		return reading.Detected{}
	}
	var read reading.Detected
	if a.text != nil {
		read = known.Extract(a.kind, a.text)
		if *a.matchedBy != byFileName {
			return read
		}
	}
	extra := ""
	if named != nil && named.Kind.ID == a.kind.ID {
		extra = named.Extra
	}
	return known.FromExtra(a.kind, extra, day).Over(read)
}

func findOwner(ctx context.Context, known *reading.Vocabulary, path string, found *analysis) (*change.Ref, error) {
	if path != "" {
		rules, err := storedOwnerRules(ctx)
		if err != nil {
			return nil, err
		}
		if owner, err := ownerByPath(ctx, rules, path); err != nil || owner != nil {
			return owner, err
		}
	}
	for _, identifier := range found.identifiers {
		scheme := known.SchemeOf(identifier)
		if scheme == "" {
			continue
		}
		lookup := party.Lookup{Scheme: scheme, Values: []string{identifier}}
		if found.kind != nil {
			lookup.Types = found.kind.RecordTypes
		}
		matches, err := party.Find(ctx, lookup)
		if err != nil {
			return nil, err
		}
		if len(matches) > 0 {
			return &matches[0].Record, nil
		}
	}
	return nil, nil
}

func ownerByPath(ctx context.Context, rules []reading.OwnerRule, path string) (*change.Ref, error) {
	for index := range rules {
		rule := &rules[index]
		value := rule.Value(path)
		if value == "" {
			continue
		}
		rows, _, err := records.Rows(ctx, rule.RecordType, &query.Query{
			Filter: query.Where(rule.Field, query.In, codesLike(value)), Archived: query.WithoutArchived, Limit: 2,
		})
		if err != nil {
			return nil, err
		}
		if len(rows) == 1 {
			id, _ := rows[0]["id"].(string)
			return &change.Ref{Type: rule.RecordType, ID: id}, nil
		}
	}
	return nil, nil
}

func codesLike(value string) []any {
	values := []any{value}
	if text.Digits(value) != value {
		return values
	}
	short := strings.TrimLeft(value, "0")
	if short == "" {
		short = "0"
	}
	for _, other := range []string{short, strings.Repeat("0", max(6-len(short), 0)) + short} {
		if other != value && (len(values) == 1 || values[len(values)-1] != any(other)) {
			values = append(values, other)
		}
	}
	return values
}

func storedFile(ctx context.Context, id string) (*files.File, []byte, error) {
	file, err := files.Find(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if file == nil {
		return nil, nil, fault.New(fault.Conflict, codeFileMissing, "the stored file no longer exists")
	}
	content, err := file.Read(ctx)
	return file, content, err
}
