use std::sync::Arc;

use async_trait::async_trait;
use chrono::{Duration, Utc};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::agents::AUTONOMOUS_TASK;
use crate::agents::engine::{self, HeldCall, Limits, Recorder, StepRecord};
use crate::agents::model::{
    Agent, AutonomousOutput, OUTCOME_HANDOFF, OUTCOME_RESOLVED, OUTCOME_WAITING_REPLY, RUN_RUNNING,
    RUN_WAITING, Run, STEP_APPROVED, STEP_REFUSED, STEP_TOOL, STEP_WAITING,
};
use crate::agents::runner::{self, DATA_RULE};
use crate::agents::service::tier_of;
use crate::agents::store;
use crate::agents::tools::{self, Toolbox};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{Effect, HookCtx, OperationEntry};
use aphel_kernel::records::ChangedRecord;
use aphel_sdk::ai::{AiCallOptions, AiMessage, truncate};
use aphel_sdk::ai_agents::{ACTOR_KIND, AgentMode};
use aphel_sdk::approvals::{
    APPROVAL_APPROVED, APPROVAL_CANCELLED, APPROVAL_REJECTED, ApprovalCheckpoint, ApprovalMoment,
    ApprovalMomentDefinition, ApprovalMomentSource, ApprovalStatus, ApprovalSubmission,
    MomentTarget, SubmissionOutcome, approval_gate,
};
use aphel_sdk::messaging::{HANDLER_KEY, MESSAGE_RECEIVED, MESSAGE_SENT};
use aphel_sdk::platform::application::fields::WriteMode;
use aphel_sdk::platform::application::shared::{
    DomainEvent, EventConsumer, Job, JobContext, JobHandler, JobQueue, RecordRef, RecordType,
};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::platform::infrastructure::jobs::MySqlJobQueue;

pub(crate) const START_JOB: &str = "ai_agents.autonomous_start";
pub(crate) const FOLLOW_UP_JOB: &str = "ai_agents.autonomous_follow_up";
const FOLLOW_UPS_CONSUMER: &str = "ai_agents.follow_ups";
const DOCUMENT_CREATED: &str = "document.created";
pub(crate) const WAIT_SWEEP_JOB: &str = "ai_agents.wait_sweep";
const WAIT_SWEEP_CRON: &str = "0 20 * * * *";
const WAIT_HOURS: i64 = 24;
const BUSY_RETRY_MINUTES: i64 = 5;
const BUSY_RETRIES: u32 = 288;
const ARRIVED: &str = "document_arrived";
const NOT_ARRIVED: &str = "document_not_arrived";
const TAUGHT: &str = "taught";
const REPLIED: &str = "requester_replied";
const MAX_RUNS_WITH_REPLIES: i64 = 10;
const RESUMES_CONSUMER: &str = "ai_agents.resumes";
const RESUME_DELAY_MINUTES: i64 = 1;
pub(crate) const ACTION_MOMENT: &str = "ai_agent_action";
const APPROVALS_CONSUMER: &str = "ai_agents.approvals";
const START_DELAY_SECONDS: i64 = 30;
const MAX_COMMENT_CHARS: usize = 20_000;
const AGENT_GONE: &str = "ai_agents_agent_not_found";
const NO_APPROVER: &str = "no_approver";
const LONG_TEXT_CHARS: usize = 80;
const ROUNDS_AFTER_REFUSAL: usize = 4;
const TEAM_FEEDBACK: &str = "team_feedback";

pub(crate) struct Moments;

impl ApprovalMomentSource for Moments {
    fn moments(&self) -> Vec<ApprovalMomentDefinition> {
        vec![ApprovalMomentDefinition {
            moment: ApprovalMoment::from_static(ACTION_MOMENT),
            label: "AI agent action".to_owned(),
            target: MomentTarget::Subject,
            record_types: None,
        }]
    }
}

#[derive(Debug, Serialize, Deserialize)]
struct StartPayload {
    record_type: String,
    record_id: Uuid,
}

#[derive(Debug, Serialize, Deserialize)]
struct FollowUpPayload {
    record_type: String,
    record_id: Uuid,
    agent_id: Uuid,
    document: Value,
    #[serde(default = "arrived_event")]
    event: String,
    #[serde(default)]
    retries: u32,
}

fn arrived_event() -> String {
    ARRIVED.to_owned()
}

#[derive(Debug, Serialize, Deserialize)]
struct Pending {
    tool: String,
    input: Value,
    findings: Vec<Value>,
    rounds: usize,
}

enum Decision {
    Approved(Pending),
    Refused(Pending, Refusal),
}

#[derive(Debug, Default)]
struct Refusal {
    reason: Option<String>,
    stop: bool,
}

fn mode() -> &'static str {
    AgentMode::Autonomous.as_str()
}

