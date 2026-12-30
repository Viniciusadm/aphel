# Comparator

Sends the same requests to two Aphel servers, each with its own copy of the same database, and reports every difference in status, body, headers, stored rows and number of queries.

```
go run ./compare -left <rust binary> -right <go binary> -work <folder> -mysql 127.0.0.1:3306 compare/scenarios/*.json
```

- The MySQL user needs to create databases and users, change global variables and read `performance_schema`. `COMPARE_MYSQL_PASSWORD` holds its password. Use a throwaway server: the general log is turned on during the run.
- `scenarios/setup.json` prepares the database and runs only on the left. The result is kept in the work folder and rebuilt when the binary or the setup changes.
- Every step needs `expect`, the status of the left side, so a scenario that stops exercising what it should is reported.
- `"expect": -1` accepts whatever the left answers. It is for scenarios generated from plugin manifests.
- `"package": "example.aphelplugin"` uploads the file of that name found in `<packages>/left` or `<packages>/right`, because each server runs plugins built for it. `-packages` names the folder.
- `finance_plugins` and `crm_operations` install `crm_probe.aphelplugin`: `compare/probe/crm.toml` as `plugin.toml` with the backend of `compare_probe`.
- `esign` and `document_library_plugins` install `compare_probe.aphelplugin`, built from `compare/probe` for each server. It calls host operations and answers as a signature provider. `esign` also needs a local SMTP server on `127.0.0.1:2597`.
- `"save": {"id": "data.id"}` keeps a value of the answer for the next steps; `"Location:state"` takes a parameter of the redirect.
- `{"worker": true}` starts the worker on both sides and waits for the queue to empty. Schedules are disabled.
- `{"sql": "INSERT ..."}` runs one statement on both databases, to prepare what no route writes, such as a scheduled job or an old date.
- `{"answers": [{"text": "..."}, {"object": {...}}, {"tools": [...]}, {"status": 500, "body": {...}}]}` queues what the fake external service answers next. Its address is `{{service}}` and the key that tells the sides apart is `{{service_key}}`. It speaks as an Anthropic or OpenAI-compatible provider by path, and what each side sent to it is compared.
- Generated ids are tied in pairs: an id of the left must always correspond to the same id of the right. Times may differ by 10 seconds.
- `50` and `50.0` are the same number.
- More queries on the right is a difference. Fewer is not.
- `accepted.json` lists the differences already read and accepted, by scenario, step and place. They are printed as `ACEITA` and do not fail the run. `-accept` adds every difference found to the file: read them before committing it.
- The exit code is 0 without new differences, 1 with new differences and 2 when the comparison could not run.
- `compare/all.sh <rust binary> <go binary> <folder> [lanes] [flags]` runs each scenario alone, on a fresh copy of the database, in parallel lanes. It leaves out the scenarios that need a plugin package, an e-mail server or a fake of Google, Microsoft or WhatsApp.

A step with `load` measures speed instead of comparing: each server in turn answers the same request for `seconds` with `connections` at a time. It is a difference when Go serves less than 90% of what Rust serves. `compare/load` has the scenario used by the CI. A `sql` step with `load` prepares rows without comparing them.

The Rust server also asks `webhooks.outgoing` to handle events such as `plugin.installed`, which are not public and are never delivered. The Go server does not, and those jobs are left out of the comparison.

Four behaviours of the Rust server depend on timing and are not reported:

- The worker may lose the completion of a job in a deadlock. On the left side only, a job locked for 8 seconds is marked as finished, with a notice.
- While the cache of active automations loads, events are delivered to `automations.trigger`, which ignores them. A finished delivery of that consumer may exist on one side only.
- Caches that expire are renewed by whichever request comes next. A query that disappears when the same GET is repeated is taken as the loading of a cache and left out of the count.
- Requests to dispatch events are merged by second of the clock, so the number of `outbox.dispatch` jobs may differ. The events themselves are compared.

The finance module of the Rust server takes the current day in UTC, so a payment entered after 21:00 in Brazil is dated the next day. The Go server uses the time zone of the organization. The scenarios that pay entries set that time zone to UTC, where both agree.
