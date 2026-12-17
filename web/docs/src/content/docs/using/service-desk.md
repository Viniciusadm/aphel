---
title: Service desk
description: Tickets opened from WhatsApp, email and phone calls, reopening by the customer, first response and the notices sent to the requester.
sidebar:
  order: 9
---

The `service_desk` blueprint organizes requests from customers and between teams as **tickets** (`tickets` module): each ticket has a requester, a service, a responsible team, a stage and SLA deadlines. This page covers how tickets arrive through the customer channels.

## Availability

| Area | Module | Recommended in blueprints |
| --- | --- | --- |
| Tickets | `tickets` | Service desk |
| Customer conversations | `messaging` | Service desk |
| Call logging | `telephony` | Service desk |
| Notices to the requester | `automations` | Service desk |

## Tickets from messages

When a message arrives by WhatsApp, email or another channel of the shared inbox, the conversation is checked against its linked tickets:

- If the conversation is linked to an open ticket, the message simply joins it.
- If its latest ticket was resolved less than **Days to reopen by the customer** ago (7 by default), that ticket goes back to an open stage.
- An email whose subject carries a ticket number such as `#123` joins that ticket, reopening it when it was resolved.
- Otherwise the message goes through the triage below. A ticket is opened with the first line of the message as subject, the message as description, the contact as requester and the channel (WhatsApp, email, web or other), and the conversation is linked to it.

### Customer and internal tickets

Every ticket has a kind (`kind`): **De cliente** (`request`, the default) or **Interno** (`internal`). An internal ticket is the team's own work: it has no company and no requester (`ticket_internal_without_company` when one is given), nobody gets a reply, and **Enviado por** (`sender`) shows who wrote, as text. Sub-tickets take the kind of their parent.

- **Novo chamado** starts with **De um cliente** or **Interno**, and the list has the shortcuts **Todos**, **De clientes** and **Internos**.
- **Ações › Marcar como interno** removes the company and the requester; **É de um cliente** asks for them.
- Each service says who it is for (**Para quem é**: customers, internal or both). Forms and the AI only offer the services that match the ticket. When every internal service has the same team, internal tickets with no service go to it.
- SLA policies can tell them apart with the `kind` field.

### Triage of received messages

A new message that does not belong to a ticket first becomes a received message (`tickets.inbound`) and is classified as a request, internal, a notice about a customer, spam, an offer or advertising, or unrelated:

1. Sender rules decide first: an allowed address, phone number or domain (`@example.com`) is always a request. A blocked one never reaches triage: its messages are stored but stay out of the inbox, start no bot, ticket, notification or AI call, and its earlier conversations disappear from the inbox too (they still show on linked records).
2. Bulk email (with `List-Unsubscribe` or `Precedence: bulk`) and automatic senders go to the AI like the rest, because invoices, subscription changes and security alerts arrive that way too. When the AI is not sure, bulk email is set aside as an offer and an automatic sender opens a ticket: a notice when the message names a customer, internal otherwise; without AI both are set aside as offers. The automatic senders are the **Remetentes automáticos** setting of the `tickets` module, one address start per line (`noreply`, `nao.responda` and similar by default), editable in the module settings.
3. The AI classifies the rest with the **Category** rule of **Received messages**, editable in the AI rules like any other field rule. It runs under its own AI task, **Triagem das mensagens recebidas**, so a cheap model can be routed to it in Settings › AI while the other field rules keep their model. Without AI, or when the AI is unsure or does not answer within ten minutes, the message counts as a request, so a known contact never loses a ticket. The exception is a reply to an e-mail the system has never seen (for example, a customer answering a message sent from another mailbox, often just to say thanks): when the AI is not sure about it, it waits in **Mensagens separadas** with the reason **Resposta a e-mail que o sistema não conhece**, and **É chamado** turns it into a ticket.

A message nobody expects an answer to opens a ticket right away, marked **Aviso, sem resposta** (`no_reply`), in one of two kinds:

- **Internal**: about the company itself, such as a supplier invoice, a subscription about to change, an account alert or its certificate expiring. It opens an internal ticket (see below).
- **Notice about a customer**: such as a filing of that customer that was approved. The ticket is linked to the company found by the document number or the full name written in the message; when none is found, the ticket asks for it.

While **Aviso, sem resposta** is on, automations and AI agents cannot write in the conversation the message came from (`reply_not_expected`), no agent works on the ticket alone, and the first-response SLA clock does not start; the resolution clock does. A person can still write. On a customer ticket, turning the field off returns it to normal.

A request from a known contact opens the ticket right away. Nothing creates companies or contacts: a request from an unknown sender waits in **Revisão da IA** in the main menu, in two tabs:

