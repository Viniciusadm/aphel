package document_library

import (
	"context"
	"log/slog"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/modules/document_library/reading"
	"aphel/payload"
	"aphel/records"
	"aphel/text"
)

const longestExcerpt = 4000

type owner struct {
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	Title      *string `json:"title"`
}

type shownPending struct {
	ID         string            `json:"id"`
	FileName   string            `json:"file_name"`
	Source     string            `json:"source"`
	Detail     *string           `json:"source_detail"`
	Reason     string            `json:"reason"`
	Problem    *string           `json:"detail"`
	KindID     *string           `json:"document_type_id"`
	Owner      *owner            `json:"owner"`
	Identifier *string           `json:"found_identifier"`
	Detected   *reading.Detected `json:"detected"`
	ExistingID *string           `json:"existing_document_id"`
	CreatedAt  clock.Exact       `json:"created_at"`
}

type resolveBody struct {
	_          payload.Strict
	KindID     string           `json:"document_type_id"`
	RecordType string           `json:"record_type"`
	RecordID   string           `json:"record_id"`
	Metadata   reading.Detected `json:"metadata,default"`
}

type openCount struct {
	Open *int64 `json:"open"`
}

type excerpt struct {
	Text *string `json:"text"`
}

type reprocessed struct {
	Stored  int `json:"stored"`
	Pending int `json:"pending"`
}

func pendingMissing() error {
	return fault.New(fault.NotFound, codePendingMissing, "this pending document no longer exists")
}

func titled(ctx context.Context, subject change.Ref) *owner {
	labels, err := records.LabelsOf(ctx, []change.Ref{subject})
	if err != nil {
		labels = nil
	}
	return &owner{subject.Type, subject.ID, labels[subject].Title}
}

func (p *pending) subject() (change.Ref, bool) {
	if p.RecordType == nil || p.RecordID == nil {
		return change.Ref{}, false
	}
	return change.Ref{Type: *p.RecordType, ID: *p.RecordID}, true
}

func showPending(ctx context.Context, items ...pending) []shownPending {
	var subjects []change.Ref
	for index := range items {
		if subject, known := items[index].subject(); known {
			subjects = append(subjects, subject)
		}
	}
	labels, err := records.LabelsOf(ctx, subjects)
	if err != nil {
		slog.WarnContext(ctx, "the owners of pending documents have no title", "error", err)
	}
	shown := make([]shownPending, len(items))
	for index := range items {
		item := &items[index]
		shown[index] = shownPending{
			ID: item.ID, FileName: item.FileName, Source: item.Source, Detail: item.Detail, Reason: item.Reason, Problem: item.Problem, KindID: item.KindID,
			Identifier: item.Identifier, Detected: item.Detected, ExistingID: item.ExistingID, CreatedAt: item.CreatedAt,
		}
		if subject, known := item.subject(); known {
			shown[index].Owner = &owner{subject.Type, subject.ID, labels[subject].Title}
		}
	}
	return shown
}

func listPending(ctx context.Context) ([]shownPending, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	items, err := openPending(ctx)
	if err != nil {
		return nil, err
	}
	return showPending(ctx, items...), nil
}

func pendingCount(ctx context.Context) (openCount, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return openCount{}, err
	}
	open, err := countPending(ctx)
	return openCount{open}, err
}

func pendingItem(ctx context.Context, id string) (*pending, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	item, err := findPending(ctx, id)
	if err == nil && item == nil {
		err = pendingMissing()
	}
	return item, err
}

func openItem(ctx context.Context, path string) (*pending, error) {
	id, err := identified(path, pendingMissing)
	if err != nil {
		return nil, err
	}
	item, err := pendingItem(ctx, id)
	if err == nil && item.Status != inboxOpen {
		err = fault.New(fault.Conflict, codePendingClosed, "this pending document was already handled")
	}
	return item, err
}

func (p *pending) received(size int, source string) *incoming {
	return &incoming{fileID: p.FileID, name: p.FileName, checksum: p.Checksum, size: int64(size), source: source, detail: p.Detail}
}

func tidyMetadata(sent reading.Detected) reading.Detected {
	sent.Identifier = reading.Given(sent.Identifier)
	return sent
}

