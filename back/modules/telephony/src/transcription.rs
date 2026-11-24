use std::sync::Arc;

use aphel_contract_crm::CrmRecordTypes;
use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::call::TranscriptStatus;
use crate::domain::CALL_TRANSCRIBED;
use crate::store::CallStore;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{WorkerEnv, module_settings};
use aphel_sdk::platform::application::shared::{
    Actor, AuditEntry, DomainEvent, FieldChange, Job, JobContext, JobHandler, RecordRef, RecordType,
};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::tasks::transactions;

pub(crate) const TRANSCRIBE_JOB: &str = "telephony.transcribe";
pub(crate) const SETTING_TRANSCRIBE: &str = "transcribe_calls";
pub(crate) const SETTING_KEEP_AUDIO: &str = "keep_audio_after_transcription";
const ATTEMPTS: u32 = 5;
const MAX_EVENT_TRANSCRIPT_CHARS: usize = 2_000;

async fn setting(ctx: &Ctx<'_>, key: &str, default: bool) -> Result<bool, AppError> {
    Ok(module_settings(ctx.pool(), crate::KEY)
        .await?
        .get(key)
        .and_then(Value::as_bool)
        .unwrap_or(default))
}

pub(crate) async fn schedule(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    activity_id: Uuid,
    previous: Option<Uuid>,
    current: Option<Uuid>,
) -> Result<(), AppError> {
    let Some(file_id) = current.filter(|file_id| previous != Some(*file_id)) else {
        return Ok(());
    };
    let store = CallStore::of(ctx);
    if !setting(ctx, SETTING_TRANSCRIBE, true).await? || aphel_sdk::ai::gateway(ctx).is_err() {
        return store
            .mark_transcript(tx, activity_id, TranscriptStatus::Skipped)
            .await;
    }
    store
        .mark_transcript(tx, activity_id, TranscriptStatus::Pending)
        .await?;
    ctx.jobs()
        .enqueue(
            tx,
            Job::new(
                TRANSCRIBE_JOB,
                json!({ "activity_id": activity_id.to_string() }),
            )
            .with_max_attempts(ATTEMPTS)
            .with_unique_key(format!("{TRANSCRIBE_JOB}:{activity_id}:{file_id}")),
        )
        .await?;
    Ok(())
}

pub(crate) struct TranscribeJob {
    env: WorkerEnv,
}

impl TranscribeJob {
    pub(crate) fn shared(env: &WorkerEnv) -> Arc<dyn JobHandler> {
        Arc::new(Self { env: env.clone() })
    }
}

#[async_trait]
impl JobHandler for TranscribeJob {
    fn kind(&self) -> &str {
        TRANSCRIBE_JOB
    }

    async fn handle(&self, context: &JobContext, payload: Value) -> Result<(), AppError> {
        let activity_id = payload
            .get("activity_id")
            .and_then(Value::as_str)
            .and_then(|id| Uuid::parse_str(id).ok())
            .ok_or_else(|| {
                AppError::validation_code("invalid_job_payload", "missing activity_id")
            })?;
        let scope = AccessScope::system();
        let ctx = self.env.ctx(&scope).await?;
        run(&ctx, activity_id, context.attempt >= context.max_attempts).await
    }
}

fn truncate(text: &str, max: usize) -> String {
    text.chars().take(max).collect()
}

async fn run(ctx: &Ctx<'_>, activity_id: Uuid, last_attempt: bool) -> Result<(), AppError> {
    let store = CallStore::of(ctx);
    let Some(call) = store.find(activity_id).await? else {
        return Ok(());
    };
    if call.transcript_status != Some(TranscriptStatus::Pending) {
        return Ok(());
    }
    let Some(file_id) = call.recording_file_id else {
        let mut tx = ctx.begin().await?;
        store
            .mark_transcript(&mut tx, activity_id, TranscriptStatus::Skipped)
            .await?;
        return Ok(tx.commit().await?);
    };
    let activity = RecordRef::new(RecordType::ACTIVITY, activity_id);
    let options = aphel_sdk::transcription::options()
        .about(activity.record_type.as_str(), activity_id.to_string())
        .correlated(activity_id.to_string());
    let outcome = aphel_sdk::transcription::transcribe_file(ctx, options, file_id).await;
    let now = ctx.now();
    match outcome {
        Err(error) if !last_attempt => Err(error),
        Err(error) => {
            tracing::warn!(%error, activity = %activity_id, "call transcription failed");
            let mut tx = ctx.begin().await?;
            store
                .save_transcript(
                    &mut tx,
                    activity_id,
                    None,
                    TranscriptStatus::Failed,
                    true,
                    now,
                )
                .await?;
            Ok(tx.commit().await?)
        }
        Ok(transcript) => {
            let keep = setting(ctx, SETTING_KEEP_AUDIO, false).await?;
            let related = transactions()?
                .get(ctx, &activity_id.to_string())
                .await
                .ok()
                .and_then(|task| task.record);
            let mut tx = ctx.begin().await?;
            store
                .save_transcript(
                    &mut tx,
                    activity_id,
                    Some(&transcript),
                    TranscriptStatus::Done,
                    keep,
                    now,
                )
                .await?;
            let released = if keep {
                Vec::new()
            } else {
                aphel_sdk::files::release(&mut tx, &[file_id]).await?
            };
            let actor = Actor::from_scope(ctx.scope);
            ctx.events()
                .publish(
                    &mut tx,
                    DomainEvent::new(actor.clone(), CALL_TRANSCRIBED, now)
                        .with_record(activity.clone())
                        .with_payload(json!({
                            "activity_id": activity_id.to_string(),
                            "call_id": call.provider_call_id,
                            "provider": call.provider,
                            "direction": call.direction.as_str(),
                            "phone_number": call.phone_number,
                            "record_type": related.as_ref().map(|record| record.record_type.as_str().to_owned()),
                            "record_id": related.as_ref().map(|record| record.record_id.to_string()),
                            "transcript": truncate(&transcript, MAX_EVENT_TRANSCRIPT_CHARS),
                            "audio_kept": keep,
                        })),
                )
                .await?;
            ctx.audit()
                .record(
                    &mut tx,
                    AuditEntry::new(actor, CALL_TRANSCRIBED, now)
                        .with_record(activity)
                        .with_changes(vec![FieldChange::new(
                            "transcript_status",
                            json!(TranscriptStatus::Pending.as_str()),
                            json!(TranscriptStatus::Done.as_str()),
                        )]),
                )
                .await?;
            tx.commit().await?;
            if !released.is_empty() {
                aphel_sdk::files::delete_objects(&ctx.storage()?, &released).await;
            }
            Ok(())
        }
    }
}
