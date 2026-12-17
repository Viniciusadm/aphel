---
title: Local connectors from a plugin
description: Receive files from the organization's watched folders and read local systems through a local connector, with the connectors.intake and connectors.source contributions and the connectors.query operation.
sidebar:
  order: 18
---

The `connectors` module links Aphel to programs installed on the organization's own computers (see [Local connectors](/_aphel/docs/admin/connectors/)). A plugin uses it in two ways: it **receives files** that people drop in a watched folder, and it **reads a local system**, such as an on-premises ERP database, without that system being reachable from the internet.

## Receive files from a folder

Contribute an intake to `connectors.intake`. Administrators can then point a watched folder at it.

```toml
[[contribute]]
point = "connectors.intake"
name = "acme_documents"
title = "ACME documents"
data = { label = "ACME documents", extensions = ["pdf", "xml"] }
```

`extensions` tells the connector program which files to send; leave it empty to receive every file. For each new file, Aphel stores it and calls your contribution with:

```json
{
  "connector_id": "…", "folder_id": "…", "file_id": "…",
  "name": "nota.xml", "relative_path": "2026/nota.xml",
  "checksum": "sha256 hex", "size": 1234
}
```

The call runs with the permissions of the person who created the connector (the file is stored in their name), limited by your plugin's capabilities. Read the content with `read-file(file_id)`, then answer what you did:

```json
{ "status": "accepted", "message": "Imported as invoice 123", "record_type": "acme.invoice", "record_id": "…" }
```

`status` is `accepted`, `pending` (kept for someone to review) or `rejected`; `message` is shown to administrators in the connector's file log. An error raised by the contribution is recorded as `error` with its message. The same content is never delivered twice from the same connector.

## Read a local system

Declare the source and the queries you need in `connectors.source`. The connector program runs only these statements, on a connection configured on its own computer:

```toml
[[contribute]]
point = "connectors.source"
name = "acme_erp"
title = "ACME ERP"
data = { label = "ACME ERP", kind = "firebird", queries = [
  { key = "companies", statement = "SELECT CODE, NAME, CNPJ FROM COMPANIES WHERE ACTIVE = 1" },
  { key = "company", statement = "SELECT CODE, NAME FROM COMPANIES WHERE CODE = :code", params = ["code"] },
] }
```

`kind` tells the program which driver to use. Parameters are named (`:code`) and must be listed in `params`.

Then call the operation (list it in the manifest's `operations`):

```rust
let result: serde_json::Value = ctx.invoke("connectors.query", json!({
    "source": "acme_erp",
    "query": "company",
    "params": { "code": 42 },
    "timeout_seconds": 8
}))?;
// { "rows": [ { "NAME": "…" } ] }
```

| Field | Notes |
| --- | --- |
| `source`, `query` | A declared source and one of its queries (`connector_unknown_source`, `connector_unknown_query`). |
| `params` | Only declared parameters are accepted. |
| `connector_id` | Optional: ask a specific connector; otherwise any online connector with the source configured answers. |
| `timeout_seconds` | 8 by default, up to 60. A route or hook has its own call time, so keep it short there; scheduled jobs can wait longer. |

Errors: `connector_offline` when no online connector has the source configured, `connector_query_timeout` when none answers in time, `connector_query_failed` with the source's own error. Up to 10,000 rows are returned. Aphel keeps the request in its log for 7 days, but not the rows: they are erased as soon as they are delivered.
