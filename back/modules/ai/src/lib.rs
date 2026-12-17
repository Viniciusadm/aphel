mod agents;
mod config;
mod context;
mod exposed_operations;
mod features;
mod fields;
mod gateway;
mod http;
mod http_config;
mod knowledge;
mod model;
mod profiles;
mod provider;
mod query;
mod records;
mod section;
mod service;
mod store;
mod vector_store;
mod vectors;

use std::sync::Arc;

use async_trait::async_trait;
use serde_json::{Value, json};

use crate::config::{
    DEFAULT_DAILY_LIMIT, DEFAULT_USER_HOURLY_LIMIT, MAX_KEEP_PROMPTS_DAYS, SETTING_DAILY_LIMIT,
    SETTING_KEEP_PROMPTS_DAYS, SETTING_SEND_PERSONAL_DATA, SETTING_USER_HOURLY_LIMIT, TASK_COMPOSE,
    TASK_NEXT_ACTIONS, TASK_QUERY, TASK_SUMMARY,
};
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::modules::{
    AppBuilder, Manifest, Migration, Module, ModuleCtx, SettingField, SettingKind,
};
use aphel_sdk::ai::{AiGateway, AiRecordContexts, AiTask, AiTier, AiVectorIndex, PLUGIN_TASK};
use aphel_sdk::platform::application::jobs::ScheduledJobDefinition;
use aphel_sdk::platform::application::shared::{JobContext, JobHandler};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};

pub(crate) const KEY: &str = "ai";
pub(crate) const VERSION: &str = "0.3.0";
pub(crate) const TAG: &str = "ai";
pub(crate) const USE_PERMISSION: &str = "ai.use";
pub(crate) const VIEW_USAGE_PERMISSION: &str = "ai.view_usage";
pub(crate) const USE: Permission = Permission::from_static(USE_PERMISSION);
pub(crate) const VIEW_USAGE: Permission = Permission::from_static(VIEW_USAGE_PERMISSION);
const PAYLOAD_PRUNE_JOB: &str = "ai.prune_payloads";
const PAYLOAD_PRUNE_CRON: &str = "0 15 3 * * *";

const TASKS: [AiTask; 6] = [
    AiTask::new(
        aphel_sdk::ai::TRANSCRIBE_TASK,
        AiTier::Transcription,
        "Transcrição de áudio",
        "Audio transcription",
    ),
    AiTask::new(
        TASK_SUMMARY,
        AiTier::Strong,
        "Resumo do registro",
        "Record summary",
    ),
    AiTask::new(
        TASK_NEXT_ACTIONS,
        AiTier::Strong,
        "Sugestões de próximas ações",
        "Next action suggestions",
    ),
    AiTask::new(
        TASK_COMPOSE,
        AiTier::Strong,
        "Assistente de redação",
        "Writing assistant",
    ),
    AiTask::new(
        TASK_QUERY,
        AiTier::Fast,
        "Consulta em linguagem natural",
        "Natural language query",
    ),
    AiTask::new(
        PLUGIN_TASK,
        AiTier::Strong,
        "Uso por plugins",
        "Use by plugins",
    ),
];

pub struct AiModule;

struct PayloadPrune {
    pool: Db,
}

#[async_trait]
impl JobHandler for PayloadPrune {
    fn kind(&self) -> &str {
        PAYLOAD_PRUNE_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        store::config::prune_payloads(&self.pool).await?;
        Ok(())
    }
}

fn payload_prune_schedule() -> ScheduledJobDefinition {
    ScheduledJobDefinition::new(PAYLOAD_PRUNE_JOB, PAYLOAD_PRUNE_CRON)
        .expect("the AI payload prune cron expression is valid")
        .with_max_attempts(1)
}

