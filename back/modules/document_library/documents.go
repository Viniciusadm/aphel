package document_library

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/modules/document_library/reading"
	"aphel/pdftext"
	"aphel/period"
	"aphel/query"
	"aphel/records"
	"aphel/tenant"
	"aphel/text"
)

const longestIP = 64

type recordDocuments struct {
	Kinds     []reading.Kind `json:"types"`
	Documents []document     `json:"documents"`
}

type downloadsQuery struct {
	RecordID  *string    `query:"record_id"`
	UserID    *string    `query:"user_id"`
	Customers *bool      `query:"customers_only"`
	From      *clock.Day `query:"from"`
	To        *clock.Day `query:"to"`
}

type fileContent struct {
	name, kind string
	content    []byte
}

type testAnswer struct {
	Excerpt     *string          `json:"text_excerpt"`
	KindID      *string          `json:"document_type_id"`
	KindName    *string          `json:"document_type_name"`
	MatchedBy   *string          `json:"matched_by"`
	RulesMatch  *bool            `json:"rules_match"`
	Owner       *owner           `json:"owner"`
	Identifiers []string         `json:"identifiers"`
	Detected    reading.Detected `json:"detected"`
	FileName    *string          `json:"file_name"`
}

func excerptOf(name string, content []byte) *string {
	raw, found := pdftext.Extract(name, content)
	if !found {
		return nil
	}
	return shortExcerpt(raw)
}

func ownKinds(ctx context.Context, wanted func(*reading.Kind) bool) ([]reading.Kind, error) {
	kinds, err := everyKind(ctx)
	kept := []reading.Kind{}
	for index := range kinds {
		if kinds[index].Active && wanted(&kinds[index]) {
			kept = append(kept, kinds[index])
		}
	}
	return kept, err
}

func documentsOfRecord(ctx context.Context, kind, id string) (*recordDocuments, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	subject, err := records.Accessible(ctx, kind, id, records.Reading)
	if err != nil {
		return nil, err
	}
	kinds, err := ownKinds(ctx, func(known *reading.Kind) bool { return known.Keeps(subject.Type) })
	if err != nil {
		return nil, err
	}
	documents, err := documentsOf(ctx, subject.Type, subject.ID)
	return &recordDocuments{kinds, append([]document{}, documents...)}, err
}

func documentMissing() error {
	return fault.New(fault.NotFound, codeDocumentMissing, "document not found")
}

func contentOf(ctx context.Context, fileID, name string) (*fileContent, error) {
	file, content, err := storedFile(ctx, fileID)
	if err != nil {
		return nil, err
	}
	return &fileContent{name, file.Type, content}, nil
}

func (d *document) delivered(ctx context.Context, customer, ip *string, more map[string]any) error {
	var by *string
	if customer == nil {
		var err error
		if by, err = author(ctx); err != nil {
			return err
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := deliveryTable.Insert(ctx, tx, &delivery{
			ID: clock.NewID(), DocumentID: d.ID, RecordType: d.RecordType, RecordID: d.RecordID, FileName: d.Name, UserID: by, Customer: customer,
			IP: cut(ip, longestIP), At: offsetTime{clock.Moment{Time: clock.Now()}},
		}); err != nil {
			return err
		}
		return d.announce(ctx, tx, "document.downloaded", more)
	})
}

func download(ctx context.Context, path string) (*fileContent, error) {
	id, err := identified(path, documentMissing)
	if err != nil {
		return nil, err
	}
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	kept, err := findDocument(ctx, id)
	if err != nil {
		return nil, err
	}
	if kept == nil {
		return nil, documentMissing()
	}
	if _, err := records.Accessible(ctx, kept.RecordType, kept.RecordID, records.Reading); err != nil {
		return nil, err
	}
	content, err := contentOf(ctx, kept.FileID, kept.Name)
	if err != nil {
		return nil, err
	}
	return content, kept.delivered(ctx, nil, change.From(ctx).IP, nil)
}

func downloadPending(ctx context.Context, path string) (*fileContent, error) {
	id, err := identified(path, pendingMissing)
	if err != nil {
		return nil, err
	}
	item, err := pendingItem(ctx, id)
	if err != nil {
		return nil, err
	}
	return contentOf(ctx, item.FileID, item.FileName)
}

func searchDownloads(ctx context.Context, asked *downloadsQuery, offset, limit int) ([]delivery, int, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, 0, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, 0, err
	}
	search := &deliverySearch{customers: asked.Customers != nil && *asked.Customers}
	if written := reading.Given(asked.RecordID); written != nil {
		id, valid := clock.ParseID(*written)
		if !valid {
			return nil, 0, fault.Field("invalid record", "record_id", "must be a valid id")
		}
		search.record = id
	}
	if user := reading.Given(asked.UserID); user != nil {
		search.user = *user
	}
	start := func(day time.Time) *time.Time {
		at := period.StartOfDay(zone, day)
		return &at
	}
	if asked.From != nil {
		search.from = start(asked.From.Time)
	}
	if asked.To != nil {
		search.until = start(asked.To.AddDate(0, 0, 1))
	}
	found, total, err := deliveries(ctx, search, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	subjects := make([]change.Ref, len(found))
	for index := range found {
		subjects[index] = change.Ref{Type: found[index].RecordType, ID: found[index].RecordID}
	}
	if labels, err := records.LabelsOf(ctx, subjects); err == nil {
		for index := range found {
			found[index].Title = labels[subjects[index]].Title
		}
	}
	return found, total, nil
}

func try(ctx context.Context, name string, content []byte, candidate *reading.Written) (*testAnswer, error) {
	found, err := analyze(ctx, &incoming{name: name, source: fromUpload}, content)
	if err != nil {
		return nil, err
	}
	answer := &testAnswer{Identifiers: found.identifiers}
	if candidate != nil {
		if err := checked(ctx, candidate); err != nil {
			return nil, err
		}
		chosen := byChoice
		found.kind, found.matchedBy = candidate.Kind(""), &chosen
		found.kind.Name, found.kind.NamePattern = candidate.Name, candidate.NamePattern
		if found.text != nil {
			known, err := reading.Load(ctx)
			if err != nil {
				return nil, err
			}
			matches := found.kind.Matches(found.text)
			answer.RulesMatch, found.detected = &matches, known.Extract(found.kind, found.text)
		}
	}
	answer.MatchedBy, answer.Detected = found.matchedBy, found.detected
	if found.text != nil {
		answer.Excerpt = shortExcerpt(found.text.Raw)
	}
	if found.kind != nil {
		answer.KindName = &found.kind.Name
		if found.kind.ID != "" {
			answer.KindID = &found.kind.ID
		}
		if given, complete := found.kind.FileName(&found.detected); complete {
			given = reading.WithExtension(given, name)
			answer.FileName = &given
		}
	}
	if found.owner != nil {
		answer.Owner = titled(ctx, *found.owner)
	}
	return answer, nil
}

func customerName(written string) *string {
	shown := text.Cut(written, longestName)
	return &shown
}