- **Mensagens separadas** (spam, offers and unrelated): **É chamado** turns the message into a request and **É interno** or **É aviso de um cliente** opens a ticket with no reply; the last two are also in the other tab.
- **Pedidos sem contato**: **Identificar com a IA** finds out who wrote and from which company (see below), or pick the contact who wrote, or add one, and the ticket opens. Adding a contact elsewhere with the sender's email or phone number also opens the waiting tickets.

Each item shows the start of the message; **Ver tudo** opens the whole text, the names of the attached files and whatever the sender wrote afterwards in the same conversation, with the quoted history behind **Mostrar histórico**. Reading it needs only `tickets.triage`, not access to the inbox. Both tabs can block the sender or its domain and dismiss the message; **Remetentes bloqueados e liberados** at the top of each tab lists the sender rules. The old address `/tickets/triage` opens **Mensagens separadas**. Each correction is saved as an approved example the AI learns from. The page needs the `tickets.triage` permission. The **Separar as mensagens antes de abrir chamado** setting, in **Integrações › Inteligência artificial › Entrada** (also in the `tickets` module settings), turns the triage off, and the messages then open tickets directly.

Email attachments (up to 50 per message) are stored with the message and show in the ticket's conversation; the description lists their names. When a triaged message brings PDFs or images, the AI reads them under the **Leitura dos anexos dos chamados** AI task and pins a **Leitura dos anexos (IA)** note on each ticket opened from it: what the customer asks, the data of each document, mismatches between the email and the files, and missing information. It follows the service's required information and AI instructions and the knowledge base articles that match the subject, so what to extract from each kind of document is set there, not in code. Up to 60 files (10 MB each) are read, in batches of 20. Without the AI task routed, or without the `notes` module, no note is written.

The inbox shows which mailbox received each conversation, in the list and at the top of the conversation, and has a mailbox filter above the list. On computer screens the list can be resized or hidden, the menu shrinks below 1440 px, and the details open on demand below 1600 px. `Alt+↓` and `Alt+↑` go to the next and the previous conversation, and **Abrir em tela cheia** opens a formatted email on the whole window. **Revisão da IA** shows the receiving mailbox too, and its windows can be dragged by the bar at the top (or with the arrow keys) to read what is behind them.

Emails with a layout (invoices, alerts, newsletters) show in the inbox as they were sent, in an isolated frame without scripts and with external images blocked until someone clicks **Mostrar imagens**; **Ver só o texto** switches to plain text. Emails people write show as text, with **Ver e-mail formatado** when there is a formatted version. The text version, also used in tickets and by the AI, has no style code, hidden characters or repeated blank lines. To fix messages stored before this existed, run `aphel messaging reread` (see [CLI](/_aphel/docs/admin/cli/)).

The **Create contact for unknown sender** setting of the `messaging` module is off by default, so conversations from unknown senders stay unlinked until someone links them.

Email auto-replies and bounces never open or reopen tickets. An automatic email that answers nothing (`Auto-Submitted: auto-generated` without `In-Reply-To`) is a normal message and goes through triage. The **Open tickets for received messages** setting of the `tickets` module turns this off. Automations can react with the triggers **Ticket resolved**, **Ticket canceled** and **Ticket reopened**.

The **Conversations** section of the ticket lists its conversations, and the agent replies from the inbox. The first reply a person sends in a linked conversation fills **First response** and stops the first-response SLA clock; notices sent by automations don't count.

## Ticket assignee

