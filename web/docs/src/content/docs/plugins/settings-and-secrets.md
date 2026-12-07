---
title: Settings and secrets
description: Let administrators configure a plugin and store API keys safely, with setting types, validation, permissions and the secrets vault.
sidebar:
  order: 10
---

Settings let an administrator configure a plugin after it is installed, without changing its package. They are declared in the manifest, edited in the interface or through the API, and read by the backend.

```toml
settings_permission = "library.configure"

[[permissions]]
key = "library.configure"
label = "Configure the library plugin"

[[settings]]
key = "loan_days"
label = "Loan period (days)"
type = "number"
default = 14
min = 1
max = 90
group = "Loans"
help = "How long a book can be borrowed."

[[settings]]
key = "notify_overdue"
label = "Notify when overdue"
type = "boolean"
default = true
group = "Loans"

[[settings]]
key = "currency_display"
label = "Price display"
type = "select"
default = "symbol"
options = [
  { value = "symbol", label = "Symbol" },
  { value = "code", label = "ISO code" },
]
group = "Display"

[[settings]]
key = "catalog_url"
label = "Catalog URL"
type = "text"
group = "Catalog"

[[settings]]
key = "catalog_token"
label = "Catalog API token"
type = "secret"
group = "Catalog"
```

## Setting types

| `type` | Value | Validation when saved |
| --- | --- | --- |
| `number` | Integer | Must be an integer inside `min` and `max` when set. Decimals are not accepted. |
| `boolean` | `true` or `false` | Must be a boolean. |
| `text` | String | At most 1000 characters. |
| `select` | String | Must be the `value` of one of `options`. `options` is required for `select` and not allowed for other types. A `default` must be one of the options. |
| `secret` | String, write-only | Non-empty text of at most 8 KiB, or `null` to remove. Cannot have a `default`. |

Other keys: `label` (required), `help` (text under the input), `default` (not for secrets) and `group`. There is no `group` setting type: `group` is a text label. In the interface, a heading with that text appears before the first setting of each run of settings that share the same group, so keep settings of the same group next to each other.

Keys are lowercase, start with a letter and have at most 64 characters. A setting has no `required` flag; if your plugin needs a value, check for it and fail with a clear plugin error.

## Who can change settings

An administrator with `system.manage` can always read and change settings. Set `settings_permission` to a permission declared in your own `[[permissions]]` to let other users do it as well. Anything else answers `403 permission_denied`.

## Where they are edited

In **Settings**, **Integrations**, **Plugins**, each installed plugin with settings has a settings dialog. Numbers use a number input with the `min` and `max`, booleans a checkbox, selects a dropdown, text a text input, PEM identities a file input, and secrets/HTTP credentials a password input that shows whether a value is configured and offers to clear it. Leaving a non-secret input empty restores the default.

## API

| Endpoint | Description |
| --- | --- |
| `GET /api/v1/wasm-runtime/{key}/settings` | The settings with their current values. |
| `PUT /api/v1/wasm-runtime/{key}/settings` | Saves settings. Body: a JSON object of setting key to value. |

A GET answers `{ "data": [...] }`. Each item has this shape.

```json
{
  "key": "loan_days",
  "label": "Loan period (days)",
  "type": "number",
  "help": "How long a book can be borrowed.",
  "min": 1,
  "max": 90,
  "group": "Loans",
  "options": [],
  "value": 14,
  "configured": null
}
```

`value` is the stored value, or the default when nothing is stored, or `null`. For any sensitive setting, `value` is always `null` and `configured` is `true` or `false`. For other types `configured` is `null`.

A PUT validates every key you send against the declarations:

- A key that is not a setting of the plugin is refused: `is not a setting of this plugin`.
- A value of the wrong type or outside the limits: `must be a valid <type>`.
- A secret value that is not a non-empty text of at most 8 KiB (or `null`): `must be a non-empty text or null`.
- All problems are returned together as `422 plugin_settings_invalid` with a field entry per key.

Semantics: the non-secret settings you send **replace** the stored ones, so a non-secret key you leave out falls back to its default. `null` also restores the default. For secrets, a string stores a new secret, `null` removes it and leaving the key out keeps the current secret. The answer is the updated plugin. A successful PUT publishes the event `plugin.settings_updated` and writes an audit entry; secret values are recorded as `[redacted]`.

## Reading settings in the backend

The host function `settings-json` returns the effective settings as one JSON object: the defaults declared in the manifest overlaid with the stored values. Secrets are never included.

```js
const days = ctx.setting('loan_days') ?? 14
const all = ctx.settings()
```

In Rust, `ctx.setting::<i64>("loan_days")?` and `ctx.settings()?`.

