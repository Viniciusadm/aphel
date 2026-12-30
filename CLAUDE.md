# Aphel

Aphel is an open source platform for composing business systems from modules and plugins. The core knows no business domain: a blueprint (`back/installer/blueprints/<key>`) picks the modules, configuration and navigation of a system, and a blank system is valid. Today's product is the `crm` blueprint and its variants (freelancer, agency, real estate, consultancy, SaaS, B2B sales, retail); fields, workflow, automations and plugins adapt each installation without code changes.

It ships as one Go binary with the React app embedded. Each company (the "organization") has its own MySQL database. A process serves one company (`DATABASE_URL`) or many (`CONTROL_DATABASE_URL`, routed by host, with an operator console). What goes into the binary is listed in `back/modules/modules.go`.

Production exists: schema changes are always new migrations.

## Repository map

| Path | Contents |
| --- | --- |
| `back/` | The Go server (module `aphel`). Layout, rules and checks in `back/README.md`: read it before changing the backend |
| `back/modules/<key>` | One module each: `module.go` declares it, one file per use case, `store*.go` holds its SQL, `migrations/` its schema. `back/modules/modules.go` lists the compiled ones |
| `back/contracts/<name>` | What modules offer to each other: keys, types, interfaces, hooks and operations |
| `back/installer/blueprints/<key>` | Blueprints (`blueprint.toml`); their configuration packages are in `back/modules/config_packages/templates` |
| `back/openapi/{platform,console}.json` | API documents, edited together with the routes |
| `back/tools` | `limits`, `transactions`, `tokens` and the comparator `compare` |
| `web/` | React app: `src/app` (shell), `src/kernel` (web module system), `src/modules/<key>` (web modules), `src/features` (platform screens), `src/components` (UI), `src/sdk` (public web SDK), `src/console` (operator console), `src/api` (client and generated types) |
| `web/docs` | Public documentation site (Astro); pages in `src/content/docs/{start,using,admin,plugins,reference}`, served at `/_aphel/docs` |
| `sdk/rust/aphel-plugin-sdk`, `sdk/js/aphel-plugin-sdk`, `sdk/cli`, `sdk/js/aphel-ui` | SDKs and CLI for runtime plugins (own workspaces) |
| `docs/` | Only files the code or scripts rely on: generated `modules/hooks.md`, `plugins/host-catalog.md`, `ui/tokens.md`, backup scripts |
| `docker/`, `docker-compose*.yml` | Production image and local services |

Runtime plugins built for real customers live outside this repository (`../plugins/<name>`, own git repositories).

## Global decisions (do not reopen)

| Area | Decision |
| --- | --- |
| Backend | Go, standard library HTTP and `database/sql` (MySQL), no CGO; route → use case → store |
| Frontend | React 19 + TypeScript + Vite, embedded in the binary; Tailwind v4, in-house components on Radix, React Router 7, TanStack Query 5 and Table, react-hook-form + zod, i18next (pt-BR default, en) |
| Database | MySQL 8, one database per company, never rows of several companies in one table; no `organization_id` anywhere |
| Tenancy | Single mode (`DATABASE_URL`) or multi mode (`CONTROL_DATABASE_URL`); see Multi-tenancy |
| IDs and money | UUID v7 in `CHAR(36)`; `DECIMAL(18,2)` + ISO currency |
| Authentication | Web: opaque session in an `HttpOnly`/`SameSite=Lax` cookie, token hashed in the database. API: tokens `aphel_<prefix>_<secret>` with scopes in `Authorization: Bearer` |
| API | REST under `/api/v1`, every route described in `back/openapi`; the web generates its types with `openapi-typescript` |
| Events | Domain events written to an outbox in the business transaction, dispatched by the worker |
| Jobs | MySQL queue (`FOR UPDATE SKIP LOCKED`) + scheduler; `aphel serve`, `aphel worker`, `aphel serve --with-worker` |
| Files | Local disk or S3-compatible, downloads only through authenticated endpoints |
| Email | SMTP; Mailpit in development |
| Architecture | Modular monolith, no microservices |
| Tests | Go tests for rules and invariants (`make test`), `make probe`, and the comparator in `back/tools/compare` against the previous version for refactorings. The web has no test suite: `npm run typecheck`/`lint` |