Tickets that arrive without an assignee get one from a distribution rule (see [Lead distribution](/_aphel/docs/using/leads/#lead-distribution)). Choose the rule in the **Responsável pelos chamados** card of the `tickets` module settings (**Integrações › Inteligência artificial › Entrada**). It needs the `assignment` module and the `assignment.manage` permission.

- The rule runs for every ticket created without an assignee: from messages, triage (also when someone converts a message by hand), phone calls, the customer portal, AI agents and the **New ticket** form left without an assignee. Whoever creates or converts the ticket is recorded in **Created by** and does not become the assignee.
- When a ticket moves to another team, the rule runs again. The current assignee stays when they can still receive tickets under the rule (for example, a member of the new team); otherwise someone else is chosen. Changing the team and the assignee in the same edit keeps the assignee you chose.
- Resolved and closed tickets are not distributed.
- Without a rule, or when the rule finds nobody, the ticket stays unassigned in its team's queue.

The usual rule distributes by team: record type **Tickets**, routing by **Responsible team**, and **Distribute among the members of the record's team** when no route matches, with no routes. Each ticket then goes to someone on its own team, and people who join or leave a team start or stop receiving tickets without changing the rule. With **Least loaded**, the count is of the tickets each person has that are not resolved or closed, and a tie goes to whoever waited longest.

## Service tasks

Each service in **Serviços** can list **Tarefas do serviço**, one per line. When a ticket gets the service, on creation or when the AI classifies it, those tasks are created linked to the ticket, without an owner (they stay with the team) or with the ticket owner when it has one. Later, when the ticket gets an owner, the tasks without an owner follow it.

- `(2 dias)` at the end of the line sets the due date relative to the moment the task is created (`dia`, `dias`, `d`, `day`, `days`).
- `[IA]` at the start of the line marks a task the AI agent may complete itself, such as checking the information received.
- If the service of the ticket changes, the open tasks of the previous service are canceled and those of the new one are created. A task is never created twice for the same ticket and service.
- When the ticket is canceled, its open service tasks are canceled too, and none are created while it stays canceled.

Example: `[IA] Conferir empresa, guia e competência`, `Emitir a guia (1 dia)`, `Enviar a guia ao cliente (1 dia)`.

## Teaching the AI a new request

When the AI cannot pick a service for a ticket, the ticket's AI tab shows **A IA não sabe que pedido é este** with the **Ensinar a IA** button. When the ticket already has a service but the AI's last pick for it is only a suggestion or found nothing, the tab shows **A IA não tem certeza do serviço deste pedido** with the same button, and the AI judges the request without trusting the current service. When the agent gave the ticket back to the team because something was missing (for example, office hours that are not written anywhere), the tab shows **A IA não soube responder este pedido**: the AI keeps the service when it fits, asks only for the missing facts and proposes the article with them. The same button appears on uncertain service values in **Revisão da IA**. Anyone who can edit tickets can use it.

The AI reads the ticket and asks a few short questions, one at a time, with suggested answers: what the request is, which team handles it, what to ask the customer, the steps and their deadlines, what the customer should be told and, last, whether the AI may handle it alone (autonomous, with a person approving each message) or only help the team (assisted). **Já pode criar** ends the questions early. It then shows what it will create:

- a new service with name, description, team, priority, mode, information to ask, service tasks and AI instructions; or, when an existing service already covers the request, a sentence added to that service's AI instructions;
- a published knowledge base article with what the team and the AI should know, when the knowledge base is enabled.

Typing a change asks for a new proposal. Nothing is saved until **Criar e usar neste chamado**; the service and the article are saved on behalf of the person even without permission to manage services or publish articles, and the ticket takes the service, which creates its tasks and sets its team. When an autonomous agent had worked on the ticket, it picks the request back up about a minute later, searches the knowledge base again and answers the customer when it now has what it needs. The conversation uses the AI task **Ensinar a IA um pedido novo**, on the strong level.

## Which company a request is about

A contact can speak for several companies: the main one, and the others in the **Empresas** tab of the contact. The ticket goes to the company of the **request**, found in this order:

1. a CNPJ, then a company name, written in the subject; then in the text and the names of the attachments. Earlier messages quoted below the reply do not count. The name matches without "LTDA", "ME" and similar endings and without accents, but it must be complete; the first word is enough only among the contact's own companies, when no other of them starts with it;
2. the company of the last ticket opened from the same conversation;
3. the contact's only company.

The name of the sender, or of a person on file who only signs the message, does not count when the contact has companies. In **Integrações › Inteligência artificial › Entrada**, **Empresa do próprio escritório** is your own company's record, whose name never decides the customer, and **E-mails do próprio escritório** are the addresses your team writes from: what they send opens a ticket for the company named, without a requester.

When doubt remains, the ticket opens **without a company** and asks **De qual empresa é este chamado?**, with the possible ones to choose in one click. No agent handles it alone before that. When one email asks for several companies, it becomes one ticket per company, and per service.

A company named in the message that is not one of the contact's still gets the ticket, with the notice **Quem pediu não está ligado a esta empresa**. Until someone selects **Ligar o contato a ela**, no autonomous agent answers or sends anything about that company, so naming a company is not enough to receive its data. The link is kept for the next requests, and the agent of the service starts.

## Identifying the contact and company

A request from an unknown sender, in **Pedidos sem contato**, has the **Identificar com a IA** button; a ticket without a company shows **De qual empresa é este chamado?** (or **Não sabemos quem pediu este chamado** when it has no requester) at the top, with the same button. The first needs the `tickets.triage` permission, the second `tickets.update`.

The AI reads the message, its signature and the sender, and looks for contacts and companies already on file with the same email or phone, a company whose domain is the sender's email domain (webmail such as gmail.com is ignored), a CNPJ written in the message, or the names the person mentions. When the message or the person names a company, a CNPJ or a domain that is not among them, the AI asks for that name to be searched and answers with what was found, before saying a company is not on file. It asks at most three short questions, with suggested answers, and proposes one contact and the company of the request: existing ones, new ones, or no company for a private person. When the same person speaks for other companies on file, they are listed under **Também fala por**. A contact keeps the companies they already have.

Typing a change asks for a new proposal. Nothing is saved until the confirmation: the new company and contact are saved on behalf of the person even without permission to create them, the contact is linked to the proposed companies (the main company is never replaced), and then the received message opens its ticket, or the ticket takes the requester and the company. Later messages from that address arrive linked to the contact. The conversation uses the AI task **Identificar contato e empresa de um pedido**, on the strong level.

## Tickets from phone calls

**New, Incoming call** opens the ticket form with the channel already set to phone and only the fields needed while talking: requester, company, subject, description, service and priority. After saving, the ticket opens: use **Log activity** on it to record the call, so the conversation shows on the ticket timeline.

### Calls through an integrated phone system

When a phone provider is connected through a plugin (see [Telephony from a plugin](/_aphel/docs/plugins/telephony/)), inbound calls need no typing:

1. The call is logged on the timeline, and the caller is found by phone number among people and companies.
2. With **Abrir chamado para ligações recebidas** on (`tickets` module, on by default), a ticket is opened with channel phone, the caller as requester and the call linked to it.
3. When the recording arrives, it is transcribed (`telephony` settings **Transcrever gravações de ligações**, on by default, and **Guardar a gravação depois de transcrita**, off by default: the audio is deleted and only the text stays).
4. The transcript becomes the ticket description (when empty) and the subject (its first line, replacing "Ligação recebida"), and the AI fills service, priority, team and the other AI fields from it.

The copilot also sees the calls of the record with their transcripts (without phone numbers, emails or links). Module settings are changed in **Integrações › Módulos**.

## Notices to the requester

The blueprint installs two automations that write in the conversation the customer used:

| Automation | When |
| --- | --- |
| Notify ticket opened | A customer conversation is linked to a ticket that has no first response yet. The message carries the ticket number. |
| Notify ticket resolved | The ticket enters a done stage (trigger **Ticket resolved**). |

They are installed as drafts: publish and activate them in Automations, where they can also be edited. Both use the **Send message** action. With Meta's official WhatsApp API, free text is only accepted within 24 hours of the customer's last message: set an approved template on the resolution notice so it is used outside that window.

## TV panel

The ticket widgets (queue, tickets by team, tickets needing attention and operations status) are safe for TVs. Build a board with them in **Boards** and pair the room's TV as described in [Boards and TVs](/_aphel/docs/using/dashboards-and-reports/#boards-and-tvs). Colors follow the SLA levels: at risk, critical and overdue.

## Initial configuration

When the `service_desk` blueprint is installed, its configuration package (see [Configuration packages](/_aphel/docs/admin/config-packages/)) sets up a working starting point:

| Area | What comes installed |
| --- | --- |
| Teams | Front desk, Technical support, Billing and Sales |
| Activities and calls | Activity types (call, meeting, email and others) and call outcomes (answered, voicemail, no answer, wrong number), needed to log calls |
| Business hours | One calendar in the `America/Sao_Paulo` time zone, used as the default |
| Ticket pipeline | The default pipeline of tickets |
| Services | General question, Complaint, Invoice copy, Billing and payment, Technical issue, Access and password, New order and plan change, Cancellation, each with its team and instructions for the AI |
| SLA | Three policies: urgent tickets (first response in 30 minutes, resolution in 4 hours), high priority (1 hour, 8 hours) and a standard policy for everything else (2 hours, 24 hours) |
| AI | Provider profiles for DeepSeek, OpenAI and Anthropic, switched off and without API keys, and the routing of each model level |
| AI agents | A ticket copilot and a virtual assistant for the bot |
| Bot | A WhatsApp bot with a menu |
| Knowledge base | Four starter articles, such as business hours and the cancellation policy |
| Dashboard | A board for the TV |
| Automations | The two requester notices described above |
| Approvals | A policy that asks an administrator to approve the actions of AI agents in autonomous mode; they decide in the ticket's **IA** tab or in **Aprovações** (see [AI in Aphel](/_aphel/docs/using/ai-overview/)) |

After installing, before opening the service desk to customers:

1. In **Integrações › Inteligência artificial**, add the API key of each provider you use, switch the profiles on and check the routing. Until then, nothing is filled or suggested by the AI.
2. Connect the WhatsApp channel of the shared inbox. The bot serves every channel until you choose its channels.
3. Review the teams and their members, the services, the business hours (holidays included) and the SLA targets, and adjust them to how your company works.
4. Read the starter articles and the instructions of the AI agents and the bot, and rewrite them in your own terms.
5. Publish and activate the requester notices in Automations.
