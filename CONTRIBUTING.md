# How to contribute to Aphel

Thank you for your interest! This guide explains how to set up the environment, validate and submit changes. By participating, you agree to follow the [code of conduct](CODE_OF_CONDUCT.md).

## Before you start

- **Bugs:** search the issues to see whether the problem has already been reported. If not, open one with the "Report a bug" template, with steps to reproduce and the version.
- **Features:** open an issue with the "Suggest a feature" template before writing a large amount of code, to align on the idea first.
- **Security:** do not open a public issue. Follow [SECURITY.md](SECURITY.md).
- Small changes (typos, documentation, obvious fixes) can go straight to a pull request.

## Environment

Requirements: Go 1.27, Node.js 24, Docker with `docker compose` and GNU Make. Rust is needed only for `sdk/` and `connector/`.

```bash
cp .env.example .env   # fill in APP_ENCRYPTION_KEY with: openssl rand -base64 32
make up
make dev-back
make dev-web
```

- `make up` starts MySQL 8.4 and Mailpit (emails at http://127.0.0.1:8025).
- `make dev-back` runs the backend at http://127.0.0.1:3001; `make dev-web` runs Vite at http://localhost:5173.
- On an empty database, the first access opens the installation assistant.

Ports in use and other details: the Development section of the [README](README.md#development).

## Checks

```bash
make lint
make test
```

| Command | What it runs |
| --- | --- |
| `make lint` | gofmt, `go vet`, the limits of size, imports and SQL, the use of transactions, design tokens, oxlint, the web checks and TypeScript type checking |
| `make test` | The Go tests. Those that need MySQL run when `APHEL_TEST_DATABASE_URL` is set, and skip otherwise |
| `make probe` | Platform invariants without a database. Run it after changing access filters, hook order, the entity registry, operations or event actors |
| `make fmt` | Formats the Go code |
| `make api-types` | Regenerates the web API types from the OpenAPI documents |

The comparator in `back/tools/compare` sends the same requests to two versions of the server and reports every difference. The **Compare** workflow runs it against the commit you choose.

CI runs the same checks and tests, verifies that the generated files are up to date, and builds the web app and the TypeScript SDK. A PR is only accepted when everything is green.

If you changed an API route or its types, also edit the document in `back/openapi/` (a test fails when it does not match the routes) and run `make api-types`.

Generated files are committed and regenerated with their command, never edited by hand.

## Branches and commits

- Create a branch from the main branch following the `<type>/<short-name>` pattern, for example `feat/tag-filter`, `fix/kanban-order` or `chore/update-deps`.
- Commit messages in the `<type>: <description>` format, in English, in the imperative mood:
  - `feat:` new feature or visible behavior change.
  - `fix:` bug fix.
  - `chore:` maintenance, dependencies, build, CI, documentation, refactoring without behavior change.
- Examples: `feat: export organizations to XLSX`, `fix: make the Kanban total respect the owner filter`.
- Prefer small, cohesive commits. Do not mix a large refactoring with a bug fix.

## Pull requests

1. Keep the PR focused on one subject. Smaller PRs are reviewed faster.
2. Fill in the PR template: what changes, why, how to test, and screenshots when there is a visual change.
3. Update the affected documentation (`web/docs/src/content/docs`, `back/README.md`, `README.md`).
4. Run `make lint` before opening it.
5. Database changes always go in a new migration of the table owner (`back/modules/<key>/migrations`). Never edit a migration that was already released: installations check it.
6. Respond to review comments with new commits; squashing, if needed, is done on merge.

## Code rules

The project follows simple rules, which the review checks (the full list is in [`CLAUDE.md`](CLAUDE.md)):

- **Everything in English in the code:** names of variables, functions, types and files. Texts the user sees always go through translation (i18n) and must exist in both supported languages, Brazilian Portuguese and English: `web/src/i18n/<locale>/<namespace>.json` and `web/src/modules/<key>/i18n/<locale>.json`. No hardcoded text in components.
- **No explanatory comments and no docstrings.** The code should explain itself through good names and good structure. Only `TODO`/`FIXME` and directives required by some tool are allowed.
- **Core and modules:** the kernel knows no business domain. Business features are modules (`back/modules/<key>`) that depend on contracts, never on each other's internals. Each table has one owner, with no SQL or foreign keys across owners.
- **Layers** (details in [`back/README.md`](back/README.md)): route → use case → store. SQL lives only in the stores of the owner (`store.go`, `store_*.go`). An interface in front of a store only when there are two implementations or a fake is needed.
- **One database per company:** never put rows of several companies in one table; there is no `organization_id` tenant column and no tenant filter in queries. The company travels in the `context.Context`; what must be remembered per company uses `tenant.NewLocal`, never a package variable.
- **Authorization in the use case:** the use case checks the permission explicitly. Hiding a button on the frontend is not authorization. Core permissions go in `back/permissions`, module permissions in their contract.
- **Writes, events and audit:** record writes go through the record pipeline, and every business change writes the domain event and the audit entry in the same transaction.
- **API:** REST at `/api/v1`, every route described in `back/openapi`; items as `{ "data": ... }`, lists as `{ "data": [...], "meta": { "total", "page", "per_page" } }`, errors as `{ "error": { "code", "message", "details" } }`. Unsafe requests require the `X-Requested-With: aphel` header, except with a bearer token and on public and incoming webhook routes.
- **Lists and custom fields** go through the record engine (`back/query`, `back/records`); never build SQL with text coming from the user. Guide: [architecture](web/docs/src/content/docs/start/architecture.md).
- **Frontend:** domain screens in `web/src/modules/<key>`, platform screens in `web/src/features/<feature>`; API calls only through `web/src/api` (generated types); base components in `web/src/components/ui`; record screens reuse the blocks from `web/src/features/records`.

## Contribution license

Aphel is distributed under the [GNU AGPL v3.0 or later](LICENSE) (`AGPL-3.0-or-later`). By submitting a contribution, you agree that it will be distributed under the same license and declare that you have the right to submit it.