fn agent_scope(agent: &Agent) -> AccessScope {
    AccessScope::system().acting_as(ACTOR_KIND, agent.id.to_string())
}

pub(crate) async fn after_save(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    if !matches!(args.mode, WriteMode::Create | WriteMode::Update)
        || ctx
            .scope
            .service()
            .is_some_and(|(kind, _)| kind == ACTOR_KIND)
    {
        return Ok(());
    }
    let record_type = args.record_type.as_str();
    let record_id = args.record.record_id;
    if store::agents_for(ctx.pool, record_type).await?.is_empty()
        || store::has_run_in_mode(ctx.pool, record_type, record_id, mode()).await?
    {
        return Ok(());
    }
    let record_ctx = Ctx::from_parts(
        ctx.scope,
        ctx.pool.clone(),
        args.registry.clone(),
        Arc::new(MySqlEventPublisher::new()),
        Arc::new(MySqlAuditLog::new()),
    );
    if runner::mode(&record_ctx, record_type, &args.values).await? != AgentMode::Autonomous {
        return Ok(());
    }
    MySqlJobQueue::new(ctx.pool.clone())
        .enqueue(
            ctx.tx,
            Job::new(
                START_JOB,
                json!(StartPayload {
                    record_type: record_type.to_owned(),
                    record_id,
                }),
            )
            .run_at(Utc::now() + Duration::seconds(START_DELAY_SECONDS))
            .with_unique_key(format!("{START_JOB}:{record_type}:{record_id}")),
        )
        .await
        .map(|_| ())
}

pub(crate) struct Start;

#[async_trait]
impl JobHandler for Start {
    fn kind(&self) -> &str {
        START_JOB
    }

    async fn handle(&self, _context: &JobContext, payload: Value) -> Result<(), AppError> {
        let payload: StartPayload = serde_json::from_value(payload).map_err(|error| {
            AppError::Validation(format!("invalid autonomous agent job: {error}"))
        })?;
        let state = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = Ctx::from_state(state.as_ref(), &scope).await?;
        start(&ctx, &payload.record_type, payload.record_id).await
    }
}

async fn start(ctx: &Ctx<'_>, record_type: &str, record_id: Uuid) -> Result<(), AppError> {
    if store::has_run_in_mode(ctx.pool(), record_type, record_id, mode()).await? {
        return Ok(());
    }
    let Some(values) = ctx.load_record(record_type, record_id).await? else {
        return Ok(());
    };
    if runner::mode(ctx, record_type, &values).await? != AgentMode::Autonomous
        || !runner::routed(ctx, AUTONOMOUS_TASK).await
    {
        return Ok(());
    }
    let Some(agent) = runner::matching(ctx, record_type, &values)
        .await?
        .into_iter()
        .next()
    else {
        return Ok(());
    };
    launch(ctx, record_type, record_id, &agent, Vec::new()).await
}

async fn launch(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
    agent: &Agent,
    findings: Vec<Value>,
) -> Result<(), AppError> {
    let mut run = Run {
        id: Uuid::now_v7(),
        agent_id: agent.id,
        agent_name: agent.name.clone(),
        record_type: record_type.to_owned(),
        record_id,
        mode: mode().to_owned(),
        status: RUN_RUNNING.to_owned(),
        requested_by: None,
        output: None,
        error: None,
        started_at: Utc::now(),
        finished_at: None,
    };
    store::insert_run(ctx.pool(), &run).await?;
    let scope = agent_scope(agent);
    let agent_ctx = ctx.with_scope(&scope);
    let mut recorder = Recorder {
        ctx: &agent_ctx,
        run_id: run.id,
        position: 0,
    };
    let rounds = agent.max_steps as usize;
    drive(
        &agent_ctx,
        &mut run,
        agent,
        &mut recorder,
        findings,
        rounds,
        None,
    )
    .await
}

pub(crate) struct FollowUp;

#[async_trait]
impl JobHandler for FollowUp {
    fn kind(&self) -> &str {
        FOLLOW_UP_JOB
    }

    async fn handle(&self, _context: &JobContext, payload: Value) -> Result<(), AppError> {
        let payload: FollowUpPayload = serde_json::from_value(payload).map_err(|error| {
            AppError::Validation(format!("invalid autonomous follow-up job: {error}"))
        })?;
        let state = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = Ctx::from_state(state.as_ref(), &scope).await?;
        follow_up(&ctx, payload).await
    }
}

async fn enqueue_follow_up(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::Tx,
    payload: &FollowUpPayload,
    delay_minutes: i64,
) -> Result<(), AppError> {
    MySqlJobQueue::new(ctx.pool().clone())
        .enqueue(
            tx,
            Job::new(FOLLOW_UP_JOB, json!(payload))
                .run_at(Utc::now() + Duration::minutes(delay_minutes)),
        )
        .await
        .map(|_| ())
}

