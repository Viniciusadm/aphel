mod agent_tools;
mod ai_context;
mod ai_knowledge;
mod call_intake;
mod companies;
mod conversation;
mod distribution;
mod hooks;
mod identify;
mod intake;
mod notifications;
mod party_tools;
mod portal;
mod service_tasks;
mod store;
mod teach;
mod transfer;
mod transfer_store;
mod triage;
mod triggers;
mod widgets;

use aphel_contract_automation::AutomationBuilder;
use aphel_sdk::assignment::AssignmentTraits;
use std::sync::Arc;

use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, DEFAULT_PRIORITY, Manifest, Migration, Module, SettingField, SettingKind,
};
use aphel_kernel::records::{RecordSaved, RecordSaving, RecordValidating};
use aphel_sdk::platform::application::fields::builtin::{
    field, priority_field, record_field, timestamps, with_fields,
};
use aphel_sdk::platform::application::fields::{
    EntityDefinition, EntityTraits, LocalizedLabels, RecordRelation,
};
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::domain::fields::FieldType;
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::records::GenericRecordHandler;
use aphel_sdk::tickets::{CREATE, DELETE, KEY, KIND_INTERNAL, KIND_REQUEST, READ, TICKET, UPDATE};
use aphel_sdk::workflow::{
    DefaultStage, StageKind, StagedMapping, StagedTable, WorkflowRecordTypes, WorkflowTraits,
};

pub(crate) const TABLE: &str = "tickets";

pub(crate) fn labels(key: &str) -> LocalizedLabels {
    LocalizedLabels::from_catalog(include_str!("../locales/labels.json"), key)
}

fn managed(
    key: &str,
    label: &str,
    field_type: FieldType,
) -> Result<aphel_sdk::platform::application::fields::SystemField, AppError> {
    Ok(field(key, labels(label), field_type)?.owner_managed())
}

fn stage(kind: StageKind, probability: u8, pt: &str, en: &str) -> DefaultStage {
    DefaultStage::new(kind, probability, &[("pt-BR", pt), ("en", en)])
}

fn mapping() -> StagedMapping {
    StagedMapping {
        required_kinds: vec![StageKind::Open, StageKind::Done, StageKind::Canceled],
        completion_by_team: true,
        default_stages: vec![
            stage(StageKind::Open, 0, "Novo", "New"),
            stage(StageKind::Open, 0, "Em atendimento", "In progress"),
            stage(
                StageKind::Open,
                0,
                "Aguardando solicitante",
                "Waiting for requester",
            ),
            stage(
                StageKind::Open,
                0,
                "Aguardando outro setor",
                "Waiting for another team",
            ),
            stage(StageKind::Done, 0, "Resolvido", "Resolved"),
            stage(StageKind::Canceled, 0, "Cancelado", "Canceled"),
        ],
        ..StagedMapping::default()
    }
    .with_kind_label(
        StageKind::Done,
        &[("pt-BR", "Resolvido"), ("en", "Resolved")],
    )
    .with_kind_label(
        StageKind::Canceled,
        &[("pt-BR", "Cancelado"), ("en", "Canceled")],
    )
}

