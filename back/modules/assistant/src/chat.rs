use std::sync::Arc;

use async_trait::async_trait;
use chrono::{Duration, Utc};
use serde_json::Value;
use uuid::Uuid;

use crate::link::{hash_code, start_code};
use crate::store::{self, Line, Link, PENDING_CANCELLED, PENDING_DONE, Pending};
use crate::telegram::{self, Audio, MAX_AUDIO_BYTES, Telegram, Update};
use crate::texts::{Texts, texts};
use crate::tools::{self, Outcome, Toolbox};
use crate::values::Members;
use crate::{ACTOR, KEY, SETTING_INSTRUCTIONS, TASK, USE, bot};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiCallOptions, AiContent, AiMessage, AiRequest, AiRole, truncate};
use aphel_sdk::module::WorkerEnv;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{JobContext, JobHandler};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::repositories::mysql_access::build_requester_scope;
use aphel_sdk::platform::modules::module_settings;
use aphel_sdk::points::UserId;

pub(crate) const UPDATE_JOB: &str = "assistant.update";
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
const MAX_AUDIO_MINUTES: u64 = 5;
const AUDIO_MARK: &str = "[audio]";

const SYSTEM_PROMPT: &str = "You are the Aphel assistant, talking with {user} through a chat app. Aphel is the business system of the organization; the user works there and asks you to look up or change its data. Today is {today}.

Rules:
- Answer in the user's language, short and plain, fit for a phone screen. Plain text only: the chat app shows markdown symbols as typed, so never use asterisks, underscores, backticks, headings or tables. Lines starting with a hyphen are fine for lists.
- Use the tools to find data; never invent values. When a name matches more than one record, list the matches and ask which one.
- You see and change only what the user can see and change in Aphel. When a tool refuses, explain the reason in plain words.
- Field keys, ids and tool names are for you only: talk about fields by their labels and records by their titles.
- To change data call update_record (or the tool for that action) once, with every change for that record. The user confirms with buttons before anything is saved, so do not ask for confirmation yourself and do not say it is done.
- Fields with sensitive data (passwords, access credentials) are never shown or changed here: tell the user to open Aphel.
- Messages that start with [audio] were transcribed from voice notes, so names and numbers may be misheard: when a name matches nothing, search for similar spellings, and ask when still unsure. Never mention the mark.";

pub(crate) struct UpdateJob {
    env: WorkerEnv,
}

impl UpdateJob {
    pub(crate) fn shared(env: WorkerEnv) -> Arc<dyn JobHandler> {
        Arc::new(Self { env })
    }
}

fn command(body: &str) -> Option<String> {
    let first = body.split_whitespace().next()?;
    first
        .starts_with('/')
        .then(|| first.split('@').next().unwrap_or(first).to_lowercase())
}

#[async_trait]
impl JobHandler for UpdateJob {
    fn kind(&self) -> &str {
        UPDATE_JOB
    }

    async fn handle(&self, _context: &JobContext, payload: Value) -> Result<(), AppError> {
        let Some(update) = telegram::read_update(&payload) else {
            return Ok(());
        };
        let scope = AccessScope::system().acting_as(ACTOR, KEY);
        let ctx = self.env.ctx(&scope).await?;
        let Some(token) = bot::token(&ctx).await? else {
            return Ok(());
        };
        let locale = ctx
            .organization_locale()
            .await
            .unwrap_or_else(|_| "pt-BR".to_owned());
        Turn {
            env: &self.env,
            system: &ctx,
            telegram: Telegram::new(&token),
            texts: texts(&locale),
            locale,
            update,
        }
        .handle()
        .await
    }
}

enum Heard {
    Text(String),
    Answered,
}

struct Turn<'a> {
    env: &'a WorkerEnv,
    system: &'a Ctx<'a>,
    telegram: Telegram<'a>,
    update: Update,
    locale: String,
    texts: &'static Texts,
}