#[async_trait]
impl Module for AiModule {
    fn manifest(&self) -> Manifest {
        let mut manifest = Manifest::new(KEY, "AI", VERSION)
            .description(
                "AI for the whole platform: providers and models with prices, routing by task with fallback, limits, a cost log, transcription, embeddings, the record summary, next actions, writing and query assistants, fields filled by AI with a review queue, and AI agents that help on records or work on them alone",
            )
            .requires_aphel("0.1.0");
        manifest.base = manifest
            .base
            .permission(USE_PERMISSION, "Usar o assistente de IA")
            .permission(
                VIEW_USAGE_PERMISSION,
                "Ver o uso e o registro de chamadas da IA",
            );
        let manifest = manifest
            .setting(
                SettingField::new(
                    SETTING_DAILY_LIMIT,
                    "Limite diário de chamadas",
                    SettingKind::Number {
                        min: Some(1),
                        max: Some(1_000_000),
                    },
                )
                .required()
                .default_value(json!(DEFAULT_DAILY_LIMIT))
                .help("Chamadas aos provedores por dia, somando todas as tarefas"),
            )
            .setting(
                SettingField::new(
                    SETTING_USER_HOURLY_LIMIT,
                    "Limite por usuário por hora",
                    SettingKind::Number {
                        min: Some(1),
                        max: Some(10_000),
                    },
                )
                .required()
                .default_value(json!(DEFAULT_USER_HOURLY_LIMIT))
                .help("Chamadas feitas pelo sistema (automações, atendimento automático) não entram neste limite"),
            )
            .setting(
                SettingField::new(
                    SETTING_SEND_PERSONAL_DATA,
                    "Enviar dados pessoais",
                    SettingKind::Boolean,
                )
                .default_value(json!(true))
                .help("Desligado, campos marcados como dados pessoais (nome, e-mail, telefone…) e nomes de pessoas não são enviados. Campos sensíveis nunca são enviados"),
            )
            .setting(
                SettingField::new(
                    SETTING_KEEP_PROMPTS_DAYS,
                    "Guardar pedidos e respostas (dias)",
                    SettingKind::Number {
                        min: Some(0),
                        max: Some(i64::from(MAX_KEEP_PROMPTS_DAYS)),
                    },
                )
                .default_value(json!(0))
                .help("0 não guarda o conteúdo enviado à IA. Acima de 0, o pedido e a resposta de cada chamada ficam disponíveis para revisão por esse número de dias"),
            )
            .migration(Migration::new(
                1,
                "create ai call log and daily usage",
                include_str!("../migrations/0001_ai.sql"),
            ))
            .migration(Migration::new(
                2,
                "providers, models and routing",
                include_str!("../migrations/0002_providers_and_routes.sql"),
            ))
            .migration(Migration::new(
                3,
                "embeddings searched by meaning",
                include_str!("../migrations/0003_embeddings.sql"),
            ));
        knowledge::manifest(agents::manifest(fields::manifest(manifest)))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contract(aphel_sdk::ai::DESCRIPTOR);
        for task in TASKS {
            app.contribute(Arc::new(task));
        }
        app.provide::<dyn AiGateway>(Arc::new(gateway::Gateway));
        app.provide::<dyn AiRecordContexts>(Arc::new(context::Contexts));
        app.provide::<dyn AiVectorIndex>(Arc::new(vectors::Index));
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(40, |pool, _| {
                Arc::new(section::AiSection::new(pool.clone()))
            }),
        ));
        app.openapi_tag(
            TAG,
            "AI: providers, models, routing by task, usage and cost, and the record assistants",
        )
        .routes(|_| http::router().merge(http_config::router()))
        .job(|env| {
            Arc::new(PayloadPrune {
                pool: env.pool.clone(),
            })
        })
        .schedule(payload_prune_schedule())
        .job(|env| Arc::new(vectors::Reindex::new(env.clone())));
        app.permission(PermissionDefinition::administrative(USE));
        app.permission(PermissionDefinition::administrative(VIEW_USAGE));
        exposed_operations::register(app);
        fields::register(app);
        agents::register(app);
        knowledge::register(app);
        Ok(())
    }

    fn validate_settings(&self, settings: &Value) -> Vec<FieldViolation> {
        let mut violations = Vec::new();
        if settings
            .get(SETTING_KEEP_PROMPTS_DAYS)
            .and_then(Value::as_f64)
            .is_some_and(|days| days < 0.0 || days > f64::from(MAX_KEEP_PROMPTS_DAYS))
        {
            violations.push(FieldViolation::new(
                SETTING_KEEP_PROMPTS_DAYS,
                format!("must be between 0 and {MAX_KEEP_PROMPTS_DAYS}"),
            ));
        }
        violations
    }

    async fn export_data(&self, ctx: &mut ModuleCtx<'_>) -> Result<Value, AppError> {
        let totals = store::totals_since(ctx.pool, store::thirty_days_ago()).await?;
        Ok(json!({
            "note": "ai_calls holds call metadata and cost; prompts and answers are kept in ai_call_payloads only when keep_prompts_days is above 0",
            "last_30_days": {
                "calls": totals.calls,
                "errors": totals.errors,
                "input_tokens": totals.input_tokens,
                "output_tokens": totals.output_tokens,
            }
        }))
    }

    async fn purge_data(&self, _ctx: &mut ModuleCtx<'_>, tx: &mut Tx) -> Result<(), AppError> {
        store::purge(tx).await
    }
}