## Working rules

- Code, comments, docs (`.md`), commit messages, API descriptions and JSON schemas in English. Every UI text through i18n in pt-BR and en.
- No explanatory comments or docstrings; only `TODO`/`FIXME` and directives tools require.
- Follow existing patterns and layering; read the neighbouring code before adding a new shape.
- Generated files are committed and regenerated, never edited by hand: `web/src/api/schema.d.ts`, module `api-types.d.ts` and `web/src/console/api-types.d.ts` (`make api-types`), `web/src/i18n/i18next.d.ts` (`npm run i18n:types`), `docs/modules/hooks.md`, `docs/plugins/host-catalog.md` and the SDK catalogs (`make catalog-docs`), the design token files (`make tokens`), `sdk/rust/aphel-plugin-sdk/src/bindings.rs` (`bindings.py`). A new module is added by hand to `back/modules/modules.go` and `web/src/modules/index.ts`.
- **Migrations:** production exists. A migration that was released is never edited; every schema change is a new migration of the table owner.
- **Checks:** `make lint` and `make test`. The web checks (`web/scripts/check-architecture.mjs`, part of `npm run lint`) compare counts with `web/scripts/architecture-baseline.json` and fail when one changes: raw controls, hand-made spinners, raw labels, direct UI package imports, ConfirmDialog bypasses, Radix-based components, imports between modules and domain words in the shell. `--details` lists the findings and `--write` saves a lower count.
- Public documentation goes to `web/docs/src/content/docs`; error codes are listed in `reference/errors.md`, settings in `admin/configuration.md`, commands in `admin/cli.md`.

## Platform rules

- Only the kernel and `wasm_runtime` (the plugin runtime) are always on; neither appears among the modules a company or operator can toggle. Every other module is optional and blueprints declare their own required modules.
- Modules and plugins depend on contracts, never on each other's internals. Each table has one owner; no SQL or foreign keys across owners. The kernel never reads a module's table and holds no domain words.
- **Data layer:** SQL lives only in stores (`store.go`, `store_*.go`). Handlers, use cases, hooks and workflows call store functions, with the context of the transaction when inside one.
- Capability modules have generic names (`workflow`, `tasks`, `assignment`); domain constants live in contracts.
- Open vocabulary: field types, reference kinds, entity traits, service actors and localized labels are open catalogs, never closed lists.

## Kernel

### Modules

- A module is one `module.Module` value: key, dependencies, tables, migrations, permissions, routes and extensions (hooks, operations, contracts, jobs, consumers, schedules, public events, widgets and others). Modules are ordered by their dependencies, and what a disabled module contributes is ignored.
- A module reaches another through `module.Extensions[T]`, a `module.Hook`, a `module.Operation` or a contract (`module.Provider`, `module.Require`).
- Enablement lives in `installed_modules`; module migrations are recorded in `module_migrations`. A module declares its dependencies on every module whose tables it references.
- CLI: `aphel modules list|doctor|uninstall <key> [--purge]`, `aphel org`, `aphel search`.

### Access and authorization

- The company, the actor and the application travel in the `context.Context`. `access.From(ctx)` gives the scope: user, role, expanded teams, permissions, API token, automation, enabled extensions.
- Authorization is an explicit check in the use case, never in the handler: an administrative permission, or the own, team or organization filter of a record permission.
- Permissions are constants in `back/permissions` (core) or in contracts. `/api/v1/system/*` needs `system.manage`.
- Unsafe requests need `X-Requested-With: aphel` except with a bearer token and on `/api/v1/public/*` and `/api/v1/hooks/*`. Sessions in `aphel_session`; API tokens act with permissions = scopes ∩ creator's permissions.
- Fields the actor cannot see are hidden from answers and refused in filters, sorting and writes. Personal data is flagged `is_personal`/`is_sensitive`; data subjects and retention live in `modules/privacy`.

### API conventions

