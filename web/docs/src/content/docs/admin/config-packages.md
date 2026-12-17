---
title: Configuration packages
description: Export, validate, plan and apply portable configuration between installations, without touching business data.
sidebar:
  order: 7
---

A **configuration package** is a JSON file that carries how an organization is set up, never its data. You can export the configuration of one installation and apply it to another, install a ready-made template, or keep a copy as a baseline. The feature belongs to the `config_packages` module and needs the `settings.manage` permission.

Open Settings, Configuration packages. It has three tabs: Export, Install and History.

## What a package carries

A package is a JSON object with the format `aphel-config`:

```json
{
  "format": "aphel-config",
  "format_version": 1,
  "min_aphel_version": "0.1.0",
  "name": "Agency",
  "description": "For marketing, design and development agencies.",
  "author": "Aphel",
  "locale": "en",
  "sections": {
    "fields": [],
    "workflow": []
  }
}
```

| Field | Meaning |
| --- | --- |
| `format`, `format_version` | Must be `aphel-config` and a version this Aphel reads (currently up to 1). |
| `min_aphel_version` | The oldest Aphel that can apply the package. A newer requirement is rejected (`aphel_too_old`). |
| `id`, `version` | Optional. A package with both can be installed and updated as a versioned package. |
| `name` | Required, 1 to 140 characters. |
| `description`, `author` | Optional, up to 2000 and 140 characters. |
| `locale` | `en` or `pt-BR`. |
| `sections` | The content, grouped by section. |

A package can be at most 2 MB, and unknown top-level keys are rejected.

### Sections

Each section is owned by a module. If the module is disabled, the section is skipped when you plan or apply. `GET /api/v1/config-packages/sections` lists the sections the installation can carry, in installation order. The build includes these keys:

| Section | Carries |
| --- | --- |
| `fields` | Custom fields and their options |
| `workflow` | Pipelines and stages |
| `lost_reasons` | Lost reasons |
| `stage_guidance` | Guidance shown on stages |
| `task_types` | Activity types |
| `deal_member_roles` | Deal team roles |
| `currencies` | Enabled currencies and rates |
| `tags` | Tags |
| `layouts` | Record form layouts |
| `views` | Organization saved views |
| `dashboard` | The default dashboard |
| `custom_objects` | Custom record types |
| `validation_rules` | Validation rules |
| `lifecycle` | Lifecycle transitions and disqualification reasons |
| `scoring_models` | Lead scoring models |
| `assignment_rules` | Lead distribution rules |
| `approval_policies` | Approval policies |
| `automations` | Automations |
| `sequences` | Email sequences |
| `email_templates` | Email templates |
| `proposals.templates` | Proposal templates |
| `price_lists`, `discount_limits` | Price lists and discount limits |
| `line_items` | Line item settings |
| `forecast` | Forecast settings |
| `pipeline_renewals` | Renewal pipelines |
| `call_outcomes` | Call outcomes |
| `roles` | Roles and the scope of the permissions the package lists (members are not carried) |
| `teams` | Teams and their parent team (members are not carried) |
| `business_calendars` | Business hours, closed days and the teams that follow each calendar |
| `services` | Service catalog |
| `sla_policies` | SLA policies |
| `knowledge_articles` | Knowledge base articles, as drafts or published |
| `ai` | AI provider profiles, their models and the routing of tasks |
| `ai_field_rules` | Fields the AI fills |
| `finance_plans` | Recurrence plans of the finance module |
| `ai_agents` | AI agents |
| `ai_knowledge_rules` | Rules taught to the AI |
| `bots` | Bots and their menus |
| `dashboard_boards` | Dashboard boards |

### Service desk and AI sections

These sections carry the setup of a service desk. Items in them point to each other by key: a service names its team, an SLA policy names services, teams and a business calendar, a bot names an AI agent. A key must exist in the same package or already exist in the organization, otherwise the plan reports an issue.

