use std::sync::Arc;

use async_trait::async_trait;
use chrono::{Duration, Utc};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::link::{hash_code, start_code};
use crate::store::{self, Link, PENDING_CANCELLED, PENDING_DONE, Pending};
use crate::texts::{Texts, texts};
use crate::tools::{self, Outcome, Toolbox};
use crate::values::Members;
use crate::{ACTOR, HANDLER, KEY, SETTING_INSTRUCTIONS, TASK, USE};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiCallOptions, AiContent, AiMessage, AiRequest, AiRole, truncate};
use aphel_sdk::messaging::{
    ChoiceOption, HANDLER_KEY, MESSAGE_RECEIVED, OutgoingContent, TranscriptLine,
    conversation_handling,
};
use aphel_sdk::module::WorkerEnv;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{DomainEvent, EventConsumer};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::repositories::mysql_access::build_requester_scope;
use aphel_sdk::platform::modules::module_settings;
use aphel_sdk::points::UserId;
use aphel_sdk::{OperationKey, operation};

const OP_REPLY: OperationKey<Value, Value> = operation!("messaging.reply");
const TRANSCRIPT_LINES: u32 = 60;
const CONTEXT_LINES: usize = 20;
const MAX_ROUNDS: usize = 6;
const MAX_TOKENS: u32 = 2_000;
const REPLY_CHARS: usize = 3_500;
const PENDING_MINUTES: i64 = 10;
const CONFIRM_PREFIX: &str = "assistant:ok:";
const CANCEL_PREFIX: &str = "assistant:no:";
const NEW_COMMANDS: &[&str] = &["/novo", "/new", "/reset"];
const LEAVE_COMMANDS: &[&str] = &["/sair", "/logout", "/desvincular", "/unlink"];
const HELP_COMMANDS: &[&str] = &["/ajuda", "/help"];

const SYSTEM_PROMPT: &str = "You are the Aphel assistant, talking with {user} through a chat app. Aphel is the business system of the organization; the user works there and asks you to look up or change its data. Today is {today}.

Rules:
- Answer in the user's language, short and plain, fit for a phone screen. Plain text only: the chat app shows markdown symbols as typed, so never use asterisks, underscores, backticks, headings or tables. Lines starting with a hyphen are fine for lists.
- Use the tools to find data; never invent values. When a name matches more than one record, list the matches and ask which one.
- You see and change only what the user can see and change in Aphel. When a tool refuses, explain the reason in plain words.
- Field keys, ids and tool names are for you only: talk about fields by their labels and records by their titles.
- To change data call update_record (or the tool for that action) once, with every change for that record. The user confirms with buttons before anything is saved, so do not ask for confirmation yourself and do not say it is done.
- Fields with sensitive data (passwords, access credentials) are never shown or changed here: tell the user to open Aphel.";

pub(crate) struct Consumer {
    env: WorkerEnv,
}

impl Consumer {
    pub(crate) fn shared(env: WorkerEnv) -> Arc<dyn EventConsumer> {
        Arc::new(Self { env })
    }
}

fn text(payload: &Value, key: &str) -> Option<String> {
    payload.get(key).and_then(Value::as_str).map(str::to_owned)
}

fn uuid(payload: &Value, key: &str) -> Option<Uuid> {
    payload
        .get(key)
        .and_then(Value::as_str)
        .and_then(|value| Uuid::parse_str(value).ok())
}

fn is_start_command(body: &str) -> bool {
    command(body).is_some_and(|command| crate::link::START_COMMANDS.contains(&command.as_str()))
}

fn command(body: &str) -> Option<String> {
    let first = body.split_whitespace().next()?;
    first
        .starts_with('/')
        .then(|| first.split('@').next().unwrap_or(first).to_lowercase())
}

struct Incoming {
    conversation_id: Uuid,
    channel_id: Uuid,
    peer: String,
    peer_name: Option<String>,
    option_id: Option<String>,
}

#[async_trait]
impl EventConsumer for Consumer {
    fn name(&self) -> &str {
        "assistant.messages"
    }

