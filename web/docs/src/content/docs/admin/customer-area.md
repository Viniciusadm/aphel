---
title: Customer area
description: Give the people of client companies their own sign-in on the site, where they see documents, requests and the other sections of the modules and plugins, limited to the companies and roles you choose.
sidebar:
  order: 10
---

The `customer_portal` module puts a **customer area** on the organization's site. People of a client company sign in with their own account, switch between the companies they reach and see the sections the installed modules and plugins bring, such as documents, requests, finance or payroll. It is built on the customer accounts of the `site` module and on the links between people and companies of `people`.

## Give access

Access is given person by person, to a company the person is linked to (the main company of the contact or another link).

1. Open the person's page. The **Área do cliente** section lists the companies the person reaches.
2. Choose **Dar acesso**, the company and the role, and keep **Enviar convite por e-mail agora** on.
3. The person receives an email with a link to create the password, valid for 7 days. After that, they sign in on the site with their email. A lost link is replaced with **Reenviar convite** or by the person with *Forgot password*.

**Many at once.** On the company's page, **Dar acesso aos contatos** gives every person whose main company is that one, who has an email and does not reach it yet, access with the chosen role, and sends the invitations. Turn on **Fazer o mesmo em todas as empresas** to do it for every company: it runs in the background and ends with the `customer_portal.bulk_access_completed` event, with the counts. Over the API, `POST /api/v1/customer-portal/access/bulk` takes `company_ids` or `all_companies`, `role` and `invite`.

The company's page lists who reaches it, where the role can be changed, the invitation sent again and the access removed. Removing an access keeps the customer account; it just no longer sees that company. Giving access needs the permission `customer_portal.manage` (administrators and managers by default) and sending the invitation needs outgoing email (SMTP).

**Roles.** `admin` sees every section. The other roles come from the installed sections: each section says which roles see it, and a section that names none is seen by everyone with access to the company. A plugin of payroll may declare a `payroll` role, for example, so the person who only handles payroll sees just that section.

## Sign in with a company identifier

Clients sign in with their e-mail and password. A plugin can let clients sign in with a company identifier instead: the sign-in page then asks for the e-mail or that identifier. The password is still the one of the person's own account: Aphel finds the companies whose identifier field holds the value and signs in an account with access to one of them whose password matches. When accounts of the same company share a password, the most recently used one signs in, so give each person their own password.

- A wrong identifier, a company without access and a wrong password give the same message.
- Attempts are limited like e-mail sign-in: 10 per identifier every 15 minutes, besides the limit per network address.
- Only the 10 most recently used accounts of a company are tried; anyone else signs in with the e-mail.
- Passwords are recovered by e-mail, and the sign-in link by e-mail also needs the e-mail address.

**From a plugin**, the identifier is data only:

```toml
[[contribute]]
point = "customer_portal.login_identifier"
name = "cnpj"

[contribute.data]
label = { "pt-BR" = "CNPJ", en = "CNPJ" }
field = "tax_id"
pattern = "[0-9A-Z]{12}[0-9]{2}"
ignore = ".-/ "
uppercase = true
```

`field` is a filterable field of the company record (`organizations.organization`). The typed value has the `ignore` characters removed and, with `uppercase`, is uppercased; it must then match the whole `pattern`. A value with `@` is always treated as an e-mail.

## On the site

The area answers at `/area` under the site address and appears in *My account* (`/conta`). It needs a signed-in customer, is never cached and is not indexed. The page shows the companies of the person (a list to switch when there are several), and a tab for each section the person's role sees in the chosen company. The chosen company and section stay in the address (`?empresa=<id>&secao=<key>`), so the page can be bookmarked.

## Sections that come with Aphel

| Section | Module | What the person does |
| --- | --- | --- |
| **Documentos** | `document_library` | Sees the documents of the company by group and type (valid or expired, with dates), downloads them, and asks for a missing or expired one, which opens a request. Every download publishes `document.downloaded` with the customer, kept in the audit for privacy rules. |
| **Pedidos** | `tickets` | Sees the requests of the company with their stage and opens a new one, choosing among the services marked **O cliente pode pedir pela área do cliente** in the service catalog. The request arrives with the company, the person as requester and the channel `web`, and follows the usual service, team and SLA rules. It also shows the office's replies: messages already sent to the person who asked, in a conversation linked to the ticket after it was opened. Internal notes never appear. |