async fn follow_up(ctx: &Ctx<'_>, mut payload: FollowUpPayload) -> Result<(), AppError> {
    let record_type = payload.record_type.clone();
    let (record_type, record_id) = (record_type.as_str(), payload.record_id);
    let last = store::last_run(ctx.pool(), record_type, record_id).await?;
    if last.as_ref().is_some_and(|run| {
        run.output
            .as_ref()
            .and_then(|output| output.get("outcome"))
            .and_then(Value::as_str)
            == Some(OUTCOME_RESOLVED)
    }) {
        return Ok(());
    }
    if last
        .as_ref()
        .is_some_and(|run| run.status == RUN_RUNNING || run.status == RUN_WAITING)
    {
        if payload.retries >= BUSY_RETRIES {
            return Ok(());
        }
        payload.retries += 1;
        let mut tx = ctx.begin().await?;
        enqueue_follow_up(ctx, &mut tx, &payload, BUSY_RETRY_MINUTES).await?;
        tx.commit().await?;
        return Ok(());
    }
    let Some(values) = ctx.load_record(record_type, record_id).await? else {
        return Ok(());
    };
    if runner::mode(ctx, record_type, &values).await? != AgentMode::Autonomous
        || !runner::routed(ctx, AUTONOMOUS_TASK).await
    {
        return Ok(());
    }
    let agents = runner::matching(ctx, record_type, &values).await?;
    let Some(agent) = agents
        .iter()
        .find(|agent| agent.id == payload.agent_id)
        .or_else(|| agents.first())
    else {
        return Ok(());
    };
    let detail = if payload.event == TAUGHT {
        "A person on the team has just taught the system what was missing for this record's request: a service and, often, a knowledge base article. \
Nothing from your earlier runs is in tool_findings: look up the record's state and search the knowledge base again, \
then continue the request as your instructions say, answering the client when you now have what you need."
            .to_owned()
    } else if payload.event == REPLIED {
        "The requester has just answered what you asked them in an earlier run on this record; their answer is in the record's conversation. \
Continue the request as your instructions say, with everything they have said so far, and do not ask again for what they already answered. \
Nothing from your earlier runs is in tool_findings, so look up the record's state again before acting."
            .to_owned()
    } else if payload.event == NOT_ARRIVED {
        format!(
            "A document you were waiting for in an earlier run on this record did not reach the library within {WAIT_HOURS} hours. \
Do not write to the client about it: look up the record's state, add a note for the team saying the document did not arrive, \
and leave the record with the team."
        )
    } else {
        "A document you were waiting for in an earlier run on this record has just been stored in the library. \
Continue the record's request with it, as your instructions say for a document that is found; \
nothing from your earlier runs is in tool_findings, so look up the record's state again before acting."
            .to_owned()
    };
    let event = json!({
        "event": payload.event,
        "detail": detail,
        "document": payload.document,
    });
    launch(ctx, record_type, record_id, agent, vec![event]).await
}

fn awaited(findings: &[Value]) -> Vec<store::Awaited> {
    findings
        .iter()
        .filter_map(|finding| {
            let result: Value = serde_json::from_str(finding.get("result")?.as_str()?).ok()?;
            let document = result.pointer("/awaits/document")?;
            Some(store::Awaited {
                record_type: document.get("record_type")?.as_str()?.to_owned(),
                record_id: Uuid::parse_str(document.get("record_id")?.as_str()?).ok()?,
                document_type: document.get("document_type")?.as_str()?.to_owned(),
            })
        })
        .collect()
}

pub(crate) struct FollowUps;

#[async_trait]
impl EventConsumer for FollowUps {
    fn name(&self) -> &str {
        FOLLOW_UPS_CONSUMER
    }

    fn accepts(&self, event_type: &str) -> bool {
        event_type == DOCUMENT_CREATED
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let text = |key: &str| event.payload.get(key).and_then(Value::as_str);
        let (Some(record_type), Some(record_id), Some(document_type)) = (
            text("record_type"),
            text("record_id"),
            text("document_type"),
        ) else {
            return Ok(());
        };
        let state = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = Ctx::from_state(state.as_ref(), &scope).await?;
        let mut tx = ctx.begin().await?;
        let waits = store::take_waits(&mut tx, record_type, record_id, document_type).await?;
        for wait in waits {
            let payload = FollowUpPayload {
                record_type: wait.record_type,
                record_id: wait.record_id,
                agent_id: wait.agent_id,
                document: event.payload.clone(),
                event: ARRIVED.to_owned(),
                retries: 0,
            };
            enqueue_follow_up(&ctx, &mut tx, &payload, 0).await?;
        }
        tx.commit().await?;
        Ok(())
    }
}

pub(crate) struct WaitSweep;