- Item `{ data }`, list `{ data, meta: { total, page, per_page } }`; filters `filter[field][op]`, `include=`, optimistic locking with `If-Match`, rechecked in the transaction.
- Every error is a `fault` rendered as `{ "error": { "code", "message", "details" } }`; new codes go to `web/docs/src/content/docs/reference/errors.md`.
- Every route appears in `back/openapi`; a test in `back/server` compares both.

### Mutations, events and jobs

- Every business mutation publishes a domain event and writes an audit entry in the same transaction. Sensitive values become `"[redacted]"`.
- `outbox.dispatch` fans out one `event.consume` job per consumer (at least once, retried per consumer). Consumers and job handlers are idempotent.
- Jobs are enqueued inside the transaction that needs them. Schedules are cron expressions with seconds.
- Long user processes finish by publishing an event with `requested_by` in the payload.

### Records and entities

- One entity definition covers native, plugin and administrator entities; storage is a native table, host-generated `managed` columns or `dynamic` values. Keys are `<owner>.<entity>`; administrator objects are `custom.<key>`. Generic routes: `/api/v1/entities/{entity}/records`.
- Every write goes through the record pipeline (`back/records`): authorization → `saving` (filter) → write → `validating` (veto) → `saved` → event + audit → commit → `committed`; deletions run `deleting`/`deleted` with `restrict`/`clear`/`cascade` reference policies.
- Listing, filtering, sorting and search only through the query engine (`back/query`), validated against the entity registry.

### Organization data and configuration

- Company data lives in `organization_settings` (single row `id = 1`). The company and its first administrator are created only by the installer or by tenant provisioning; other users join by invitation.
- The environment holds infrastructure only (reference: `web/docs/src/content/docs/admin/configuration.md`). Public address, upload limit, file storage, webhooks, token limits and SMTP are organization configuration edited in the UI.
- Secrets only through `back/secrets` (encrypted with `APP_ENCRYPTION_KEY`); never returned by the API, logged or audited in clear.
- Files only through `back/storage` and authenticated endpoints.
- Without SMTP, sending fails with `mail_not_configured`. Email links use the saved public address, never the request `Host`.

### Mounts

Aphel's own paths are `/api` and `/_aphel` (`/_aphel/assets`, `/_aphel/shared`, `/_aphel/docs`, `/_aphel/health`, `/_aphel/health/ready`, `/_aphel/metrics`). The app is mounted at `organization_settings.mounts.app.base_path` (`/` or one segment) and always at `/_aphel/app`; `aphel mounts reset` puts it back at `/`. `back/webapp` resolves the mount, serves the routes of the app and falls back to `index.html` with `<meta name="aphel-base">`. On the web, links to app screens go through `appPath`/`appUrl` (`web/src/sdk/app-base.ts`).

## Multi-tenancy

Code in `back/tenancy` and `back/console`; guide `web/docs/src/content/docs/admin/multi-tenancy.md`.

- **Control plane:** the control database holds `tenants`, `tenant_hosts`, `operators`, `operator_sessions` and `operator_audit`; tenant databases are named `<control database>_<slug>`.
- **Routing:** hosts are mapped to tenants (reloaded every 5 s and after console changes). `CONSOLE_HOST` goes to the console, active tenants to their runtime; anything else answers `404 tenant_not_found` or `503 tenant_unavailable`.
- **Rules for new code:** the tenant travels in the `context.Context`. What must be remembered per tenant uses `tenant.NewLocal`, never a package variable. Package variables are only for code-level things (expressions, HTTP clients, compiled plugins by hash, environment settings).
- **Worker:** one worker per active tenant over a process-wide `WORKER_CONCURRENCY` limit shared in turn.
- **Provisioning and CLI:** `aphel tenants list|create|suspend|resume|delete|migrate`, `aphel console create-operator`, `aphel tenancy-check` (two throwaway tenants, fails on any leak). `aphel migrate` and boot migrations cover the control database and every tenant. Commands acting on one company take `--tenant <slug>` and refuse to run without it in multi mode.
- **Console:** `back/console` serves `/api/console/v1` (own OpenAPI) and the SPA on the `console` surface (`web/src/console`), with operator sessions in `aphel_console_session`, invitations by one-time link, tenant management, health, audit, the per-company plugin management switch (`tenants.plugin_management_enabled`) and operator management of a company's plugins and modules.

