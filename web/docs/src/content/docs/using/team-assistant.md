---
title: Team assistant
description: Members of the organization link their Telegram account to the team's own bot and look up or change Aphel data by chatting with an AI assistant, with their own permissions and a confirmation before every change.
sidebar:
  order: 9.5
---

The **team assistant** (`assistant` module) lets the people who work in Aphel use it from Telegram. After linking their account once, they write in plain language ("what is Acme's base month?", "mark transport voucher on Acme") and the assistant answers with data from Aphel or prepares the change and asks them to confirm.

It is separate from customer service. The assistant has a Telegram bot of its own, connected in its own page; it does not use the messaging channels, the [bots](/_aphel/docs/using/bots/) or the shared inbox. Nothing said to it becomes a contact, a conversation in the inbox or a ticket.

## Availability

| Action | Permission |
| --- | --- |
| Link a Telegram account and talk to the assistant | `assistant.use` |
| Connect the team's Telegram bot | `assistant.manage` |
| Write the instructions about the organization | `settings.manage` (module settings) |

The module needs the `ai` module. AI calls use the task **Assistente da equipe** (`assistant.chat`), routed and limited in **Integrações › IA** like every other task, and their cost appears under that task.

## Set it up

1. In Telegram, open @BotFather, send `/newbot` and choose the bot's name and username. Use a new bot: a bot connected to a messaging channel for customers cannot be the assistant's bot at the same time, because Telegram delivers a bot's messages to one address only.
2. In **Integrações › Assistente**, paste the token BotFather showed and click **Conectar**. Aphel checks the token with Telegram, points the bot's webhook to `/api/v1/public/assistant/telegram` on the organization's public address and keeps the token in the vault. The public address must be reachable by Telegram over HTTPS.
3. Give the permission **Usar o assistente pelo Telegram** to the roles that may use it.
4. Optional: in **Integrações › Módulos › Assistente**, write what the assistant should know about the organization (what the fields mean, how the team names things). The text goes with every conversation.

**Trocar bot** connects another token in place of the current one; links keep working, because a Telegram chat id belongs to the person, not to the bot. **Desconectar** removes the webhook and the token; links are kept for the next bot.

## Link an account

In **Minha conta › Assistente**, click **Vincular Telegram**. Aphel shows a one-time code, valid for 15 minutes:

- **Abrir no Telegram** opens the bot with the code already filled; tap **Iniciar**;
- sending `/start CODE` to the bot does the same.

The page notices the link by itself and shows the account name. **Desvincular** on that page, or `/sair` in the chat, removes the link. A Telegram account reaches one user only, and a user has one Telegram account: linking again replaces the previous one. The bot only answers private chats, never groups.

## Talking to the assistant

- The assistant sees only what the user sees in Aphel: the same record types, rows and fields. Fields marked as sensitive (passwords, access credentials) are never shown or changed through it.
- It searches records by name and by document (CNPJ or CPF, with or without punctuation), filters by field values and reads a record with every visible field.
- To change data it sends a summary such as "Folha de ponto: Não → Sim" with **Confirmar** and **Cancelar** buttons. Nothing is saved before **Confirmar**. The change runs with the user's permissions at that moment, through the same validation, field locks and audit as a change made on the screen, and the record history shows the user as its author.
- A confirmation is valid for 10 minutes, and a new message cancels the one waiting.
- Tools that modules and plugins expose to AI are available too: tools that only read run directly, and tools that change something ask for the same confirmation.
- Voice notes and audio files are understood when the AI task **Transcrição de áudio** has a model (in **Integrações › Assistente de IA**, an OpenAI-compatible provider with a transcription model such as `whisper-1`). The audio is transcribed in the organization's language and answered like a typed message; a caption sent with it goes along. Audio longer than 5 minutes or larger than 20 MB gets a reply asking for a shorter one, and the file itself is never stored: only the transcribed text stays in the conversation. Without a transcription model, audio gets the same short reply as before.
- Photos, files and stickers get a short reply saying which messages are understood (text, plus audio when transcription is set up). A caption sent with a photo is read as text.

Commands:

| Command | What it does |
| --- | --- |
| `/novo` | Starts a new conversation; the assistant forgets what was said before |
| `/ajuda` | Explains how to use it |
| `/sair` | Unlinks the Telegram account from the user |

## Privacy

The assistant keeps each member's conversation in its own tables, apart from the inbox, to give the AI the recent context; unlinking deletes it. The AI calls are recorded under the task **Assistente da equipe**, and every change is in the record's history.