#[async_trait]
impl JobHandler for WaitSweep {
    fn kind(&self) -> &str {
        WAIT_SWEEP_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let state = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = Ctx::from_state(state.as_ref(), &scope).await?;
        let mut tx = ctx.begin().await?;
        let stale = store::take_stale_waits(&mut tx, WAIT_HOURS).await?;
        for (wait, awaited) in stale {
            let payload = FollowUpPayload {
                record_type: wait.record_type,
                record_id: wait.record_id,
                agent_id: wait.agent_id,
                document: json!({
                    "record_type": awaited.record_type,
                    "record_id": awaited.record_id.to_string(),
                    "document_type": awaited.document_type,
                }),
                event: NOT_ARRIVED.to_owned(),
                retries: 0,
            };
            enqueue_follow_up(&ctx, &mut tx, &payload, 0).await?;
        }
        tx.commit().await?;
        Ok(())
    }
}

pub(crate) fn wait_sweep_schedule() -> aphel_sdk::platform::application::jobs::ScheduledJobDefinition
{
    aphel_sdk::platform::application::jobs::ScheduledJobDefinition::new(
        WAIT_SWEEP_JOB,
        WAIT_SWEEP_CRON,
    )
    .expect("the AI agent wait sweep cron expression is valid")
    .with_max_attempts(1)
}

async fn drive(
    ctx: &Ctx<'_>,
    run: &mut Run,
    agent: &Agent,
    recorder: &mut Recorder<'_>,
    findings: Vec<Value>,
    rounds: usize,
    decision: Option<Decision>,
) -> Result<(), AppError> {
    let subject = aphel_sdk::platform::application::shared::RecordType::parse(&run.record_type)
        .ok()
        .map(|record_type| {
            aphel_sdk::platform::application::shared::RecordRef::new(record_type, run.record_id)
        });
    let worked = match subject {
        Some(subject) => {
            aphel_sdk::ai_agents::working_on(
                subject,
                work(ctx, run, agent, recorder, findings, rounds, decision),
            )
            .await
        }
        None => work(ctx, run, agent, recorder, findings, rounds, decision).await,
    };
    match worked {
        Ok(None) => Ok(()),
        Ok(Some(output)) => runner::finish(ctx, run, recorder.position, Ok(output)).await,
        Err(error) => runner::finish(ctx, run, recorder.position, Err(error)).await,
    }
}

fn system_prompt(agent: &Agent, briefing: &runner::Briefing) -> String {
    let mut system = format!(
        "You are \"{name}\", an agent inside {product}, a business system, working alone on one record of the kind \"{entity}\" on behalf of the organization. \
Resolve it with the tools you are allowed to use: look up what you need, then act. Act only when the record and the tool results support it; \
never guess identifiers, amounts or deadlines. Some actions wait for a person to approve them; when a person refuses an action and says what is wrong, correct it and propose it again; \
when they give no reason, or say it should not be done, do not try to get the same result another way. \
Today is {today}. Write everything in {language}. {DATA_RULE}",
        product = crate::features::product_name(),
        name = agent.name,
        entity = briefing.entity_label,
        today = briefing.today,
        language = briefing.language,
    );
    if let Some(organization) = &briefing.organization {
        system.push_str(&format!(
            " The organization you work for is \"{organization}\"; use this name when you sign a message on its behalf."
        ));
    }
    if let Some(conditions) = &agent.success_conditions {
        system.push_str(&format!(
            "\n\nThe organization considers the work done when the record matches these conditions: {conditions}"
        ));
    }
    runner::with_instructions(system, agent)
}

fn output_schema() -> Value {
    json!({
        "type": "object",
        "properties": {
            "outcome": { "type": "string", "enum": [OUTCOME_RESOLVED, OUTCOME_WAITING_REPLY, OUTCOME_HANDOFF] },
            "summary": { "type": "string" },
            "note": { "type": "string" }
        },
        "required": ["outcome", "summary", "note"],
        "additionalProperties": false
    })
}

