package esign

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"aphel/change"
	"aphel/contracts/documents"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/text"
)

const (
	providerPoint = "documents.signature_provider"

	codeUnavailable      = "esign_provider_unavailable"
	codeUnauthorized     = "esign_provider_unauthorized"
	codeRejected         = "esign_provider_rejected"
	codeProviderRequired = "esign_provider_required"
	codeNotConfigured    = "esign_not_configured"

	mostFileBytes   = 20 << 20
	longestProblem  = 300
	longestEnvelope = 128
	unexpected      = "resposta inesperada do plugin de assinatura"
)

type provider struct {
	contribution module.Contribution

	Key         string `json:"key"`
	Label       string `json:"label"`
	Ordered     bool   `json:"ordered"`
	SelfSigning bool   `json:"self_signing"`
	MostBytes   int64  `json:"max_file_bytes"`
}

func unavailable(problem string) error { return fault.New(fault.Unavailable, codeUnavailable, problem) }

func notConfigured(problem string) error {
	return fault.New(fault.Unavailable, codeNotConfigured, problem)
}

func rejected(problem string) error {
	return fault.New(fault.Validation, codeRejected, "o provedor de assinatura recusou a solicitação: "+problem)
}

func providerOf(contribution module.Contribution) provider {
	var data map[string]any
	if json.Unmarshal(contribution.Data, &data) != nil {
		data = nil
	}
	labels, _ := data["label"].(map[string]any)
	portuguese, translated := labels["pt-BR"]
	if !translated {
		portuguese = labels["en"]
	}
	label, _ := portuguese.(string)
	ordered, _ := data["ordered"].(bool)
	most, _ := data["max_file_bytes"].(float64)
	if most < 1 || most != math.Trunc(most) || most > mostFileBytes {
		most = mostFileBytes
	}
	return provider{
		contribution: contribution, Key: contribution.Name, Label: cmp.Or(label, contribution.Title, contribution.Name), Ordered: ordered,
		SelfSigning: data["signers"] == "provider", MostBytes: int64(most),
	}
}

func providers(ctx context.Context) ([]provider, error) {
	contributed, err := module.Contributions(ctx, providerPoint)
	known := make([]provider, len(contributed))
	for index := range contributed {
		known[index] = providerOf(contributed[index])
	}
	slices.SortStableFunc(known, byLabel)
	return known, err
}

func providerNamed(ctx context.Context, name string) (*provider, error) {
	known, err := providers(ctx)
	if err != nil {
		return nil, err
	}
	for index := range known {
		if known[index].Key == name {
			return &known[index], nil
		}
	}
	return nil, notConfigured("o provedor de assinatura " + name + " não está instalado ou está desligado")
}

func choose(ctx context.Context, asked *string, selfSigning bool) (*provider, error) {
	if asked != nil && strings.TrimSpace(*asked) != "" {
		return providerNamed(ctx, strings.TrimSpace(*asked))
	}
	known, err := providers(ctx)
	if err != nil {
		return nil, err
	}
	if selfSigning {
		at := slices.IndexFunc(known, func(one provider) bool { return one.SelfSigning })
		if at < 0 {
			return nil, notConfigured("nenhum provedor que assina com o certificado instalado")
		}
		return &known[at], nil
	}
	switch len(known) {
	case 0:
		return nil, notConfigured("nenhum provedor de assinatura instalado; instale um plugin de assinatura")
	case 1:
		return &known[0], nil
	}
	return nil, fault.New(fault.Validation, codeProviderRequired, "escolha o provedor de assinatura")
}

func (p *provider) call(ctx context.Context, input any) (map[string]json.RawMessage, json.RawMessage, error) {
	output, err := p.contribution.Call(ctx, input)
	if err != nil {
		return nil, nil, unavailable("o plugin de assinatura falhou: " + err.Error())
	}
	var answer map[string]json.RawMessage
	if json.Unmarshal(output, &answer) != nil {
		return nil, output, nil
	}
	written, failed := answer["error"]
	if !failed {
		return answer, output, nil
	}
	var problem map[string]any
	if json.Unmarshal(written, &problem) != nil {
		problem = nil
	}
	message, told := problem["message"].(string)
	if !told {
		message = "o provedor de assinatura informou um erro"
	}
	message = text.Cut(message, longestProblem)
	switch problem["code"] {
	case "unauthorized":
		return nil, nil, fault.New(fault.Unavailable, codeUnauthorized, "o provedor de assinatura recusou as credenciais configuradas")
	case "not_configured":
		return nil, nil, notConfigured(message)
	case "rejected":
		return nil, nil, rejected(message)
	}
	return nil, nil, unavailable(message)
}

type envelopeRequest struct {
	Operation  string             `json:"op"`
	Reference  string             `json:"reference"`
	RecordType string             `json:"record_type"`
	RecordID   string             `json:"record_id"`
	Name       string             `json:"name"`
	FileName   string             `json:"file_name"`
	Content    []byte             `json:"content_base64"`
	Signers    []documents.Signer `json:"signers"`
	Ordered    bool               `json:"ordered"`
	Message    *string            `json:"message"`
}

func (p *provider) send(ctx context.Context, sending *envelopeRequest) (*documents.Envelope, error) {
	sending.Operation = "send"
	_, output, err := p.call(ctx, sending)
	if err != nil {
		return nil, err
	}
	var sent documents.Envelope
	if payload.Decode(output, &sent) != nil || sent.ID == "" || len(sent.ID) > longestEnvelope || len(sent.DocumentID) > longestEnvelope {
		return nil, unavailable(unexpected)
	}
	return &sent, nil
}

func (p *provider) plan(ctx context.Context, record change.Ref) ([]documents.Signer, error) {
	answer, _, err := p.call(ctx, map[string]string{"op": "plan", "record_type": record.Type, "record_id": record.ID})
	if err != nil {
		return nil, err
	}
	var signers []documents.Signer
	written, given := answer["signers"]
	if !given || payload.Decode(written, &signers) != nil {
		return nil, unavailable(unexpected)
	}
	if len(signers) == 0 {
		return nil, rejected("o provedor não encontrou quem assina")
	}
	return signers[:min(len(signers), mostSigners)], nil
}

func (p *provider) cancel(ctx context.Context, envelope string) error {
	_, _, err := p.call(ctx, map[string]string{"op": "cancel", "envelope_id": envelope})
	return err
}

func (p *provider) signedDocument(ctx context.Context, envelope, document string) ([]byte, error) {
	answer, _, err := p.call(ctx, map[string]string{"op": "signed_document", "envelope_id": envelope, "document_id": document})
	if err != nil {
		return nil, err
	}
	var written *string
	if json.Unmarshal(answer["content_base64"], &written) != nil || written == nil {
		return nil, fault.New(fault.Unavailable, codeNotReady, "o PDF assinado ainda não está disponível no provedor")
	}
	content, err := base64.StdEncoding.Strict().DecodeString(*written)
	if err != nil {
		return nil, unavailable("o plugin de assinatura devolveu um PDF inválido")
	}
	return content, nil
}
func byLabel(left, right provider) int { return cmp.Compare(left.Label, right.Label) }
