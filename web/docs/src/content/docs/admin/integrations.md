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
| Electronic signature | `esign` | Settings, Modules and Plugins | A signature provider plugin, such as Clicksign |
| AI assistant | `ai` | Settings, Modules | An Anthropic or OpenAI-compatible endpoint |
| CNPJ enrichment | `enrichment` | Settings, Modules | Nothing, it uses public APIs |
| Messaging channels | `messaging` | Messaging, Channels | Channels from plugins (WhatsApp of Meta, Z-API) or an IMAP and SMTP mailbox |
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

The `esign_clicksign` plugin brings **Clicksign** (PDF up to 8 MB):

1. In Clicksign, generate an access token in the API settings.
2. In Settings, Plugins, configure the plugin: the environment (`sandbox` or `production`, default sandbox), the access token and the HMAC secret of the webhook.
3. In Clicksign, register the webhook address `<public address>/api/v1/public/p/esign_clicksign/webhook` with the same HMAC secret. Requests are verified with the `Content-Hmac` header.

The `esign_a1` plugin (**Certificado digital A1**, PDF up to 10 MB) signs on the spot, without sending the document anywhere: a PAdES signature (`ETSI.CAdES.detached`, SHA-256) with the A1 certificate of the record the PDF is attached to (a company or person with a certificate in [Digital certificates](/_aphel/docs/admin/certificates/)) and with the certificate of the firm, one after the other, each as an incremental update so the first stays valid. Each signature has a visible stamp with the holder, document, date (Brasília time) and authority. In the plugin settings choose the firm's company, who signs (the record and the firm, only the record or only the firm), the order, and where the stamps go: by default, as GDoc did, both right below the first place **Brasília** appears (accents and case ignored), the client's centered on the left half of the page and the firm's on the right half; or each one below its own anchor text. Without an anchor, or when the text is not found, the stamps go at the foot of the last page. The person who sends needs `certificates.use` (administrators and managers), and every use of a certificate is recorded as `certificate.used`. The signature does not yet carry an ICP-Brasil signature policy (AD-RB) or a timestamp.

## Dexion

The `dexion` plugin links Aphel to the Dexion accounting and payroll ERP through a [local connector](/_aphel/docs/admin/connectors/), reading only: nothing goes back to Dexion. Configure the `dexion` source on the connector (Firebird, the database path, a read-only user and the `WIN1252` charset).

