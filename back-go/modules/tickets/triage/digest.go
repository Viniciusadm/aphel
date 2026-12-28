package triage

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/agents"
	"aphel/contracts/ai"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/messaging"
	"aphel/contracts/notes"
	"aphel/contracts/tickets"
	"aphel/jobs"
	"aphel/modules/tickets/desk"
	"aphel/payload"
	"aphel/text"
)

const (
	digestJob       = "tickets.attachments_digest"
	digestTask      = "tickets.attachments_digest"
	digestAttempts  = 3
	digestTokens    = 16_000
	batchFiles      = 10
	batchBytes      = 15 << 20
	longestQuestion = 300
	shortestSearch  = 2
	knowledgeItems  = 5
	longestNote     = 48_000

	cutNotice = "_(A leitura ficou grande demais e foi cortada aqui: confira os últimos anexos.)_"
	noteTitle = "**Leitura dos anexos (IA)**"

	digestSystem = "Você prepara um chamado para a pessoa da equipe que vai executá-lo. " +
		"Você recebe o e-mail do cliente, os anexos dele (PDFs e imagens), o serviço em que o chamado foi classificado " +
		"e trechos da base de conhecimento da empresa. " +
		"Escreva em português uma nota objetiva que poupe essa pessoa de abrir anexo por anexo: " +
		"1) em uma ou duas frases, o que o cliente pede; " +
		"2) os dados de cada anexo que importam para executar o serviço, um item de lista por documento; " +
		"quando o serviço ou a base de conhecimento disserem quais dados levantar, siga o que eles dizem; " +
		"senão, traga o que identifica cada documento (tipo, número, datas, quem emitiu, para quem, valores, períodos ou competências); " +
		"3) divergências e pendências: dados que não batem entre o e-mail e os anexos ou entre os anexos, " +
		"anexos ilegíveis, duplicados ou fora do esperado, e informações que o serviço exige e não vieram; " +
		"4) totais ou contagens, quando ajudarem a conferir o trabalho. " +
		"Não invente dados: o que não estiver legível, diga que não está. " +
		"Use Markdown simples (títulos, negrito e listas), sem tabelas."

	mergeSystem = "Você recebe a leitura dos anexos de um mesmo e-mail feita em partes. " +
		"Junte as partes em uma única nota, na mesma estrutura, sem repetir documentos, " +
		"somando totais e contagens e mantendo todas as divergências apontadas. " +
		"Use Markdown simples (títulos, negrito e listas), sem tabelas."
)

var (
	digestAllowance = allowance{60, 200 << 20}
)

type (
	excerpt struct {
		Title string `json:"titulo"`
		Text  string `json:"trecho"`
	}
	guidance struct {
		Description *string  `json:"descricao"`
		Required    []string `json:"informacoes_necessarias"`
		When        *string  `json:"instrucoes"`
		Name        string   `json:"nome"`
	}
	digestOrder struct {
		Conversation string   `json:"conversation_id"`
		Subject      string   `json:"subject,default"`
		Tickets      []string `json:"tickets,default"`
	}
)

func askDigest(ctx context.Context, conversation, subject string, opened []string) error {
	_, err := jobs.EnqueueNow(ctx, jobs.Job{Kind: digestJob, Payload: digestOrder{conversation, subject, opened}, MaxAttempts: digestAttempts})
	return err
}

func guidanceFor(ctx context.Context, opened []string) ([]guidance, error) {
	guides, seen := []guidance{}, map[string]bool{"": true}
	found, err := desk.LoadAll(ctx, tickets.Ticket, opened)
	if err != nil {
		return nil, err
	}
	for _, ticket := range found {
		id := desk.ID(ticket, "service_id")
		if seen[id] {
			continue
		}
		seen[id] = true
		service, err := desk.ServiceOf(ctx, id)
		if err != nil {
			return nil, err
		}
		if service != nil {
			guides = append(guides, guidance{service.Description, listOf(service.Required), service.Instructions, service.Name})
		}
	}
	return guides, nil
}

func knowledgeAbout(ctx context.Context, question string) []excerpt {
	found := []excerpt{}
	question = strings.TrimSpace(text.Cut(question, longestQuestion))
	if utf8.RuneCountInString(question) < shortestSearch {
		return found
	}
	most := uint32(knowledgeItems)
	answer, err := aiknowledge.Search.Call(ctx, aiknowledge.SearchInput{Query: question, Limit: &most})
	if err != nil {
		slog.DebugContext(ctx, "no knowledge base for the attachment reading", "error", err)
		return found
	}
	for _, item := range answer.Items {
		found = append(found, excerpt{item.Title, item.Excerpt})
	}
	return found
}