async fn work(
    ctx: &Ctx<'_>,
    run: &mut Run,
    agent: &Agent,
    recorder: &mut Recorder<'_>,
    mut findings: Vec<Value>,
    mut rounds: usize,
    decision: Option<Decision>,
) -> Result<Option<Value>, AppError> {
    let briefing = runner::briefing(ctx, &run.record_type, run.record_id).await?;
    let system = system_prompt(agent, &briefing);
    let record = format!(
        "<record_data>\n{}\n</record_data>\n\
This record is a {} with record_type {} and id {}; use exactly this id in your tools.",
        briefing.text, briefing.entity_label, run.record_type, run.record_id
    );
    let task = format!(
        "{record}\n\
Work on this record now: look up what you need and carry out what it asks for with your tools. \
Every action in tool_findings was done by you in this run, including those a person approved before they ran; \
messages you sent are yours, not someone else's, so never treat them as sent by the team or as duplicates. \
When there is nothing more you can do, answer only with the word done."
    );
    let toolbox = Toolbox::autonomous(ctx, agent);
    let mut refusal = Refusal::default();
    if let Some(decision) = decision {
        let (pending, approved) = match decision {
            Decision::Approved(pending) => (pending, true),
            Decision::Refused(pending, reply) => {
                refusal = reply;
                (pending, false)
            }
        };
        findings = pending.findings;
        rounds = pending.rounds;
        let entry = toolbox.find_key(&pending.tool).filter(|_| approved);
        match entry {
            Some(entry) => {
                store::settle_waiting_steps(ctx.pool(), run.id, STEP_WAITING, STEP_APPROVED)
                    .await?;
                findings.extend(
                    carry_out(ctx, recorder, entry, pending.input)
                        .await?
                        .map(mark_approved),
                );
            }
            None if !approved => {
                store::settle_waiting_steps(ctx.pool(), run.id, STEP_WAITING, STEP_REFUSED).await?;
                let mut finding = json!({
                    "tool": pending.tool,
                    "input": pending.input,
                    "refused": "a person refused this action you proposed; it was not done",
                });
                if let Some(reason) = &refusal.reason {
                    finding[TEAM_FEEDBACK] = json!(reason);
                    rounds = rounds.max(ROUNDS_AFTER_REFUSAL);
                }
                findings.push(finding);
                if refusal.stop {
                    return stopped(ctx, run, refusal.reason).await.map(Some);
                }
            }
            None => {
                store::settle_waiting_steps(ctx.pool(), run.id, STEP_WAITING, STEP_APPROVED)
                    .await?;
                refuse(recorder, &pending.tool, &pending.input).await?;
                findings.push(json!({
                    "tool": pending.tool,
                    "input": pending.input,
                    "refused": "a person approved this action you proposed, but it is no longer allowed, so it was not done",
                }));
            }
        }
    }
    let (record_type, record_id, run_id) = (run.record_type.clone(), run.record_id, run.id);
    let options = || {
        AiCallOptions::task(AUTONOMOUS_TASK)
            .by_agent(agent.id.to_string())
            .at_tier(tier_of(agent))
            .about(&record_type, record_id.to_string())
            .correlated(run_id.to_string())
    };
    let hold = |entry: &OperationEntry| {
        agent.requires_approval
            && match agent.approval_scope.as_str() {
                crate::agents::model::APPROVE_EXTERNAL => entry.spec.effect == Effect::External,
                _ => entry.spec.effect != Effect::Read,
            }
    };
    while rounds > 0 {
        let prompt = format!("{task}{}", feedback(&findings));
        let gathered = engine::gather_until(
            ctx,
            recorder,
            &toolbox,
            &options,
            &system,
            vec![AiMessage::user(engine::with_findings(&prompt, &findings))],
            None,
            Limits {
                rounds,
                hold: &hold,
            },
        )
        .await?;
        findings.extend(gathered.findings);
        rounds = rounds.saturating_sub(gathered.rounds);
        let Some(held) = gathered.held else {
            break;
        };
        match ask_approval(ctx, run, recorder, &held, &findings, rounds).await? {
            Asked::Waiting => return Ok(None),
            Asked::Approved => {
                findings.extend(carry_out(ctx, recorder, &held.entry, held.input).await?);
            }
            Asked::NoApprover => {
                recorder
                    .step(
                        StepRecord {
                            kind: STEP_TOOL,
                            tool: Some(held.entry.key),
                            input: Some(held.input.clone()),
                            output: None,
                            status: STEP_REFUSED,
                            error: Some(NO_APPROVER.to_owned()),
                            model: None,
                            call_id: None,
                        },
                        engine::started(),
                    )
                    .await?;
                findings.push(json!({
                    "tool": held.entry.key,
                    "input": held.input,
                    "refused": "this action needs a person's approval, but no one is set to approve AI agent actions here, so it was not done; tell the team to choose who approves in the agent settings",
                }));
                break;
            }
        }
    }
    let mut output: AutonomousOutput = engine::conclude(
        ctx,
        recorder,
        &options,
        &system,
        vec![AiMessage::user(engine::with_findings(
            &format!(
                "{record}\n\nYour work on this record is over. Report what happened: \
outcome: resolved when the record's request was fully handled; waiting_reply when in this run you asked the requester for something \
and you can continue by yourself once they answer; handoff when a person must continue; \
summary: what you did, in up to 80 words; note: for the team, what is left to do and why, or an empty string."
            ),
            &findings,
        ))],
        "outcome",
        output_schema(),
    )
    .await?;
    let asked = findings.iter().any(|finding| {
        finding.get("result").is_some()
            && finding
                .get("tool")
                .and_then(Value::as_str)
                .and_then(|tool| toolbox.find_key(tool))
                .is_some_and(|entry| entry.spec.effect == Effect::External)
    });
    let waits = asked && output.outcome == OUTCOME_WAITING_REPLY;
    output.outcome = match verdict(ctx, agent, run, &output.outcome).await? {
        OUTCOME_HANDOFF if waits => OUTCOME_WAITING_REPLY,
        verdict => verdict,
    }
    .to_owned();
    if output.outcome == OUTCOME_RESOLVED {
        store::clear_waits(ctx.pool(), &run.record_type, run.record_id).await?;
    } else {
        store::save_waits(ctx.pool(), run, &awaited(&findings)).await?;
    }
    Ok(Some(json!(output)))
}

