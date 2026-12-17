---
title: AI in Aphel
description: How AI fields, the copilot and agents, approvals and the knowledge base fit together on tickets and other records, and where each one shows up.
sidebar:
  order: 9.05
---

The AI in Aphel is four parts with different jobs. Each record gathers what they did in a single **IA** tab, and everything that needs a person waits in one queue, **Revisão da IA**.

| Part | What it does | Where it shows up | What people do |
| --- | --- | --- | --- |
| [What the AI knows](/_aphel/docs/using/ai-knowledge/) | Gathers the rules, procedures, services and examples behind every AI decision | **O que a IA sabe** in the main menu; **Ensinar a IA** and **O que a IA usou aqui** on records | Teach, test, correct and undo |
| [AI fields](/_aphel/docs/using/ai-fields/) | Classifies and fills fields (service, priority, team, requester) from the text of the record | **Campos preenchidos pela IA** block in the record's **IA** tab; **Revisão da IA** in the main menu | Accept or dismiss uncertain values; approve corrections that become examples |
| [Copilot and agents](/_aphel/docs/using/ai-agents/) | Reads the record and suggests a reply, what is missing and next steps; in autonomous mode, handles the ticket alone | Copilot block in the **IA** tab; agent status at the top of the record; **Resposta do copiloto** in conversations | Ask for an analysis, use or edit the suggestion |
| Approval of agent actions | In autonomous mode, holds the actions that change data or talk to the customer until someone approves them | **Ações do agente que pedem aprovação** at the top of the **IA** tab; **Revisão da IA › Ações do agente** | Approve or reject each action |
| [Knowledge base](/_aphel/docs/using/knowledge-base/) | Published articles the copilot, agents and bots look up | **Base de conhecimento** in the main menu | Write, publish and keep articles current |

## On a ticket

1. A message arrives and the triage decides whether it is a request (see [Service desk](/_aphel/docs/using/service-desk/)).
2. The ticket is created and the **AI fields** fill service, priority and team. Values below the minimum confidence wait in **Revisão da IA › Valores incertos**.
3. The service's **Modo de execução** decides what the copilot does: nothing (**Manual**), suggestions (**Assistido pela IA**) or the whole service (**IA autônoma**).
4. While it works, the agent searches the **knowledge base** for the procedure.
5. The **IA** tab of the ticket opens with **Por que a IA está (ou não está) agindo aqui**: the service, its mode, the agent that applies, whether the copilot and autonomous tasks have a model, and whether someone approves the agent's actions. Each missing piece links to where it is fixed.
6. In autonomous mode, an action that needs approval shows **Resposta aguardando aprovação** at the top of the ticket. **Aprovar aqui** opens the action in the **IA** tab, where an approver decides without leaving the ticket.

## One queue for people

**Revisão da IA**, in the main menu, gathers everything the AI leaves for a person. Each module adds its tabs:

| Tab | What it holds | Module |
| --- | --- | --- |
| Ações do agente | Agent actions waiting for your approval, with the whole message or data the agent wants to send (**Ver tudo**); approve or reject right there | `approvals` |
| Pedidos sem contato | Requests from senders without a contact; identify the contact and company with the AI, or link or create the contact, to open the ticket | `tickets` |
| Valores incertos | Field values the AI was not sure about | `ai` |
| Correções | Corrections people made to AI values, to approve as examples | `ai` |
| Mensagens separadas | Spam, offers and unrelated messages the triage kept out of tickets | `tickets` |

The menu badge counts what needs someone: agent actions for you, requests without a contact and uncertain values. **Aprovações** still lists requests of every kind (quotes, stage changes, publications and agent actions).

## Settings

Everything is in **Integrações › Inteligência artificial**, with the tabs in the order a message travels:

| Tab | What it sets |
| --- | --- |
| Visão geral | Status, daily use and **Pronto para atender com IA?**, a checklist of every piece in the path: provider, models, messages that become tickets, classification, services and their AI mode, agents, who approves their actions, published articles and agents that search them. Each missing item links to where it is fixed |
| Conexão | Providers, models and which model runs each AI task |
| Entrada | Whether received messages and calls open tickets, the days to reopen, and the triage before a ticket opens (the same settings as the `tickets` module) |
| Classificação | Which fields the AI fills, how, and the minimum confidence |
| Agentes | Copilot and bot agents, their tools and autonomous mode; who approves their actions, chosen inside each agent |
| Uso e custo | The log of AI calls |

Other modules add their own items to the checklist and the **Entrada** tab, so the page only shows what is installed. Approval rules with several steps or conditions stay in **Aprovações › Políticas**, at the moment **Ação de agente de IA**.