The values the backend sees are those of the plugin catalog snapshot. A change made through the API reaches a running process after the catalog refresh, which is checked every few seconds (at most every two seconds per process).

## Secrets

Use a `secret` setting for anything you must not expose: API keys, tokens, signing secrets.

- Secrets are stored in the organization's secrets vault, encrypted with `APP_ENCRYPTION_KEY`, under the owner `plugin` / plugin key and the setting key as the name.
- They are never returned by the API: the settings endpoints only say whether a secret is configured. They are not written to logs, and audit entries record `[redacted]`.
- The backend reads one with `secret(key)` (JavaScript `ctx.secret('catalog_token')`, Rust `ctx.secret("catalog_token")?`). The result is the string, or `null` (`None` in Rust) when nothing is configured. Asking for a key that is not a declared `secret` setting fails with `404 plugin_secret_not_declared`.
- `secret` is available in every entry point, including hooks.
- Uninstalling the plugin deletes its secrets.

Handle secrets in plugin code with care. The plugin is trusted with its own secrets: it can send them to any host in `[http] allowed_hosts` or return them in a route response. A deferred effect stores its command as JSON. For external authentication, use `http_credential` references, which the backend resolves at execution. Do not copy secrets into command headers, URLs, bodies or context. A plain `secret` remains appropriate when the plugin itself needs the value; protected credentials are appropriate when only the backend should use it.

The vault is covered in [Security model](/_aphel/docs/plugins/security-model/) and for operators in [Security](/_aphel/docs/admin/security/).


## Client certificates (mTLS)

Use a `tls_identity` setting when an HTTPS endpoint requires a client certificate. The backend uses the identity on behalf of the plugin; `ctx.secret` cannot read it.

```toml
[http]
allowed_hosts = ["api.example.com"]

[[settings]]
key = "partner_certificate"
label = "Partner client certificate (PEM)"
type = "tls_identity"
tls_origins = ["https://api.example.com"]
```

`tls_origins` must contain at least one exact HTTPS origin, including a port if it differs from 443. Wildcards, credentials, paths other than `/`, queries and fragments are not accepted. The request must also pass `http.allowed_hosts` and the installation's outbound network policy. Redirects remain disabled.

An operator with access to the plugin settings uploads a `.pem` file in the settings dialog, or sends its contents as the setting value to `PUT /wasm-runtime/{key}/settings`. The PEM must contain the client certificate chain (leaf first) and its matching unencrypted private key, up to 8 KiB total. The backend validates that it can configure a TLS client before saving. No default is allowed. As with secrets, omitting the key preserves it, a string replaces it, and `null` revokes it. API responses only return `configured`; the material is encrypted at rest, with audit values redacted.

The credential uses a separate vault owner, `plugin_tls` / plugin key, so changing a setting to `secret` cannot expose a previously stored private key. It is never included in settings or job payloads and is removed on uninstall. Each request resolves the credential again and constructs its own TLS client: replacement or removal affects subsequent requests and job attempts without restarting. An already established connection is not revoked retroactively. Certificate expiry and acceptance are checked during TLS negotiation with the remote server; there is no expiry-alert UI in this implementation.

PFX/PKCS#12 files are not accepted directly by the current rustls-based client. Convert an A1 to PEM before upload; OpenSSL prompts for the PFX password:

```sh
openssl pkcs12 -in certificado.pfx -out identidade.pem -nodes
```

Keep the resulting private-key file restricted to the operator and remove it when no longer needed. This configures connection authentication, not XML/document signing.

JavaScript:

```js
const response = ctx.http.send({
  method: 'POST',
  url: 'https://api.example.com/documents',
  clientIdentity: 'partner_certificate',
  body: xml,
})
```

Rust:

```rust
let response = ctx.http().send(
    HttpRequest::new("POST", "https://api.example.com/documents")
        .client_identity("partner_certificate")
        .body(xml),
)?;
```

For durable HTTP effects, use the snake-case JSON field `client_identity`:

```js
ctx.deferEffect('send-document', {
  kind: 'http',
  method: 'POST',
  url: 'https://api.example.com/documents',
  client_identity: 'partner_certificate',
  body: xml,
})
```

The job stores only the reference and checks the current declaration, destination and credential on every attempt. HTTP effects have a 30-second attempt timeout and persist the result. Non-2xx responses and unknown outcomes must be handled explicitly by polling or a continuation. A timeout can leave the remote outcome unknown: implement reconciliation and use idempotency supported by the destination. The HTTP effect adds its existing stable `Idempotency-Key`; a remote endpoint must honor it for deduplication.


## HTTP authentication by reference

