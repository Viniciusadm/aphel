mod ai_knowledge;
mod article;
mod chunks;
mod config_references;
mod http;
mod index;
mod search;
mod section;

use std::sync::Arc;

use aphel_contract_publication::PublishableDeclaration;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, Manifest, Module, OperationSpec};
use aphel_sdk::ai::{AiTask, AiTier, AiVectorSource};
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::{OperationKey, operation};

use crate::article::{CREATE, DELETE, PUBLISH, READ, UPDATE};

const KEY: &str = "knowledge";
const OP_SEARCH: OperationKey<search::SearchInput, search::SearchOutput> =
    operation!("knowledge.search");

pub struct KnowledgeModule;

impl Module for KnowledgeModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Knowledge base", APHEL_VERSION)
            .description(
                "Internal articles written by teams, reviewed and published, searched by words or by meaning, and handed to the AI as reference",
            )
            .depends_on("publication", "*")
            .optional("ai")
            .optional("search")
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.entity(article::definition()?);
        app.permission(PermissionDefinition::record(Permission::from_static(READ)))
            .grant_to(["admin", "manager", "member"]);
        for permission in [CREATE, UPDATE] {
            app.permission(PermissionDefinition::record(Permission::from_static(
                permission,
            )))
            .grant_team_wide_to(["admin", "manager", "member"]);
        }
        app.permission(PermissionDefinition::record(Permission::from_static(
            DELETE,
        )))
        .grant_to(["admin", "manager"]);
        app.permission(PermissionDefinition::administrative(
            Permission::from_static(PUBLISH),
        ))
        .grant_to(["admin", "manager"]);
        app.contribute(Arc::new(PublishableDeclaration {
            entity: article::ARTICLE.into(),
            format: 1,
            permission: PUBLISH.into(),
        }));
        app.contribute(Arc::new(AiTask::new(
            index::EMBED_TASK,
            AiTier::Embedding,
            "Base de conhecimento: busca por significado",
            "Knowledge base: search by meaning",
        )));
        app.contribute::<dyn AiVectorSource>(Arc::new(index::ArticleVectors));
        app.contribute::<dyn aphel_sdk::ai_knowledge::KnowledgeSource>(Arc::new(
            ai_knowledge::Articles,
        ));
        app.contribute::<dyn aphel_sdk::configuration::ConfigurationReferences>(Arc::new(
            config_references::References,
        ));
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(70, |pool, _registry| {
                Arc::new(section::ArticlesSection::new(pool.clone()))
            }),
        ));
        app.consumer(|env| index::IndexConsumer::shared(env.clone()));
        app.operation(
            OP_SEARCH,
            OperationSpec::read(
                "Search the published knowledge base articles the actor can read: { query, limit? (1-10, default 5) } -> { mode: meaning|text, items: [{ article_id, title, excerpt, score }] }",
            )
            .requiring(READ)
            .labelled(article::labels("Knowledge base search"))
            .ai_tool()
            .with_schemas(search::input_schema(), search::output_schema()),
            |ctx, input| Box::pin(search::for_tool(ctx, input)),
        );
        app.openapi_tag(
            http::TAG,
            "Knowledge base: internal articles and search by meaning",
        )
        .routes(|_| http::router());
        Ok(())
    }
}
