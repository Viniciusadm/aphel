---
title: Team assistant
description: Members of the organization link their Telegram or WhatsApp account and look up or change Aphel data by chatting with an AI assistant, with their own permissions and a confirmation before every change.
sidebar:
  order: 9.5
---

The **team assistant** (`assistant` module) lets the people who work in Aphel use it from a chat app. After linking their account once, they write in plain language ("what is Acme's base month?", "mark transport voucher on Acme") and the assistant answers with data from Aphel or prepares the change and asks them to confirm.

It is not the customer service [bot](/_aphel/docs/using/bots/): on a channel where the assistant is on, only accounts linked to a member reach it. Every other sender is served as before, by the bots and the shared inbox.

## Availability

| Action | Permission |
| --- | --- |
| Link a chat account and talk to the assistant | `assistant.use` |
| Choose the channels where the assistant answers | `assistant.manage` |
| Write the instructions about the organization | `settings.manage` (module settings) |

The module needs the `messaging` and `ai` modules. AI calls use the task **Assistente da equipe** (`assistant.chat`), routed and limited in **Integrações › IA** like every other task, and their cost appears under that task.

## Set it up

1. Create a messaging channel for the team. For Telegram, a bot of its own for the staff is the clearest: install the Telegram plugin, create the bot with BotFather and add the channel in **Integrações › Canais de mensagem**.
2. In the **Assistente da equipe** part of the same page, turn the assistant on for that channel and save.
3. Give the permission **Usar o assistente pelos canais de mensagem** to the roles that may use it.
4. Optional: in **Integrações › Módulos › Assistente**, write what the assistant should know about the organization (what the fields mean, how the team names things). The text goes with every conversation.

## Link an account

In **Minha conta › Assistente**, click **Vincular** next to the channel. Aphel shows a one-time code, valid for 15 minutes:

- on Telegram, **Abrir conversa** opens the bot with the code already filled; tap **Iniciar**;
- on any channel, sending `/start CODE` to the bot does the same.

The page notices the link by itself and shows the account name. **Desvincular** on that page, or `/sair` in the chat, removes the link. A chat account reaches one user only, and a user has one account per channel: linking again replaces the previous one.

## Talking to the assistant

- The assistant sees only what the user sees in Aphel: the same record types, rows and fields. Fields marked as sensitive (passwords, access credentials) are never shown or changed through it.
- It searches records by name and by document (CNPJ or CPF, with or without punctuation), filters by field values and reads a record with every visible field.
- To change data it sends a summary such as "Folha de ponto: Não → Sim" with **Confirmar** and **Cancelar** buttons. Nothing is saved before **Confirmar**. The change runs with the user's permissions at that moment, through the same validation, field locks and audit as a change made on the screen, and the record history shows the user as its author. The confirmed change also stays in the private conversation with the assistant.
- A confirmation is valid for 10 minutes, and a new message cancels the one waiting.
- Tools that modules and plugins expose to AI are available too: tools that only read run directly, and tools that change something ask for the same confirmation.

Commands:

| Command | What it does |
| --- | --- |
| `/novo` | Starts a new conversation; the assistant forgets what was said before |
| `/ajuda` | Explains how to use it |
| `/sair` | Unlinks the chat account from the user |

## Privacy

Conversations with the assistant never appear in the inbox, not even for the linked user: the inbox is for customers, and a member talking to the assistant is not one. They create no contact and open no ticket. The messages, the AI calls and every change stay recorded in Aphel.
