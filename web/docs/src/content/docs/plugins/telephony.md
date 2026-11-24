---
title: Telephony from a plugin
description: Connect a phone provider or PBX with a plugin, report calls with the telephony.event operation and hand the recording over for transcription.
sidebar:
  order: 17
---

Aphel does not ship a phone provider. A plugin connects one: it receives the provider's webhooks on a public route, reports each call to the `telephony` module and hands the recording over as a file. From there Aphel does the rest without knowing the provider: it logs the call on the timeline, finds the caller by phone number, opens a ticket for inbound calls (with the `tickets` module), transcribes the recording and lets the AI fill the ticket. See [Service desk](/_aphel/docs/using/service-desk/#tickets-from-phone-calls).

## What the plugin declares

```toml
requires = ["tasks.read", "tasks.create", "tasks.update", "people.read", "organizations.read"]
operations = ["telephony.event"]

[http]
allowed_hosts = ["api.voip.example.com"]

[[settings]]
key = "webhook_secret"
label = "Webhook secret"
type = "secret"

[[routes]]
method = "POST"
path = "/webhooks/calls"
public = true
```

- `telephony.event` writes calls as activities, so the plugin needs the activity permissions. Finding the caller by phone number reads contacts and companies with the plugin's own permissions: without `people.read` and `organizations.read` the call is logged without a caller.
- `allowed_hosts` lists the host the recordings are downloaded from.
- The public route has no signed-in caller. Check the request yourself, for example with a shared secret (see [Public routes](/_aphel/docs/plugins/routes/#public-routes)).

## `telephony.event`

| Field | Required | Meaning |
| --- | --- | --- |
| `provider` | yes | The plugin's key, or `<plugin key>.<name>` when the plugin connects several accounts or providers. A plugin can only report calls under its own key. |
| `provider_call_id` | yes | The provider's id of the call. |
| `direction` | no | `inbound` or `outbound`. |
| `phone_number` | no | The other party's number. For an inbound call without `record_type`/`record_id`, Aphel looks for the person or company with this number and links the call to it. |
| `outcome_key` | no | A call outcome. Without it, the first active outcome that counts as connected is used when `duration_seconds` is above 0, otherwise the first one that does not. |
| `duration_seconds` | no | Length of the call. |
| `recording_url` | no | An http(s) address where people can listen to the recording. |
| `recording_file_id` | no | A file stored in Aphel with the recording. It must exist and be audio. Setting it starts the transcription. |
| `record_type`, `record_id` | no | The record the call belongs to, when the plugin already knows it. |
| `occurred_at` | no | When the call happened, RFC 3339. |

The operation is an upsert keyed by `provider` and `provider_call_id`. The first event of a call logs it (event `call.logged`); every later event with the same id updates only the fields it carries (event `call.updated`). Send one event when the call ends and another when the recording is ready, or one per provider callback; both work. The answer is the call activity, with its `id`.

## Handing over the recording

A route only receives JSON, so the plugin downloads the recording from the provider and stores it with `upload-file`, attached to the call activity (record type `tasks.task`). Then it reports the file id:

```rust
use aphel_plugin_sdk::{Ctx, Plugin, PluginError, Request, Response, Result, export_plugin, json};
use serde_json::Value;

const PROVIDER: &str = "voip_demo";
const ACTIVITY: &str = "tasks.task";

struct Voip;

fn text<'a>(body: &'a Value, key: &str) -> Option<&'a str> {
    body.get(key).and_then(Value::as_str)
}

impl Plugin for Voip {
    fn on_route(&self, ctx: &Ctx, request: &Request) -> Result<Response> {
        if !request.is("POST", "/webhooks/calls") {
            return Err(PluginError::not_found("route_not_found", "No such route."));
        }
        let expected = ctx.secret("webhook_secret")?;
        let token = request.query.get("token").and_then(Value::as_str);
        if expected.is_none() || token != expected.as_deref() {
            return Err(PluginError::forbidden("invalid_token", "Unknown sender."));
        }
        let body = &request.body;
        let call_id = text(body, "call_id")
            .ok_or_else(|| PluginError::field("missing_call", "call_id", "Send the call id."))?;
        let activity: Value = ctx.invoke(
            "telephony.event",
            json!({
                "provider": PROVIDER,
                "provider_call_id": call_id,
                "direction": text(body, "direction"),
                "phone_number": text(body, "from"),
                "duration_seconds": body.get("duration"),
            }),
        )?;
        if let (Some(url), Some(activity_id)) = (text(body, "recording_url"), text(&activity, "id")) {
            let audio = ctx.http().get(url)?;
            if !audio.is_success() {
                return Err(PluginError::new("recording_unavailable", "The recording could not be downloaded."));
            }
            let file = ctx.upload_file(ACTIVITY, activity_id, &format!("{call_id}.mp3"), &audio.body)?;
            ctx.invoke::<Value>(
                "telephony.event",
                json!({
                    "provider": PROVIDER,
                    "provider_call_id": call_id,
                    "recording_file_id": text(&file, "id"),
                }),
            )?;
        }
        Ok(Response::ok(json!({ "received": true })))
    }
}

export_plugin!(Voip);
```

Things to know:

- **Audio formats.** Files stored through `upload-file` go through the file API's type check, which accepts MP3, M4A, OGG, WAV and WebM audio.
- **Time limit.** A route has 10 seconds. A long recording may not download in time; in that case answer the webhook first and fetch the recording on the provider's "recording ready" callback, which usually comes separately.
- **Transcription.** When `recording_file_id` is set and the **Transcrever gravações de ligações** setting of the `telephony` module is on, a background job transcribes the file with the AI task `ai.transcribe`, stores the text on the call and publishes `call.transcribed`. By default the audio file is deleted afterwards (**Guardar a gravação depois de transcrita** keeps it). Without an AI module or with the setting off, the call shows the transcript status `skipped`.
- **Retries.** Providers retry webhooks. Because the operation is keyed by `provider_call_id`, repeating an event updates the same call instead of logging a second one.

## Events

| Event | When | Payload highlights |
| --- | --- | --- |
| `call.logged` | First event of a call | `activity_id`, `direction`, `outcome_key`, `duration_seconds`, `provider`, `provider_call_id`, `record_type`, `record_id` |
| `call.updated` | A later event changed something | the same, plus `changes` |
| `call.transcribed` | The recording was transcribed | `activity_id`, `call_id`, `direction`, `record_type`, `record_id`, `transcript` (first 2,000 characters) |

Plugins can subscribe to them like any other event (see [Events](/_aphel/docs/plugins/events/)).