func resolve(ctx context.Context, path string, body resolveBody) (*document, error) {
	if _, err := identified(path, pendingMissing); err != nil {
		return nil, err
	}
	kindID, err := identified(body.KindID, kindMissing)
	if err != nil {
		return nil, err
	}
	item, err := openItem(ctx, path)
	if err != nil {
		return nil, err
	}
	subject, err := records.Accessible(ctx, body.RecordType, body.RecordID, records.Reading)
	if err != nil {
		return nil, err
	}
	kind, err := findKind(ctx, kindID)
	if err != nil {
		return nil, err
	}
	if kind == nil {
		return nil, kindMissing()
	}
	if !kind.Keeps(subject.Type) {
		return nil, notKept()
	}
	_, content, err := storedFile(ctx, item.FileID)
	if err != nil {
		return nil, err
	}
	received := item.received(len(content), fromUpload)
	received.owner, received.kindID, received.metadata = &subject, kindID, tidyMetadata(body.Metadata)
	found, err := analyze(ctx, received, content)
	if err != nil {
		return nil, err
	}
	kept, err := place(ctx, received, found, true)
	if err != nil {
		return nil, err
	}
	by, err := author(ctx)
	if err != nil {
		return nil, err
	}
	return kept.document, item.close(ctx, inboxResolved, &kept.document.ID, by)
}

func discard(ctx context.Context, path string) error {
	item, err := openItem(ctx, path)
	if err != nil {
		return err
	}
	by, err := author(ctx)
	if err != nil {
		return err
	}
	return item.close(ctx, inboxDiscarded, nil, by)
}

func pendingText(ctx context.Context, path string) (excerpt, error) {
	item, err := openItem(ctx, path)
	if err != nil {
		return excerpt{}, err
	}
	_, content, err := storedFile(ctx, item.FileID)
	if err != nil {
		return excerpt{}, err
	}
	return excerpt{excerptOf(item.FileName, content)}, nil
}

func reprocess(ctx context.Context) (reprocessed, error) {
	var done reprocessed
	if err := access.Require(ctx, canManage); err != nil {
		return done, err
	}
	items, err := openPending(ctx)
	if err != nil {
		return done, err
	}
	for index := range items {
		stored, err := items[index].again(ctx)
		if err != nil {
			slog.WarnContext(ctx, "could not read a pending document again", "error", err, "item", items[index].ID)
		}
		if stored {
			done.Stored++
		} else {
			done.Pending++
		}
	}
	return done, nil
}

func (p *pending) again(ctx context.Context) (stored bool, err error) {
	_, content, err := storedFile(ctx, p.FileID)
	if err != nil {
		return false, err
	}
	source := fromUpload
	if p.Source == fromConnector || p.Source == fromPlugin {
		source = p.Source
	}
	received := p.received(len(content), source)
	if source == fromConnector && p.Detail != nil {
		received.path = *p.Detail
	}
	found, err := analyze(ctx, received, content)
	if err != nil {
		return false, err
	}
	if found.kind == nil || found.owner == nil || !found.kind.Keeps(found.owner.Type) {
		p.learn(found)
		return false, p.suggest(ctx)
	}
	kept, err := place(ctx, received, found, false)
	if err != nil {
		return false, err
	}
	by, err := author(ctx)
	if err != nil {
		return false, err
	}
	if kept.document == nil {
		return false, p.close(ctx, inboxDiscarded, nil, by)
	}
	err = p.close(ctx, inboxResolved, &kept.document.ID, by)
	return err == nil, err
}

func (p *pending) learn(found *analysis) {
	if found.kind != nil {
		p.KindID, p.Reason, p.Problem = &found.kind.ID, reasonNoOwner, nil
	}
	if found.owner != nil {
		p.RecordType, p.RecordID = &found.owner.Type, &found.owner.ID
	}
	if p.Identifier = nil; len(found.identifiers) > 0 {
		p.Identifier = &found.identifiers[0]
	}
	p.Detected = &found.detected
}

func shortExcerpt(raw string) *string {
	shown := text.Cut(raw, longestExcerpt)
	return &shown
}
