package esign

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/automation"
	"aphel/contracts/documents"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
)

const (
	key = "esign"

	canSend access.Permission = "esign.send"
	canView access.Permission = "esign.view"

	attachSetting = "attach_signed_document"

	eventQueued       = "esign.queued"
	eventCancelQueued = "esign.cancel_queued"
	eventFailed       = "esign.failed"
	eventSent         = "esign.sent"
	eventSigned       = "esign.signed"
	eventRefused      = "esign.refused"
	eventCancelled    = "esign.cancelled"
	eventCompleted    = "esign.completed"
	eventExpired      = "esign.expired"
	eventAttached     = "esign.signed_file_attached"
	eventEmailed      = "esign.signed_file_emailed"
)

var public = change.PublicResource{Key: "esign.request", Payload: true}

var Module = module.Module{
	Key:         key,
	Name:        "Electronic signature",
	Description: "Sends PDFs attached to any record for electronic signature, one or several signers, in order when the provider supports it, through the providers that plugins contribute to `documents.signature_provider`, and tracks their status. It has no legal validity of its own: validity comes from the provider",
	After:       []string{"tasks"},
	Permissions: []access.Definition{{Permission: canSend}, {Permission: canView}},
	Settings:    []module.Setting{{Key: attachSetting, Label: "Anexar o PDF assinado ao registro", Kind: module.Boolean, Default: true}},
	Contracts:   []module.Contract{documents.Contract},
	Migrations:  []module.Migration{{Version: 1, Description: "create esign requests, signers and webhook receipts", File: "0001_esign.sql"}},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{deliverJob: deliver, attachJob: attachSigned},
	Public: []change.PublicEvent{
		{Type: eventQueued, Resource: public, Description: "A signature request was queued for delivery"},
		{Type: eventCancelQueued, Resource: public, Description: "A signature cancellation was queued"},
		{Type: eventFailed, Resource: public, Description: "A signature delivery could not be confirmed"},
		{Type: eventSent, Resource: public, Description: "A document of a record was sent for electronic signature"},
		{Type: eventSigned, Resource: public, Description: "A signer signed a document of a record"},
		{Type: eventRefused, Resource: public, Description: "A signer refused a document of a record"},
		{Type: eventCancelled, Resource: public, Description: "A signature request of a record was cancelled"},
		{Type: eventCompleted, Resource: public, Description: "Every signer signed a document of a record"},
		{Type: eventExpired, Resource: public, Description: "A signature request of a record expired"},
		{Type: eventAttached, Resource: public, Description: "The signed file was attached to the record"},
		{Type: eventEmailed, Resource: public, Description: "The signed file was sent by e-mail from the signature request"},
	},
	Lifecycle: module.Lifecycle{
		Purge: purge,
		Export: func(ctx context.Context) (any, error) {
			providers, total, err := usage(ctx)
			return map[string]any{"providers": providers, "requests_total": total, "secrets": "not exported"}, err
		},
	},
	Extensions: []any{
		sendOperation, providersOperation, getOperation, cancelOperation, noticeOperation,
		files.Reference{Table: requestsTable, Column: "file_id"},
		files.Reference{Table: requestsTable, Column: "signed_file_id"},
		automation.OnEvent(eventSent, "Documento enviado para assinatura", "Quando um PDF do registro é enviado para assinatura eletrônica"),
		automation.OnEvent(eventSigned, "Documento assinado por um signatário", "Quando um dos signatários assina o documento"),
		automation.OnEvent(eventRefused, "Assinatura recusada", "Quando um signatário recusa o documento"),
		automation.OnEvent(eventCancelled, "Assinatura cancelada", "Quando a solicitação de assinatura é cancelada"),
		automation.OnEvent(eventCompleted, "Assinatura concluída", "Quando todos os signatários assinam e o documento é finalizado"),
		automation.OnEvent(eventAttached, "PDF assinado anexado", "Quando o PDF assinado é anexado ao registro; {{trigger.payload.signed_file_id}} é o arquivo, para enviar por e-mail ou mensagem"),
		automation.OnEvent(eventExpired, "Assinatura expirada", "Quando o prazo da solicitação termina sem todas as assinaturas"),
	},
}
