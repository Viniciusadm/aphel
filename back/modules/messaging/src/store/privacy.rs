use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::fields::LocalizedLabels;
use aphel_sdk::platform::application::shared::RecordRef;
use aphel_sdk::platform::database::Tx;
use aphel_sdk::platform::domain::access::Permission;
use aphel_sdk::privacy::sql::{push_ids, push_text_match, redact_text, table_exists};
use aphel_sdk::privacy::{
    PrivacyItem, PrivacySource, Redaction, SourceOutcome, SourceRequest, SourceSnapshot,
    SourceTarget, SubjectMatcher,
};
use serde_json::{Value, json};
use sqlx::{MySql, QueryBuilder, Row};
use uuid::Uuid;

pub(crate) struct MessagingPrivacy;

fn ids(values: &[String]) -> Result<Vec<Uuid>, AppError> {
    values
        .iter()
        .map(|value| {
            Uuid::parse_str(value)
                .map_err(|_| AppError::Validation("invalid conversation privacy target".to_owned()))
        })
        .collect()
}

fn push_linked(builder: &mut QueryBuilder<MySql>, records: &[RecordRef]) {
    builder.push(
        "EXISTS (SELECT 1 FROM messaging_conversation_links l WHERE l.conversation_id = c.id AND (FALSE",
    );
    for record in records {
        builder
            .push(" OR (l.record_type = ")
            .push_bind(record.record_type.as_str().to_owned())
            .push(" AND l.record_id = ")
            .push_bind(record.record_id.to_string())
            .push(")");
    }
    builder.push("))");
}

fn selection(builder: &mut QueryBuilder<MySql>, records: &[RecordRef], ids: &[Uuid]) {
    builder.push("(FALSE");
    if !ids.is_empty() {
        builder.push(" OR c.id");
        push_ids(builder, ids);
    }
    if !records.is_empty() {
        builder.push(" OR ");
        push_linked(builder, records);
    }
    builder.push(")");
}