pub(crate) fn definition() -> Result<EntityDefinition, AppError> {
    let record_type = RecordType::from_static(TICKET);
    let mut channel = field("channel", labels("Channel"), FieldType::Select)?;
    for (value, label) in [
        ("whatsapp", "WhatsApp"),
        ("telegram", "Telegram"),
        ("email", "Email"),
        ("phone", "Phone"),
        ("web", "Web"),
        ("internal", "Internal"),
        ("other", "Other"),
    ] {
        channel = channel.with_option(value, labels(label), None);
    }
    let definition =
        EntityDefinition::new(record_type.clone(), TABLE, Permission::from_static(READ))
            .events("ticket")
            .capabilities(
                EntityTraits::default()
                    .with_trait(aphel_sdk::tagging::TAGGABLE)
                    .relatable()
                    .importable()
                    .exportable()
                    .staged(mapping())
                    .notifies()
                    .automatable()
                    .validation_rules()
                    .web_path("tickets")
                    .primary_type()
                    .localized_labels(labels("Tickets"))
                    .singular_labels(labels("Ticket"))
                    .owner_assigned_later()
                    .team_access()
                    .workload_open_while_empty(&["resolved_at", "closed_at"])
                    .related_record("requester_id", RecordType::CONTACT)
                    .related_record("organization_id", RecordType::COMPANY)
                    .free_text_fields(&["description"]),
            )
            .update_permission(Permission::from_static(UPDATE))
            .title_field("subject")
            .owner_column("owner_id")
            .team_column("team_id")
            .soft_delete_column("deleted_at")
            .archive_column("archived_at")
            .system_field(managed("number", "Number", FieldType::Number)?.searchable())
            .system_field(
                field("subject", labels("Subject"), FieldType::Text)?
                    .required()
                    .searchable(),
            )
            .system_field(
                field("description", labels("Description"), FieldType::LongText)?.searchable(),
            )
            .system_field(record_field(
                "requester_id",
                labels("Requester"),
                RecordType::CONTACT.as_str(),
            )?)
            .system_field(record_field(
                "organization_id",
                labels("Organization"),
                RecordType::COMPANY.as_str(),
            )?)
            .system_field(channel)
            .system_field(
                field("kind", labels("Kind"), FieldType::Select)?
                    .with_option(KIND_REQUEST, labels("From a customer"), Some("#1f6feb"))
                    .with_option(KIND_INTERNAL, labels("Internal ticket"), Some("#6e7781")),
            )
            .system_field(field("sender", labels("Sent by"), FieldType::Text)?.searchable())
            .system_field(field("no_reply", labels("Notice"), FieldType::Checkbox)?)
            .system_field(record_field(
                "service_id",
                labels("Service"),
                aphel_sdk::service_catalog::SERVICE,
            )?)
            .system_field(field(
                "team_id",
                labels("Responsible team"),
                FieldType::Team,
            )?)
            .system_field(field("owner_id", labels("Assignee"), FieldType::User)?)
            .system_field(priority_field("priority", None)?)
            .system_field(record_field(
                "pipeline_id",
                labels("Pipeline"),
                RecordType::PIPELINE.as_str(),
            )?)
            .system_field(record_field(
                "stage_id",
                labels("Stage"),
                RecordType::PIPELINE_STAGE.as_str(),
            )?)
            .system_field(managed(
                "stage_entered_at",
                "In stage since",
                FieldType::DateTime,
            )?)
            .system_field(record_field("parent_id", labels("Parent ticket"), TICKET)?)
            .system_field(record_field("root_id", labels("Root ticket"), TICKET)?.owner_managed())
            .system_field(managed(
                "first_response_at",
                "First response at",
                FieldType::DateTime,
            )?)
            .system_field(managed("resolved_at", "Resolved at", FieldType::DateTime)?)
            .system_field(managed("closed_at", "Closed at", FieldType::DateTime)?)
            .system_field(managed(
                "reopened_count",
                "Times reopened",
                FieldType::Number,
            )?)
            .system_field(managed("created_by", "Created by", FieldType::User)?)
            .relation(RecordRelation::has_many(
                "subtickets",
                labels("Subtickets"),
                record_type.clone(),
                "parent_id",
            ))
            .relation(RecordRelation::belongs_to(
                "requester",
                labels("Requester"),
                RecordType::CONTACT,
                "requester_id",
            ))
            .relation(RecordRelation::belongs_to(
                "organization",
                labels("Organization"),
                RecordType::COMPANY,
                "organization_id",
            ));
    Ok(with_fields(definition, timestamps()?)
        .generic_mutations(
            Permission::from_static(CREATE),
            Permission::from_static(DELETE),
        )
        .handler(Arc::new(GenericRecordHandler::new(record_type))))
}

pub struct TicketsModule;

