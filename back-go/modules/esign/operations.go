package esign

import (
	"context"

	"aphel/module"
)

type sendInput struct {
	writtenRequest
	SignedBy *any `json:"signed_by"`
}

type reference struct {
	ID string `json:"id"`
}

type providerItem struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	SelfSigning bool   `json:"self_signing"`
}

type providerItems struct {
	Items []providerItem `json:"items"`
}

var (
	sendOperation = module.Handle(module.Operation[sendInput, *request]{Key: "esign.send"}, module.Spec{
		Description: "Queue a PDF attached to a record for electronic signature (needs esign.send and read access to the record): { record_type, record_id, file_id, signers: [{ name, email, contact_id? }], message?, provider?, signed_by?: \"provider\" (pick a provider that signs with its own certificates instead of naming one), ordered?, related_type?, related_id? }",
		Permission:  canSend, Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, input sendInput) (*request, error) {
		return sendWritten(ctx, input.writtenRequest, input.SignedBy != nil && *input.SignedBy == any("provider"))
	})
	providersOperation = module.Handle(module.Operation[struct{}, *providerItems]{Key: "esign.providers"}, module.Spec{
		Description: "Installed signature providers (needs esign.view or esign.send): -> { items: [{ key, label, self_signing }] }; self_signing providers sign with their own certificates and pick the signers",
		Effect:      module.Reads,
	}, func(ctx context.Context, _ struct{}) (*providerItems, error) {
		if err := requireViewer(ctx); err != nil {
			return nil, err
		}
		known, err := providers(ctx)
		found := &providerItems{Items: []providerItem{}}
		for _, one := range known {
			found.Items = append(found.Items, providerItem{one.Key, one.Label, one.SelfSigning})
		}
		return found, err
	})
	getOperation = module.Handle(module.Operation[reference, *request]{Key: "esign.get"}, module.Spec{
		Description: "A signature request with its status and signers (needs esign.view or esign.send and read access to the record): { id } -> { id, record_type, record_id, file_id, file_name, provider, status, signed_file_id, completed_at, signers }",
		Effect:      module.Reads,
	}, func(ctx context.Context, input reference) (*request, error) { return show(ctx, input.ID) })
	cancelOperation = module.Handle(module.Operation[reference, *request]{Key: "esign.cancel"}, module.Spec{
		Description: "Queue cancellation of an open signature request (needs esign.send): { id }",
		Permission:  canSend, Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, input reference) (*request, error) { return cancel(ctx, input.ID) })
	noticeOperation = module.Handle(module.Operation[noticeInput, noticeResult]{Key: "esign.notice"}, module.Spec{
		Description: "Deliver a notice of a signature provider (only the plugin that contributes the provider to documents.signature_provider may call it): { event_id, event_name, kind?: signer_signed|signer_refused|completed|cancelled|expired, references: [envelope or document id], signer_email? } -> { result: applied|ignored|duplicate }",
		Effect:      module.Writes,
	}, notice)
)
