use chrono::{Duration, Utc};
use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::model::{
    Flow, MODE_AGENT, MODE_MENU, Menu, MenuOption, OptionAction, SESSION_ACTIVE, SESSION_HANDOFF,
    SESSION_RESOLVED, Session, SessionState,
};
use crate::{BOT_ACTOR, HANDLER, store};
use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::truncate;
use aphel_sdk::ai_agents::{Behalf, ConverseOutcome, ConverseRequest, on_behalf_of};
use aphel_sdk::conditions::{ConditionContext, condition_matches};
use aphel_sdk::messaging::{
    ChoiceOption, ChoiceSection, ConversationHandling, ConversationInfo, OutgoingContent,
};
use aphel_sdk::platform::application::query::Filter;
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::{OperationKey, operation};

const OP_REPLY: OperationKey<Value, Value> = operation!("messaging.reply");
const OP_OPEN_TICKET: OperationKey<Value, Value> = operation!("tickets.open");
const LIST_TITLE_CHARS: usize = 24;
const TRANSCRIPT_LINES: u32 = 40;
const DESCRIPTION_LINES: usize = 20;
const DEFAULT_LIST_BUTTON: &str = "Opções";

pub(crate) struct Inbound {
    pub(crate) conversation_id: Uuid,
    pub(crate) message_id: Uuid,
    pub(crate) body: String,
    pub(crate) option_id: Option<String>,
}

struct Outgoing {
    body: String,
    content: OutgoingContent,
}

enum Ending {
    Keep,
    Resolved,
    Handoff {
        open_ticket: bool,
        summary: Option<String>,
    },
}

struct Turn {
    outgoing: Vec<Outgoing>,
    ending: Ending,
}

impl Turn {
    fn new() -> Self {
        Self {
            outgoing: Vec::new(),
            ending: Ending::Keep,
        }
    }

    fn say(&mut self, body: impl Into<String>) {
        self.outgoing.push(Outgoing {
            body: body.into(),
            content: OutgoingContent::Text,
        });
    }
}

fn handling(ctx: &Ctx<'_>) -> Result<std::sync::Arc<dyn ConversationHandling>, AppError> {
    aphel_sdk::messaging::conversation_handling(ctx.services())
        .ok_or_else(|| AppError::Configuration("messaging is unavailable".to_owned()))
}

pub(crate) fn party_of(info: &ConversationInfo) -> Option<RecordRef> {
    info.links
        .iter()
        .find(|link| link.record_type == RecordType::CONTACT)
        .or_else(|| {
            info.links
                .iter()
                .find(|link| link.record_type == RecordType::COMPANY)
        })
        .cloned()
}

fn menu_message(channel_kind: &str, menu: &Menu) -> Outgoing {
    let rules = aphel_sdk::messaging::channel_provider(channel_kind)
        .ok()
        .and_then(|provider| provider.rules());
    let numbered = || {
        let lines: Vec<String> = menu
            .options
            .iter()
            .enumerate()
            .map(|(index, option)| format!("{} - {}", index + 1, option.label))
            .collect();
        Outgoing {
            body: format!("{}\n\n{}", menu.text, lines.join("\n")),
            content: OutgoingContent::Text,
        }
    };
    let Some(rules) = rules else {
        return numbered();
    };
    let option = |option: &MenuOption, max: usize| ChoiceOption {
        id: option.key.clone(),
        title: truncate(&option.label, max.saturating_sub(1).max(1)),
        description: option.description.clone(),
    };
    if menu.options.len() <= rules.max_buttons
        && menu
            .options
            .iter()
            .all(|option| option.label.chars().count() <= rules.max_button_title)
    {
        return Outgoing {
            body: menu.text.clone(),
            content: OutgoingContent::Buttons {
                options: menu
                    .options
                    .iter()
                    .map(|option| ChoiceOption {
                        id: option.key.clone(),
                        title: option.label.clone(),
                        description: None,
                    })
                    .collect(),
            },
        };
    }
    if menu.options.len() <= rules.max_list_options {
        let button = menu
            .button
            .clone()
            .filter(|button| !button.trim().is_empty())
            .unwrap_or_else(|| DEFAULT_LIST_BUTTON.to_owned());
        return Outgoing {
            body: menu.text.clone(),
            content: OutgoingContent::List {
                button: truncate(&button, rules.max_button_title.max(1)),
                sections: vec![ChoiceSection {
                    title: None,
                    options: menu
                        .options
                        .iter()
                        .map(|item| option(item, LIST_TITLE_CHARS + 1))
                        .collect(),
                }],
            },
        };
    }
    numbered()
}

