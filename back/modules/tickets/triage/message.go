package triage

import (
	"cmp"
	"context"
	"log/slog"
	"path"
	"slices"
	"strings"

	"aphel/contracts/ai"
	"aphel/contracts/messaging"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/record"
)

const (
	transcriptLines = 10
	largestFile     = 10 << 20
)

var readableEndings = map[string]string{
	"pdf": "application/pdf", "png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "webp": "image/webp", "gif": "image/gif",
}

type allowance struct {
	files int
	bytes int64
}

var splitAllowance = allowance{5, 18 << 20}

type attachments struct {
	names    []string
	contents []ai.Content
	sizes    []int64
}

type message struct {
	conversation string
	subject      string
	body         string
	channel      string
	attached     attachments
}

func messageOf(ctx context.Context, item record.Values) *message {
	conversation := desk.ID(item, "conversation_id")
	return &message{
		conversation: conversation, subject: desk.Text(item, "subject"), channel: cmp.Or(desk.Text(item, "channel"), desk.OtherOrigin),
		body: FullText(ctx, conversation, desk.Text(item, "excerpt")), attached: attachmentsOf(ctx, conversation, splitAllowance, messaging.Conversations.InboundFiles),
	}
}

func (m *message) withFiles() string {
	if len(m.attached.names) == 0 {
		return m.body
	}
	return strings.TrimSpace(m.body + "\n\nAnexos: " + strings.Join(m.attached.names, ", "))
}

func (m *message) digest(ctx context.Context, opened ...string) error {
	if m.conversation == "" || len(m.attached.names) == 0 || len(opened) == 0 {
		return nil
	}
	return askDigest(ctx, m.conversation, m.subject, opened)
}

func conversations(ctx context.Context) messaging.Conversations {
	known, _, err := module.Provider[messaging.Conversations](ctx)
	if err != nil {
		slog.WarnContext(ctx, "conversations unavailable", "error", err)
	}
	return known
}

func FullText(ctx context.Context, conversation, otherwise string) string {
	known := conversations(ctx)
	if known == nil || conversation == "" {
		return otherwise
	}
	lines, err := known.Transcript(ctx, conversation, transcriptLines)
	if err != nil {
		return otherwise
	}
	for _, line := range slices.Backward(lines) {
		if line.Inbound && strings.TrimSpace(line.Body) != "" {
			return line.Body
		}
	}
	return otherwise
}

func readableType(written, name string) string {
	kind, _, _ := strings.Cut(written, ";")
	if kind = strings.ToLower(strings.TrimSpace(kind)); slices.Contains(ai.FileTypes, kind) {
		return kind
	}
	return readableEndings[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))]
}

type listing func(known messaging.Conversations, ctx context.Context, id string) ([]messaging.ConversationFile, error)

func attachmentsOf(ctx context.Context, conversation string, most allowance, list listing) attachments {
	var attached attachments
	known := conversations(ctx)
	if known == nil || conversation == "" {
		return attached
	}
	found, err := list(known, ctx, conversation)
	if err != nil {
		slog.WarnContext(ctx, "could not list the message attachments", "error", err)
		return attached
	}
	total := int64(0)
	for _, file := range found {
		name := file.Name
		if strings.TrimSpace(name) == "" {
			name = "anexo"
		}
		attached.names = append(attached.names, name)
		size := int64(0)
		if file.Size != nil {
			size = *file.Size
		}
		kind := readableType(file.MimeType, name)
		if kind == "" || len(attached.contents) == most.files || size > largestFile || total+size > most.bytes {
			continue
		}
		content, err := readFile(ctx, file.FileID)
		if err != nil {
			slog.WarnContext(ctx, "could not read an attachment", "error", err, "file_id", file.FileID)
			continue
		}
		if size = int64(len(content)); size <= largestFile {
			total += size
			attached.contents, attached.sizes = append(attached.contents, ai.FileContent(kind, &name, content)), append(attached.sizes, size)
		}
	}
	return attached
}

func readFile(ctx context.Context, id string) ([]byte, error) {
	file, err := files.Find(ctx, id)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, fault.New(fault.Validation, "", "the attached file does not exist")
	}
	return file.Read(ctx)
}
