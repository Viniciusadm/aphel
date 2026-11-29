---
title: Blueprints
description: What a blueprint is, the eleven blueprints that ship with Aphel, and how to read a blueprint.toml file.
sidebar:
  order: 6
---

A **blueprint** is a recipe for a system. It declares which modules an installation needs, which ones it recommends, how the navigation starts, which roles to create and which configuration packages to apply. The installer asks you to pick one on the Business step. You can also skip it and start from a blank system.

A blueprint is chosen once, at install time. It does not stay in control afterwards: you can enable or disable modules, edit roles and change the configuration freely. `GET /api/v1/blueprint` returns the blueprint the instance was installed from (key, name and navigation home), or `null` for a blank system.

## Built-in blueprints

Blueprints live in the `blueprints/` folder of the repository and are embedded in the binary. A blueprint is offered in the installer only if every module it names is compiled into the build.

A blueprint can extend another one, and then includes everything in its parent first. The CRM variants extend `crm`, `accounting_firm` extends `service_desk`, and `service_desk` and `retail` stand on their own.

| Key | Name | Modules (variants: on top of the parent) | Configuration package |
| --- | --- | --- | --- |
| `crm` | CRM | Required: `people`, `organizations`, `deals`, `notes`, `tagging`, `integrations`, `exports`, `org_export`. Recommended: `timeline`, `dashboard`, `reminders`, `favorites`, `followers`, `imports`, `bulk_actions`, `duplicates`, `trash`, `privacy`, `notifications`, `objects`, `search`, `saved_views`, `record_layouts`, `formulas`, `validation_rules`, `config_packages`, `calendar`, `business_calendar`, `tasks`, `workflow`, `money`, `documents` | `crm` |
| `freelancer` | Freelancer | Recommended: `booking`, `catalog_items`, `quotes`, `email`, `automations`, `google`, `ai` | `crm`, then `freelancer` |
| `agency` | Agency | Recommended: `leads`, `catalog_items`, `line_items`, `deals_revenue`, `pricing`, `quotes`, `proposals`, `email`, `sequences`, `segments`, `automations`, `reports`, `booking`, `google`, `microsoft`, `ai`, `enrichment`, `esign` | `crm`, then `agency` |
| `consultancy` | Consultancy | Recommended: `booking`, `catalog_items`, `line_items`, `deals_revenue`, `quotes`, `proposals`, `approvals`, `email`, `reports`, `google`, `microsoft`, `ai`, `esign` | `crm` |
| `real_estate` | Real Estate | Recommended: `leads`, `assignment`, `forms`, `telephony`, `messaging`, `booking`, `email`, `automations`, `google`, `ai`, `enrichment`, `esign` | `crm`, then `real_estate` |
| `saas` | SaaS | Recommended: `leads`, `scoring`, `line_items`, `deals_revenue`, `renewals`, `goals`, `forecast`, `segments`, `automations`, `webhooks`, `google`, `microsoft`, `sso`, `ai` | `crm`, then `saas` |
| `sales` | B2B Sales | Recommended: `leads`, `assignment`, `scoring`, `goals`, `forecast`, `reports`, `telephony`, `email`, `sequences`, `segments`, `automations`, `approvals`, `google`, `microsoft`, `sso`, `ai`, `enrichment` | `crm`, then `sales` |
| `other` | Other business | Recommended: `leads`, `catalog_items`, `quotes`, `email`, `automations`, `reports` | `crm` |
| `service_desk` | Service desk | Required: `people`, `organizations`, `workflow`, `service_catalog`, `dependencies`, `tickets`, `sla`, `notes`, `messaging`, `ai`, `ai_fields`, `integrations`, `exports`, `org_export`. Recommended: `knowledge`, `ai_agents`, `approvals`, `bots`, `publication`, `business_calendar`, `assignment`, `automations`, `notifications`, `followers`, `timeline`, `dashboard`, `tasks`, `email`, `telephony`, `imports`, `bulk_actions`, `duplicates`, `trash`, `privacy`, `objects`, `search`, `saved_views`, `record_layouts`, `formulas`, `validation_rules`, `config_packages`, `tagging`, `reports` | `service_desk` |
| `accounting_firm` | Accounting firm | On top of `service_desk`. Required: `connectors`, `document_library`, `site`, `customer_portal`, `certificates`, `finance`, `objects`, `config_packages`, `automations`, `email`, `esign`. Recommended: `enrichment` | `accounting_firm`, `accounting_firm_payroll` |
| `retail` | Retail and point of sale | Required: `catalog_items`, `objects`. Recommended: `money`, `documents`, `notifications`, `search`, `exports`, `saved_views`, `privacy`, `trash`, `site`, `publication`, `media` | none |

What the descriptions say about each variant:

- **Freelancer:** a lean pipeline for solo professionals, with hourly rate, estimated hours, delivery deadline and payment terms.
- **Agency:** new projects and contract renewals in separate workflows, with scope, contracted services and monthly retainer.
- **Real Estate:** sales and rental workflow, property details, rental fields shown only for rentals, showings, inspections and client profile tags.
- **SaaS:** from trial to closed subscription, with plan, MRR, seats, trial end and renewal date.
- **B2B Sales:** a consultative pipeline with qualification, demo, proposal and negotiation, and account industry, size and revenue.
- **Service desk:** requests from customers and between teams, with services, responsible teams, blocking sub-tickets, SLA deadlines in working hours and the customer conversation.
- **Accounting firm:** the service desk plus local connectors for the office's folders and systems, and the clients' document library.
- **Retail and point of sale:** catalog, prices, sales and the plugins that complete each sale.

