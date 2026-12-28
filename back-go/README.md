# Aphel server (Go)

## Layout

| Path | Holds |
| --- | --- |
| `contracts/<name>` | What modules offer to each other: keys, types, interfaces, hooks and operations. No SQL, no logic beyond the types. |
| `modules/<name>` | One module: `module.go` declares it, one file per use case, `store.go` (or `store_*.go`) holds its SQL. |
| `records`, `query`, `fields`, `crud`, `entities` | The record engine shared by every module. |
| `module` | Declaration of modules, extensions, hooks, operations and contracts. |
| `cmd/aphel`, `cli` | The commands of the binary and what they share: options, `--tenant`, settings and connections. |
| `migrate`, `installer`, `modadmin`, `system` | Migrations, first installation, module administration, health and upgrades. |
| `tenancy`, `console`, `isolation` | Many companies on one server: hosts, databases and runtimes, the operators' console and the check that companies never see each other. |
| `openapi` | The documents of the API, edited by hand together with the routes; a test in `server` holds one to the other. |
| `tools/compare` | Runs a scenario against the Rust and the Go servers and compares answers, rows and queries. |

## Rules

- A request goes through at most three steps: route, use case, store.
- A module never imports another module. It imports `contracts/<name>` and reaches the other side through `module.Extensions[T]`, a `module.Hook` or a `module.Operation`.
- SQL lives only in stores.
- Tenant, actor and application travel in the `context.Context`. No global state; what must be remembered per tenant uses `tenant.NewLocal`.
- Everything inside a transaction uses the context the transaction gives: `db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {…})`. That context carries the connection; the one from outside asks the pool for another and freezes the server when many requests write at once. `tools/transactions` checks it.
- What is shared by all requests is read with `tenant.Hold`. A transaction never fills a shared value and never waits for one.
- Lists come from the shared engine. A module writes its own listing only when it does not list records.
- Related rows are loaded in one query for the whole page, never one per row.
- Functions have at most 80 lines and files at most 500.
- Behaviour seen from outside equals the Rust server: paths, status, bodies, messages, events, audit, jobs. The comparator is the judge, and a route never runs more queries than in Rust.

## Checks

```
go vet ./... && go test ./...
cd tools && go vet ./... && go run ./limits && go run ./transactions && go run ./tokens -check
```