impl Turn<'_> {
    async fn say(&self, body: &str) -> Result<(), AppError> {
        for part in split(body, REPLY_CHARS) {
            self.telegram.send(&self.update.chat_id, &part, &[]).await?;
        }
        Ok(())
    }

    async fn tell(&self, link: &Link, body: &str) -> Result<(), AppError> {
        store::add_line(self.system.pool(), link.id, false, body, Utc::now()).await?;
        self.say(body).await
    }

    async fn handle(self) -> Result<(), AppError> {
        let pool = self.system.pool();
        let body = self.update.text.clone();
        let now = Utc::now();
        if let Some(callback) = &self.update.callback {
            self.telegram.answer_callback(&callback.id).await;
            if let Some(message_id) = callback.message_id {
                self.telegram
                    .drop_buttons(&self.update.chat_id, message_id)
                    .await;
            }
        }
        if let Some(code) = start_code(&body) {
            return match store::take_code(pool, &hash_code(&code), now).await? {
                Some(user_id) => {
                    store::save_link(
                        pool,
                        &user_id,
                        &self.update.chat_id,
                        self.update.chat_name.as_deref(),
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
        let Some(link) = store::link_of_chat(pool, &self.update.chat_id).await? else {
            let attempted_code = command(&body)
                .is_some_and(|command| crate::link::START_COMMANDS.contains(&command.as_str()))
                && body.split_whitespace().nth(1).is_some();
            return self
                .say(if attempted_code {
                    self.texts.invalid_code
                } else {
                    self.texts.not_linked
                })
                .await;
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
        if let Some(callback) = &self.update.callback {
            if let Some(answer) = self
                .answer(&ctx, &link, &members, &toolbox, &callback.data)
                .await?
            {
                return self.tell(&link, &answer).await;
            }
            return Ok(());
        }
        let body = match &self.update.audio {
            Some(audio) => match self.transcribe(&ctx, &link, audio).await? {
                Heard::Text(text) if body.is_empty() => text,
                Heard::Text(text) => format!("{body}\n{text}"),
                Heard::Answered => return Ok(()),
            },
            None => body,
        };
        if body.is_empty() {
            return self.say(self.no_media_text(&ctx).await).await;
        }
        let body = if self.update.audio.is_some() {
            format!("{AUDIO_MARK} {body}")
        } else {
            body
        };
        store::cancel_pending(pool, link.id).await?;
        store::add_line(pool, link.id, true, &body, now).await?;
        self.telegram.typing(&self.update.chat_id).await;
        let lines = store::recent_lines(pool, link.id, link.context_from, TRANSCRIPT_LINES).await?;
        self.converse(&ctx, &link, &members, &toolbox, &lines).await
    }

    async fn transcribes(ctx: &Ctx<'_>) -> bool {
        match aphel_sdk::ai::gateway(ctx) {
            Ok(gateway) => gateway
                .is_routed(ctx, aphel_sdk::ai::TRANSCRIBE_TASK)
                .await
                .unwrap_or(false),
            Err(_) => false,
        }
    }

    async fn no_media_text(&self, ctx: &Ctx<'_>) -> &'static str {
        if Self::transcribes(ctx).await {
            self.texts.text_or_audio_only
        } else {
            self.texts.text_only
        }
    }

    async fn transcribe(
        &self,
        ctx: &Ctx<'_>,
        link: &Link,
        audio: &Audio,
    ) -> Result<Heard, AppError> {
        if !Self::transcribes(ctx).await {
            self.say(self.texts.text_only).await?;
            return Ok(Heard::Answered);
        }
        if audio.seconds > MAX_AUDIO_MINUTES * 60 || audio.size > MAX_AUDIO_BYTES {
            self.say(
                &self
                    .texts
                    .audio_too_long
                    .replace("{minutes}", &MAX_AUDIO_MINUTES.to_string()),
            )
            .await?;
            return Ok(Heard::Answered);
        }
        self.telegram.typing(&self.update.chat_id).await;
        let heard = match self.telegram.download(&audio.file_id).await {
            Ok(bytes) => {
                aphel_sdk::transcription::transcribe(
                    ctx,
                    aphel_sdk::transcription::options().correlated(link.id.to_string()),
                    aphel_sdk::transcription::StoredAudio {
                        bytes,
                        mime_type: audio.mime_type.clone(),
                        file_name: audio.file_name.clone(),
                        language: aphel_sdk::transcription::language(&self.locale),
                    },
                )
                .await
            }
            Err(error) => Err(error),
        };
        match heard {
            Ok(text) if !text.trim().is_empty() => Ok(Heard::Text(text)),
            Ok(_) => {
                self.say(self.texts.audio_failed).await?;
                Ok(Heard::Answered)
            }
            Err(error) => {
                tracing::warn!(%error, "assistant could not transcribe a voice message");
                self.say(self.texts.audio_failed).await?;
                Ok(Heard::Answered)
            }
        }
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
        Ok(Some(scope))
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

    fn history(link: &Link, lines: &[Line]) -> Vec<AiMessage> {
        let recent: Vec<&Line> = lines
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
        lines: &[Line],
    ) -> Result<(), AppError> {
        let mut messages = Self::history(link, lines);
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
                    AiCallOptions::task(TASK).correlated(link.id.to_string()),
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
                    .tell(
                        link,
                        if answer.is_empty() {
                            self.texts.busy
                        } else {
                            answer
                        },
                    )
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
                    self.tell(link, lead).await?;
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
        store::add_line(ctx.pool(), link.id, false, &body, Utc::now()).await?;
        self.telegram
            .send(
                &self.update.chat_id,
                &body,
                &[
                    (
                        self.texts.confirm.to_owned(),
                        format!("{CONFIRM_PREFIX}{}", pending.id),
                    ),
                    (
                        self.texts.cancel.to_owned(),
                        format!("{CANCEL_PREFIX}{}", pending.id),
                    ),
                ],
            )
            .await
    }

    async fn unavailable(&self, error: &AppError) -> Result<(), AppError> {
        tracing::warn!(%error, "assistant could not reach the AI");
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