fn normalized(text: &str) -> String {
    aphel_sdk::text::normalize_name(text)
}

fn choose<'a>(menu: &'a Menu, inbound: &Inbound) -> Option<&'a MenuOption> {
    if let Some(id) = inbound.option_id.as_deref()
        && let Some(found) = menu.options.iter().find(|option| option.key == id)
    {
        return Some(found);
    }
    let text = normalized(&inbound.body);
    if let Ok(number) = text.trim_end_matches(['.', ')', '-']).parse::<usize>() {
        return number
            .checked_sub(1)
            .and_then(|index| menu.options.get(index));
    }
    menu.options
        .iter()
        .find(|option| normalized(&option.label) == text || normalized(&option.key) == text)
}

fn wants_person(flow: &Flow, text: &str) -> bool {
    let text = normalized(text);
    flow.definition
        .handoff_keywords
        .iter()
        .map(|keyword| normalized(keyword))
        .filter(|keyword| !keyword.is_empty())
        .any(|keyword| format!(" {text} ").contains(&format!(" {keyword} ")))
}

async fn profile(
    ctx: &Ctx<'_>,
    flow: &Flow,
    party: Option<&RecordRef>,
) -> Result<(String, String), AppError> {
    let person = match party.filter(|party| party.record_type == RecordType::CONTACT) {
        Some(party) => {
            ctx.load_record(party.record_type.as_str(), party.record_id)
                .await?
        }
        None => None,
    };
    let context = match &person {
        Some(_) => Some(
            ConditionContext::new(ctx.now(), ctx.organization_timezone().await?, "").with_fields(
                &ctx.field_set(ctx.scope, RecordType::CONTACT.as_str())
                    .await?,
            ),
        ),
        None => None,
    };
    for candidate in &flow.definition.profiles {
        let condition = candidate
            .condition
            .clone()
            .and_then(|value| serde_json::from_value::<Filter>(value).ok());
        let matches = match (&condition, &person, &context) {
            (None, _, _) => true,
            (Some(filter), Some(person), Some(context)) => {
                let values: Map<String, Value> = person.as_object().cloned().unwrap_or_default();
                condition_matches(filter, &values, context)
            }
            _ => false,
        };
        if matches {
            return Ok((candidate.key.clone(), candidate.menu.clone()));
        }
    }
    let fallback = flow
        .definition
        .profiles
        .last()
        .map(|profile| (profile.key.clone(), profile.menu.clone()))
        .or_else(|| {
            flow.definition
                .menus
                .first()
                .map(|menu| (String::new(), menu.key.clone()))
        })
        .unwrap_or_default();
    Ok(fallback)
}