- **Companies.** Every 15 minutes the companies of Aphel follow the companies of Dexion, matched by CNPJ (or by the Dexion code): name, CNPJ, phone, email, address and, when the fields exist (the accounting firm package creates them), **Código Dexion**, **Honorários mensais**, **Dia de vencimento** and **Inscrição estadual**. Active companies missing in Aphel are created; inactive ones, those with one of the configured words in the name (`SAIU`, `SUSPENSO`, `SUSPENSA`, `BAIXADA` by default) and those that left Dexion are archived, and restored when they come back. Companies without a 14-digit CNPJ are skipped. Each change is a normal change of the company, in its history. Settings of the plugin turn off the sync, the creation or the archiving.
- **Payroll data for other plugins.** The `payroll_source.*` operations (contract `payroll_source@1`) give the company's payroll flags, its employees and an employee's record, the rubrics it used in the last months (without the ones payroll calculates, such as INSS, IRRF and FGTS) and its whole rubric catalog, the vacation situation under the CLT (periods, deadlines, `vencida`, `acumulada`, `vence_em_breve`) and the INSS and IRRF tables in force on a date. `dexion.revenue` gives the monthly revenue of the tax calculation and `dexion.signatory` the partner who signs the books. They need `dexion.read` (administrators and managers); a plugin that calls them lists it in `optional_requires`.
- **Revenue statement (Demonstrativo de Faturamento).** On a company, **Demonstrativo de faturamento** draws, for the chosen months, the same page GDoc drew: the firm's name, CNPJ and registrations at the top, the client and its CNPJ, the monthly revenue of the Dexion tax calculation (outputs, services and other revenue) with the total, the city and date, the signature lines of the partner who signs the books and of the accountant, the firm's address and contacts at the foot and, when uploaded in the same section, the firm's watermark (PNG or JPEG) at 25%. Set the firm's company, its registrations (lines separated by `|`, for example `CF/DF: 07.410.740/001-89 | CRC/DF: 917`), the accountant's name, CPF and CRC, the city of the date and, optionally, the footer lines in the plugin settings; without a footer, the firm's address, phone and email are used. The PDF is attached to the company. Signed (the default), it goes to the [A1 signature](#electronic-signature) with the company's certificate and then the firm's, the stamps side by side right below the date (the default layout and anchor of `esign_a1`), and the signed copy goes to the company's document library as **Demonstrativo de faturamento** once the signature ends. Unsigned, it goes to the library right away. It needs `dexion.statement` (administrators and managers).

## Fiscal audit

The `fiscal_audit` plugin audits the NF-e, NFC-e and NFS-e (ABRASF) XMLs the client companies issue. Point a folder of the [local connector](/_aphel/docs/admin/connectors/) at **XMLs de notas fiscais (auditoria)**; ZIP files with XMLs inside are read too. Each note becomes a **Documento fiscal** of the company whose CNPJ issued it, with the XML attached; a file that is not a note, or whose issuer is not a company of Aphel, stays pending in the connector's file log with the reason.

| Rule | What it checks | Where it comes from |
| --- | --- | --- |
| R1 | Each item's NCM is in the company's list | Only companies with an R1 rule |
| R2 | Items whose NCM is under tax substitution (ICMS Convention 142/2018) carry a CEST | Firm default, on |
| R3 | Interstate notes with an ST CST (10, 30, 60, 70, 90) carry the ST base | Firm default, on |
| R4 | The CST is one of those accepted for the CFOP (`5102: 00,20`, one line per CFOP) | Firm default, off until you review it |
| R5 | NFS-e: ISS rate and withholdings (ISS, INSS, IRRF, CSLL, PIS, COFINS) by CNAE and taker; a taker not listed is R5-A | **Regras de NFS-e** of the company |

R1 to R4 are **Regras de auditoria de NF-e**: a rule with a company overrides the default for that company. Each problem is an **Achado fiscal** (warning or error), which the team resolves or ignores with a note; changing a rule audits that company's notes again, keeping what was resolved or ignored. `fiscal_audit.summary` gives the open findings per company and month, and `fiscal_audit.import` (`{ file_id }`, or `{ name, content_base64 }`) imports a file for other plugins, such as the notes received through the Emissor. The **Fiscal** role preset gives the audit to the fiscal team.

## Invoices (Emissor)

The `fiscal_emissor` plugin issues service invoices (NFS-e) and NF-e of the firm and of its clients through the **Emissor**, the separate invoicing service that talks to the city halls and the SEFAZ. Aphel keeps the fiscal documents (in the `fiscal_core` plugin, with the PDV's NFC-e) and the Emissor numbers, signs and transmits them.

1. **Connection.** In the plugin settings put the Emissor address (HTTPS), the partner key (`fk_partner_…`, with the scopes `accounts:manage`, `documents:*`, `establishments:*`, `dfe:*`, `webhooks:manage` and `sso:create`), a secret of 32 to 128 visible characters for the callbacks, and the environment (homologation first). Then call `POST /api/v1/p/fiscal_emissor/setup` with `{ "public_url": "https://<this Aphel>" }` once: it registers `…/api/v1/public/p/fiscal_emissor/webhook` in the Emissor with that secret.
2. **Companies.** On a company, **Notas fiscais** › **Ligar ao Emissor** creates its sub-account and establishment from its fields: CNPJ, name, address (the IBGE city code comes from the postal code), **Inscrição estadual** (empty is ISENTO, and then the company does not issue NF-e), **Inscrição municipal** and **Regime tributário** (MEI, Simples Nacional or not opting). Missing fields are listed. **Atualizar dados no Emissor** sends them again.
3. **Certificate.** **Enviar certificado** hands the company's A1 from the [certificate vault](/_aphel/docs/admin/certificates/) to the Emissor; it is sent again whenever the certificate is added or replaced in the vault. The plugin never sees the key: Aphel rebuilds the file with a one-time password and records the use as `certificate.used`. The Emissor's warnings of expiring certificates show on the company and become the event `plugin.fiscal_emissor.certificate_expiring`.
4. **Issuing.** **Emitir NFS-e** asks for the customer, amount, description, national service code (cTribNac), NBS (when the code has more than one, the error lists them) and, optionally, the ISS rate and the period. The fee of a receivable in [Finance](/_aphel/docs/admin/finance/) is issued by the firm's company (setting) to the entry's company with the configured service, NBS (113022100, accounting services, by default) and description: on the entry, **Nota fiscal** › **Emitir NFS-e dos honorários**, or automatically when the recurring charge is created or paid (setting). Each request is issued once, however often it is repeated.
5. **Results.** The Emissor's callbacks are checked (signature, five-minute window, each event once) and move the note to authorized, rejected or cancelled; every hour the plugin also fetches events that did not arrive. An authorized note gets its PDF and XML, and the PDF goes to the document library of the company that received it, as **Nota fiscal emitida**. A rejection shows the authority's message, publishes `plugin.fiscal_emissor.document_failed` for automations and can be sent again with the same number after the data is fixed. **Cancelar nota** asks for a reason of at least 15 characters.
6. **Received notes.** Notes the companies receive arrive from the Emissor and go to the [fiscal audit](#fiscal-audit) when `fiscal_audit` is installed.
7. **Fine-tuning.** **Abrir no Emissor** opens the Emissor panel for that company with a one-time link, for series, ICMS by state and the request to issue in production.

`fiscal_emissor.issue` (administrators and managers) issues and cancels; `fiscal_emissor.manage` (administrators) links companies and sends certificates. The accounting firm blueprint installs both plugins; nothing is issued until the connection is configured.

## Payroll (departamento pessoal)

The `br_payroll` plugin brings the firm's payroll work with its clients to the [customer area](/_aphel/docs/admin/customer-area/), as the **Departamento pessoal** section (role `dp`, or `admin`). It reads the payroll data through a payroll source plugin (`dexion`), so it never talks to Dexion itself.

- **Rubrics.** **Rubricas do cliente** is the list of what clients may enter (overtime, absences with their dates, health plan, medical certificates with period, doctor and ICD, work accident), each with what it asks for and the group and code it has in the payroll system. Twelve come ready, as in GDoc. A rubric for **Só as liberadas** companies appears only where a **Rubrica da empresa** links it, which may also give that company its own payroll code.
- **Company.** On the company, **Lançamentos de DP liberados para o cliente** turns the entries on, and **Dia de corte** closes the month: after that day, entries go to the next month.
- **Monthly entries.** The client enters, per employee, quantities, amounts, dates and attachments (PDF or photo, up to 8 MB; large photos are reduced in the browser), and sends the month to the firm. A work accident (CAT) publishes `plugin.br_payroll.accident_reported` right away, for an automation to warn the team (the CAT is due in one business day). Sending publishes `plugin.br_payroll.entries_sent` and, with a service chosen in the settings, opens a ticket. The team sees the entries in **Lançamentos de DP**, marks them as typed into payroll, and downloads them for typing at `GET /api/v1/p/br_payroll/export?month=AAAA-MM` (CSV with the Dexion code, registration, payroll group and code, amount and readable details; needs `br_payroll.manage`).
- **Vacations.** The client sees each employee's vacation situation under the CLT and requests vacations (start, days, selling a third, advancing the 13th); a request that exceeds the available days is refused. Each request is a **Pedido de férias** and opens a ticket with the chosen service.
- **Termination estimate.** The five CLT kinds with the employee's salary, hiring date, vacations and the INSS and IRRF tables of the payroll system, the same calculation as GDoc. Nothing is saved.
- **Hiring.** The client starts an **Admissão** with the CPF (the name comes from the SERPRO when the `serpro` plugin is installed), fills the contract and personal data (the address from the postal code), attaches the documents and can have the AI read them to fill the empty fields (`ai_fields` set up for **Admissão**), then sends it, which opens a ticket. The team downloads, on the admission (**Dexion** section), a sheet with its data in the order of the Dexion employee form (company and Dexion code, personal data, documents, address, contact, contract and bank) to type it in, at `GET /api/v1/p/br_payroll/admissions/{id}/export` (CSV; needs `br_payroll.manage`).

## SERPRO

The `serpro` plugin uses the SERPRO APIs the firm contracts. In the plugin settings put the consumer key and secret (as user and password of the **consumer** credential) and choose the firm's company, which must have its e-CNPJ in the [certificate vault](/_aphel/docs/admin/certificates/).

- **CND.** Every hour it looks at the active companies with a CNPJ that have no valid **CND - Receita Federal** in the document library or whose CND expires within the configured days (15 by default), up to the configured number per hour, each one at most once a day. It asks the Consulta CND API and delivers the PDF to the library.
- **SITFIS.** When the CND is not issued because of pending debts, it asks for the tax situation report through the Integra Contador, authenticating with the firm's e-CNPJ from the vault (each use recorded) and the client's power of attorney, and delivers it to the library as **Relatório de Situação Fiscal (SITFIS)** when it is ready.
- **Errors** become the events `plugin.serpro.check_failed` (with the SERPRO message), `plugin.serpro.cnd_not_issued`, `plugin.serpro.cnd_issued` and `plugin.serpro.sitfis_delivered` on the company, for automations, for example to open a task for the person responsible.
- **CPF.** `serpro.cpf` (`{ cpf }`) answers name, situation and birth date, for the admission of employees; it needs `serpro.cpf`.

## CNAE

The `br_cnae` plugin brings the CNAE 2.0 catalog (1,313 subclasses, the **CNAE** list) with the kind of activity (product for divisions 01 to 47, service for the rest) and, for the 392 activities allowed in the Simples Nacional, the annex, whether the R factor applies and the starting rate. The catalog is loaded a few minutes after the install, in the background. Companies get **CNAE principal** (a pick from the catalog) and **CNAEs secundários** (the codes, separated by commas). With `enrichment` and a CNPJ source such as `br_public_data`, both are filled from the CNPJ when a company is created or changed and they are empty (setting of the plugin, on by default), or by the automation action **Preencher CNAEs pelo CNPJ**. Other plugins read them with `br_cnae.of_company` (`{ company_id }` returns the main and secondary activities with the catalog data and `activity_types`) and `br_cnae.lookup` (`{ codes }`). The accounting firm blueprint installs it.

## AI assistant

The `ai` module adds summaries, next-step suggestions, a writing assistant and natural-language queries, and serves the AI tasks of other modules. It keeps the routing, limits, costs and the call log; the services it talks to are the providers in AI, Providers.

A provider speaks one of two APIs built into the module, the Anthropic API or the OpenAI-compatible Chat Completions API (OpenAI, DeepSeek, Ollama, LM Studio and similar, at any address, including the local network), or is a plugin that calls its own API (`plugin:<key>`). Plugins contribute to the `ai.provider` point: with `protocol = "anthropic"` or `"openai_compatible"` the contribution is a ready-made provider (address, where to get a key, suggested models) that appears as a button in AI, Providers; with `protocol = "plugin"` the module also calls the contribution for `complete`, `embed` and `transcribe`, passing `base_url`, `api_key`, `model` and the request, and expects the response, the vectors or the text back, or `{ error: { code, message } }` with `auth_failed`, `rate_limited`, `timeout`, `refused`, `unsupported` or another code. Such a contribution should set `timeout_seconds` (up to 180). The `ai_anthropic`, `ai_openai` and `ai_deepseek` plugins bring the ready-made providers; blueprints that use AI install them.

| Setting | Meaning |
| --- | --- |
| Daily limit | Calls to the provider per day, 1 to 100000. Default 200. |
| Limit per user per hour | 1 to 10000. Default 60. |
| Send personal data | On by default. When off, fields marked as personal data and names of people are not sent. Sensitive fields are never sent. |
| Features | Each of the four features (summary, next actions, composing, query) can be switched off. |

Calls are logged and visible to users with the `ai.view_usage` permission (`ai.use` allows using the assistant). Data leaves your installation when this module is enabled. Decide what to allow in line with your privacy policy.

## Data enrichment

The `enrichment` module looks up public data by identifier and fills the fields you choose, recording the source of each value: company data by CNPJ (the company tab and the automation action) and the address of a postal code (`GET /api/v1/enrichment/postal-codes/{postal_code}` and the `enrichment.postal_code` operation, for forms and plugins). By default it runs only when a user asks. The automation action that fills fields without a click works only if you turn on automatic enrichment.

The sources come from plugins. Each one contributes to the `enrichment.source` point with `identifier` (`cnpj` or `postal_code`), an optional `priority` (lower first, default 100) and an optional `max_per_minute`; the module tries them in order and moves to the next when one fails. The contribution receives `{ op: "lookup", identifier, value }` (only digits) and answers `{ source, data }` with the data keys of the module (`legal_name`, `address_street` and so on) or `{ error: { code, message } }` with `not_found`, `rate_limited` or `unavailable`. The `br_public_data` plugin brings CNPJ from BrasilAPI with ReceitaWS as a fallback (ReceitaWS takes 3 lookups per minute) and postal codes from ViaCEP with BrasilAPI as a fallback; its settings choose one source or both. The server needs outbound internet access. Without a source plugin the lookups answer `enrichment_no_source`.

## Messaging channels

The `messaging` module is a shared inbox with conversations on the contact timeline. It holds the rules shared by every channel (conversations, assignment, the WhatsApp 24-hour window, templates, buttons and lists); the channels themselves come from the `email` module (IMAP and SMTP) and from plugins. Channels are managed with the `messaging.manage_channels` permission.

The official WhatsApp channel (Meta Cloud API) comes from the `whatsapp_meta` plugin. A channel needs the phone number ID and three secrets: the access token, the app secret and a verify token. After saving, use **Test connection**: it checks the number at Meta and activates the webhook, whose address (`/api/v1/public/p/whatsapp_meta/webhook/{channel_id}`) the channel shows for you to register at Meta. Most of the work happens at Meta, not in Aphel: verifying the business in Business Manager, creating an app with the WhatsApp product, registering the number (it cannot be active in the regular WhatsApp app), generating a permanent token with a system user, and registering the webhook address with the same verify token. The new channel dialog lists these steps with direct links. To try the flow without your own number, use the test number Meta provides, which sends to up to 5 registered recipients. WhatsApp accepts free-form replies only within 24 hours of the customer's last message, then only approved templates. The module settings include whether to create a contact for an unknown sender and which user acts for inbound messages.

Any runtime plugin can add a channel kind: it declares a `messaging.channel` contribution and then appears in the channel list like the native kinds. It sends messages and downloads media through its `on-contribution` export and delivers received messages and delivery statuses with the `messaging.ingest` operation (see [Host API](/_aphel/docs/plugins/host-api/)). The `whatsapp_zapi` plugin, for example, connects WhatsApp channels of the Omni Z-API: create the channel with the Omni channel ID and the account Secret Key, and saving it registers the signed webhook at Omni. It sends text, images, audio, video, documents, reply buttons, option lists and approved templates, and receives the option the customer picked. Media goes to Omni as a temporary link to the file, so the public address must be reachable from the internet, as for the webhook.

A phone channel can also send the staff's notifications: turn on **Usar para avisos da equipe** in the channel. Each person then sets their phone in the notification preferences and picks which notifications arrive by message. Outside the 24-hour window WhatsApp only delivers approved templates, so for WhatsApp set the name and language of an approved template with three variables (title, text and link); without one, the notification goes as plain text, which only arrives while the window is open. These messages go straight to the person and do not open conversations in the inbox.

### Writing to a number without a conversation

The automation action **Send a message to a phone** (`messaging.send_to_phone`) and the operation `messaging.send_to` write to a phone, to a user (on the phone set in the notification preferences, with the `notifications` module) or to a record with a phone, such as a person. The recipient can come from a field, also of a referenced record (`organization_id.owner_id`). The conversation is created when there is none; it is linked to the record that owns the phone, or to the contact found by the number, and to the record of the automation. Conversations with users are not linked to records. Without a chosen channel, the active phone channel with the latest conversation with that number is used, or the first one.

Phone numbers must be in international format. Opt-outs (`privacy.manage`) also take phone numbers and block these messages. Channels with a reply window (`whatsapp_meta`) only accept the approved template for a number that has not written in the last 24 hours, so an attached file does not go then; `whatsapp_zapi` has no window.

Email auto-replies and bounces stay in the conversation but are marked as automatic, so they don't open tickets or start automations that answer them.

## Webhooks

The `webhooks` module has two directions. See [Webhooks and events](/_aphel/docs/reference/webhooks-and-events/) for payloads and signatures.

- **Outgoing** webhooks call your URL when events happen. Delivery behavior (https required, timeout, failures before disabling, history retention) is set in Settings, Outgoing webhooks, Delivery. Targets on private networks are blocked unless `WEBHOOKS_ALLOW_PRIVATE_NETWORKS` is set.
- **Incoming** webhooks give you a URL with a token (`/api/v1/hooks/{token}`) that outside systems call. A signing secret can be set and the token regenerated.

## Check an integration

The System screen lists recent failures of automations, outgoing webhooks and integrations. See [Operations](/_aphel/docs/admin/operations/). Plugins can add their own integrations, see [Plugins overview](/_aphel/docs/plugins/overview/).
