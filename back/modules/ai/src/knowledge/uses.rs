use crate::knowledge::model::KnowledgeUseResponse;
use crate::knowledge::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai_knowledge::{PROCEDURE, RULE, SERVICE};
use aphel_sdk::platform::application::shared::RecordRef;
use aphel_sdk::records::{RecordAccess, accessible_record};

fn path(kind: &str, id: &str) -> Option<String> {
    match kind {
        RULE => Some(format!("/ai-knowledge?rule={id}")),
        PROCEDURE => Some(format!("/knowledge/{id}")),
        SERVICE => Some("/settings/services".to_owned()),
        _ => None,
    }
}

async fn served(ctx: &Ctx<'_>, record: &RecordRef) -> Result<Vec<KnowledgeUseResponse>, AppError> {
    let record_type = record.record_type.as_str();
    let Some(values) = ctx.load_record(record_type, record.record_id).await? else {
        return Ok(Vec::new());
    };
    let mut out = Vec::new();
    for scope in aphel_sdk::ai_knowledge::scopes(ctx) {
        let ids = scope.of_record(ctx, record_type, &values).await?;
        if ids.is_empty() {
            continue;
        }
        for target in scope.targets(ctx).await? {
            if ids.contains(&target.id) {
                out.push(KnowledgeUseResponse {
                    kind: scope.kind().to_owned(),
                    path: path(scope.kind(), &target.id),
                    id: target.id,
                    title: target.label,
                    task: None,
                    times: 1,
                    last_used_at: ctx.now(),
                });
            }
        }
    }
    Ok(out)
}

pub(crate) async fn of_record(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: &str,
) -> Result<Vec<KnowledgeUseResponse>, AppError> {
    let record = accessible_record(ctx, record_type, record_id, RecordAccess::Read).await?;
    let locale = ctx.organization_locale().await?;
    let tasks = aphel_sdk::ai::tasks(ctx);
    let mut out: Vec<KnowledgeUseResponse> = served(ctx, &record).await?;
    out.extend(
        store::uses(ctx.pool(), record.record_type.as_str(), record.record_id)
            .await?
            .into_iter()
            .map(|item| KnowledgeUseResponse {
                path: path(&item.kind, &item.item_id),
                task: tasks.iter().find(|task| task.key == item.task).map(|task| {
                    if locale.to_ascii_lowercase().starts_with("pt") {
                        task.label_pt
                    } else {
                        task.label_en
                    }
                    .to_owned()
                }),
                kind: item.kind,
                id: item.item_id,
                title: item.title,
                times: item.times,
                last_used_at: item.last_used_at,
            })
            .filter(|item: &KnowledgeUseResponse| item.kind != SERVICE),
    );
    Ok(out)
}