impl Module for TicketsModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Tickets", APHEL_VERSION)
            .description(
                "Requests handled by teams: requester, channel, service, responsible team and assignee, priority and stage, sub-tickets between teams that block the parent until they are done",
            )
            .depends_on("workflow", "*")
            .depends_on("people", "*")
            .depends_on("organizations", "*")
            .depends_on("service_catalog", "*")
            .depends_on("dependencies", "*")
            .optional("messaging")
            .optional("sla")
            .setting(
                SettingField::new(
                    intake::SETTING_CREATE,
                    "Abrir chamado para mensagens recebidas",
                    SettingKind::Boolean,
                )
                .help("Mensagens de WhatsApp e e-mail que não pertencem a um chamado aberto abrem um chamado novo, vinculado à conversa")
                .default_value(serde_json::json!(true)),
            )
            .setting(
                SettingField::new(
                    intake::SETTING_REOPEN_DAYS,
                    "Dias para reabrir pelo cliente",
                    SettingKind::Number {
                        min: Some(0),
                        max: Some(90),
                    },
                )
                .help("Se o cliente escrever até esse número de dias depois da resolução, o mesmo chamado é reaberto; depois disso, abre-se um novo")
                .default_value(serde_json::json!(7)),
            )
            .setting(
                SettingField::new(
                    call_intake::SETTING_CREATE_FROM_CALLS,
                    "Abrir chamado para ligações recebidas",
                    SettingKind::Boolean,
                )
                .help("Ligações recebidas pela telefonia integrada abrem um chamado para quem ligou; quando a gravação é transcrita, o texto entra no chamado e a IA preenche os campos")
                .default_value(serde_json::json!(true)),
            )
            .setting(
                SettingField::new(
                    triage::SETTING_TRIAGE,
                    "Separar as mensagens recebidas antes de abrir chamado",
                    SettingKind::Boolean,
                )
                .help("Cada mensagem nova passa por um filtro e pela IA: o que é pedido vira chamado; avisos que a equipe precisa acompanhar viram chamado sem resposta; spam, ofertas e mensagens sem relação, e pedidos de quem não tem contato cadastrado, ficam na triagem")
                .default_value(serde_json::json!(true)),
            )
            .setting(
                SettingField::new(
                    triage::SETTING_AUTOMATIC,
                    "Remetentes automáticos",
                    SettingKind::LongText,
                )
                .help("Um início de endereço por linha, como noreply ou nao.responda: a IA lê os e-mails desses endereços para saber se são avisos ou ofertas; na dúvida, abre um chamado sem resposta. Sem IA, são separados como ofertas")
                .default_value(serde_json::json!(triage::DEFAULT_AUTOMATIC)),
            )
            .setting(
                SettingField::new(
                    triage::SETTING_OWN_COMPANY,
                    "Empresa do próprio escritório",
                    SettingKind::Text,
                )
                .help("Cadastro da própria empresa entre as empresas: o nome dela na mensagem não diz de qual cliente é o pedido"),
            )
            .setting(
                SettingField::new(
                    triage::SETTING_OFFICE_ADDRESSES,
                    "E-mails do próprio escritório",
                    SettingKind::LongText,
                )
                .help("Um por linha: o que a equipe envia desses endereços abre chamado na empresa citada, sem solicitante"),
            )
            .setting(
                SettingField::new(
                    distribution::SETTING_ASSIGNMENT_RULE,
                    "Regra de distribuição",
                    SettingKind::Text,
                )
                .help("Regra que escolhe o responsável dos chamados que chegam sem um, e de novo quando o chamado muda de equipe; sem regra, o chamado fica na fila da equipe"),
            )
            .optional("ai")
            .optional("assignment")
            .owned_tables(&[
                "ticket_transfers",
                TABLE,
                "ticket_sequence",
                "ticket_service_tasks",
                triage::TABLE,
                "ticket_inbound_senders",
            ])
            .migration(Migration::new(
                1,
                "create tickets",
                include_str!("../migrations/0001_create_tickets.sql"),
            ))
            .migration(Migration::new(
                2,
                "link service tasks to tickets",
                include_str!("../migrations/0002_ticket_service_tasks.sql"),
            ))
            .migration(Migration::new(
                3,
                "triage received messages",
                include_str!("../migrations/0003_create_ticket_inbound.sql"),
            ))
            .migration(Migration::new(
                4,
                "mark tickets that expect no reply",
                include_str!("../migrations/0004_add_ticket_no_reply.sql"),
            ))
            .migration(Migration::new(
                5,
                "requests and internal tickets",
                include_str!("../migrations/0005_ticket_kind.sql"),
            ))
            .migration(Migration::new(
                6,
                "teams of tickets before a conversation transfer",
                include_str!("../migrations/0006_ticket_transfers.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        let definition = definition()?;
        app.contribute::<dyn aphel_sdk::workflow::StagedRecordSource>(Arc::new(StagedTable::of(
            &definition,
        )?));
        app.entity(definition);
        app.entity(triage::definition()?);
        app.contribute(Arc::new(triage::ai_rule()));
        app.contribute(Arc::new(triage::TRIAGE_AI_TASK));
        app.contribute(Arc::new(triage::TRIAGE_FIELDS_TASK));
        app.contribute(Arc::new(triage::digest::AI_TASK));
        app.contribute(Arc::new(triage::split::AI_TASK));
        app.contribute::<dyn aphel_sdk::ai_knowledge::KnowledgeSource>(Arc::new(
            ai_knowledge::Senders,
        ));
        app.contribute::<dyn aphel_sdk::messaging::BlockedSenders>(Arc::new(
            triage::SenderVerdicts,
        ));
        app.contribute::<dyn aphel_sdk::messaging::SilentConversations>(Arc::new(triage::Notices));
        app.contribute::<dyn aphel_sdk::ai_fields::AiFieldScope>(Arc::new(
            ai_context::TicketFields,
        ));
        app.contribute::<dyn aphel_sdk::sla::SlaExemption>(Arc::new(triage::Notices));
        app.contribute(Arc::new(widgets::BRIEF_AI_TASK));
        app.contribute(Arc::new(teach::AI_TASK));
        app.contribute(Arc::new(identify::AI_TASK));
        let board_widgets: [aphel_sdk::dashboard::DashboardWidget; 4] = [
            Arc::new(widgets::QueueWidget),
            Arc::new(widgets::ByTeamWidget),
            Arc::new(widgets::AttentionWidget),
            Arc::new(widgets::BriefWidget),
        ];
        for widget in board_widgets {
            app.contribute::<dyn aphel_sdk::dashboard::WidgetProvider<aphel_sdk::dashboard::WidgetPorts>>(widget);
        }
        app.contribute::<dyn aphel_sdk::dashboard::DashboardSource>(Arc::new(
            widgets::TicketPendingSource,
        ));
        app.contribute::<dyn aphel_sdk::ai::AiContextSource>(Arc::new(ai_context::AiTicket));
        app.contribute::<dyn aphel_sdk::ai_agents::AgentModeSource>(Arc::new(
            ai_context::ServiceMode,
        ));
        party_tools::register(app);
        agent_tools::register(app);
        app.contribute::<dyn aphel_sdk::customer_portal::PortalSection>(std::sync::Arc::new(
            portal::RequestsSection,
        ));
        app.contribute::<dyn aphel_contract_site::SiteContentSource>(std::sync::Arc::new(
            aphel_contract_site::CoreIslands {
                owner: aphel_sdk::tickets::KEY,
                islands: portal::ISLANDS,
            },
        ));
        for default in ai_context::triage() {
            app.contribute(Arc::new(default));
        }
        app.filter(RecordSaving, DEFAULT_PRIORITY, |ctx, saving| {
            Box::pin(hooks::prepare(ctx, saving))
        })
        .on(RecordValidating, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(hooks::validate(ctx, args))
        })
        .on(RecordSaved, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(hooks::after_save(ctx, args))
        })
        .consumer(|env| intake::Intake::shared(env.pool.clone(), env.record_types.clone()))
        .consumer(|env| triage::Decisions::shared(env.pool.clone(), env.record_types.clone()))
        .job(|env| triage::Sweep::shared(env.pool.clone(), env.record_types.clone()))
        .job(|env| triage::digest::Digest::shared(env.pool.clone(), env.record_types.clone()))
        .schedule(triage::sweep_schedule()?)
        .openapi_tag(
            triage::http::TAG,
            "Tickets: triage of received messages before they become tickets",
        )
        .routes(|_| triage::http::router())
        .routes(|_| teach::router())
        .routes(|_| identify::router())
        .routes(|_| companies::router())
        .consumer(|env| call_intake::CallIntake::shared(env.pool.clone(), env.record_types.clone()))
        .consumer(|env| {
            service_tasks::ServiceTasks::shared(env.pool.clone(), env.record_types.clone())
        })
        .consumer(|env| {
            distribution::Distribution::shared(env.pool.clone(), env.record_types.clone())
        })
        .consumer(|env| transfer::Transfers::shared(env.pool.clone(), env.record_types.clone()))
        .triggers(triggers::ticket_triggers());
        app.contribute(Arc::new(aphel_sdk::messaging::ConversationOwner(TICKET)));
        app.contribute::<dyn aphel_sdk::notifications::NotificationSource>(Arc::new(
            notifications::TicketNotifications,
        ));
        app.contribute::<dyn aphel_sdk::notifications::NotificationTexts>(Arc::new(
            notifications::TicketNotificationTexts,
        ));
        app.contribute(Arc::new(
            aphel_sdk::notifications::NotificationKindDefinition::new(
                notifications::TICKET_ASSIGNED,
            )
            .push_by_default(),
        ));
        app.contribute(Arc::new(
            aphel_sdk::notifications::NotificationKindDefinition::new(
                notifications::SUBTICKET_RESOLVED,
            )
            .email_by_default()
            .push_by_default(),
        ));
        for permission in [READ, CREATE, UPDATE] {
            app.permission(PermissionDefinition::record(Permission::from_static(
                permission,
            )))
            .grant_team_wide_to(["admin", "manager", "member"]);
        }
        app.permission(PermissionDefinition::record(Permission::from_static(
            DELETE,
        )))
        .grant_to(["admin", "manager"]);
        app.permission(PermissionDefinition::record(Permission::from_static(
            aphel_sdk::tickets::TRIAGE,
        )))
        .grant_organization_wide_to(["admin", "manager", "member"]);
        Ok(())
    }
}