    fn accepts(&self, event_type: &str) -> bool {
        event_type == MESSAGE_RECEIVED
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let payload = &event.payload;
        if payload.get("direction").and_then(Value::as_str) == Some("out") {
            return Ok(());
        }
        let handler = payload.get(HANDLER_KEY).and_then(Value::as_str);
        let unlinked_start = handler.is_none()
            && text(payload, "excerpt").is_some_and(|body| is_start_command(&body));
        if handler != Some(HANDLER) && !unlinked_start {
            return Ok(());
        }
        let (Some(conversation_id), Some(channel_id), Some(peer)) = (
            uuid(payload, "conversation_id"),
            uuid(payload, "channel_id"),
            text(payload, "peer"),
        ) else {
            return Ok(());
        };
        let incoming = Incoming {
            conversation_id,
            channel_id,
            peer,
            peer_name: text(payload, "peer_name"),
            option_id: text(payload, "option_id"),
        };
        let scope = AccessScope::system().acting_as(ACTOR, KEY);
        let ctx = self.env.ctx(&scope).await?;
        if unlinked_start {
            if !store::channel_enabled(ctx.pool(), incoming.channel_id).await?
                || store::link_of_peer(ctx.pool(), incoming.channel_id, &incoming.peer)
                    .await?
                    .is_some()
            {
                return Ok(());
            }
            let turn = Turn::new(&self.env, &ctx, incoming).await?;
            let body = turn.body();
            let answer = if start_code(&body).is_some() || body.split_whitespace().nth(1).is_some()
            {
                turn.texts.invalid_code
            } else {
                turn.texts.not_linked
            };
            return turn.say(answer).await;
        }
        Turn::new(&self.env, &ctx, incoming).await?.handle().await
    }
}

struct Turn<'a> {
    env: &'a WorkerEnv,
    system: &'a Ctx<'a>,
    incoming: Incoming,
    locale: String,
    texts: &'static Texts,
    lines: Vec<TranscriptLine>,
}

impl<'a> Turn<'a> {
    async fn new(
        env: &'a WorkerEnv,
        system: &'a Ctx<'a>,
        incoming: Incoming,
    ) -> Result<Self, AppError> {
        let locale = system
            .organization_locale()
            .await
            .unwrap_or_else(|_| "pt-BR".to_owned());
        let lines = match conversation_handling(system.services()) {
            Some(handling) => {
                handling
                    .transcript(system, incoming.conversation_id, TRANSCRIPT_LINES)
                    .await?
            }
            None => Vec::new(),
        };
        Ok(Self {
            env,
            system,
            incoming,
            texts: texts(&locale),
            locale,
            lines,
        })
    }

    fn body(&self) -> String {
        self.lines
            .iter()
            .rev()
            .find(|line| line.inbound)
            .map(|line| line.body.trim().to_owned())
            .unwrap_or_default()
    }

    async fn reply(&self, body: &str, content: OutgoingContent) -> Result<(), AppError> {
        self.system
            .call(
                OP_REPLY,
                json!({
                    "conversation_id": self.incoming.conversation_id.to_string(),
                    "body": body,
                    "content": content,
                }),
            )
            .await
            .map(|_| ())
    }

    async fn say(&self, body: &str) -> Result<(), AppError> {
        for part in split(body, REPLY_CHARS) {
            self.reply(&part, OutgoingContent::Text).await?;
        }
        Ok(())
    }

    async fn handle(self) -> Result<(), AppError> {
        let pool = self.system.pool();
        let body = self.body();
        let now = Utc::now();
        if let Some(code) = start_code(&body) {
            return match store::take_code(pool, &hash_code(&code), self.incoming.channel_id, now)
                .await?
            {
                Some(user_id) => {
                    store::save_link(
                        pool,
                        &user_id,
                        self.incoming.channel_id,
                        &self.incoming.peer,
                        self.incoming.peer_name.as_deref(),
                        now,
                    )
                    .await?;
                    let name = store::member(pool, &user_id)
                        .await?
                        .map(|member| member.name)
                        .unwrap_or_default();
                    self.say(&self.texts.welcome.replace("{name}", name.trim()))
                        .await
                }
                None => self.say(self.texts.invalid_code).await,
            };
        }
        let Some(link) =
            store::link_of_peer(pool, self.incoming.channel_id, &self.incoming.peer).await?
        else {
            return self.say(self.texts.not_linked).await;
        };
        if let Some(command) = command(&body) {
            if NEW_COMMANDS.contains(&command.as_str()) {
                store::cancel_pending(pool, link.id).await?;
                store::restart_context(pool, link.id, now).await?;
                return self.say(self.texts.restarted).await;
            }
            if LEAVE_COMMANDS.contains(&command.as_str()) {
                store::delete_link(pool, link.id, &link.user_id).await?;
                return self.say(self.texts.unlinked).await;
            }
            if HELP_COMMANDS.contains(&command.as_str()) || command == "/start" {
                return self.say(self.texts.help).await;
            }
        }
        let Some(scope) = self.user_scope(&link).await? else {
            return self.say(self.texts.access_off).await;
        };
        let ctx = self.env.ctx(&scope).await?;
        let members = Members::new(store::active_members(pool).await?);
        let toolbox = Toolbox::new(&ctx);
        if let Some(option) = self.incoming.option_id.as_deref()
            && let Some(answer) = self.answer(&ctx, &link, &members, &toolbox, option).await?
        {
            return self.say(&answer).await;
        }
        store::cancel_pending(pool, link.id).await?;
        self.converse(&ctx, &link, &members, &toolbox).await
    }

