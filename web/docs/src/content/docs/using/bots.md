---
title: Bots
description: Automatic service on WhatsApp and the other channels with menus per contact profile, answers, AI agents and handoff to the team with the ticket already open; taking over a conversation and reading the latest bot conversations.
sidebar:
  order: 9.4
---

A **bot** (`bots` module) greets customers who write on WhatsApp or another channel of the shared inbox. It shows a menu, answers what is simple, can hand the conversation to an [AI agent](/_aphel/docs/using/ai-agents/), and passes to the team when a person is needed, with a ticket already opened from the conversation.

## Availability

| Action | Permission |
| --- | --- |
| See the **Bots** part of **Integrações › Canais de mensagem** and **Últimos atendimentos** | `bots.read` |
| Create, change and delete bots | `bots.manage` |
| **Assumir** a conversation | `messaging.reply` |

## When the bot answers

The bot takes a conversation when a message arrives and the conversation is:

- new, or
- coming back after being resolved, and not assigned to anyone.

A conversation the team is already handling never goes to the bot. With more than one bot on the same channel, the one with the lowest **Ordem** is used.

While the bot handles a conversation, no ticket is opened for its messages: the ticket is opened when the bot passes the conversation to the team.

The bot stops when:

| What happens | Result in **Últimos atendimentos** |
| --- | --- |
| An option ends the conversation, or the AI agent solves the request | Resolvido pelo bot |
| The customer picks **Passar para uma pessoa**, writes one of the **Palavras para pedir atendente**, or the bot does not understand too many times | Passou para a equipe |
| Someone on the team replies or selects **Assumir** | Assumido pela equipe |
| The customer stops answering for longer than the configured minutes | Encerrado por inatividade |

## In the conversation: Assumir

When the bot is handling a conversation, the inbox shows *"O bot está atendendo esta conversa. Se você responder, ele para."* with the **Assumir** button.

- **Assumir** stops the bot without sending anything, so you can read first and reply when ready.
- Replying directly also stops the bot.

The customer's messages and the bot's answers stay in the conversation, so whoever takes over sees everything that was said.

## Handoff to the team

When the bot passes a conversation to the team, it:

1. sends the **Antes de passar para uma pessoa** message to the customer;
2. opens a ticket for the customer, with the summary as subject and the last lines of the conversation as description, linked to the conversation (when the option has **Abrir chamado com o resumo da conversa** on, and always when it gives up or the customer asks for a person);
3. leaves the conversation in the inbox for the team.

From there, the ticket follows the normal flow: the [AI fields](/_aphel/docs/using/ai-fields/) fill service, team and priority, and the first reply from a person counts as the first response. See [Service desk](/_aphel/docs/using/service-desk/).

The ticket is only opened when the conversation is linked to a contact or a company. Otherwise the conversation goes to the team without a ticket.

## Latest conversations

**Últimos atendimentos**, in the **Bots** part of **Integrações › Canais de mensagem**, lists the conversations the bots handled, with the customer, the bot, the result and the steps: **Início**, **Escolheu uma opção**, **Não entendeu**, **Conversa com o agente**, **Pediu atendente**, **Passou para a equipe** and so on. Each step shows what the customer wrote and what the bot answered, the ticket number when one was opened and the agent's summary. Use it to find menus that confuse customers (many **Não entendeu**) and options that always end with a person.

## Set up a bot

Open **Integrações › Canais de mensagem**, go down to **Bots** and select **Novo bot**. The editor has three tabs.

### Geral

| Field | What it does |
| --- | --- |
| Nome, Ligado | The bot's name; off bots answer nothing. |
| Ordem | With more than one bot on the same channel, the lowest number wins. |
| Canais | The channels it serves. None ticked means every chat channel. Bots never answer e-mail, and e-mail channels are not listed. |
| Saudação | Sent before the first menu. Optional. |
| Quando não entende | Sent when the answer does not match any option, followed by the menu again. |
| Antes de passar para uma pessoa | Sent when the conversation passes to the team. |
| Tentativas antes de passar para uma pessoa | How many answers the bot may not understand in a row before passing (2 by default). |
| Encerrar depois de quantos minutos sem resposta | Inactivity limit (30 by default). |
| Palavras para pedir atendente | Comma-separated, for example `atendente, humano, pessoa`. If the customer writes one of them, the team takes over at once. |

### Menus

Each menu has a **Mensagem do menu** and its options. Each option has a **Texto da opção** and **O que acontece**:

| O que acontece | Effect |
| --- | --- |
| Abrir outro menu | Shows the chosen **Menu**. Use it for sub-menus, such as *Financeiro › Segunda via*. |
| Responder com uma mensagem | Sends the **Mensagem**. With **Encerrar o atendimento depois**, the conversation ends as solved; otherwise the same menu is shown again. |
| Conversar com um agente de IA | From here the customer talks with the chosen **Agente** about the **Objetivo**, for example *"emitir a segunda via e informar o vencimento"*. The agent answers in free text, consults the knowledge base, and ends the conversation when it solves the request or passes it to the team when it cannot. |
| Passar para uma pessoa | Passes to the team, optionally opening the ticket (**Abrir chamado com o resumo da conversa**). |

How the menu looks depends on the channel: on WhatsApp, up to three short options come as buttons and longer menus come as a list opened by the **Texto do botão da lista**; channels without buttons get a numbered list. Customers can tap the option, type its number or type its text.

Only agents with tools marked **na conversa com o cliente (bot)** can look up the customer's tickets or open one; without them the agent only talks and consults the knowledge base. If the agent fails, the conversation passes to the team.

### Perfis

Profiles choose which menu each customer starts on. Each profile has a **Nome do perfil**, the menu it **Começa no menu**, and **Quem se encaixa**: a condition on the contact's record, for example contacts of client companies versus everyone else.

The first profile that matches is used. Leave the last profile without a condition for everyone else, including people without a record.

Select **Salvar**. If someone else changed the bot while you were editing, close the dialog and open it again. **Excluir** removes a bot; conversations it is handling pass to the team on their next message.
