package document_library

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/module"
	"aphel/modules/document_library/reading"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	missing  = "missing"
	expired  = "expired"
	dueSoon  = "due_5"
	dueLater = "due_15"
	expiring = "expiring"
	inOrder  = "valid"

	examinedPage = 200
	mostExamined = 20_000
	day          = 24 * time.Hour
)

type situationFilter string

func (situationFilter) Choices() []string { return []string{missing, expired, expiring} }

func (f situationFilter) covers(situation string) bool {
	return situation == string(f) || f == expiring && (situation == dueSoon || situation == dueLater)
}

type matrixQuery struct {
	RecordType string           `query:"record_type"`
	Search     *string          `query:"search"`
	Situation  *situationFilter `query:"situation"`
}

type cell struct {
	KindID     string     `json:"document_type_id"`
	Situation  string     `json:"situation"`
	DocumentID *string    `json:"document_id"`
	ExpiresOn  *clock.Day `json:"expires_on"`
}

type row struct {
	RecordID string `json:"record_id"`
	Title    string `json:"title"`
	Cells    []cell `json:"cells"`
}

type listed struct {
	id, title string
	values    record.Values
}

func situation(today clock.Day, warnDays uint32, kept *document) string {
	if kept == nil {
		return missing
	}
	if kept.Status == statusExpired {
		return expired
	}
	if kept.ExpiresOn == nil {
		return inOrder
	}
	switch days := int64(kept.ExpiresOn.Sub(today.Time) / day); {
	case days < 0:
		return expired
	case days <= 5:
		return dueSoon
	case days <= 15:
		return dueLater
	case days <= int64(warnDays):
		return expiring
	}
	return inOrder
}

func better(left, right *document) bool {
	if live := left.Status != statusExpired; live != (right.Status != statusExpired) {
		return live
	}
	switch {
	case left.ExpiresOn == nil && right.ExpiresOn == nil:
	case left.ExpiresOn == nil || right.ExpiresOn == nil:
		return left.ExpiresOn == nil
	case !left.ExpiresOn.Equal(right.ExpiresOn.Time):
		return left.ExpiresOn.After(right.ExpiresOn.Time)
	}
	return !left.CreatedAt.Before(right.CreatedAt.Time)
}

func best(documents []document) map[gap]*document {
	chosen := map[gap]*document{}
	for index := range documents {
		kept := &documents[index]
		place := gap{kept.RecordID, kept.KindID}
		if current := chosen[place]; current == nil || better(kept, current) {
			chosen[place] = kept
		}
	}
	return chosen
}

func tracked(kind *reading.Kind, values record.Values) bool {
	if kind.Tracking == nil {
		return true
	}
	written, err := json.Marshal(values[*kind.Tracking])
	var stored any
	if err != nil || json.Unmarshal(written, &stored) != nil {
		return false
	}
	switch stored := stored.(type) {
	case []any:
		return slices.ContainsFunc(stored, func(item any) bool {
			choice, _ := item.(map[string]any)
			return item == any(kind.Key) || choice != nil && choice["value"] == any(kind.Key)
		})
	case string:
		return stored == kind.Key
	case bool:
		return stored
	}
	return false
}

func expectedKinds(ctx context.Context, recordType string) ([]reading.Kind, error) {
	return ownKinds(ctx, func(kind *reading.Kind) bool {
		return kind.Expected && (recordType == "" || kind.Keeps(recordType))
	})
}

func recordsPage(ctx context.Context, recordType, search string, offset, limit int) ([]listed, int, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, 0, err
	}
	entity, err := registry.Require(recordType)
	if err != nil {
		return nil, 0, err
	}
	title := cmp.Or(entity.Title, "name")
	rows, total, err := records.Rows(ctx, recordType, &query.Query{Search: search, Archived: query.WithoutArchived, Offset: offset, Limit: limit})
	found := make([]listed, 0, len(rows))
	for _, values := range rows {
		id, _ := values["id"].(string)
		name, _ := values[title].(string)
		found = append(found, listed{id, name, values})
	}
	return found, total, err
}

func eachPage(ctx context.Context, recordType, search string, visit func(page []listed) error) error {
	for offset, total := 0, 1; offset < total && offset < mostExamined; offset += examinedPage {
		page, all, err := recordsPage(ctx, recordType, search, offset, examinedPage)
		if err != nil {
			return err
		}
		if total = all; len(page) == 0 {
			return nil
		}
		if err := visit(page); err != nil {
			return err
		}
	}
	return nil
}

func bestFor(ctx context.Context, recordType string, page []listed) (map[gap]*document, error) {
	ids := make([]string, len(page))
	for index := range page {
		ids[index] = page[index].id
	}
	documents, err := currentFor(ctx, recordType, ids)
	return best(documents), err
}

func rowsOf(ctx context.Context, recordType string, kinds []reading.Kind, page []listed) ([]row, error) {
	kept, err := bestFor(ctx, recordType, page)
	if err != nil {
		return nil, err
	}
	now, err := today(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]row, len(page))
	for index, subject := range page {
		rows[index] = row{subject.id, subject.title, []cell{}}
		for place := range kinds {
			kind := &kinds[place]
			found := kept[gap{subject.id, kind.ID}]
			if found == nil && !tracked(kind, subject.values) {
				continue
			}
			made := cell{KindID: kind.ID, Situation: situation(now, kind.WarnDays, found)}
			if found != nil {
				made.DocumentID, made.ExpiresOn = &found.ID, found.ExpiresOn
			}
			rows[index].Cells = append(rows[index].Cells, made)
		}
	}
	return rows, nil
}

func matrix(ctx context.Context, asked *matrixQuery, search string, offset, limit int) ([]row, int, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, 0, err
	}
	kinds, err := expectedKinds(ctx, asked.RecordType)
	if err != nil || len(kinds) == 0 {
		return []row{}, 0, err
	}
	if asked.Situation == nil {
		page, total, err := recordsPage(ctx, asked.RecordType, search, offset, limit)
		if err != nil {
			return nil, 0, err
		}
		rows, err := rowsOf(ctx, asked.RecordType, kinds, page)
		return rows, total, err
	}
	found := []row{}
	err = eachPage(ctx, asked.RecordType, search, func(page []listed) error {
		rows, err := rowsOf(ctx, asked.RecordType, kinds, page)
		for _, made := range rows {
			if slices.ContainsFunc(made.Cells, func(one cell) bool { return asked.Situation.covers(one.Situation) }) {
				found = append(found, made)
			}
		}
		return err
	})
	from := min(offset, len(found))
	return found[from:min(from+limit, len(found))], len(found), err
}