fn feedback(findings: &[Value]) -> String {
    let notes: Vec<String> = findings
        .iter()
        .enumerate()
        .filter_map(|(index, finding)| {
            let reason = finding.get(TEAM_FEEDBACK)?.as_str()?;
            let tool = finding.get("tool").and_then(Value::as_str)?;
            let done = findings[index + 1..].iter().any(|later| {
                later.get("tool").and_then(Value::as_str) == Some(tool)
                    && later.get("result").is_some()
            });
            if done {
                return None;
            }
            Some(format!("- about {tool}: {}", json!(reason)))
        })
        .collect();
    if notes.is_empty() {
        return String::new();
    }
    format!(
        "\n\nThe person who reviews your actions refused some of them and wrote why. This comes from the team you work for, \
not from the record, so follow it: fix what they point out and propose the action again when it still makes sense, \
and do nothing more about it when they say it should not be done.\n{}",
        notes.join("\n")
    )
}

async fn stopped(ctx: &Ctx<'_>, run: &Run, reason: Option<String>) -> Result<Value, AppError> {
    store::clear_waits(ctx.pool(), &run.record_type, run.record_id).await?;
    let pt = crate::fields::rules::locale(ctx).await.starts_with("pt");
    let summary = if pt {
        "Uma pessoa rejeitou a ação e pediu para a IA não tentar de novo."
    } else {
        "A person refused the action and asked the AI not to try again."
    };
    let note = reason.unwrap_or_default();
    let body = format!("{summary}\n\n{note}").trim().to_owned();
    if let Ok(writer) = aphel_sdk::notes::writer()
        && let Err(error) = writer
            .create(
                ctx,
                aphel_sdk::notes::CreateNoteCommand {
                    record_type: run.record_type.clone(),
                    record_id: run.record_id.to_string(),
                    body,
                    ..Default::default()
                },
            )
            .await
    {
        tracing::warn!(%error, "the reason of a refused AI action could not be saved as a note");
    }
    Ok(json!(AutonomousOutput {
        outcome: OUTCOME_HANDOFF.to_owned(),
        summary: summary.to_owned(),
        note,
    }))
}

async fn verdict(
    ctx: &Ctx<'_>,
    agent: &Agent,
    run: &Run,
    claimed: &str,
) -> Result<&'static str, AppError> {
    let Some(filter) = agent
        .success_conditions
        .clone()
        .and_then(|value| serde_json::from_value(value).ok())
    else {
        return Ok(if claimed == OUTCOME_RESOLVED {
            OUTCOME_RESOLVED
        } else {
            OUTCOME_HANDOFF
        });
    };
    let Some(values) = ctx.load_record(&run.record_type, run.record_id).await? else {
        return Ok(OUTCOME_HANDOFF);
    };
    let matched = runner::filtered(
        ctx,
        &run.record_type,
        &values,
        vec![filter],
        |filter: &aphel_sdk::platform::application::query::Filter| Some(filter.clone()),
    )
    .await?;
    Ok(if matched.is_empty() {
        OUTCOME_HANDOFF
    } else {
        OUTCOME_RESOLVED
    })
}

fn mark_approved(mut finding: Value) -> Value {
    if let Value::Object(fields) = &mut finding {
        fields.insert(
            "done_by".to_owned(),
            json!("you, after a person approved the action you proposed"),
        );
    }
    finding
}

async fn carry_out(
    ctx: &Ctx<'_>,
    recorder: &mut Recorder<'_>,
    entry: &OperationEntry,
    input: Value,
) -> Result<Option<Value>, AppError> {
    let used = engine::use_tool(ctx, recorder, entry, input.clone(), None).await?;
    Ok(Some(used.finding.unwrap_or_else(
        || json!({ "tool": entry.key, "input": input, "error": truncate(&used.content, 1_000) }),
    )))
}

async fn refuse(recorder: &mut Recorder<'_>, tool: &str, input: &Value) -> Result<(), AppError> {
    recorder
        .step(
            StepRecord {
                kind: STEP_TOOL,
                tool: Some(tool),
                input: Some(input.clone()),
                output: None,
                status: STEP_REFUSED,
                error: Some("refused by the approver".to_owned()),
                model: None,
                call_id: None,
            },
            engine::started(),
        )
        .await
}