The installer always installs the blueprint's **required** modules, together with their dependencies. It pre-selects the **recommended** modules that need no settings. You can add or remove recommended modules on the Features step. Recommended modules that need credentials, such as `google` or `esign`, are left for you to enable later. See [Integrations](/_aphel/docs/admin/integrations/).

## Read a blueprint.toml

A blueprint is a TOML file in `blueprints/<key>/blueprint.toml`. This is the full shape, using the `crm` blueprint as the base:

```toml
key = "crm"
name = "CRM"
version = "1.0.0"
description = "Sales and customer relationship management."

[plugins]
required = ["people", "organizations", "deals"]
recommended = ["timeline", "dashboard"]

[navigation]
home = "/"

[configuration]
packages = ["crm"]
```

A child blueprint extends it:

```toml
key = "freelancer"
name = "Freelancer"
version = "1.0.0"
extends = "crm"

[plugins]
recommended = ["booking", "quotes"]
exclude = ["trash"]

[configuration]
packages = ["freelancer"]
```

| Field | Meaning |
| --- | --- |
| `key` | Unique identifier. Lowercase letters, digits, `_` and `-`. |
| `name`, `version`, `description` | Shown in the installer. The description is optional. |
| `extends` | Key of a parent blueprint. Chains are resolved from the root down. An unknown parent or a cycle is an error. |
| `[plugins] required` | Modules that are always installed. |
| `[plugins] recommended` | Modules pre-selected in the installer. A module that is required is never also listed as recommended. |
| `[plugins] exclude` | Modules removed from the lists inherited from the parent chain, before this blueprint adds its own. Also removes runtime plugins with that key. |
| `[plugins] runtime` | Runtime plugins (`.aphelplugin`) the installer installs from the plugin bundle. Each entry is a key (`"br_public_data"`) or a table `{ key = "br_public_data", with = "enrichment" }`, installed only when the module named by `with` is enabled. Entries merge through `extends`; a child entry with the same key replaces the parent's `with`. |
| `[navigation] home` | Path of the home screen. |
| `[[navigation.sections]]` | Sidebar sections, each with a `key`, a `label` (a string, or a table of labels by language) and the `items` it contains. A section with the same key as an inherited one replaces its label and adds items. |
| `[[roles]]` | Roles created at install, each with a `key`, a `label` and a list of `permissions`. Permissions the build does not know are ignored, and the rest are granted at the organization scope. A role with the same key as an inherited one replaces its label and adds permissions. |
| `[configuration] packages` | Configuration packages applied right after installation. |

A navigation section and a role look like this:

```toml
[[navigation.sections]]
key = "sales"
label = { en = "Sales", pt-BR = "Vendas" }
items = ["deals", "people"]

[[roles]]
key = "account_executive"
label = "Account executive"
permissions = ["people.read", "deals.read"]
```

The blueprints that ship today define no roles. `crm`, `service_desk` and `retail` set the navigation home and sections, and their variants inherit them.

## Runtime plugins of a blueprint

Some capabilities live in runtime plugins rather than in modules, such as the data sources of `enrichment` (`br_public_data`) and the WhatsApp channel of Meta (`whatsapp_meta`). The blueprint lists them under `[plugins] runtime`, and the installer installs them right after the roles, before the configuration packages, with the first administrator as the actor. The packages come from the plugin bundle: the `plugin-bundle/` folder of the repository, shipped next to the binary and in the Docker image, or the folder in `PLUGIN_BUNDLE_DIR`. When several versions of a plugin are there, the newest is used. A plugin that is already installed is left as it is. `make plugin-bundle` copies the newest `<key>-<version>.aphelplugin` of every plugin the blueprints name from `../plugins/<key>/` into `plugin-bundle/` (`cargo run -p xtask -- plugins bundle --from <folder>` for another source).

If a package is missing or an install fails, the other plugins and the configuration packages are still applied, and the error appears in `GET /api/v1/blueprint` (`blueprint_plugins_failed`, listing each plugin). After adding the package, apply the blueprint again with `POST /api/v1/blueprint/configuration`.

## Configuration packages of a blueprint

The names under `[configuration] packages` are the keys of the templates embedded in the binary. For each one, `blueprints/<package>/config/<language>.json` holds the package in `en` and `pt-BR`. The installer applies them after the modules are enabled, and creates the blueprint's roles first. If applying fails, the installation still completes, and the error is shown by `GET /api/v1/blueprint`. An administrator with `settings.manage` can apply them again with `POST /api/v1/blueprint/configuration`. Applying twice changes nothing, because packages reconcile by stable key. See [Configuration packages](/_aphel/docs/admin/config-packages/).

:::note
The `blueprints/` directory is compiled into the binary. To add or change a blueprint you edit the files and rebuild. See [Installation](/_aphel/docs/admin/installation/).
:::