#[async_trait::async_trait]
impl PrivacySource for MessagingPrivacy {
    fn key(&self) -> &'static str {
        "messaging"
    }

    async fn available(&self, ctx: &Ctx<'_>) -> Result<bool, AppError> {
        table_exists(ctx, "messaging_conversations").await
    }

    fn labels(&self) -> LocalizedLabels {
        LocalizedLabels(std::collections::BTreeMap::from([
            ("en".into(), "Conversations".into()),
            ("pt-BR".into(), "Conversas".into()),
        ]))
    }

    async fn search(
        &self,
        ctx: &Ctx<'_>,
        matcher: &SubjectMatcher,
        records: &[RecordRef],
        limit: u32,
    ) -> Result<Vec<PrivacyItem>, AppError> {
        ctx.scope.require(&Permission::PRIVACY_MANAGE)?;
        let mut builder = QueryBuilder::<MySql>::new(
            "SELECT c.id, c.peer, c.peer_name, c.subject, c.last_message_preview, c.last_message_at FROM messaging_conversations c WHERE (",
        );
        push_text_match(&mut builder, "c.peer", matcher);
        builder.push(" OR ");
        push_text_match(&mut builder, "c.peer_name", matcher);
        if !records.is_empty() {
            builder.push(" OR ");
            push_linked(&mut builder, records);
        }
        builder
            .push(") ORDER BY c.last_message_at DESC, c.id LIMIT ")
            .push_bind(limit);
        builder
            .build()
            .fetch_all(ctx.pool())
            .await?
            .iter()
            .map(|row| {
                let id: String = row.try_get("id")?;
                let peer: String = row.try_get("peer")?;
                let name: Option<String> = row.try_get("peer_name")?;
                let preview: Option<String> = row.try_get("last_message_preview")?;
                let at: chrono::NaiveDateTime = row.try_get("last_message_at")?;
                Ok(PrivacyItem {
                    target: SourceTarget {
                        source: self.key().into(),
                        id,
                    },
                    record: None,
                    title: name.unwrap_or_else(|| peer.clone()),
                    excerpt: preview,
                    reason: "conversation".into(),
                    metadata: json!({ "peer": peer, "last_message_at": at.and_utc() }),
                })
            })
            .collect()
    }

    async fn existing(&self, ctx: &Ctx<'_>, values: &[String]) -> Result<Vec<String>, AppError> {
        ctx.scope.require(&Permission::PRIVACY_MANAGE)?;
        let ids = ids(values)?;
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        let mut builder =
            QueryBuilder::<MySql>::new("SELECT id FROM messaging_conversations WHERE id");
        push_ids(&mut builder, &ids);
        Ok(builder.build_query_scalar().fetch_all(ctx.pool()).await?)
    }

    async fn snapshot(
        &self,
        ctx: &Ctx<'_>,
        records: &[RecordRef],
        values: &[String],
    ) -> Result<SourceSnapshot, AppError> {
        ctx.scope.require(&Permission::PRIVACY_MANAGE)?;
        let ids = ids(values)?;
        if records.is_empty() && ids.is_empty() {
            return Ok(SourceSnapshot::default());
        }
        let mut builder = QueryBuilder::<MySql>::new(
            "SELECT c.id AS conversation_id, c.peer, c.peer_name, m.direction, m.subject, m.body, m.created_at \
             FROM messaging_conversations c JOIN messaging_messages m ON m.conversation_id = c.id WHERE ",
        );
        selection(&mut builder, records, &ids);
        builder.push(" ORDER BY c.id, m.created_at, m.id");
        let rows = builder.build().fetch_all(ctx.pool()).await?;
        let data: Vec<Value> = rows
            .iter()
            .map(|row| {
                let at: chrono::NaiveDateTime = row.try_get("created_at")?;
                Ok(json!({
                    "conversation_id": row.try_get::<String, _>("conversation_id")?,
                    "peer": row.try_get::<String, _>("peer")?,
                    "peer_name": row.try_get::<Option<String>, _>("peer_name")?,
                    "direction": row.try_get::<String, _>("direction")?,
                    "subject": row.try_get::<Option<String>, _>("subject")?,
                    "body": row.try_get::<String, _>("body")?,
                    "created_at": at.and_utc(),
                }))
            })
            .collect::<Result<_, AppError>>()?;
        let identifiers = data
            .iter()
            .filter_map(|value| value.get("peer").cloned())
            .collect();
        Ok(SourceSnapshot { data, identifiers })
    }

    async fn erase(
        &self,
        ctx: &Ctx<'_>,
        tx: &mut Tx,
        request: &SourceRequest<'_>,
    ) -> Result<SourceOutcome, AppError> {
        ctx.scope.require(&Permission::PRIVACY_MANAGE)?;
        let ids = ids(request.items)?;
        if request.records.is_empty() && ids.is_empty() {
            return Ok(SourceOutcome::default());
        }
        let mut builder =
            QueryBuilder::<MySql>::new("SELECT c.id FROM messaging_conversations c WHERE ");
        selection(&mut builder, request.records, &ids);
        builder.push(" FOR UPDATE");
        let found: Vec<String> = builder.build_query_scalar().fetch_all(&mut **tx).await?;
        if found.is_empty() {
            return Ok(SourceOutcome::default());
        }
        let mut files = QueryBuilder::<MySql>::new(
            "SELECT a.file_id FROM messaging_attachments a JOIN messaging_messages m ON m.id = a.message_id \
             WHERE a.file_id IS NOT NULL AND m.conversation_id IN (",
        );
        let mut separated = files.separated(", ");
        for id in &found {
            separated.push_bind(id.clone());
        }
        files.push(")");
        let file_ids: Vec<Uuid> = files
            .build_query_scalar::<String>()
            .fetch_all(&mut **tx)
            .await?
            .into_iter()
            .filter_map(|id| Uuid::parse_str(&id).ok())
            .collect();
        let mut delete =
            QueryBuilder::<MySql>::new("DELETE FROM messaging_conversations WHERE id IN (");
        let mut separated = delete.separated(", ");
        for id in &found {
            separated.push_bind(id.clone());
        }
        delete.push(")");
        delete.build().execute(&mut **tx).await?;
        let storage_keys = aphel_sdk::files::release(tx, &file_ids).await?;
        Ok(SourceOutcome {
            affected: found.len() as u64,
            storage_keys,
        })
    }

    async fn redact(
        &self,
        _ctx: &Ctx<'_>,
        tx: &mut Tx,
        redaction: &Redaction,
    ) -> Result<u64, AppError> {
        Ok(
            redact_text(tx, "messaging_messages", "body", redaction).await?
                + redact_text(tx, "messaging_attachments", "transcript", redaction).await?,
        )
    }
}
