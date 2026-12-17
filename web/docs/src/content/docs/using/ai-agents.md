---
title: AI copilot and agents
description: The copilot on records (summary, suggested reply, missing information, next steps), the "Resposta do copiloto" button in conversations, and how administrators set up AI agents and their tools.
sidebar:
  order: 9.3
---

The `ai` module puts a **Copiloto** on records, for example on tickets. It reads the record and what the other modules show about it (notes, tasks, conversations, SLA, dependencies), searches the [knowledge base](/_aphel/docs/using/knowledge-base/) and suggests what to do. It only suggests: nothing is saved or sent without you. For how the copilot fits with AI fields, approvals and the knowledge base, see [AI in Aphel](/_aphel/docs/using/ai-overview/).

Behind the copilot is an **agent**: a set of instructions, a model and the tools it may use, configured by an administrator for a record type.

## Availability

| Action | Permission |
| --- | --- |
| Use the copilot on records and **Resposta do copiloto** in conversations | `ai_agents.use` |
| **Integrações › Inteligência artificial › Agentes** | `ai_agents.manage` |

The copilot needs a model for the task **Copiloto nos registros** in **Integrações › Inteligência artificial › Conexão**; bot agents use the task **Conversa com clientes**.

## The copilot on a record

Open the record's **IA** tab. **Por que a IA está (ou não está) agindo aqui** lists what decides it on this record: the service and its mode (on tickets), the agent that applies, the models of the copilot and autonomous tasks and, for an agent that asks for approval, whether someone approves. It opens by itself when something is missing. In the agent dialog, on tickets, **Quando este agente age em chamados** lists the autonomous and assisted services. It gathers everything the AI did on the record: the actions of the agent waiting for approval (when there are any), the copilot, and the fields the AI filled (see [AI fields](/_aphel/docs/using/ai-fields/)). In the copilot block, select **Analisar**. After a few seconds it shows:

| Part | What it is |
| --- | --- |
| Resumo | What the record is about and where it stands. |
| Sugestão de resposta | A reply to the requester, ready to adjust. **Copiar** copies it. When no reply is needed, it says so. |
| O que falta | Information the service requires that is still missing, sometimes with the question to ask the requester. |
| Próximos passos | What to do next, in order. |

The line under the title shows when the analysis ran and which agent made it. The analysis stays on the record: the next person who opens it sees the same result. Select **Analisar de novo** after the record changes, for example when the requester answers.

When more than one agent applies to the record, the first in order is used; choose another one in **Agente** before analyzing.

**Como o copiloto chegou aqui** opens the steps of the analysis: each model call and each tool it used (for example a search in the knowledge base), marked **feito**, **falhou** or **não permitida**. Use it when a suggestion looks wrong, to see what the copilot read.

The copilot respects your access: it only reads what you can read, and its tools only look things up.

### When the copilot is not available

When no active agent applies to the record (its type or its conditions), the **IA** tab shows the general AI assistant (summary and next actions) instead of the copilot. Other cases show a message:

| Message | What to do |
| --- | --- |
| **Atendimento sem IA** | The ticket's service is in **Manual** mode. An administrator changes the service's **Modo de execução** to **Assistido pela IA** in the service catalog. |
| **Copiloto sem modelo de IA** | An administrator picks a model for **Copiloto nos registros** in **Integrações › Inteligência artificial › Conexão**. |

## "Resposta do copiloto" in the conversation

When you reply in a conversation linked to a record that has a copilot analysis with a suggested reply, the reply box shows **Resposta do copiloto**. Hover it to see which agent made the suggestion and when.

Selecting it puts the suggestion in the reply box; if you already typed something, the suggestion is added below. Review and edit before sending: the message only goes out when you send it.

The button uses the latest analysis. If the conversation moved on since then, run **Analisar de novo** on the record first.

## Set up agents

Open **Integrações › Inteligência artificial › Agentes**. Each agent helps with one record type. Select **Novo agente** and fill in:

