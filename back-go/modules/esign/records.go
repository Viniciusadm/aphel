package esign

import (
	"context"
	"slices"
	"strings"

	"aphel/change"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	codeRecordMissing   = "esign_record_not_found"
	codeRelatedMissing  = "esign_related_not_found"
	codeOrder           = "esign_order_unsupported"
	codeRequestMissing  = "esign_request_not_found"
	codeNotAttached     = "esign_file_not_attached"
	codeNotPDF          = "esign_file_not_pdf"
	codeTooLarge        = "esign_file_too_large"
	codeInvalid         = "esign_invalid_request"
	codeClosed          = "esign_request_closed"
	codeNotReady        = "esign_signed_document_unavailable"
	codeUnreadableFile  = "file_too_large"
	mostReadBytes       = 64 << 20
	typePDF             = "application/pdf"
	closedAlready       = "esta solicitação de assinatura já foi encerrada"
	reviseTheRequest    = "revise os dados da solicitação"
	unreadableByModules = "the file is too large to be read by a module"
)

func invalid(message string, problems ...fault.Violation) error {
	return &fault.Error{Kind: fault.Validation, Code: codeInvalid, Message: message, Fields: problems}
}

func requestMissing() error {
	return fault.New(fault.NotFound, codeRequestMissing, "solicitação de assinatura não encontrada")
}

func recordMissing() error {
	return fault.New(fault.NotFound, codeRecordMissing, "registro não encontrado")
}

func relatedMissing() error {
	return fault.New(fault.NotFound, codeRelatedMissing, "o registro relacionado não foi encontrado")
}

func hidden(err error) bool {
	if err == nil {
		return false
	}
	kind := fault.From(err).Kind
	return kind == fault.NotFound || kind == fault.Forbidden
}

func requireReadable(ctx context.Context, target change.Ref, missing func() error) error {
	_, err := records.Accessible(ctx, target.Type, target.ID, records.Reading)
	if hidden(err) {
		return missing()
	}
	return err
}

func titleOf(ctx context.Context, target change.Ref) (string, error) {
	entity, enabled, err := module.EnabledEntity(ctx, target.Type)
	if hidden(err) || err == nil && !enabled {
		return "", recordMissing()
	}
	if err != nil {
		return "", err
	}
	values, err := records.Load(ctx, entity, target.ID)
	if hidden(err) || err == nil && values == nil {
		return "", recordMissing()
	}
	title, _ := values[entity.Title].(string)
	return strings.TrimSpace(title), err
}

func queueTitle(values record.Values) string {
	for _, field := range []string{"name", "title", "number"} {
		if title, written := values[field].(string); written {
			return title
		}
	}
	return ""
}

func readableTitles(ctx context.Context, requests []request) (map[change.Ref]string, error) {
	ids := map[string][]string{}
	for index := range requests {
		if one := &requests[index]; !slices.Contains(ids[one.RecordType], one.RecordID) {
			ids[one.RecordType] = append(ids[one.RecordType], one.RecordID)
		}
	}
	titles := map[change.Ref]string{}
	for kind, wanted := range ids {
		rows, _, err := records.Rows(ctx, kind, query.ByID(wanted...))
		if hidden(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, values := range rows {
			id, _ := values["id"].(string)
			titles[change.Ref{Type: kind, ID: id}] = queueTitle(values)
		}
	}
	return titles, nil
}

func attachedFile(ctx context.Context, target change.Ref, id string) (*files.File, error) {
	notAttached := fault.New(fault.Validation, codeNotAttached, "o arquivo escolhido não está anexado a este registro")
	attached, err := files.AttachedRecords(ctx, id)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(attached, target) {
		return nil, notAttached
	}
	file, err := files.Readable(ctx, id)
	if err != nil && fault.From(err).Kind == fault.NotFound {
		return nil, notAttached
	}
	return file, err
}

func contentOf(ctx context.Context, file *files.File) ([]byte, error) {
	if file.Size > mostReadBytes {
		return nil, fault.New(fault.Validation, codeUnreadableFile, unreadableByModules)
	}
	return file.Read(ctx)
}