async fn talk(
    ctx: &Ctx<'_>,
    info: &ConversationInfo,
    session: &mut Session,
    turn: &mut Turn,
) -> Result<(), AppError> {
    let Some(agent_id) = session.state.agent_id else {
        turn.ending = Ending::Handoff {
            open_ticket: true,
            summary: None,
        };
        return Ok(());
    };
    let Some(service) = aphel_sdk::ai_agents::conversations(ctx.services()) else {
        turn.ending = Ending::Handoff {
            open_ticket: true,
            summary: None,
        };
        return Ok(());
    };
    let transcript = handling(ctx)?
        .transcript(ctx, info.id, TRANSCRIPT_LINES)
        .await?;
    let reply = service
        .converse(
            ctx,
            ConverseRequest {
                agent_id,
                conversation_id: info.id,
                party: party_of(info),
                transcript,
                goal: session.state.goal.clone(),
            },
        )
        .await;
    match reply {
        Ok(reply) => {
            if !reply.reply.trim().is_empty() {
                turn.say(reply.reply);
            }
            session.outcome_note = Some(truncate(&reply.summary, 480));
            turn.ending = match reply.outcome {
                ConverseOutcome::Continue => Ending::Keep,
                ConverseOutcome::Resolved => Ending::Resolved,
                ConverseOutcome::Handoff => Ending::Handoff {
                    open_ticket: true,
                    summary: Some(reply.summary),
                },
            };
        }
        Err(error) => {
            tracing::warn!(%error, conversation = %info.id, "bot agent failed, passing to a person");
            turn.ending = Ending::Handoff {
                open_ticket: true,
                summary: None,
            };
        }
    }
    Ok(())
}

async fn act(
    ctx: &Ctx<'_>,
    info: &ConversationInfo,
    flow: &Flow,
    session: &mut Session,
    option: &MenuOption,
    turn: &mut Turn,
) -> Result<(), AppError> {
    session.state.misses = 0;
    match &option.action {
        OptionAction::Menu { menu } => {
            if let Some(next) = flow.definition.menu(menu) {
                session.state.menu = next.key.clone();
                turn.outgoing.push(menu_message(&info.channel_kind, next));
            }
        }
        OptionAction::Message { text, end } => {
            turn.say(text.clone());
            if *end {
                turn.ending = Ending::Resolved;
            } else if let Some(menu) = flow.definition.menu(&session.state.menu) {
                turn.outgoing.push(menu_message(&info.channel_kind, menu));
            }
        }
        OptionAction::Agent { agent_id, goal } => {
            session.state.mode = MODE_AGENT.to_owned();
            session.state.agent_id = Some(*agent_id);
            session.state.goal = Some(match goal {
                Some(goal) if !goal.trim().is_empty() => format!("{}: {goal}", option.label),
                _ => option.label.clone(),
            });
            talk(ctx, info, session, turn).await?;
        }
        OptionAction::Handoff { open_ticket } => {
            turn.ending = Ending::Handoff {
                open_ticket: *open_ticket,
                summary: Some(option.label.clone()),
            };
        }
    }
    Ok(())
}

async fn transcript_text(ctx: &Ctx<'_>, conversation_id: Uuid) -> Result<String, AppError> {
    let lines = handling(ctx)?
        .transcript(ctx, conversation_id, TRANSCRIPT_LINES)
        .await?;
    let customer = if ctx.organization_locale().await?.starts_with("en") {
        "Customer"
    } else {
        "Cliente"
    };
    Ok(lines
        .iter()
        .rev()
        .take(DESCRIPTION_LINES)
        .rev()
        .map(|line| {
            format!(
                "{}: {}",
                if line.inbound { customer } else { "Bot" },
                line.body.trim()
            )
        })
        .collect::<Vec<_>>()
        .join("\n"))
}

async fn send(ctx: &Ctx<'_>, conversation_id: Uuid, outgoing: Outgoing) -> Result<(), AppError> {
    ctx.call(
        OP_REPLY,
        json!({
            "conversation_id": conversation_id.to_string(),
            "body": outgoing.body,
            "content": outgoing.content,
        }),
    )
    .await
    .map(|_| ())
}

