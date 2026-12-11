---
title: Integrations
description: What each integration needs, where to configure it, and where its credentials are stored.
sidebar:
  order: 8
---

Aphel connects to outside services through modules. Each integration is a module you enable, and its credentials are module settings or per-user connections. Settings that hold secrets are encrypted with `APP_ENCRYPTION_KEY`, so set that key before configuring any of them. See [Security](/_aphel/docs/admin/security/).

All of this needs the `settings.manage` permission, except mailboxes, which each user connects for themselves.

| Integration | Module | Configured in | Needs |
| --- | --- | --- | --- |
| Outgoing email (system messages) | kernel | Settings, System email | An SMTP server |
| Email mailboxes | `email` | My account, Email mailboxes (per user) | IMAP and SMTP credentials, or Google or Microsoft connected |
| Google | `google` | Settings, Modules | An OAuth client in Google Cloud |
| Microsoft | `microsoft` | Settings, Modules | An app registration in Microsoft Entra ID |
| Single sign-on | `sso` | Settings, Modules | An OpenID Connect provider |
| Telephony | `telephony` plus a provider module | Settings, Modules | A telephony provider module |
| Electronic signature | `esign` | Settings, Modules and Plugins | A signature provider plugin |
| Artificial intelligence | `ai` | Integrations, Inteligência artificial | An Anthropic or OpenAI-compatible endpoint |
| Data enrichment | `enrichment` | Settings, Modules | A data source plugin |
| Messaging channels | `messaging` | Messaging, Channels | Channels from plugins or an IMAP and SMTP mailbox |
| Outgoing and incoming webhooks | `webhooks` | Settings, Outgoing webhooks and Incoming webhooks | A URL to call or to be called |

The `integrations` module is the integration center: it lists providers, stores their configuration, runs a connection test and activates or deactivates them. The webhook provider is built in, and other modules contribute their own screens.

Note on language: the labels of some module settings are written in Portuguese in the current version, for example "Tipo de atividade das reuniões". The keys and behavior are the same.

## Outgoing email

System messages (invitations, password resets, notifications, reports, security notices) are sent over SMTP.

1. Open Settings, System email.
2. Fill the SMTP host, port (default 587), connection security (`starttls`, `tls` or `none`), user name, sender address and password. Host and sender are required together.
3. Use Test to check the connection. Tick the option to send a test message to yourself.