## Runtime plugins

Third parties ship `.aphelplugin` packages (`plugin.toml` + `backend.wasm` + `web/`), installed from the UI or API without rebuilding, handled by the required module `modules/wasm_runtime` (always enabled, not listed among modules). Guide: `web/docs/src/content/docs/plugins`.

- Contract: WIT world `aphel:plugin@1.0.0` in `sdk/rust/aphel-plugin-sdk/wit/plugin.wit` (the same file is in the JavaScript SDK). `1.x` only adds functions; existing records, enums and signatures are frozen. Changing the WIT needs `bindings.py`, `back/modules/wasm_runtime/guest` and a rebuild of the plugins installed in production.
- The host API exposes records only through the record engine, plus key-value, settings, secrets, outbound HTTP under the SSRF policy, clock, log, notifications, events, operations and files; never SQL. Calls run as actor ∩ plugin capabilities; events, schedules and public routes run as the installer.
- Manifests declare managed entities, fields, permissions, hooks, operations, events, routes, schedules, settings, automation actions, notifications, widgets, menus, site pages and UI plugins; installs show a consent dialog from a dry run and reconcile grants, fields and entities on upgrade.
- Writes from in-transaction hooks are refused (`plugin_write_in_hook`); retryable callbacks write only retry-safe changes or go through `defer-effect`.
- Backends are WebAssembly modules for `wasm32-wasip1`, run by `wazero` with a time limit per call and 64 MB per instance; compiled code is cached by the SHA-256 of `backend.wasm`. The registry rechecks `plugins_state.version` every 2 s per tenant. JavaScript backends are not supported.
- Module operations and hooks are offered to plugins by their declaration; a new one never changes the WIT. Catalog: `GET /api/v1/wasm-runtime/host-catalog`, `docs/plugins/host-catalog.md`.
- Web: enabled bundles load before the app router (`web/src/kernel/modules/wasm_runtime.ts`) and import shared modules through the import map (`/_aphel/shared/*.js`, built from `web/runtime` and `web/src/sdk/index.ts`). The public web SDK and `@aphel/ui` (`web/src/sdk/ui.ts`) only grow.

## Public site

The optional module `site` serves plugin pages at `organization_settings.mounts.site` (prefix `/s` by default, optional host). The kernel only knows the mount; content comes from the contributions of `contracts/site`, built by `wasm_runtime` from `[site]` in `plugin.toml` and `site/*.html`. `site` renders MiniJinja templates inside its theme (`modules/site/theme`), reads records with exposure filters and field projections, caches pages per tenant with tag invalidation, and provides SEO, sitemaps, redirects, themes, menus, languages, islands, customer accounts and previews. Guide: `web/docs/src/content/docs/plugins/site-pages.md`.

## Frontend