| Section | Item | Notes |
| --- | --- | --- |
| `roles` | `{ key, name?, grants: { <permission>: own\|team\|organization } }` | Matched by role key (`manager`, `member` or a custom key). Only the permissions listed are set or changed; the others the role already has stay. A new role needs `name`. The administrator role cannot be changed (`role_locked`); unknown permissions (`unknown_permission`) mean the module that provides them is off. Administrative permissions are always organization-wide. Applied before every other section. |
| `teams` | `{ key, name, parent? }` | `parent` is the key of another team. Members are never added or removed. Reference kind `teams.team`. |
| `business_calendars` | `{ key, name, timezone, weekly_hours: [{ weekday, start, end }], closures: [{ date, name, yearly }], teams: [team keys], default }` | `timezone` is an IANA name such as `America/Sao_Paulo`, `weekday` goes from 1 (Monday) to 7, dates are `YYYY-MM-DD`. A team can follow only one calendar. At most one calendar is `default`; applying never removes the default flag from the current default calendar, and a new calendar becomes the default when the organization has none. Reference kind `business_calendar.calendar`. |
| `services` | `{ key, name, description?, team?, default_priority, execution_mode, required_info: [lines], ai_instructions? }` | `default_priority` is `low`, `normal` (default), `high` or `urgent`; `execution_mode` is `manual` (default), `assisted` or `autonomous`. Export carries active services only; applying a package to an archived service brings it back. Reference kind `service_catalog.service`. |
| `sla_policies` | `{ key, name, record_type, match_rules: { field: [values] }, calendar?, paused_stages: ["pipeline/stage"], targets: [{ metric, minutes, warning_percent, critical_percent }], position, active }` | `record_type` must have stages. In `match_rules`, values of team, service, calendar, pipeline and stage fields are keys; other fields (priority, channel) keep their own values. `metric` is `first_response` or `resolution`. Reference kind `sla.policy`. |
| `knowledge_articles` | `{ key, title, summary?, body, team?, published }` | The content is written to the draft. With `published: true` the article is also published in the same transaction, without an approval step; the revision and the publication record the reason `config_package`. `published: false` never withdraws an article that is already published. Reference kind `knowledge.article`. |
| `ai` | `{ profiles: [{ key, name, protocol, base_url?, is_active, models: [{ model, label?, capabilities, input_price?, output_price?, audio_minute_price? }] }], routes: [{ target, models: [{ profile, model }], enabled }] }` | `protocol` is `openai_compatible`, `anthropic` or `plugin:<key>` (a provider plugin). A route `target` is `tier:<level>` or `task:<task>`, and each model names a profile key. The API key never goes in a package: add it to each profile after installing. When `routes` is present, it replaces the current routes. |
| `ai_field_rules` | `[{ record_type, field, kind, instructions?, threshold, enabled }]` | `kind` is `classify`, `extract` or `identify`; `threshold` goes from 0 to 100. |
| `finance_plans` | `[{ name, amount_field, day_field?, default_day?, days_ahead? }]` | A plan creates one receivable per company each month from the custom field `amount_field`; plans are matched by name. |
| `ai_agents` | `{ key, name, record_type, instructions?, conditions?, tools, success_conditions?, requires_approval, max_steps, tier, position, enabled }` | `tier` is `fast`, `strong` or `long_context`. In `conditions` and `success_conditions`, a condition on a field that points to a keyed item (for example a ticket's `service_id`) takes the item's key, such as `{ "field": "service_id", "operator": "eq", "value": "termination" }`; it becomes the id when the package is applied and a key again on export. A key found neither in the package nor in the organization is `unknown_reference`. Reference kind `ai_agents.agent`. |
| `ai_knowledge_rules` | `{ key, text, scope?, target? }` | `scope` is `all` (the default), `agent`, `service` or `task`; `target` is the key of the agent or service, or the AI task. A rule someone removed is not brought back, and a changed text shows as an update to decide on. |
| `bots` | `{ key, name, position, enabled, definition }` | `definition` holds the greeting, menus, options and profiles. An option that talks with an AI agent names it with `"agent": "<agent key>"`. Channels are not carried: a new bot serves every channel, and an existing bot keeps its channels. |
| `dashboard_boards` | `{ key, name, team?, period, rotation_seconds, refresh_seconds, pages: [{ title, widgets: [{ key, size, settings? }] }] }` | Named boards for wall screens. Without `team` the board covers the whole organization. `size` is `small`, `medium` or `large`; `period` is any preset except `custom`. Paired screens are not carried: pair them and pick the board on each screen. Reference kind `dashboard.board`. |

## Stable keys

Items in a package are referenced by **stable keys**, never by database id. A key is an identifier of up to 64 characters. When you export an item that has no key yet, Aphel derives one from its name (and adds a numeric suffix if it clashes), and it keeps that key from then on. When a package is applied, items are matched by key:

- A key that does not exist yet creates the item.
- A key that exists is compared with the package and updated if it differs.

This makes packages **idempotent**: applying the same package twice changes nothing the second time. It also means you can edit an exported package by hand, as long as you keep the keys.

## Export

On the Export tab, choose the sections and optionally a name, description and author, then download the file. Without a selection, all sections are exported. The API is `POST /api/v1/config-packages/export` with optional `sections`, `name`, `description`, `author` and `locale`.

An export contains only portable settings. No contact, company or deal is exported.

## Validate, plan and apply

Installing is a two-step flow so that you always see what will change before anything is written.

1. **Plan.** Send the package (or a template key) to `POST /api/v1/config-packages/plan`. Nothing is written. The answer says whether the package is valid, with `issues` that have paths such as `sections.fields.0.type`. When it is valid, it lists one item per field, pipeline, stage, lost reason, activity type, tag, layout, view and dashboard with an action, and a `fingerprint`:

   | Action | Meaning |
   | --- | --- |
   | `create` | The key does not exist yet |
   | `update` | The key exists and differs |
   | `unchanged` | The item already matches |
   | `skip_conflict` | The change cannot be applied as is, for example because the installation holds data that conflicts. It carries a `conflict` with a code and message, and it is skipped unless it is resolvable and you decide `apply` |

   Sections of disabled modules are listed in `skipped_sections`. References to fields of a disabled module (in a layout, a view column or sort, a stage requirement) are removed before validation and listed in `skipped_fields`. A view whose filter uses such a field is left out.

2. **Apply.** Send the same package or template together with the `fingerprint` to `POST /api/v1/config-packages/apply`. Optionally add `decisions`, a map from conflicting item to `apply` or `skip`. The plan is applied in one transaction. If the organization changed after the plan, Aphel answers `409 plan_outdated` and you plan again. The application publishes `config_package.applied`, writes an audit entry and records the installation in the history.

In the app, the Install tab accepts an uploaded `.json` file (up to 2 MB) or a ready-made template, shows the plan, and asks you to confirm.

## Templates

Templates are packages embedded in the binary, one set per blueprint (`crm`, `freelancer`, `agency`, `real_estate`, `saas`, `sales`), each in `en` and `pt-BR`. `GET /api/v1/config-packages/templates` lists them, and `GET /api/v1/config-packages/templates/{key}` returns one. If the language you ask for is not available, another one is used. The installer applies the template of the chosen blueprint automatically. See [Blueprints](/_aphel/docs/admin/blueprints/).

## History

`GET /api/v1/config-packages/installs` lists every installation, newest first, and `GET /api/v1/config-packages/installs/{id}` returns one with the package that was applied.

## Versioned packages

A package that carries an `id` and a `version` can be installed through the versioning endpoints, which keep a snapshot of each item:

- `GET /api/v1/config-package-versions` lists the installed versions.
- `POST /api/v1/config-package-versions/compare` compares a package version with the installed one. Each item gets a status (`added`, `changed`, `removed`, `unchanged`), whether it was changed locally since installation, and the resulting plan. Items changed both by the package and locally are conflicts that need a decision.
- `POST /api/v1/config-package-versions/apply` installs or updates the package. Conflicts follow `resolutions`, and the default `keep_local` keeps your local version of the item.

## What installing never does

- It **never deletes** anything. Items missing from a package are left alone.
- It **never touches business records**: contacts, companies, deals, notes, files and users are not read or written.
- It never carries or changes secrets and credentials.
- It never applies sections of modules that are disabled.
- It never writes before you confirm: planning is read-only, and applying requires the plan fingerprint.

For a full copy of an installation including its records, use a full export instead. See [Backup and restore](/_aphel/docs/admin/backup-and-restore/).
