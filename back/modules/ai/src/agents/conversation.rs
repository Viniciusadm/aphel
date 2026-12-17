use async_trait::async_trait;
use chrono::Utc;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::agents::CONVERSE_TASK;
use crate::agents::engine::{self, Recorder};
use crate::agents::model::{RUN_RUNNING, Run};
use crate::agents::runner::{DATA_RULE, finish, language};
use crate::agents::service::{self, tier_of};
use crate::agents::store;
use crate::agents::tools::Toolbox;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiCallOptions, AiContent, AiContextDepth, AiMessage, AiRole};
use aphel_sdk::ai_agents::{
    ACTOR_KIND, AgentChoice, AgentConversations, Behalf, CONVERSATION_RECORD, ConverseOutcome,
    ConverseReply, ConverseRequest,
};

pub(crate) const MODE_CONVERSATION: &str = "conversation";
const MAX_LINES: usize = 30;
const MAX_REPLY_CHARS: usize = 1_000;

#[derive(Debug, Clone, Serialize, Deserialize)]
struct Answer {
    reply: String,
    outcome: ConverseOutcome,
    summary: String,
}

fn answer_schema() -> Value {
    json!({
        "type": "object",
        "properties": {
            "reply": { "type": "string", "description": "The next message to the customer" },
            "outcome": { "type": "string", "enum": ["continue", "resolved", "handoff"] },
            "summary": { "type": "string", "description": "One or two sentences on what the customer wants and what was done, for the team" }
        },
        "required": ["reply", "outcome", "summary"],
        "additionalProperties": false
    })
}

fn messages_of(transcript: &[aphel_sdk::messaging::TranscriptLine]) -> Vec<AiMessage> {
    let mut messages: Vec<AiMessage> = Vec::new();
    for line in transcript.iter().rev().take(MAX_LINES).rev() {
        let text = line.body.trim();
        if text.is_empty() {
            continue;
        }
        let role = if line.inbound {
            AiRole::User
        } else {
            AiRole::Assistant
        };
        match messages.last_mut() {
            Some(last) if last.role == role => {
                last.content.push(AiContent::Text {
                    text: format!("\n{text}"),
                });
            }
            _ => messages.push(AiMessage {
                role,
                content: vec![AiContent::Text {
                    text: text.to_owned(),
                }],
            }),
        }
    }
    while messages
        .first()
        .is_some_and(|message| message.role != AiRole::User)
    {
        messages.remove(0);
    }
    messages
}

fn append_to_last_user(messages: &mut Vec<AiMessage>, text: String) {
    match messages.last_mut() {
        Some(last) if last.role == AiRole::User => last.content.push(AiContent::Text { text }),
        _ => messages.push(AiMessage::user(text)),
    }
}

pub(crate) struct Conversations;

#[async_trait]
impl AgentConversations for Conversations {
    async fn agents(&self, ctx: &Ctx<'_>) -> Result<Vec<AgentChoice>, AppError> {
        Ok(store::agents(ctx.pool())
            .await?
            .into_iter()
            .filter(|agent| agent.enabled)
            .map(|agent| AgentChoice {
                id: agent.id,
                name: agent.name,
            })
            .collect())
    }