Declare a setting with `type = "http_credential"` and `http_origins = ["https://api.example.com"]`. In the plugin settings screen the administrator picks the authentication type (**Usuário e senha**, **Token** or **Cabeçalho com chave**) and fills one field per part. Through the settings API the value is a JSON string with one of these shapes:

```json
{"scheme":"basic","username":"sk_example","password":""}
{"scheme":"bearer","token":"example"}
{"scheme":"header","name":"X-API-Key","value":"example"}
```

When the service always uses the same type, declare it with `credential_scheme` and name the fields with `credential_labels`, so the administrator only sees the fields that matter:

```toml
[[settings]]
key = "consumer"
label = "Credencial da API"
type = "http_credential"
http_origins = ["https://api.example.com"]
credential_scheme = "basic"
credential_labels = ["Consumer key", "Consumer secret"]
```

The credential is encrypted under a dedicated `plugin_http` vault owner and cannot be retrieved with `ctx.secret`. Pass `authentication: "setting_key"` in JavaScript direct requests or deferred HTTP commands; Rust requests use `.authentication("setting_key")`. Only the reference is persisted in the job, and the credential and exact HTTPS origin are checked again at execution. Rotation/removal affects subsequent calls. Caller headers cannot override the header supplied by the credential. Standard inline authentication headers (`Authorization`, `Proxy-Authorization`, `Cookie`, `X-API-Key`) are rejected in deferred commands; use a reference for other secret headers as well. Network policy, host allowlists and disabled redirects still apply. mTLS and HTTP authentication references can be used together.


### A record's certificate

When the certificate belongs to a company or person of the organization (a Brazilian e-CNPJ in the [digital certificate vault](/_aphel/docs/admin/certificates/)), use it instead of uploading a copy. Declare the origins in `[http] certificate_origins`, require `certificates.use`, and pass `client_identity = "record:<record type>:<record id>"` in a direct request:

```rust
ctx.http().send(
    HttpRequest::new("POST", "https://auth.example.gov.br/authenticate")
        .client_identity(format!("record:organizations.organization:{firm_id}")),
)?;
```

The backend reads the certificate from the vault only for that request, with the permissions of the call: the caller must hold `certificates.use`, and each use is recorded as `certificate.used`. It is not available to deferred HTTP effects. An expired certificate or a record without one fails the request.

To hand the certificate to a service that keeps its own copy (an invoicing service, for example), use `send-certificate` instead (Rust `ctx.http().send_certificate(certificate, file_field, password_field, request)`, JavaScript `ctx.http.sendCertificate({ certificate, fileField, passwordField, url })`). The host rebuilds the PKCS#12 from the vault with a fresh random password and sends a `multipart/form-data` body with the file in `file_field` and the password in `password_field`; the plugin builds the rest of the request (method, URL, headers) without a body and never sees the key or the password. The origin must be in `certificate_origins` or be the HTTPS host of one of the plugin's `setting_hosts`, the same rules of `certificates.use` apply, and each export is recorded as `certificate.used` with `algorithm` `pkcs12_export`.

```rust
ctx.http().send_certificate(
    &format!("record:organizations.organization:{company_id}"),
    "file",
    "password",
    HttpRequest::new("POST", format!("{base}/api/v1/establishments/{id}/certificate"))
        .bearer(&api_key),
)?;
```

## Signing without exposing private keys

Use `type = "signing_identity"` and an explicit `signing_algorithms = ["rsa_pkcs1_sha256"]` list. Upload the same PEM format as mTLS. A `tls_identity` may also declare `signing_algorithms` to use its existing certificate for both purposes; mTLS alone never grants signing access. Standalone signing credentials have the separate vault owner `plugin_signing` and cannot be read with `ctx.secret`.

Call `ctx.signBytes('identity_key', 'rsa_pkcs1_sha256', data)` in JavaScript, or `ctx.sign_bytes("identity_key", "rsa_pkcs1_sha256", bytes)` in Rust. The result contains signature bytes in `value` and the public DER certificate chain in `certificates`. Input is capped at 1 MiB. Signing work runs off the async executor with bounded concurrency. Supported deterministic algorithms are RSA PKCS#1 v1.5 with SHA-256 or SHA-512, Ed25519, and explicitly enabled `rsa_pkcs1_sha1` for legacy protocols. SHA-1 is never enabled implicitly. The key must match the first certificate and all declared algorithms.

This API signs exact bytes. The fiscal plugin must still canonicalize XML, construct XML-DSig, calculate the reference digest and validate the resulting document against the relevant schema. The API does not claim to produce a complete fiscal document or validate its legal acceptability. The backend build needs OpenSSL development libraries; runtime images include libssl3.
