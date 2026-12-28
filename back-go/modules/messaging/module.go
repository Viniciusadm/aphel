package messaging

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/messaging"
	"aphel/contracts/notifications"
	"aphel/contracts/timeline"
	"aphel/database"
	"aphel/files"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
	"aphel/record"
)

const (
	moduleKey = "messaging"

	settingCreateContacts = "create_unknown_contacts"
	settingActingUser     = "acting_user_email"
	settingTranscribe     = "transcribe_audio"
	settingKeepAudio      = "keep_audio_after_transcription"
)

var settings = []module.Setting{
	{
		Key: settingCreateContacts, Kind: module.Boolean, Default: false, Label: "Criar contato para remetente desconhecido",
		Help: "Quando ligado, mensagens de telefones ou e-mails sem contato criam o contato automaticamente; desligado, a conversa fica sem vínculo até alguém vincular",
	},
	{
		Key: settingActingUser, Kind: module.Email, Label: "Usuário de execução",
		Help: "E-mail do usuário em nome de quem os webhooks e a leitura de e-mails buscam e criam contatos e registram mensagens, quando o canal não define um. Vazio: quem criou o canal",
	},
	{
		Key: settingTranscribe, Kind: module.Boolean, Default: true, Label: "Transcrever áudios recebidos",
		Help: "Usa a camada de IA (tarefa de transcrição) para transformar áudios dos clientes em texto",
	},
	{
		Key: settingKeepAudio, Kind: module.Boolean, Default: false, Label: "Guardar o áudio depois de transcrito",
		Help: "Desligado, o arquivo de áudio é apagado assim que a transcrição dá certo; fica só o texto",
	},
}

var purged = &record.Hooks{Priority: module.UsualPriority, Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
	return forgetRecord(ctx, tx, subject)
}}

var timelineConversations = &timeline.EventExtension{Restrict: func(ctx context.Context, s *database.Statement, request *timeline.Request) error {
	scope, err := access.From(ctx)
	if err != nil || !scope.Has(canView) {
		return err
	}
	allowed, err := reachOf(scope, canView)
	if err != nil || allowed.everything {
		return err
	}
	owned, err := messaging.OwnsConversations(ctx, request.Subject.Type)
	if err == nil && !owned {
		onlyReachable(s, allowed)
	}
	return err
}}

type exportedCredentials struct {
	ChannelID string   `json:"channel_id"`
	Secrets   []string `json:"secrets"`
	Note      string   `json:"note"`
}

func exportCredentials(ctx context.Context) (any, error) {
	found, err := allChannels(ctx)
	exported := make([]exportedCredentials, len(found))
	for index, one := range found {
		exported[index] = exportedCredentials{one.id, append([]string{}, secretNames(one.compiled, false)...), "credentials are encrypted and never exported"}
	}
	return map[string]any{"credentials": exported}, err
}

var Module = module.Module{
	Key:         moduleKey,
	Name:        "Messaging channels",
	Description: "Shared inbox for WhatsApp Cloud API and email (IMAP/SMTP), with conversations on the contact timeline",
	Requires:    []string{"people"},
	After:       []string{"deals", "tasks", "notifications"},
	Routes:      routes,
	Settings:    settings,
	Permissions: []access.Definition{{Permission: canView, RecordScoped: true}, {Permission: canReply, RecordScoped: true}, {Permission: canManage}},
	Jobs: map[string]jobs.Handler{
		pollKind: queuePolls, pollChannelKind: pollChannel, rereadKind: reread, mediaKind: fetchMedia, inboundKind: receive, sendKind: deliver,
	},
	Schedules: []jobs.Schedule{{Kind: pollKind, Cron: "0 */2 * * * *"}},
	Extensions: append([]any{
		messaging.Conversations(conversations{}), messaging.RecordReplies(conversations{}), messaging.ConversationLinks(links{}), contextSource, noticeSource, noticeTexts,
		noticeKind(noticeMessage), noticeKind(noticeAssigned), noticeKind(noticeTransferred), notifications.Messenger(staffNotices{}), privacySource,
		record.TeamReach(reachByMailbox), timelineConversations, files.Reference{Table: "messaging_attachments", Column: "file_id"}, mail.RecipientPolicy(recipientPolicy{}), purged,
		rereadCommand, sendMessage, sendToPhone, messageTriggers[0], messageTriggers[1], messageTriggers[2],
	}, operations...),
	Tables:    []string{"messaging_ingest_locks", "messaging_message_html", "communication_opt_outs", "messaging_channel_teams", "messaging_transfers"},
	Lifecycle: module.Lifecycle{Export: exportCredentials, Purge: forgetCredentials},
	Migrations: []module.Migration{
		{Version: 1, Description: "create messaging channels, conversations and messages", File: "0001_messaging.sql"},
		{Version: 2, Description: "create communication opt outs", File: "2830_create_communication_opt_outs.sql"},
		{Version: 3, Description: "conversation links, attachments and structured content", File: "0003_links_attachments_content.sql"},
		{Version: 4, Description: "automatic handler of a conversation", File: "0004_conversation_handler.sql"},
		{Version: 5, Description: "per channel lock for inbound messages", File: "0005_ingest_locks.sql"},
		{Version: 6, Description: "service that sent a message", File: "0006_message_service.sql"},
		{Version: 7, Description: "formatted version of received messages", File: "0007_message_html.sql"},
		{Version: 8, Description: "teams of each channel and transfers between channels", File: "0008_channel_teams.sql"},
	},
}
