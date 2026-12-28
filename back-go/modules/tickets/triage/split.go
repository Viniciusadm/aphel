package triage

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/services"
	"aphel/contracts/tickets"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/dialogue"
	"aphel/modules/tickets/parties"
	"aphel/payload"
	"aphel/text"
)

const (
	splitTask    = "tickets.split_requests"
	mostParts    = 8
	longestBody  = 12_000
	longestTitle = 200
	splitTokens  = 1_200

	splitSystem = "Você separa um e-mail de cliente em pedidos para a equipe de atendimento de uma empresa. " +
		"Cada pedido é algo que o cliente quer que a empresa faça e que corresponde a um serviço da lista. " +
		"Antes de responder, liste para você cada item que o cliente pediu (cada documento, cada guia, cada providência). " +
		"Todo item precisa entrar em algum pedido: se nenhum serviço for exato, coloque o item no serviço mais próximo. " +
		"Junte no mesmo pedido os itens que vão para o mesmo serviço e a mesma empresa. " +
		"Quando houver empresas na lista, diga em empresa_id de qual delas é cada pedido, e separe em pedidos diferentes o que for de empresas diferentes. " +
		"Use null quando a mensagem não deixar claro de qual empresa é, e nunca escolha uma empresa só porque ela aparece na assinatura. " +
		"Perguntas que acompanham um pedido fazem parte dele. " +
		"Não invente pedidos e use só ids de serviço da lista. " +
		"Para cada pedido, escreva um assunto curto em português (até 80 caracteres) e um resumo que cite um por um os itens dele, " +
		"com as competências, nomes e dados que o cliente deu. " +
		"Os anexos do e-mail (PDFs e imagens) vêm depois da mensagem: leia-os, use o que eles trazem para identificar os pedidos " +
		"e cite no resumo os dados que vierem deles. Anexos que você não recebeu aparecem só pelo nome na lista de anexos."
)

type part struct {
	Service string `json:"service_id"`
	Company string `json:"empresa_id"`
	Subject string `json:"assunto"`
	Summary string `json:"resumo"`
}

type named struct {
	ID   string `json:"id"`
	Name string `json:"nome"`
}

type described struct {
	Description *string `json:"descricao"`
	ID          string  `json:"id"`
	Name        string  `json:"nome"`
	When        *string `json:"quando_usar"`
}

func splitSchema() any {
	asked := dialogue.Shape(map[string]any{
		"service_id": dialogue.Written(), "empresa_id": map[string]any{"type": []string{"string", "null"}}, "assunto": dialogue.Written(), "resumo": dialogue.Written(),
	}, "service_id", "empresa_id", "assunto", "resumo")
	return dialogue.Shape(map[string]any{"pedidos": map[string]any{"type": "array", "items": asked}}, "pedidos")
}

func split(ctx context.Context, item string, about *message, companies []parties.Company) []part {
	parts, err := requests(ctx, item, about, companies)
	if err != nil {
		slog.WarnContext(ctx, "could not split the message into requests", "error", err)
		return nil
	}
	return parts
}

func requests(ctx context.Context, item string, about *message, companies []parties.Company) ([]part, error) {
	serving, err := desk.Serving(ctx, false)
	if err != nil {
		return nil, err
	}
	serving = slices.DeleteFunc(serving, func(service services.Service) bool { return service.Archived })
	if len(serving) == 0 || len(serving) < 2 && len(companies) < 2 {
		return nil, nil
	}
	gateway := routed(ctx, splitTask)
	if gateway == nil {
		return nil, nil
	}
	offered, listed := make([]described, len(serving)), make([]named, len(companies))
	for index, service := range serving {
		offered[index] = described{service.Description, service.ID, service.Name, service.Instructions}
	}
	for index, company := range companies {
		listed[index] = named{company.ID, company.Name}
	}
	written, err := payload.Encode(map[string]any{
		"servicos": offered, "empresas": listed, "assunto": about.subject, "mensagem": text.Cut(about.body, longestBody), "anexos": listOf(about.attached.names),
	})
	if err != nil {
		return nil, err
	}
	options := ai.Options{Task: splitTask}
	if item != "" {
		options.Record = &change.Ref{Type: tickets.Inbound, ID: item}
	}
	answer, err := complete(ctx, gateway, options, asking(splitSystem, string(written), about.attached.contents, splitTokens))
	if err != nil {
		return nil, err
	}
	return partsIn(answer, serving, companies), nil
}

func complete(ctx context.Context, gateway ai.Gateway, options ai.Options, asked ai.Request) (json.RawMessage, error) {
	asked.Output = &ai.OutputSchema{Name: "pedidos", Schema: splitSchema()}
	outcome, err := gateway.Complete(ctx, options, asked)
	if err != nil && len(asked.Messages[0].Content) > 1 {
		slog.WarnContext(ctx, "could not read the attachments; splitting the text only", "error", err)
		asked.Messages[0].Content = asked.Messages[0].Content[:1]
		outcome, err = gateway.Complete(ctx, options, asked)
	}
	if err != nil {
		return nil, err
	}
	return dialogue.Object(&outcome.Response), nil
}

func partsIn(answer json.RawMessage, serving []services.Service, companies []parties.Company) []part {
	var written struct {
		Asked []json.RawMessage `json:"pedidos"`
	}
	if json.Unmarshal(answer, &written) != nil {
		return nil
	}
	var parts []part
	for _, item := range written.Asked {
		var found part
		if json.Unmarshal(item, &found) != nil {
			continue
		}
		service, _ := clock.ParseID(found.Service)
		found.Service, found.Subject, found.Summary = service, text.Cut(strings.TrimSpace(found.Subject), longestTitle), strings.TrimSpace(found.Summary)
		if found.Subject == "" || !slices.ContainsFunc(serving, func(known services.Service) bool { return known.ID == service }) {
			continue
		}
		if !slices.ContainsFunc(companies, func(known parties.Company) bool { return known.ID == found.Company }) {
			found.Company = ""
		}
		if parts = append(parts, found); len(parts) == mostParts {
			break
		}
	}
	return parts
}

func asking(system, written string, files []ai.Content, tokens int) ai.Request {
	steady := float32(0)
	asked := ai.Says(ai.User, written)
	asked.Content = append(asked.Content, files...)
	return ai.Request{System: system, Messages: []ai.Message{asked}, MaxTokens: tokens, Temperature: &steady}
}

func listOf(names []string) []string { return append([]string{}, names...) }