async fn open_ticket(
    ctx: &Ctx<'_>,
    info: &ConversationInfo,
    summary: Option<String>,
) -> Result<Option<Value>, AppError> {
    let Some(party) = party_of(info) else {
        return Ok(None);
    };
    if !ctx.has_operation(OP_OPEN_TICKET) {
        return Ok(None);
    }
    let lines = handling(ctx)?
        .transcript(ctx, info.id, TRANSCRIPT_LINES)
        .await?;
    let first_line = |text: &str| {
        text.lines()
            .map(str::trim)
            .find(|line| !line.is_empty())
            .map(|line| truncate(line, 150))
    };
    let words = |text: &str| text.split_whitespace().count();
    let subject = lines
        .iter()
        .filter(|line| line.inbound && line.option_id.is_none() && words(&line.body) >= 3)
        .find_map(|line| first_line(&line.body))
        .or_else(|| summary.as_deref().and_then(first_line))
        .unwrap_or_else(|| {
            info.peer_name
                .clone()
                .unwrap_or_else(|| "WhatsApp".to_owned())
        });
    let description = transcript_text(ctx, info.id).await?;
    let created = on_behalf_of(
        Behalf {
            party,
            conversation_id: Some(info.id),
        },
        ctx.call(
            OP_OPEN_TICKET,
            json!({ "subject": subject, "description": description }),
        ),
    )
    .await?;
    Ok(Some(created))
}