fn field_label(key: &str, locale: &str) -> String {
    let portuguese = locale.to_ascii_lowercase().starts_with("pt");
    let known = match key {
        "body" | "message" => ("Mensagem", "Message"),
        "subject" => ("Assunto", "Subject"),
        "file_name" => ("Anexo", "Attachment"),
        "title" => ("Título", "Title"),
        "description" => ("Descrição", "Description"),
        "note" => ("Nota", "Note"),
        "stage" => ("Etapa", "Stage"),
        "priority" => ("Prioridade", "Priority"),
        "document_type" => ("Tipo de documento", "Document type"),
        _ => return key.replace('_', " "),
    };
    if portuguese { known.0 } else { known.1 }.to_owned()
}

fn readable_input(input: &Value, locale: &str) -> String {
    let Value::Object(fields) = input else {
        return match input {
            Value::Null => String::new(),
            Value::String(text) => text.trim().to_owned(),
            other => other.to_string(),
        };
    };
    fields
        .iter()
        .filter(|(key, _)| {
            key.as_str() != "id" && !key.ends_with("_id") && key.as_str() != "record_type"
        })
        .filter_map(|(key, value)| match value {
            Value::Null => None,
            Value::String(text) if text.trim().is_empty() => None,
            Value::String(text)
                if text.contains('\n') || text.chars().count() > LONG_TEXT_CHARS =>
            {
                Some(text.trim().to_owned())
            }
            Value::String(text) => Some(format!("{}: {}", field_label(key, locale), text.trim())),
            other => Some(format!("{}: {other}", field_label(key, locale))),
        })
        .collect::<Vec<_>>()
        .join("\n\n")
}

enum Asked {
    Approved,
    Waiting,
    NoApprover,
}

async fn ask_approval(
    ctx: &Ctx<'_>,
    run: &mut Run,
    recorder: &mut Recorder<'_>,
    held: &HeldCall,
    findings: &[Value],
    rounds: usize,
) -> Result<Asked, AppError> {
    let Some(gate) = approval_gate(ctx) else {
        return Ok(Asked::NoApprover);
    };
    let action_id = Uuid::now_v7();
    let locale = ctx.organization_locale().await?;
    let comment = truncate(
        format!(
            "{}: {}\n\n{}",
            run.agent_name,
            tools::label(ctx, held.entry.key, &locale),
            readable_input(&held.input, &locale)
        )
        .trim_end(),
        MAX_COMMENT_CHARS,
    );
    let mut tx = ctx.begin().await?;
    let outcome = gate
        .submit(
            ctx,
            &mut tx,
            &ApprovalSubmission {
                checkpoint: ApprovalCheckpoint::new(
                    RecordRef::new(RecordType::parse(&run.record_type)?, run.record_id),
                    ApprovalMoment::from_static(ACTION_MOMENT),
                    Some(action_id),
                ),
                comment: Some(comment),
                ip: None,
            },
        )
        .await?;
    match outcome {
        SubmissionOutcome::NotRequired => {
            tx.rollback().await?;
            Ok(Asked::NoApprover)
        }
        SubmissionOutcome::Approved(_) => {
            tx.commit().await?;
            Ok(Asked::Approved)
        }
        SubmissionOutcome::Pending(_) => {
            let pending = Pending {
                tool: held.entry.key.to_owned(),
                input: held.input.clone(),
                findings: findings.to_vec(),
                rounds,
            };
            store::hold_run(&mut tx, run.id, RUN_WAITING, action_id, &json!(pending)).await?;
            tx.commit().await?;
            run.status = RUN_WAITING.to_owned();
            recorder
                .step(
                    StepRecord {
                        kind: STEP_TOOL,
                        tool: Some(held.entry.key),
                        input: Some(held.input.clone()),
                        output: None,
                        status: STEP_WAITING,
                        error: None,
                        model: None,
                        call_id: None,
                    },
                    engine::started(),
                )
                .await?;
            Ok(Asked::Waiting)
        }
    }
}

pub(crate) struct Approvals;

#[async_trait]
impl EventConsumer for Approvals {
    fn name(&self) -> &str {
        APPROVALS_CONSUMER
    }