- The web is assembled by modules (`web/src/kernel/modules`): each `defineModule({ key, translations, register(app) })` in `web/src/modules/<key>` contributes routes, navigation, settings, record tabs, slots, filters, overrides, field types, widgets and commands, filtered by the modules enabled on the server. There are no central lists; a page never imports another module's tabs or actions.
- Platform screens live in `web/src/features/<feature>`, registered by the `kernel` web module. Record screens use the building blocks in `web/src/features/records`.
- API calls only through `web/src/api` (it unwraps `{ data }` envelopes; pages with `meta` stay whole) with generated types.
- Texts only through i18n: module namespace = key (`web/src/modules/<key>/i18n/<locale>.json`), kernel namespaces in `web/src/i18n/<locale>/<namespace>.json`.
- UI components in `web/src/components/ui` take no i18n, session or API; colors, radii, heights and shadows come from tokens (`web/src/sdk/tokens.css`). Forms use `Field`/`ToggleField`, never a bare label and input; structured values (CPF, CNPJ, CEP, phone, fiscal codes) use masked inputs. Dialogs, toasts and error boundaries come from `web/src/components/feedback`.
- **One component library.** Screens in the app, modules and plugins are built from `web/src/components/ui` (plugins import it as `@aphel/ui`; `@aphel/web-sdk` is for the rest of the platform). Raw `button`, `input`, `select`, `textarea`, `table` and `label` elements, `animate-spin`, and imports of `@dnd-kit`, `recharts`, `@tiptap` or Radix live only inside the library. When a screen needs something the library lacks, the component is added to the library (generic, tokens, exported in `web/src/sdk/ui.ts`), never built inside the module. Public pages (site, customer area) use the islands library in `web/islands/_shared`, served to plugin islands as `@aphel/portal-ui`; islands outside `_shared` hold no raw controls either (`web_island_raw_controls`).
- **No screen depends on another plugin.** Whoever has the data places the screen: a screen that only shows a plugin's data is that plugin's own record section or page; a screen of plugin A that needs plugin B's data inside it declares a place of its own (`useContractComponent`, `<Slot>`, `<PortalSlot>`, a backend `[[points]]` entry) with a fallback that works without it, and B extends A (`[uses] optional = ["a@1"]`) and fills it. A never names B. A capability many unrelated plugins can provide is a neutral contract (`person_lookup@1`), checked with `ctx.has_contract` only to change backend behaviour. Never an error or an empty tab for a missing plugin, never a call to another plugin's HTTP routes.
- **Radix is on its way out.** No new component is built on Radix; new ones use native elements or library components. Public props and types are the library's own, never derived from Radix types; `asChild` stays supported.
- **One choice per need:**

  | Need | Use | Not for new code |
  | --- | --- | --- |
  | Choose one value | `NativeSelect` (or `SelectField` with an options array); a searchable combobox when there are many items | `Select` (Radix) |
  | Error message | `Alert` | |
  | Neutral information | `Notice` | `Alert` with color overrides |
  | Tabs | `UrlTabs` / `TabsNav` (tab kept in the URL) | `Tabs` (Radix), unless the tab cannot live in the URL |
  | Screen title | `PageHeader`; `PageTitle` only on pages without the app header (public, error, setup) | |
  | Section title | `SectionTitle` | |
  | Confirmation | `ConfirmDialog` from `components/feedback` | `components/ui/confirm-dialog` |
  | Loading indicator | `Spinner`, `PageLoader`, `Skeleton` | `Loader2` + `animate-spin` |
- Screens are designed for the person doing the job every day: grouped by task, keyboard-first, plain errors that say how to fix them, no technical identifiers in front of people.
- On phones (below 768px) a screen top is at most three lines: the title with its actions as icons (`PageAction`), the search with a Filtros button, and an optional line of shortcut chips (`FilterBar`, `SegmentedControl mobile="chips"`); every other filter or option goes into a bottom sheet. The description is hidden.
- The console (`web/src/console`) starts instead of the app when the shell carries `<meta name="aphel-surface" content="console">`; it loads no plugins or modules.

## Commands

```bash
make up            # MySQL and Mailpit (docker compose)
make dev-back      # backend on 127.0.0.1:3001 (go run -C back ./cmd/aphel serve --with-worker for the worker too)
make dev-web       # Vite with /api proxied to the backend
make lint          # gofmt, vet, limits, transactions, tokens, oxlint, web checks, typecheck
make test          # Go tests
make probe         # platform invariants without a database
make api-types     # web types from the tenant and console OpenAPI documents
make build         # release build (web + bin/aphel)
(cd web && npm run i18n:types)   # i18n types after adding or moving JSON files
make web           # refresh the embedded app before testing a local binary
```

Local throwaway instances use their own database and a free port (3001 may be taken by other projects); `*.localhost` hosts resolve to 127.0.0.1 in Chrome, which makes multi mode testable with `CONSOLE_HOST=console.localhost`.

## Where to read more

- `web/docs/src/content/docs/start/architecture.md`: folders, layers, request path, pipeline, events, jobs.
- `web/docs/src/content/docs/admin/`: installation, configuration, CLI, operations, multi-tenancy, backup.
- `web/docs/src/content/docs/plugins/`: plugin manifest, host API, SDKs, site pages, UI plugins.
- `web/docs/src/content/docs/reference/`: REST API, errors, hooks, permissions, events, design tokens.
- `docs/modules/hooks.md` (generated hook catalog), `docs/plugins/host-catalog.md`, `docs/ui/tokens.md`.