| Field | What it does |
| --- | --- |
| Nome | Shown to people in the copilot and in the bot settings. Must be unique. |
| Ajuda em | The record type, for example Chamados. |
| Instruções | How the agent behaves: tone, what never to promise, where to look. The **Instruções para a IA** of each service are added on top for tickets of that service. |
| Modelo | **Rápido**, **Forte** or **Contexto longo**. The actual model for each level is chosen in **Integrações › Inteligência artificial › Conexão**. |
| Ordem | When more than one agent applies, the lowest goes first. |
| Ligado | Off agents are not offered anywhere. |
| Ferramentas que pode usar | The tools the agent may call. See below. |
| Quando se aplica | A condition on the record, for example only tickets of a given team. Empty applies to every record of the type. |
| Modo autônomo | How the agent works alone on records whose service is in **IA autônoma**: **Pedir aprovação antes de cada ação que muda dados** (on by default), **Máximo de rodadas** (1 to 20, default 6) and **Concluído quando** (conditions the record must meet to count as resolved). See [Autonomous mode](#autonomous-mode). |

Select **Salvar**. If someone else changed the agent while you were editing, close the dialog and open it again.

**Excluir** removes an agent. The analyses it already made stay in the records' history.

### Tools

Tools are operations the modules make available to the AI, such as **Busca na base de conhecimento**. Tick only what the agent needs.

- In the copilot the agent only looks things up, even if a tool could change data.
- Tools marked **na conversa com o cliente (bot)** work when the agent talks with a customer through a [bot](/_aphel/docs/using/bots/), always limited to that customer: looking up their tickets, opening a ticket for them.
- Tools marked **altera dados (modo autônomo)** change data or call other systems; only the autonomous mode uses them.
- Plugins can offer their own operations as tools (for example the customer's ERP); they appear here once the plugin is installed. See `provides.operations[].ai` in the [plugin manifest](/_aphel/docs/plugins/manifest/).

On tickets, the autonomous agent also has:

- **Tarefas do chamado**: the tasks the service created on the ticket, with the ones the AI may complete, and the stages the ticket can move to.
- **Concluir tarefa do chamado**: completes a task of the ticket; the agent may only complete tasks marked `[IA]` in the service.
- **Alterar o chamado**: stage (by name), priority, owner and team.
- **Responder o cliente na conversa do registro**: replies in the latest conversation linked to the ticket, through the same channel (email or WhatsApp).
- **Criar nota no registro** and **Criar tarefa**.

These tools only act on the ticket the agent is handling. The agent also reads the last ten messages of the conversation linked to the ticket (when the AI may receive personal data), not only the excerpt saved in the description.

Every tool call is recorded with the agent as the author, the model used and the link to the analysis, and shows in the audit log.

## Execution mode per service

On tickets, the service decides whether the AI helps:

| Modo de execução | Effect |
| --- | --- |
| Manual | No copilot on tickets of this service. |
| Assistido pela IA | The copilot suggests; people decide and act. |
| IA autônoma | The first agent that applies works on the ticket alone (see below). People can still ask the copilot for an analysis. |

## Autonomous mode

When a ticket is created, or later classified into a service in **IA autônoma**, the first agent that applies to it starts working about 30 seconds later. It runs again by itself only when something it was waiting for arrives: the requester's answer, or a document (see below):

1. It reads the ticket and uses its tools: first looks things up, then acts (sends the second copy, opens a request in the ERP).
2. **Pedir aprovação** decides which actions wait for a person: **Só antes de mandar mensagem ao cliente** holds only tools that leave the system (such as **Responder o cliente na conversa do registro**), **Antes de cada ação que muda dados** holds every tool that changes data or calls another system, and **Nunca** lets the agent act alone. A held action opens an approval request with the action and its input. The run shows **aguardando aprovação**. Approvers decide in the ticket's **IA** tab, in **Ações do agente que pedem aprovação** at the top, or in **Aprovações** with the filter **Tipo › Ação de agente de IA**; right below **Pedir aprovação**, **Quem aprova as ações do agente** picks the approver (a user, a role or the manager of the owner's team) and keeps the approval policy for the moment **Ação de agente de IA** on that record type, shared by every agent on it. When the record type already has other policies for that moment, or the policy has several steps, the field only links to **Aprovações**, where they are edited. Without an approver, or with the approvals module off, the agent does not do the held action: the step shows **não permitida** and the run ends handed off to the team. When someone rejects an action, the agent reads the reason, fixes the action and brings a new version to approve; with **Não tentar de novo** it stops on that record and the reason becomes a note for the team.
3. When the request is approved the action runs and the agent continues; when it is rejected or cancelled the agent is told so and does not try another way.
4. It stops when it has nothing more to do or reaches **Máximo de rodadas**, and writes a summary and a note for the team.

On tickets, the agent does not work alone while the requester is not linked to the ticket's company, or while the requester has several companies and nobody chose one; see [Which company a request is about](/_aphel/docs/using/service-desk/#which-company-a-request-is-about).

The result is **resolvido** when the ticket meets **Concluído quando** (or, without conditions, when the agent says the request was fully handled); otherwise it is **com a equipe**: the ticket stays with its team, and the note says what is left. The **IA** tab of the ticket shows the result and every step, including the approvals. The top of the ticket shows where the agent is: **O agente vai analisar em instantes** (a new ticket in autonomous mode, before the run starts), **Agente analisando…**, **Resposta aguardando aprovação** (with **Aprovar aqui**, which opens the pending actions in the **IA** tab), **Agente atendeu**, **Agente perguntou e aguarda a resposta**, **Agente passou para a equipe** or **O agente não terminou**, with the summary or the error; it refreshes by itself while the agent works. Each finished run publishes `ai_agents.run_finished` with `mode` and `outcome` (`resolved`, `waiting_reply` or `handoff`), which automations can use, for example to notify the team on a handoff.

When the agent asked the requester for something it needs, the result is **aguardando o solicitante**. Their next message in the ticket's conversation makes the agent continue about a minute later, reading the whole conversation again. If a person of the team sends a message in the conversation first, the agent stops waiting and the ticket stays with the team. After 10 runs on the same ticket it no longer continues by itself.

When a tool answers that a document is pending (for example the SERPRO plugin's `fiscal_documents.request` for a fiscal situation report, which is ready minutes later) and the run ends with the team, the agent waits for that document. When it reaches the company's document library, the agent runs again on the same ticket and continues the request, for example sending the report to the client. The new run starts from the ticket's current state. While another run of the agent on the ticket is still working or waiting for approval, it tries again every 5 minutes for up to a day. When the document does not arrive within 24 hours, the agent runs once more only to leave a note for the team saying it did not arrive.

The agent acts as itself (author **agente de IA** in the history and audit log), with the tools ticked on it. Assign the task **Agentes no modo autônomo** to a model in **Integrações › Inteligência artificial › Conexão** (it uses the **Forte** level by default).