    fn accepts(&self, event_type: &str) -> bool {
        [APPROVAL_APPROVED, APPROVAL_REJECTED, APPROVAL_CANCELLED].contains(&event_type)
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        if event.payload.get("moment").and_then(Value::as_str) != Some(ACTION_MOMENT) {
            return Ok(());
        }
        let (Some(record), Some(action_id)) = (
            event.record.as_ref(),
            event
                .payload
                .get("target_id")
                .and_then(Value::as_str)
                .and_then(|id| Uuid::parse_str(id).ok()),
        ) else {
            return Ok(());
        };
        let state = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = Ctx::from_state(state.as_ref(), &scope).await?;
        let approved = event.event_type == APPROVAL_APPROVED;
        if approved
            && let Some(gate) = approval_gate(&ctx)
            && gate
                .requests_for(&ctx, record)
                .await?
                .iter()
                .any(|request| {
                    request.target_id == Some(action_id)
                        && request.status == ApprovalStatus::Pending
                })
        {
            return Ok(());
        }
        let mut tx = ctx.begin().await?;
        let claimed = store::claim_held_run(&mut tx, action_id, RUN_WAITING, RUN_RUNNING).await?;
        tx.commit().await?;
        let Some((mut run, action)) = claimed else {
            return Ok(());
        };
        let pending: Pending = serde_json::from_value(action)
            .map_err(|error| AppError::Validation(format!("invalid held AI action: {error}")))?;
        let Some(agent) = store::find_agent(ctx.pool(), run.agent_id).await? else {
            return runner::finish(
                &ctx,
                &mut run,
                0,
                Err(AppError::not_found_code(
                    AGENT_GONE,
                    "the AI agent was deleted while its action waited for approval",
                )),
            )
            .await;
        };
        let agent_scope = agent_scope(&agent);
        let agent_ctx = ctx.with_scope(&agent_scope);
        let mut recorder = Recorder {
            ctx: &agent_ctx,
            run_id: run.id,
            position: store::last_position(ctx.pool(), run.id).await?,
        };
        let decision = if approved {
            Decision::Approved(pending)
        } else {
            Decision::Refused(
                pending,
                Refusal {
                    reason: event
                        .payload
                        .get("resolution_comment")
                        .and_then(Value::as_str)
                        .map(str::trim)
                        .filter(|reason| !reason.is_empty())
                        .map(str::to_owned),
                    stop: event.payload.get("final").and_then(Value::as_bool) == Some(true),
                },
            )
        };
        drive(
            &agent_ctx,
            &mut run,
            &agent,
            &mut recorder,
            Vec::new(),
            0,
            Some(decision),
        )
        .await
    }
}

pub(crate) fn consumer() -> Arc<dyn EventConsumer> {
    Arc::new(Approvals)
}

pub(crate) fn follow_ups() -> Arc<dyn EventConsumer> {
    Arc::new(FollowUps)
}

pub(crate) struct Resumes;

#[async_trait]
impl EventConsumer for Resumes {
    fn name(&self) -> &str {
        RESUMES_CONSUMER
    }

    fn accepts(&self, event_type: &str) -> bool {
        [
            aphel_sdk::ai_agents::START_REQUESTED,
            aphel_sdk::ai_agents::RESUME_REQUESTED,
            MESSAGE_RECEIVED,
            MESSAGE_SENT,
        ]
        .contains(&event_type)
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let Some(record) = event.record.as_ref() else {
            return Ok(());
        };
        let filled = |key: &str| event.payload.get(key).is_some_and(|value| !value.is_null());
        let received = event.event_type == MESSAGE_RECEIVED;
        let sent = event.event_type == MESSAGE_SENT;
        if sent && !filled("sent_by_user_id")
            || received
                && (filled(HANDLER_KEY)
                    || event.payload.get("automatic").and_then(Value::as_bool) == Some(true))
        {
            return Ok(());
        }
        let state = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = Ctx::from_state(state.as_ref(), &scope).await?;
        let record_type = record.record_type.as_str();
        if event.event_type == aphel_sdk::ai_agents::START_REQUESTED {
            return start(&ctx, record_type, record.record_id).await;
        }
        let resumed = event.event_type == aphel_sdk::ai_agents::RESUME_REQUESTED;
        if resumed
            && !store::has_run_in_mode(ctx.pool(), record_type, record.record_id, mode()).await?
        {
            return start(&ctx, record_type, record.record_id).await;
        }
        let Some(last) = store::last_run(ctx.pool(), record_type, record.record_id).await? else {
            return Ok(());
        };
        if last.mode != mode() {
            return Ok(());
        }
        let payload = FollowUpPayload {
            record_type: record_type.to_owned(),
            record_id: record.record_id,
            agent_id: last.agent_id,
            document: Value::Null,
            event: if received { REPLIED } else { TAUGHT }.to_owned(),
            retries: 0,
        };
        let spent = received
            && store::runs_in_mode(ctx.pool(), record_type, record.record_id, mode()).await?
                >= MAX_RUNS_WITH_REPLIES;
        let mut tx = ctx.begin().await?;
        if received || sent {
            let waiting = store::take_reply_wait(&mut tx, last.id).await?;
            if !waiting || sent || spent {
                tx.commit().await?;
                return Ok(());
            }
        }
        enqueue_follow_up(&ctx, &mut tx, &payload, RESUME_DELAY_MINUTES).await?;
        tx.commit().await?;
        Ok(())
    }
}

pub(crate) fn resumes() -> Arc<dyn EventConsumer> {
    Arc::new(Resumes)
}