    async fn converse(
        &self,
        ctx: &Ctx<'_>,
        request: ConverseRequest,
    ) -> Result<ConverseReply, AppError> {
        let agent = store::find_agent(ctx.pool(), request.agent_id)
            .await?
            .filter(|agent| agent.enabled)
            .ok_or_else(service::not_found)?;
        let scope = ctx
            .scope
            .clone()
            .acting_as(ACTOR_KIND, agent.id.to_string());
        let agent_ctx = ctx.with_scope(&scope);
        let (record_type, record_id) = match &request.party {
            Some(party) => (party.record_type.as_str().to_owned(), party.record_id),
            None => (CONVERSATION_RECORD.to_owned(), request.conversation_id),
        };
        let behalf = request.party.clone().map(|party| Behalf {
            party,
            conversation_id: Some(request.conversation_id),
        });
        let customer = match &request.party {
            Some(party) => aphel_sdk::ai::record_contexts(&agent_ctx)?
                .build(
                    &agent_ctx,
                    party.record_type.as_str(),
                    &party.record_id.to_string(),
                    AiContextDepth::RecordOnly,
                )
                .await
                .map(|context| context.text)
                .unwrap_or_default(),
            None => String::new(),
        };
        let locale = ctx.organization_locale().await?;
        let today = Utc::now()
            .with_timezone(&ctx.organization_timezone().await?)
            .date_naive();
        let mut run = Run {
            id: Uuid::now_v7(),
            agent_id: agent.id,
            agent_name: agent.name.clone(),
            record_type: record_type.clone(),
            record_id,
            mode: MODE_CONVERSATION.to_owned(),
            status: RUN_RUNNING.to_owned(),
            requested_by: None,
            output: None,
            error: None,
            started_at: Utc::now(),
            finished_at: None,
        };
        store::insert_run(ctx.pool(), &run).await?;
        let mut system = format!(
            "You are \"{name}\", talking with a customer of the organization through a chat channel. Today is {today}. \
Write in {language}, in short chat messages without Markdown headings, at most {MAX_REPLY_CHARS} characters. \
Use the tools to look things up or act only for this customer; never claim you did something a tool did not confirm. \
When the customer's request is answered, set outcome to resolved. When you cannot help, the customer asks for a person, \
or the request needs a human decision, set outcome to handoff and tell the customer a person will continue. Otherwise use continue. {DATA_RULE}",
            name = agent.name,
            language = language(&locale),
        );
        if let Some(instructions) = &agent.instructions {
            system.push_str(&format!(
                "\n\nInstructions from the organization:\n{instructions}"
            ));
        }
        if let Some(goal) = request
            .goal
            .as_deref()
            .filter(|goal| !goal.trim().is_empty())
        {
            system.push_str(&format!("\n\nWhat this conversation is for:\n{goal}"));
        }
        if !customer.is_empty() {
            system.push_str(&format!("\n\n<record_data>\n{customer}\n</record_data>"));
        }
        let mut messages = messages_of(&request.transcript);
        if messages.is_empty() {
            messages.push(AiMessage::user(
                "(the customer has not written anything yet)",
            ));
        }
        let mut recorder = Recorder {
            ctx: &agent_ctx,
            run_id: run.id,
            position: 0,
        };
        let options = || {
            AiCallOptions::task(CONVERSE_TASK)
                .by_agent(agent.id.to_string())
                .at_tier(tier_of(&agent))
                .about(record_type.clone(), record_id.to_string())
                .correlated(run.id.to_string())
        };
        let result: Result<Answer, AppError> = async {
            let findings = engine::gather(
                &agent_ctx,
                &mut recorder,
                &Toolbox::conversation(&agent_ctx, &agent),
                &options,
                &system,
                messages.clone(),
                behalf.as_ref(),
            )
            .await?;
            let mut last = messages.clone();
            append_to_last_user(
                &mut last,
                engine::with_findings("Answer the customer now.", &findings),
            );
            engine::conclude(
                &agent_ctx,
                &mut recorder,
                &options,
                &system,
                last,
                "chat_answer",
                answer_schema(),
            )
            .await
        }
        .await;
        let steps = recorder.position;
        let answer = match result {
            Ok(answer) => answer,
            Err(error) => {
                let message = error.to_string();
                finish(&agent_ctx, &mut run, steps, Err(error)).await?;
                return Err(AppError::unavailable_code(
                    "ai_agents_conversation_failed",
                    format!("the agent could not answer: {message}"),
                ));
            }
        };
        finish(&agent_ctx, &mut run, steps, Ok(json!(answer))).await?;
        Ok(ConverseReply {
            run_id: run.id,
            reply: aphel_sdk::ai::truncate(answer.reply.trim(), MAX_REPLY_CHARS),
            outcome: answer.outcome,
            summary: answer.summary,
        })
    }
}
