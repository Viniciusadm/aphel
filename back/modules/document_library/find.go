package document_library

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/module"
	"aphel/modules/document_library/reading"
	"aphel/payload"
	"aphel/records"
)

const (
	codeFind     = "document_find_invalid"
	mostPeriods  = 24
	earliestYear = 1900
)

var findOperation = module.Operation[findInput, *foundDocuments]{Key: "document_library.find"}

var findSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"record_type":   map[string]any{"type": "string", "description": "Type of the record that owns the documents, e.g. organizations.organization for a company"},
		"record_id":     map[string]any{"type": "string", "format": "uuid"},
		"document_type": map[string]any{"type": "string", "description": "Key of a document type, e.g. cnd; leave it out to see the latest document of every type the record has"},
		"period":        map[string]any{"type": "string", "description": "Month the document refers to (competência), as YYYY-MM, e.g. 2025-09; leave it out for the latest one. Each item lists the periods kept for its type"},
	},
	"required":             []string{"record_type", "record_id"},
	"additionalProperties": false,
}

type findInput struct {
	_          payload.Strict
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	Kind       *string `json:"document_type"`
	Period     *string `json:"period"`
}

type foundDocument struct {
	ID        string     `json:"document_id"`
	KindID    string     `json:"-"`
	Kind      *string    `json:"document_type"`
	KindName  *string    `json:"document_type_name"`
	FileID    string     `json:"file_id"`
	FileName  string     `json:"file_name"`
	IssuedOn  *clock.Day `json:"issued_on"`
	ExpiresOn *clock.Day `json:"expires_on"`
	Period    *clock.Day `json:"period"`
	Valid     bool       `json:"valid"`
	Periods   []string   `json:"periods_kept"`
}

type foundDocuments struct {
	Today clock.Day       `json:"today"`
	Items []foundDocument `json:"items"`
}

func monthOf(written string) (month string, valid bool) {
	parts := strings.FieldsFunc(written, func(letter rune) bool { return letter == '-' || letter == '/' })
	if len(parts) < 2 {
		return "", false
	}
	year, yearErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	number, monthErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	if year <= 12 {
		year, number = number, year
	}
	if yearErr != nil || monthErr != nil || number < 1 || number > 12 || year < earliestYear {
		return "", false
	}
	return strconv.Itoa(year) + "-" + strconv.Itoa(100 + number)[1:], true
}

func latestFirst(left, right *clock.Day) int {
	switch {
	case left == nil && right == nil:
		return 0
	case left == nil:
		return 1
	case right == nil:
		return -1
	}
	return right.Compare(left.Time)
}

func monthKept(kept *document) string {
	if kept.Period == nil {
		return ""
	}
	return kept.Period.Format("2006-01")
}

func (i *findInput) wanted(kinds []reading.Kind) (kindID, month string, err error) {
	if key := reading.Given(i.Kind); key != nil {
		keys := make([]string, len(kinds))
		for index := range kinds {
			if keys[index] = kinds[index].Key; kinds[index].Key == *key {
				kindID = kinds[index].ID
			}
		}
		if kindID == "" {
			return "", "", refusedField(codeFind, "unknown document type", "document_type", "no document type has this key; known keys: "+strings.Join(keys, ", "))
		}
	}
	if written := reading.Given(i.Period); written != nil {
		var valid bool
		if month, valid = monthOf(*written); !valid {
			return "", "", refusedField(codeFind, "invalid period", "period", "use YYYY-MM, e.g. 2025-09")
		}
	}
	return kindID, month, nil
}

func find(ctx context.Context, input findInput) (*foundDocuments, error) {
	subject, err := records.Accessible(ctx, strings.TrimSpace(input.RecordType), strings.TrimSpace(input.RecordID), records.Reading)
	if err != nil {
		return nil, err
	}
	kinds, err := everyKind(ctx)
	if err != nil {
		return nil, err
	}
	kindID, month, err := input.wanted(kinds)
	if err != nil {
		return nil, err
	}
	now, err := today(ctx)
	if err != nil {
		return nil, err
	}
	documents, err := documentsOf(ctx, subject.Type, subject.ID)
	documents = slices.DeleteFunc(documents, func(kept document) bool {
		return kept.Status == statusReplaced || kindID != "" && kept.KindID != kindID
	})
	return &foundDocuments{now, latestOf(documents, kinds, month, now)}, err
}

func latestOf(documents []document, kinds []reading.Kind, month string, now clock.Day) []foundDocument {
	slices.SortStableFunc(documents, func(left, right document) int {
		return cmp.Or(latestFirst(left.Period, right.Period), latestFirst(left.IssuedOn, right.IssuedOn), right.CreatedAt.Compare(left.CreatedAt.Time))
	})
	periods := map[string][]string{}
	for index := range documents {
		kept := &documents[index]
		known, at := periods[kept.KindID], monthKept(kept)
		if at != "" && !slices.Contains(known, at) && len(known) < mostPeriods {
			periods[kept.KindID] = append(known, at)
		}
	}
	found := []foundDocument{}
	for index := range documents {
		kept := &documents[index]
		listed := slices.ContainsFunc(found, func(one foundDocument) bool { return one.KindID == kept.KindID })
		if listed || month != "" && monthKept(kept) != month {
			continue
		}
		made := foundDocument{
			ID: kept.ID, KindID: kept.KindID, FileID: kept.FileID, FileName: kept.Name, IssuedOn: kept.IssuedOn, ExpiresOn: kept.ExpiresOn, Period: kept.Period,
			Valid: kept.Status == statusValid && (kept.ExpiresOn == nil || !kept.ExpiresOn.Before(now.Time)), Periods: append([]string{}, periods[kept.KindID]...),
		}
		if kind := kindByID(kinds, kept.KindID); kind != nil {
			made.Kind, made.KindName = &kind.Key, &kind.Name
		}
		found = append(found, made)
	}
	slices.SortFunc(found, func(left, right foundDocument) int { return cmp.Compare(left.KindID, right.KindID) })
	return found
}