Both are seen by every role. Plugins add others, such as payroll.

## Sections from modules and plugins

A section is an island (see [Site pages](/_aphel/docs/plugins/site-pages/#islands)) that the area mounts with the props `company_id`, `role`, `locale` and `section`.

**From a plugin**, declare the section and ship the island:

```toml
[[contribute]]
point = "customer_portal.section"
name = "requests"

[contribute.data]
label = { "pt-BR" = "Solicitações", en = "Requests" }
island = "my_plugin:requests"
order = 40
icon = "inbox"
roles = [{ key = "requests", label = { "pt-BR" = "Solicitações", en = "Requests" } }]
```

`icon` picks the section's icon in the area menu: `file`, `folder`, `inbox`, `message`, `wallet`, `receipt`, `users`, `calendar`, `chart`, `briefcase`, `shield`, `clipboard` or `home`. Without it, the section shows a folder.

The island calls the plugin's own site routes, which receive the signed-in customer in `request.customer`. Before answering, the route checks the access with the operation `customer_portal.access` (`{ customer_id, company_id }`, with `request.customer.id`; `person_id` is also accepted), which answers the person's `role` in that company, the `sections` the role sees, the `slots` those sections reserve and the `person_id`, or `403 customer_portal_no_access`.

### Places for other plugins

A section may reserve places that another plugin fills, named after a contract, so the section never depends on that plugin. Declare them in the section and render `PortalSlot` where they go:

```toml
[contribute.data]
island = "my_plugin:requests"
slots = ["payroll_source.employee_picker"]
```

```tsx
import { PortalSlot } from '@aphel/portal-ui'

<PortalSlot slots={props.slots} name="payroll_source.employee_picker" props={{ company_id: props.company_id, locale: props.locale }} onChange={setEmployee} fallback={<ManualEmployee />} />
```

The area passes `slots` (each place and the islands that fill it) to every section. Without a provider the fallback is shown. The providing plugin contributes the island:

```toml
[[contribute]]
point = "customer_portal.slot"
name = "employee_picker"

[contribute.data]
slot = "payroll_source.employee_picker"
island = "provider:employee_picker"
order = 10
```

Its island receives the props, calls its own site routes and answers with `emitSlot(element, detail)`; the section gets `detail` in `onChange`. Its routes check the access with `customer_portal.access`, which also returns the `slots` the customer's sections reserve: refuse when the place is not among them.

**From a native module**, contribute `aphel_sdk::customer_portal::PortalSection`: `info()` gives the key, label, roles, order and the island, and `handle()` answers the island's calls to `/_aphel/site/api/customer_portal/sections/<key>/<company_id>/<path>`, which the area only forwards after checking the customer's access and role. The island of a native module lives in `web/islands/<module>/<name>.tsx`; the web build emits it as `islands/<module>/<name>.js`, and the module publishes it through a site content source that answers with `aphel_sdk::platform::api::core_island`. `info()` may also name an `icon` from the list above. These islands keep their texts in a `texts.json` next to them (pt-BR and en).

**Look.** The area loads a small style kit built on the site theme colors (`--site-color-*`), so sections from modules and plugins look alike without bringing their own CSS. Use its classes: `ap-panel` and `ap-card` for boxes, `ap-stats`/`ap-stat`/`ap-stat-value` (with `data-tone`) for figures, `ap-list` with `ap-item`, `ap-item-main`, `ap-tile`, `ap-item-title`, `ap-item-meta` and `ap-item-actions` for rows, `ap-table-wrap` with `ap-table` and `ap-num` for tables, `ap-badge` (`data-tone` `success`, `warning`, `danger` or `accent`), `ap-button` (`data-variant` `outline` or `ghost`, `data-size="sm"`), `ap-icon-button`, `ap-tabs`/`ap-tab`, `ap-chips`/`ap-chip` (`aria-pressed`), `ap-field`, `ap-input`, `ap-select`, `ap-textarea`, `ap-check`, `ap-notice` (`data-tone`), `ap-empty`, `ap-details`, `ap-muted`, `ap-row`, `ap-inline` and `ap-group`.