    async fn user_scope(&self, link: &Link) -> Result<Option<AccessScope>, AppError> {
        let Ok(user_id) = UserId::new(link.user_id.clone()) else {
            return Ok(None);
        };
        let Some(scope) = build_requester_scope(self.system.pool(), &user_id, None).await? else {
            return Ok(None);
        };
        if scope.require(&USE).is_err() {
            return Ok(None);
        }
        Ok(Some(scope.acting_as(ACTOR, link.id.to_string())))
    }

    async fn answer(
        &self,
        ctx: &Ctx<'_>,
        link: &Link,
        members: &Members,
        toolbox: &Toolbox,
        option: &str,
    ) -> Result<Option<String>, AppError> {
        let (status, id) = if let Some(id) = option.strip_prefix(CONFIRM_PREFIX) {
            (PENDING_DONE, id)
        } else if let Some(id) = option.strip_prefix(CANCEL_PREFIX) {
            (PENDING_CANCELLED, id)
        } else {
            return Ok(None);
        };
        let Ok(id) = Uuid::parse_str(id) else {
            return Ok(Some(self.texts.expired.to_owned()));
        };
        let Some(pending) =
            store::settle_pending(ctx.pool(), id, link.id, status, Utc::now()).await?
        else {
            return Ok(Some(self.texts.expired.to_owned()));
        };
        if status == PENDING_CANCELLED {
            return Ok(Some(self.texts.cancelled.to_owned()));
        }
        Ok(Some(
            match toolbox
                .execute(ctx, members, &pending.tool, pending.input)
                .await
            {
                Ok(_) => self.texts.done.to_owned(),
                Err(error) => {
                    tracing::info!(%error, tool = %pending.tool, "assistant change refused");
                    self.texts
                        .failed
                        .replace("{error}", &tools::error_text(&error))
                }
            },
        ))
    }

    fn history(&self, link: &Link) -> Vec<AiMessage> {
        let recent: Vec<&TranscriptLine> = self
            .lines
            .iter()
            .filter(|line| line.at >= link.context_from)
            .filter(|line| !line.body.trim().is_empty())
            .filter(|line| !(line.inbound && command(&line.body).is_some()))
            .collect();
        let start = recent.len().saturating_sub(CONTEXT_LINES);
        let mut messages: Vec<AiMessage> = Vec::new();
        for line in &recent[start..] {
            let role = if line.inbound {
                AiRole::User
            } else {
                AiRole::Assistant
            };
            if messages.is_empty() && role == AiRole::Assistant {
                continue;
            }
            match messages.last_mut() {
                Some(last) if last.role == role => last.content.push(AiContent::Text {
                    text: format!("\n{}", line.body),
                }),
                _ => messages.push(AiMessage {
                    role,
                    content: vec![AiContent::Text {
                        text: line.body.clone(),
                    }],
                }),
            }
        }
        messages
    }

    async fn system_prompt(&self, ctx: &Ctx<'_>, link: &Link) -> String {
        let user = store::member(ctx.pool(), &link.user_id)
            .await
            .ok()
            .flatten()
            .map(|member| member.name)
            .unwrap_or_default();
        let today = match ctx.organization_timezone().await {
            Ok(timezone) => Utc::now()
                .with_timezone(&timezone)
                .format("%d/%m/%Y")
                .to_string(),
            Err(_) => Utc::now().format("%d/%m/%Y").to_string(),
        };
        let mut prompt = SYSTEM_PROMPT
            .replace("{user}", user.trim())
            .replace("{today}", &today);
        let instructions = module_settings(ctx.pool(), KEY)
            .await
            .ok()
            .and_then(|settings| {
                settings
                    .get(SETTING_INSTRUCTIONS)
                    .and_then(Value::as_str)
                    .map(|text| text.trim().to_owned())
            })
            .filter(|text| !text.is_empty());
        if let Some(instructions) = instructions {
            prompt.push_str("\n\nAbout this organization, from its administrators:\n");
            prompt.push_str(&instructions);
        }
        prompt
    }

