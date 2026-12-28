package document_library

import (
	"bytes"
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"unicode"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/connectors"
	"aphel/files"
	"aphel/module"
	"aphel/modules/document_library/reading"
	"aphel/records"
	"aphel/text"
)

const (
	codeDelivery     = "document_delivery_invalid"
	mostDelivered    = 20 << 20
	longestDelivered = 200
	longestNumber    = 100
)

var deliverOperation = module.Operation[deliverInput, *delivered]{Key: "document_library.deliver"}

type deliverInput struct {
	RecordType string     `json:"record_type"`
	RecordID   string     `json:"record_id"`
	Kind       string     `json:"document_type"`
	FileName   string     `json:"file_name"`
	Content    string     `json:"content_base64"`
	IssuedOn   *clock.Day `json:"issued_on"`
	ExpiresOn  *clock.Day `json:"expires_on"`
	Identifier *string    `json:"identifier"`
	Detail     *string    `json:"source_detail"`
	Replaces   bool       `json:"replaces,default"`
}

type delivered struct {
	Outcome    string `json:"outcome"`
	DocumentID string `json:"document_id,omitempty"`
	PendingID  string `json:"pending_id,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

func invalidDelivery(field, problem string) error {
	return refusedField(codeDelivery, "invalid delivery", field, problem)
}

func deliveredKind(content []byte) string {
	switch {
	case bytes.HasPrefix(content, []byte("%PDF-")):
		return "application/pdf"
	case bytes.HasPrefix(content, []byte("<")):
		return "application/xml"
	}
	return "application/octet-stream"
}

func deliveredName(written string) string {
	return text.Cut(strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) || letter == '/' || letter == '\\' {
			return -1
		}
		return letter
	}, strings.TrimSpace(written)), longestDelivered)
}

func deliver(ctx context.Context, input deliverInput) (*delivered, error) {
	if err := access.Require(ctx, canUpload); err != nil {
		return nil, err
	}
	content, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(input.Content))
	if err != nil || len(content) == 0 || len(content) > mostDelivered {
		return nil, invalidDelivery("content_base64", "send the file in base64, up to 20 MB")
	}
	name := deliveredName(input.FileName)
	if name == "" {
		return nil, invalidDelivery("file_name", "required")
	}
	kinds, err := everyKind(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(kinds, func(kind reading.Kind) bool { return kind.Key == strings.TrimSpace(input.Kind) })
	if at < 0 {
		return nil, invalidDelivery("document_type", "no document type has this key")
	}
	subject, err := records.Accessible(ctx, strings.TrimSpace(input.RecordType), strings.TrimSpace(input.RecordID), records.Reading)
	if err != nil {
		return nil, err
	}
	file, err := files.Put(ctx, name, deliveredKind(content), content)
	if err != nil {
		return nil, err
	}
	kept, err := ingest(ctx, &incoming{
		fileID: file.ID, name: name, checksum: file.Checksum, size: file.Size, source: fromPlugin, detail: cut(input.Detail, longestDelivered),
		owner: &subject, kindID: kinds[at].ID, file: file, replaces: input.Replaces,
		metadata: reading.Detected{IssuedOn: input.IssuedOn, ExpiresOn: input.ExpiresOn, Identifier: cut(input.Identifier, longestNumber)},
	}, content)
	if err != nil {
		files.Discard(ctx, file)
		return nil, err
	}
	if kept.pending != nil {
		return &delivered{Outcome: kept.result, PendingID: kept.pending.ID, Reason: kept.pending.Reason}, nil
	}
	return &delivered{Outcome: kept.result, DocumentID: kept.document.ID}, nil
}

var (
	intakeLabel = "Document library"
	intake      = &connectors.Intake{Key: key, Declaration: connectors.IntakeDeclaration{Label: &intakeLabel, Extensions: []string{}}, Receive: receive}
)

func receive(ctx context.Context, file *connectors.IntakeFile) (*connectors.Outcome, error) {
	_, content, err := storedFile(ctx, file.FileID)
	if err != nil {
		return nil, err
	}
	kept, err := ingest(ctx, &incoming{
		fileID: file.FileID, name: file.Name, checksum: file.Checksum, size: file.Size, source: fromConnector, detail: &file.RelativePath, path: file.RelativePath,
	}, content)
	if err != nil {
		return nil, err
	}
	if waiting := kept.pending; waiting != nil {
		return &connectors.Outcome{Status: connectors.Pending, Message: waiting.Problem, Filing: &connectors.Filing{
			Name: &waiting.FileName, OwnerType: waiting.RecordType, OwnerID: waiting.RecordID, Values: map[string]string{},
		}}, nil
	}
	document, kind := kept.document, documentKind
	message := "kept as " + document.Name
	if kept.result == keptAlready {
		message = "already " + message
	}
	filing := &connectors.Filing{Name: &document.Name, OwnerType: &document.RecordType, OwnerID: &document.RecordID, Values: map[string]string{}}
	if day := reading.Either(document.Period, document.IssuedOn); day != nil {
		written := day.String()
		filing.Date = &written
	}
	if document.Identifier != nil {
		filing.Values["identifier"] = *document.Identifier
	}
	return &connectors.Outcome{Status: connectors.Accepted, Message: &message, RecordType: &kind, RecordID: &document.ID, Filing: filing}, nil
}