pub(crate) async fn receive(ctx: &Ctx<'_>, inbound: Inbound) -> Result<(), AppError> {
    let handling = handling(ctx)?;
    let Some(info) = handling.conversation(ctx, inbound.conversation_id).await? else {
        return Ok(());
    };
    if info.handler.as_deref() != Some(HANDLER) {
        return Ok(());
    }
    let mut tx = ctx.begin().await?;
    if store::step_exists(&mut tx, inbound.message_id).await? {
        tx.rollback().await?;
        return Ok(());
    }
    let now = Utc::now();
    let existing = store::active_session(&mut tx, info.id).await?;
    let flow = match &existing {
        Some(session) => store::find_flow(ctx.pool(), session.flow_id).await?,
        None => store::flows(ctx.pool())
            .await?
            .into_iter()
            .find(|flow| flow.serves(info.channel_id)),
    };
    let Some(flow) = flow else {
        tx.rollback().await?;
        handling.release(ctx, info.id, HANDLER, false).await?;
        return Ok(());
    };
    let scope = ctx.scope.clone().acting_as(BOT_ACTOR, flow.id.to_string());
    let bot = ctx.with_scope(&scope);
    let mut turn = Turn::new();
    let (mut session, started) = match existing {
        Some(session) => (session, false),
        None => {
            let party = party_of(&info);
            let (profile_key, menu) = profile(&bot, &flow, party.as_ref()).await?;
            let session = Session {
                id: Uuid::now_v7(),
                flow_id: flow.id,
                flow_name: flow.name.clone(),
                conversation_id: info.id,
                party_type: party
                    .as_ref()
                    .map(|party| party.record_type.as_str().to_owned()),
                party_id: party.as_ref().map(|party| party.record_id),
                profile_key: (!profile_key.is_empty()).then_some(profile_key),
                state: SessionState {
                    mode: MODE_MENU.to_owned(),
                    menu,
                    agent_id: None,
                    goal: None,
                    misses: 0,
                },
                status: SESSION_ACTIVE.to_owned(),
                outcome_note: None,
                started_at: now,
                last_activity_at: now,
                expires_at: now,
                ended_at: None,
            };
            store::insert_session(&mut tx, &session).await?;
            (session, true)
        }
    };
    let kind = if started && wants_person(&flow, &inbound.body) {
        turn.ending = Ending::Handoff {
            open_ticket: true,
            summary: None,
        };
        "asked_person"
    } else if started {
        if let Some(greeting) = &flow.definition.greeting {
            turn.say(greeting.clone());
        }
        match flow.definition.menu(&session.state.menu) {
            Some(menu) => turn.outgoing.push(menu_message(&info.channel_kind, menu)),
            None => {
                turn.ending = Ending::Handoff {
                    open_ticket: true,
                    summary: None,
                }
            }
        }
        "start"
    } else if wants_person(&flow, &inbound.body) {
        turn.ending = Ending::Handoff {
            open_ticket: true,
            summary: None,
        };
        "asked_person"
    } else if session.state.mode == MODE_AGENT {
        talk(&bot, &info, &mut session, &mut turn).await?;
        "agent"
    } else {
        let menu = flow.definition.menu(&session.state.menu).cloned();
        match menu.as_ref().and_then(|menu| choose(menu, &inbound)) {
            Some(option) => {
                let option = option.clone();
                act(&bot, &info, &flow, &mut session, &option, &mut turn).await?;
                "choice"
            }
            None => {
                session.state.misses = session.state.misses.saturating_add(1);
                if session.state.misses > flow.definition.max_misses {
                    turn.ending = Ending::Handoff {
                        open_ticket: true,
                        summary: None,
                    };
                } else {
                    turn.say(flow.definition.fallback.clone());
                    if let Some(menu) = &menu {
                        turn.outgoing.push(menu_message(&info.channel_kind, menu));
                    }
                }
                "not_understood"
            }
        }
    };
    if let Ending::Handoff { .. } = turn.ending {
        turn.say(flow.definition.handoff_message.clone());
    }
    session.last_activity_at = now;
    session.expires_at = now + Duration::minutes(i64::from(flow.definition.idle_minutes));
    match &turn.ending {
        Ending::Keep => {}
        Ending::Resolved => {
            session.status = SESSION_RESOLVED.to_owned();
            session.ended_at = Some(now);
        }
        Ending::Handoff { .. } => {
            session.status = SESSION_HANDOFF.to_owned();
            session.ended_at = Some(now);
        }
    }
    let replies: Vec<&str> = turn
        .outgoing
        .iter()
        .map(|item| item.body.as_str())
        .collect();
    store::insert_step(
        &mut tx,
        session.id,
        kind,
        Some(inbound.message_id),
        Some(&truncate(&inbound.body, 2_000)),
        Some(&json!({
            "replies": replies,
            "menu": session.state.menu,
            "mode": session.state.mode,
            "status": session.status,
        })),
    )
    .await?;
    store::save_session(&mut tx, &session).await?;
    tx.commit().await?;
    for outgoing in turn.outgoing {
        send(&bot, info.id, outgoing).await?;
    }
    match turn.ending {
        Ending::Keep => {}
        Ending::Resolved => {
            handling.release(&bot, info.id, HANDLER, true).await?;
        }
        Ending::Handoff {
            open_ticket: wanted,
            summary,
        } => {
            let ticket = if wanted {
                match open_ticket(&bot, &info, summary.or(session.outcome_note.clone())).await {
                    Ok(ticket) => ticket,
                    Err(error) => {
                        tracing::warn!(%error, conversation = %info.id, "bot could not open the ticket on handoff");
                        None
                    }
                }
            } else {
                None
            };
            let mut tx = bot.begin().await?;
            store::insert_step(
                &mut tx,
                session.id,
                "handoff",
                None,
                None,
                Some(&json!({ "ticket": ticket })),
            )
            .await?;
            tx.commit().await?;
            handling.release(&bot, info.id, HANDLER, false).await?;
        }
    }
    Ok(())
}

pub(crate) async fn end_session(
    ctx: &Ctx<'_>,
    conversation_id: Uuid,
    status: &str,
    release: bool,
) -> Result<bool, AppError> {
    let mut tx = ctx.begin().await?;
    let Some(mut session) = store::active_session(&mut tx, conversation_id).await? else {
        tx.rollback().await?;
        return Ok(false);
    };
    let now = Utc::now();
    session.status = status.to_owned();
    session.ended_at = Some(now);
    session.last_activity_at = now;
    store::insert_step(&mut tx, session.id, status, None, None, None).await?;
    store::save_session(&mut tx, &session).await?;
    tx.commit().await?;
    if release {
        handling(ctx)?
            .release(
                ctx,
                conversation_id,
                HANDLER,
                status == crate::model::SESSION_EXPIRED,
            )
            .await?;
    }
    Ok(true)
}
