package certificates

import (
	"context"
	"encoding/base64"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/certificates"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/secrets"
	"aphel/tenant"
	"aphel/text"
)

const mostSigned = 1 << 20

func use[T any](ctx context.Context, of change.Ref, algorithm string, purpose *string, work func(row *certificate, key string) (T, error)) (made T, row *certificate, err error) {
	if err := access.Require(ctx, canUse); err != nil {
		return made, nil, err
	}
	if row, err = findOf(ctx, of); err != nil {
		return made, nil, err
	}
	if row == nil {
		return made, nil, notFound()
	}
	if !row.NotAfter.After(clock.Now()) {
		return made, nil, fault.New(fault.Validation, codeExpired, "o certificado deste registro venceu")
	}
	key, err := secrets.Reveal(ctx, secretOf(row.ID))
	if err != nil {
		return made, nil, err
	}
	if key == nil {
		return made, nil, notFound()
	}
	if made, err = work(row, *key); err != nil {
		return made, nil, err
	}
	if purpose != nil {
		shortened := text.Cut(*purpose, longestPurpose)
		purpose = &shortened
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return made, nil, err
	}
	return made, row, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return row.announce(ctx, tx, eventUsed, map[string]any{"algorithm": algorithm, "purpose": purpose})
	})
}

type identities struct{}

var _ certificates.Identities = identities{}

func (identities) Identity(ctx context.Context, kind, id, purpose string) (string, error) {
	written, _, err := use(ctx, change.Ref{Type: kind, ID: id}, "tls_client", &purpose, func(row *certificate, key string) (string, error) {
		chain, err := pemOf(row.Chain)
		return chain + key, err
	})
	return written, err
}

func (identities) Export(ctx context.Context, kind, id, purpose string) (content []byte, password string, err error) {
	content, _, err = use(ctx, change.Ref{Type: kind, ID: id}, "pkcs12_export", &purpose, func(row *certificate, key string) (file []byte, err error) {
		file, password, err = rebuilt(key, row.Chain)
		return file, err
	})
	return content, password, err
}

type signInput struct {
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	Algorithm  *string `json:"algorithm"`
	Data       string  `json:"data_base64"`
	Purpose    *string `json:"purpose"`
}

type signed struct {
	Signature string   `json:"signature_base64"`
	Chain     []string `json:"chain"`
	Holder    string   `json:"holder_name"`
	Document  *string  `json:"holder_document"`
	NotAfter  string   `json:"not_after"`
}

type infoInput struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type info struct {
	Kind     string   `json:"kind"`
	Holder   string   `json:"holder_name"`
	Document *string  `json:"holder_document"`
	Issuer   string   `json:"issuer"`
	NotAfter string   `json:"not_after"`
	Status   string   `json:"status"`
	Chain    []string `json:"chain"`
}

func subjectOf(kind, id string) (change.Ref, error) {
	parsed, ok := clock.ParseID(id)
	if !ok {
		return change.Ref{}, notFound()
	}
	return change.Ref{Type: strings.TrimSpace(kind), ID: parsed}, nil
}

func sign(ctx context.Context, input signInput) (*signed, error) {
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(input.Data))
	if err != nil || len(data) > mostSigned {
		return nil, fault.New(fault.Validation, "", "data_base64 must be base64 of at most 1 MB")
	}
	of, err := subjectOf(input.RecordType, input.RecordID)
	if err != nil {
		return nil, err
	}
	algorithm := usualAlgorithm
	if input.Algorithm != nil {
		algorithm = strings.TrimSpace(*input.Algorithm)
	}
	made, row, err := use(ctx, of, algorithm, input.Purpose, func(_ *certificate, key string) ([]byte, error) { return signature(key, algorithm, data) })
	if err != nil {
		return nil, err
	}
	return &signed{base64.StdEncoding.EncodeToString(made), row.Chain, row.Holder, row.Document, clock.Offset(row.NotAfter)}, nil
}

func describe(ctx context.Context, input infoInput) (*info, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if !scope.Has(canUse) {
		if err := mayView(ctx); err != nil {
			return nil, err
		}
	}
	of, err := subjectOf(input.RecordType, input.RecordID)
	if err != nil {
		return nil, err
	}
	row, err := findOf(ctx, of)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, notFound()
	}
	return &info{row.Kind, row.Holder, row.Document, row.Issuer, clock.Offset(row.NotAfter), row.status(), row.Chain}, nil
}

var operations = []any{
	module.Handle(module.Operation[signInput, *signed]{Key: "certificates.sign"}, module.Spec{
		Description: "Sign data with the A1 certificate of a record (needs certificates.use; each use is audited as certificate.used): { record_type, record_id, algorithm?: rsa_pkcs1_sha256|rsa_pkcs1_sha512, data_base64 (up to 1 MB), purpose? } -> { signature_base64, chain: [base64 DER, leaf first], holder_name, holder_document, not_after }",
		Effect:      module.Writes,
	}, sign),
	module.Handle(module.Operation[infoInput, *info]{Key: "certificates.info"}, module.Spec{
		Description: "The A1 certificate of a record without the key: { record_type, record_id } -> { kind, holder_name, holder_document, issuer, not_after, status: ok|expiring|expired, chain }",
		Effect:      module.Reads,
	}, describe),
}