func (a *attachments) batches() [][]ai.Content {
	var batches [][]ai.Content
	total := int64(0)
	for index, content := range a.contents {
		last := len(batches) - 1
		if last < 0 || len(batches[last]) == batchFiles || total+a.sizes[index] > batchBytes {
			batches, total = append(batches, nil), 0
			last++
		}
		batches[last], total = append(batches[last], content), total+a.sizes[index]
	}
	return batches
}

func (a *attachments) unread() []string {
	return slices.DeleteFunc(listOf(a.names), func(name string) bool {
		return slices.ContainsFunc(a.contents, func(content ai.Content) bool { return content.Name != nil && *content.Name == name })
	})
}

type reading struct {
	gateway  ai.Gateway
	about    change.Ref
	context  map[string]any
	attached *attachments
}

func (r *reading) read(ctx context.Context, system, written string, files []ai.Content) (string, error) {
	outcome, err := r.gateway.Complete(ctx, ai.Options{Task: digestTask, Record: &r.about}, asking(system, written, files, digestTokens))
	if err != nil {
		return "", err
	}
	answer := strings.TrimSpace(outcome.Response.Text)
	if outcome.Response.Stop == ai.CutShort && answer != "" {
		answer += "\n\n" + cutNotice
	}
	return answer, nil
}

func (r *reading) whole(ctx context.Context) (string, error) {
	batches := r.attached.batches()
	readings := make([]string, len(batches))
	for index, files := range batches {
		r.context["parte"] = nil
		if len(batches) > 1 {
			r.context["parte"] = fmt.Sprintf("%d de %d", index+1, len(batches))
		}
		written, err := payload.Encode(r.context)
		if err != nil {
			return "", err
		}
		if readings[index], err = r.read(ctx, digestSystem, string(written), files); err != nil {
			return "", err
		}
	}
	if len(readings) == 1 {
		return readings[0], nil
	}
	for index, written := range readings {
		readings[index] = fmt.Sprintf("### Parte %d\n\n%s", index+1, written)
	}
	return r.read(ctx, mergeSystem, strings.Join(readings, "\n\n"), nil)
}

func digest(ctx context.Context, job jobs.Reserved) error {
	var order digestOrder
	if err := json.Unmarshal(job.Payload, &order); err != nil {
		return err
	}
	conversation, valid := clock.ParseID(order.Conversation)
	if !valid || len(order.Tickets) == 0 {
		return nil
	}
	ctx = desk.AsSystem(ctx)
	gateway := routed(ctx, digestTask)
	if gateway == nil {
		return nil
	}
	attached := attachmentsOf(ctx, conversation, digestAllowance, messaging.Conversations.LatestFiles)
	if len(attached.contents) == 0 {
		return nil
	}
	guides, err := guidanceFor(ctx, order.Tickets)
	if err != nil {
		return err
	}
	question := order.Subject
	for _, guide := range guides {
		question += " " + guide.Name
	}
	about := desk.Ref(order.Tickets[0])
	reading := &reading{gateway: gateway, about: about, attached: &attached, context: map[string]any{
		"assunto": order.Subject, "mensagem": text.Cut(FullText(ctx, conversation, ""), longestBody), "servicos": guides,
		"base_de_conhecimento": knowledgeAbout(agents.WorkingOn(ctx, about), question),
		"anexos_do_email":      listOf(attached.names), "anexos_nao_lidos": attached.unread(),
	}}
	answer, err := reading.whole(ctx)
	if err != nil || answer == "" {
		return err
	}
	return pin(ctx, order.Tickets, text.Cut(noteTitle+"\n\n"+answer, longestNote))
}

func pin(ctx context.Context, opened []string, body string) error {
	writer, err := notes.FindWriter(ctx)
	if err != nil {
		slog.DebugContext(ctx, "notes are not enabled; the attachment reading is dropped", "error", err)
		return nil
	}
	pinned := true
	for _, ticket := range opened {
		if _, err := writer.Create(ctx, notes.Note{Type: tickets.Ticket, ID: ticket, Body: body, Pinned: &pinned}); err != nil {
			return err
		}
	}
	return nil
}