    async fn converse(
        &self,
        ctx: &Ctx<'_>,
        link: &Link,
        members: &Members,
        toolbox: &Toolbox,
    ) -> Result<(), AppError> {
        let mut messages = self.history(link);
        if messages.is_empty() {
            return self.say(self.texts.help).await;
        }
        let gateway = match aphel_sdk::ai::gateway(ctx) {
            Ok(gateway) => gateway,
            Err(error) => return self.unavailable(&error).await,
        };
        let system = self.system_prompt(ctx, link).await;
        let definitions = toolbox.definitions();
        for _ in 0..MAX_ROUNDS {
            let outcome = gateway
                .complete(
                    ctx,
                    AiCallOptions::task(TASK).correlated(self.incoming.conversation_id.to_string()),
                    AiRequest::new(system.clone(), messages.clone(), MAX_TOKENS)
                        .temperature(0.2)
                        .tools(definitions.clone()),
                )
                .await;
            let response = match outcome {
                Ok(outcome) => outcome.response,
                Err(error) => return self.unavailable(&error).await,
            };
            if response.tool_calls.is_empty() {
                let answer = response.text.trim();
                return self
                    .say(if answer.is_empty() {
                        self.texts.busy
                    } else {
                        answer
                    })
                    .await;
            }
            let mut said = Vec::new();
            if !response.text.trim().is_empty() {
                said.push(AiContent::Text {
                    text: response.text.clone(),
                });
            }
            let mut results = Vec::new();
            let mut proposal = None;
            for call in &response.tool_calls {
                said.push(AiContent::ToolCall {
                    id: call.id.clone(),
                    name: call.name.clone(),
                    input: call.input.clone(),
                });
                let (content, is_error) = if proposal.is_some() {
                    ("Only one change can wait for confirmation at a time; ask again after the user answers".to_owned(), true)
                } else {
                    match toolbox
                        .run(
                            ctx,
                            members,
                            self.texts,
                            &self.locale,
                            &call.name,
                            call.input.clone(),
                        )
                        .await
                    {
                        Ok(Outcome::Result(value)) => tools::result_text(&Ok(value)),
                        Ok(Outcome::Confirm(found)) => {
                            proposal = Some(found);
                            ("Sent to the user for confirmation".to_owned(), false)
                        }
                        Err(error) => tools::result_text(&Err(error)),
                    }
                };
                results.push(AiContent::ToolResult {
                    id: call.id.clone(),
                    content,
                    is_error,
                });
            }
            if let Some(proposal) = proposal {
                let lead = response.text.trim();
                if !lead.is_empty() {
                    self.say(lead).await?;
                }
                return self.ask(ctx, link, proposal).await;
            }
            messages.push(AiMessage {
                role: AiRole::Assistant,
                content: said,
            });
            messages.push(AiMessage {
                role: AiRole::User,
                content: results,
            });
        }
        self.say(self.texts.busy).await
    }

    async fn ask(
        &self,
        ctx: &Ctx<'_>,
        link: &Link,
        proposal: tools::Proposal,
    ) -> Result<(), AppError> {
        let pending = Pending {
            id: Uuid::now_v7(),
            link_id: link.id,
            conversation_id: self.incoming.conversation_id,
            tool: proposal.tool,
            input: proposal.input,
            summary: proposal.summary,
        };
        store::open_pending(
            ctx.pool(),
            &pending,
            Utc::now() + Duration::minutes(PENDING_MINUTES),
        )
        .await?;
        let body = truncate(
            &format!("{}\n\n{}", pending.summary, self.texts.ask_confirmation),
            REPLY_CHARS,
        );
        self.reply(
            &body,
            OutgoingContent::Buttons {
                options: vec![
                    ChoiceOption {
                        id: format!("{CONFIRM_PREFIX}{}", pending.id),
                        title: self.texts.confirm.to_owned(),
                        description: None,
                    },
                    ChoiceOption {
                        id: format!("{CANCEL_PREFIX}{}", pending.id),
                        title: self.texts.cancel.to_owned(),
                        description: None,
                    },
                ],
            },
        )
        .await
    }

    async fn unavailable(&self, error: &AppError) -> Result<(), AppError> {
        tracing::warn!(%error, conversation_id = %self.incoming.conversation_id, "assistant could not reach the AI");
        self.say(
            &self
                .texts
                .unavailable
                .replace("{error}", &error.to_string()),
        )
        .await
    }
}

fn split(text: &str, max: usize) -> Vec<String> {
    let mut parts = Vec::new();
    let mut current = String::new();
    for line in text.lines() {
        if !current.is_empty() && current.chars().count() + line.chars().count() + 1 > max {
            parts.push(std::mem::take(&mut current));
        }
        if !current.is_empty() {
            current.push('\n');
        }
        current.push_str(line);
        while current.chars().count() > max {
            let cut: String = current.chars().take(max).collect();
            current = current.chars().skip(max).collect();
            parts.push(cut);
        }
    }
    if !current.trim().is_empty() {
        parts.push(current);
    }
    parts
}