The password goes to the secret vault. You can also provide the values with the `SMTP_*` environment variables, which act as a fallback. See [Configuration](/_aphel/docs/admin/configuration/#which-setting-wins). Until it is configured, links for invitations and password resets are shown on screen so you can copy them.

## Email mailboxes

Each user connects their own mailbox to read and send email from records. Open My account, Email mailboxes. The available providers are the core `imap` provider and the providers of enabled modules (Gmail through `google`, Outlook through `microsoft`).

| Provider | What the user provides |
| --- | --- |
| IMAP and SMTP | Email address, IMAP host, port and security, SMTP host, port and security, user name (and an SMTP user name if different) and password, plus an optional sent folder. The server connects to these hosts, so they must be reachable from it. |
| Gmail | Consent on Google's screen (read and send access to Gmail). Requires the Google module to be configured. |
| Outlook | Consent on Microsoft's screen. Requires the Microsoft module to be configured. |

Synchronization runs as a scheduled job on the worker. Tuning variables (`EMAIL_SYNC_*`) are in [Configuration](/_aphel/docs/admin/configuration/). By default the server refuses to connect to private-network addresses. Set `EMAIL_ALLOW_PRIVATE_NETWORKS` to allow an internal mail server. Credentials are never returned by the API, only whether they are configured.

## Google

The `google` module provides sign-in with Google, meeting sync with Google Calendar and Gmail mailboxes. It depends on the `sso` module.

1. In Google Cloud, create an OAuth client for a web application.
2. Register the redirect address `<public address>/api/v1/public/google/callback`, using the public address from Settings, General. The module's status (`GET /api/v1/google/status`) returns the exact address.
3. In Settings, Modules, configure Google: client ID, client secret, the email domains that sign in with Google, and optionally the option that refuses password sign-in for those domains. For the calendar, choose the activity type used for synced meetings and whether to import only events with a CRM contact or all timed events.
4. Enable the module.

Without domains, the Google sign-in button does not appear. Requiring single sign-on needs at least one domain.

## Microsoft

The `microsoft` module provides sign-in with a Microsoft account, Outlook calendar sync and Outlook mailboxes. It depends on `sso`.

Register an app in Microsoft Entra ID with the redirect address `<public address>/api/v1/public/microsoft/callback`. In Settings, Modules, set the client ID and secret, the email domains, and the **tenant**: a directory (tenant) ID to accept only your company, or `organizations` (the default) to accept any work or school account. The calendar options are the same as for Google.

## Single sign-on (OIDC)

The `sso` module connects any OpenID Connect provider (Okta, Keycloak, Auth0, Entra ID and others).

1. Set the public address of the organization first (Settings, General): the redirect address is built from it.
2. In Settings, Modules, click **Configure** on Single sign-on. The dialog shows the redirect address (`<public address>/api/v1/public/sso/callback`) with a copy button, even while the module is disabled. Create an application at your provider and register exactly that address.
3. Fill in the issuer address or discovery document URL (an `https://` address), the client ID and secret, a label for the button, the email domains that use it, and optionally whether password sign-in is refused for those domains. **Test connection** reads the provider's discovery document and tells you whether the address is right, before anything is saved.
4. Enable the module. Its status page lives under Integrations.

The Google and Microsoft modules show their redirect address the same way.

Users whose email domain matches are offered the sign-in button. Sign-in attempts through single sign-on are rate limited to 30 per 5 minutes. See [Security](/_aphel/docs/admin/security/).

## Telephony

The `telephony` module logs calls as tasks and keeps call outcomes. Click-to-call providers come from separate provider modules, which implement a common interface. With no provider, the web app dials with a `tel:` link. A provider reports calls to `POST /api/v1/telephony/events`, and the first event of a call logs it as the acting user. No telephony provider is built into the current modules.

## Electronic signature

The `esign` module sends PDFs attached to any record (a deal, a company, a ticket, a document of the library) for electronic signature and tracks their status, with the **Assinaturas** tab on the record. One or several signers, signing in order when the provider supports it. The signed PDF is attached back to the record when the setting is on. It has no legal validity of its own: validity comes from the provider.

The providers are plugins that contribute to `documents.signature_provider`. The data of the contribution has `label`, `ordered` (whether it collects signatures in order) and `max_file_bytes`; the module calls it with `op` = `send` (`reference`, `record_type`, `record_id`, `name`, `file_name`, `content_base64`, `signers`, `ordered`, `message`, answering `envelope_id`, `document_id`, `signer_ids` and, for a provider that signs on the spot, `completed: true` with `signed_content_base64`), `cancel` (`envelope_id`) and `signed_document` (`envelope_id`, `document_id`, answering `content_base64` or nothing while not ready), or gets `{ error: { code, message } }` with `unauthorized`, `not_configured`, `rejected` or another code. The provider tells the module what happened with the `esign.notice` operation (`event_id`, `event_name`, `kind`, `references`, `signer_email`), which only the plugin of the provider of the request may call, idempotent by `event_id`. When several providers are installed, the person picks one when sending. A provider whose data has `signers = "provider"` chooses the signers itself: the module asks it with `op` = `plan` (`record_type`, `record_id`, answering `signers: [{ name, email? }]`) before queuing, and the person sending does not list anyone.

Each provider plugin documents its own settings, such as the account credentials and the webhook address to register at the provider. A provider that signs on the spot, for example with the A1 certificate of the record from [Digital certificates](/_aphel/docs/admin/certificates/), answers `completed: true` on `send`; the person who sends then needs `certificates.use`, and every use of a certificate is recorded as `certificate.used`.

## Artificial intelligence

The `ai` module adds summaries, next-step suggestions, a writing assistant and natural-language queries, and serves the AI tasks of other modules. It also holds the [fields filled by AI](/_aphel/docs/using/ai-fields/) and the [AI agents](/_aphel/docs/using/ai-agents/). Everything is set up in **Integrações › Inteligência artificial**: Visão geral (with a checklist of what is missing), Conexão (providers and routing), Entrada (messages that become tickets and their triage), Classificação (fields filled by AI), Agentes (with who approves their actions) and Uso e custo. It keeps the routing, limits, costs and the call log; the services it talks to are the providers in Inteligência artificial, Conexão.

A provider speaks one of two APIs built into the module, the Anthropic API or the OpenAI-compatible Chat Completions API (OpenAI, DeepSeek, Ollama, LM Studio and similar, at any address, including the local network), or is a plugin that calls its own API (`plugin:<key>`). Plugins contribute to the `ai.provider` point: with `protocol = "anthropic"` or `"openai_compatible"` the contribution is a ready-made provider (address, where to get a key, suggested models) that appears as a button in Inteligência artificial, Conexão; with `protocol = "plugin"` the module also calls the contribution for `complete`, `embed` and `transcribe`, passing `base_url`, `api_key`, `model` and the request, and expects the response, the vectors or the text back, or `{ error: { code, message } }` with `auth_failed`, `rate_limited`, `timeout`, `refused`, `unsupported` or another code. Such a contribution should set `timeout_seconds` (up to 180).

| Setting | Meaning |
| --- | --- |
| Daily limit | Calls to the provider per day, 1 to 100000. Default 200. |
| Limit per user per hour | 1 to 10000. Default 60. |
| Send personal data | On by default. When off, fields marked as personal data and names of people are not sent. Sensitive fields are never sent. |
| Features | Each of the four features (summary, next actions, composing, query) can be switched off. |

Calls are logged and visible to users with the `ai.view_usage` permission (`ai.use` allows using the assistant). Data leaves your installation when this module is enabled. Decide what to allow in line with your privacy policy.

## Data enrichment

The `enrichment` module looks up public data by identifier and fills the fields you choose, recording the source of each value: company data by CNPJ (the company tab and the automation action) and the address of a postal code (`GET /api/v1/enrichment/postal-codes/{postal_code}` and the `enrichment.postal_code` operation, for forms and plugins). By default it runs only when a user asks. The automation action that fills fields without a click works only if you turn on automatic enrichment.

The sources come from plugins. Each one contributes to the `enrichment.source` point with `identifier` (`cnpj` or `postal_code`), an optional `priority` (lower first, default 100) and an optional `max_per_minute`; the module tries them in order and moves to the next when one fails. The contribution receives `{ op: "lookup", identifier, value }` (only digits) and answers `{ source, data }` with the data keys of the module (`legal_name`, `address_street` and so on) or `{ error: { code, message } }` with `not_found`, `rate_limited` or `unavailable`. A source that calls a public API needs outbound internet access from the server. Without a source plugin the lookups answer `enrichment_no_source`.

## Messaging channels

The `messaging` module is a shared inbox with conversations on the contact timeline. It holds the rules shared by every channel (conversations, assignment, the WhatsApp 24-hour window, templates, buttons and lists); the channels themselves come from the `email` module (IMAP and SMTP), the `whatsapp` module (Meta's official Cloud API) and plugins. Channels are managed with the `messaging.manage_channels` permission. The [bots](/_aphel/docs/using/bots/) of the `bots` module are set up on the same screen, **Integrações › Canais de mensagem**, below the channels; they only serve chat channels and never answer e-mail.

WhatsApp accepts free-form replies only within 24 hours of the customer's last message, then only approved templates. The module settings include whether to create a contact for an unknown sender and which user acts for inbound messages.

Any runtime plugin can add a channel kind: it declares a `messaging.channel` contribution and then appears in the channel list like the native kinds. It sends messages and downloads media through its `on-contribution` export and delivers received messages and delivery statuses with the `messaging.ingest` operation (see [Host API](/_aphel/docs/plugins/host-api/)). The channel's own settings, such as credentials and the webhook address to register at the provider, come from the plugin. Install channel plugins from Settings, Plugins or through a [plugin pack](/_aphel/docs/plugins/packs/).

A phone channel can also send the staff's notifications: turn on **Usar para avisos da equipe** in the channel. Each person then sets their phone in the notification preferences and picks which notifications arrive by message. Outside the 24-hour window WhatsApp only delivers approved templates, so for WhatsApp set the name and language of an approved template with three variables (title, text and link); without one, the notification goes as plain text, which only arrives while the window is open. These messages go straight to the person and do not open conversations in the inbox.

### WhatsApp

The `whatsapp` module connects numbers through Meta's official Cloud API. A channel needs the phone number ID, the access token of a system user, the app secret and a verify token you make up. **Test connection** checks the number at Meta and, when the WhatsApp Business account ID is filled in, subscribes the Meta app to that account so its messages reach the webhook; a refused subscription is only logged, since Meta does not let every account be read through the API. The channel then shows its webhook address, `/api/v1/public/messaging/channels/{channel_id}/webhook` under the saved public address: register it in the Meta app (WhatsApp, Configuration) with the same verify token and subscribe to the **messages** field. Every call is checked against the app secret (`X-Hub-Signature-256`).

Most of the setup happens at Meta: verify the business, create an app with the WhatsApp product, register the number (it cannot stay active in the regular WhatsApp app) and create the approved templates used outside the 24-hour window. The new channel dialog lists these steps with direct links.

### Writing to a number without a conversation

The automation action **Send a message to a phone** (`messaging.send_to_phone`) and the operation `messaging.send_to` write to a phone, to a user (on the phone set in the notification preferences, with the `notifications` module) or to a record with a phone, such as a person. The recipient can come from a field, also of a referenced record (`organization_id.owner_id`). A fallback recipient (`to.fallback`, same shape, such as a fixed user) receives the message instead when the field is empty or the person has no phone, so a company without a person responsible still reaches someone. The conversation is created when there is none; it is linked to the record that owns the phone, or to the contact found by the number, and to the record of the automation. Conversations with users are not linked to records. Without a chosen channel, the active phone channel with the latest conversation with that number is used, or the first one.

Phone numbers must be in international format. Opt-outs (`privacy.manage`) also take phone numbers and block these messages. Channels with a reply window only accept the approved template for a number that has not written in the last 24 hours, so an attached file does not go then; channels without a window send anything.

Email auto-replies and bounces stay in the conversation but are marked as automatic, so they don't open tickets or start automations that answer them.

## Webhooks

The `webhooks` module has two directions. See [Webhooks and events](/_aphel/docs/reference/webhooks-and-events/) for payloads and signatures.

- **Outgoing** webhooks call your URL when events happen. Delivery behavior (https required, timeout, failures before disabling, history retention) is set in Settings, Outgoing webhooks, Delivery. Targets on private networks are blocked unless `WEBHOOKS_ALLOW_PRIVATE_NETWORKS` is set.
- **Incoming** webhooks give you a URL with a token (`/api/v1/hooks/{token}`) that outside systems call. A signing secret can be set and the token regenerated.

## Check an integration

The System screen lists recent failures of automations, outgoing webhooks and integrations. See [Operations](/_aphel/docs/admin/operations/). Plugins can add their own integrations, see [Plugins overview](/_aphel/docs/plugins/overview/).
