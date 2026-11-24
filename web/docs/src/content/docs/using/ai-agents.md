---
title: AI copilot and agents
description: The copilot on records (summary, suggested reply, missing information, next steps), the "Resposta do copiloto" button in conversations, and how administrators set up AI agents and their tools.
sidebar:
  order: 9.3
---

The `ai_agents` module puts a **Copiloto** on records, for example on tickets. It reads the record and what the other modules show about it (notes, tasks, conversations, SLA, dependencies), searches the [knowledge base](/_aphel/docs/using/knowledge-base/) and suggests what to do. It only suggests: nothing is saved or sent without you.

Behind the copilot is an **agent**: a set of instructions, a model and the tools it may use, configured by an administrator for a record type.

## Availability

| Action | Permission |
| --- | --- |
| Use the copilot on records and **Resposta do copiloto** in conversations | `ai_agents.use` |
| **Integrações › Agentes de IA** | `ai_agents.manage` |

The copilot needs a model for the task **Copiloto nos registros** in **Integrações › Assistente de IA › Roteamento**; bot agents use the task **Conversa com clientes**.

## The copilot on a record

Open the record and find the **Copiloto** section. Select **Analisar**. After a few seconds it shows:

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

When no active agent applies to the record (its type or its conditions), the AI section shows the general AI assistant instead of the copilot. Other cases show a message:

| Message | What to do |
| --- | --- |
| **Atendimento sem IA** | The ticket's service is in **Manual** mode. An administrator changes the service's **Modo de execução** to **Assistido pela IA** in the service catalog. |
| **Copiloto sem modelo de IA** | An administrator picks a model for **Copiloto nos registros** in **Integrações › Assistente de IA › Roteamento**. |

## "Resposta do copiloto" in the conversation

When you reply in a conversation linked to a record that has a copilot analysis with a suggested reply, the reply box shows **Resposta do copiloto**. Hover it to see which agent made the suggestion and when.

Selecting it puts the suggestion in the reply box; if you already typed something, the suggestion is added below. Review and edit before sending: the message only goes out when you send it.

The button uses the latest analysis. If the conversation moved on since then, run **Analisar de novo** on the record first.

## Set up agents

Open **Integrações › Agentes de IA**. Each agent helps with one record type. Select **Novo agente** and fill in:

| Field | What it does |
| --- | --- |
| Nome | Shown to people in the copilot and in the bot settings. Must be unique. |
| Ajuda em | The record type, for example Chamados. |
| Instruções | How the agent behaves: tone, what never to promise, where to look. The **Instruções para a IA** of each service are added on top for tickets of that service. |
| Modelo | **Rápido**, **Forte** or **Contexto longo**. The actual model for each level is chosen in **Integrações › Assistente de IA › Roteamento**. |
| Ordem | When more than one agent applies, the lowest goes first. |
| Ligado | Off agents are not offered anywhere. |
| Ferramentas que pode usar | The tools the agent may call. See below. |
| Quando se aplica | A condition on the record, for example only tickets of a given team. Empty applies to every record of the type. |

Select **Salvar**. If someone else changed the agent while you were editing, close the dialog and open it again.

**Excluir** removes an agent. The analyses it already made stay in the records' history.

### Tools

Tools are operations the modules make available to the AI, such as **Busca na base de conhecimento**. Tick only what the agent needs.

- In the copilot the agent only looks things up, even if a tool could change data.
- Tools marked **na conversa com o cliente (bot)** work when the agent talks with a customer through a [bot](/_aphel/docs/using/bots/), always limited to that customer: looking up their tickets, opening a ticket for them.
- Tools marked **altera dados (modo autônomo)** are for the autonomous mode, which is not available yet.

Every tool call is recorded with the agent as the author, the model used and the link to the analysis, and shows in the audit log.

## Execution mode per service

On tickets, the service decides whether the AI helps:

| Modo de execução | Effect |
| --- | --- |
| Manual | No copilot on tickets of this service. |
| Assistido pela IA | The copilot suggests; people decide and act. |
| IA autônoma | Reserved for the future: the agent will act on its own. For now the copilot only suggests, as in **Assistido pela IA**. |
