pub(crate) mod access;
pub(crate) mod attachments;
pub(crate) mod privacy;
pub(crate) mod reference_cleanup;
pub(crate) mod transfers;

use chrono::NaiveDateTime;
use serde_json::Value;
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use sqlx::{self, AssertSqlSafe, MySql, MySqlPool, Row};
use uuid::Uuid;

use crate::channels::ChannelKind;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::platform::database::transaction::Tx;

#[derive(Debug, Clone)]
pub(crate) struct StoredChannel {
    pub(crate) id: Uuid,
    pub(crate) kind: ChannelKind,
    pub(crate) name: String,
    pub(crate) config: Value,
    pub(crate) is_active: bool,
    pub(crate) status: String,
    pub(crate) last_error: Option<String>,
    pub(crate) last_checked_at: Option<NaiveDateTime>,
    pub(crate) last_polled_at: Option<NaiveDateTime>,
    pub(crate) imap_uid_validity: Option<u64>,
    pub(crate) imap_last_uid: Option<u64>,
    pub(crate) acting_user_id: Option<Uuid>,
    pub(crate) notices: crate::model::ChannelNotices,
    pub(crate) created_by: Uuid,
    pub(crate) created_at: NaiveDateTime,
    pub(crate) updated_at: NaiveDateTime,
}

impl StoredChannel {
    pub(crate) fn address(&self) -> String {
        aphel_sdk::messaging::compiled_channel_provider(self.kind.as_str())
            .map(|provider| provider.address(&self.config))
            .unwrap_or_default()
    }
}

#[derive(Debug, Clone)]
pub(crate) struct StoredConversation {
    pub(crate) id: Uuid,
    pub(crate) channel_id: Uuid,
    pub(crate) peer: String,
    pub(crate) peer_name: Option<String>,
    pub(crate) subject: Option<String>,
    pub(crate) links: Vec<RecordRef>,
    pub(crate) status: String,
    pub(crate) assignee_user_id: Option<Uuid>,
    pub(crate) handler: Option<String>,
    pub(crate) unread_count: u32,
    pub(crate) last_message_at: NaiveDateTime,
    pub(crate) last_inbound_at: Option<NaiveDateTime>,
    pub(crate) last_message_preview: Option<String>,
    pub(crate) last_message_direction: Option<String>,
    pub(crate) created_at: NaiveDateTime,
}

#[derive(Debug, Clone)]
pub(crate) struct StoredMessage {
    pub(crate) id: Uuid,
    pub(crate) conversation_id: Uuid,
    pub(crate) channel_id: Uuid,
    pub(crate) direction: String,
    pub(crate) external_id: Option<String>,
    pub(crate) sender: String,
    pub(crate) sender_name: Option<String>,
    pub(crate) subject: Option<String>,
    pub(crate) body: String,
    pub(crate) message_type: String,
    pub(crate) content: Option<Value>,
    pub(crate) option_id: Option<String>,
    pub(crate) status: String,
    pub(crate) error_code: Option<String>,
    pub(crate) error_message: Option<String>,
    pub(crate) in_reply_to: Option<String>,
    pub(crate) thread_references: Option<String>,
    pub(crate) sent_by_user_id: Option<Uuid>,
    pub(crate) sent_by_service: Option<String>,
    pub(crate) provider_timestamp: Option<NaiveDateTime>,
    pub(crate) sent_at: Option<NaiveDateTime>,
    pub(crate) delivered_at: Option<NaiveDateTime>,
    pub(crate) read_at: Option<NaiveDateTime>,
    pub(crate) html_designed: Option<bool>,
    pub(crate) created_at: NaiveDateTime,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct ConversationFilter {
    pub(crate) channel_id: Option<Uuid>,
    pub(crate) status: Option<String>,
    pub(crate) assignee: Option<AssigneeFilter>,
    pub(crate) linked: Option<RecordRef>,
    pub(crate) unread: bool,
    pub(crate) search: Option<String>,
    pub(crate) hidden: aphel_sdk::messaging::SenderRules,
    pub(crate) reach: crate::access::Reach,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum AssigneeFilter {
    Unassigned,
    User(Uuid),
}

fn uuid_column(row: &MySqlRow, column: &str) -> Result<Uuid, AppError> {
    let value: String = row.try_get(column)?;
    Uuid::parse_str(&value)
        .map_err(|_| AppError::Internal(format!("{column} {value} is not a UUID")))
}

fn optional_uuid_column(row: &MySqlRow, column: &str) -> Result<Option<Uuid>, AppError> {
    let value: Option<String> = row.try_get(column)?;
    value
        .map(|value| {
            Uuid::parse_str(&value)
                .map_err(|_| AppError::Internal(format!("{column} {value} is not a UUID")))
        })
        .transpose()
}

fn optional_id(value: Option<Uuid>) -> Option<String> {
    value.map(|id| id.to_string())
}

const CHANNEL_COLUMNS: &str = "id, kind, name, config, is_active, status, last_error, last_checked_at, last_polled_at, imap_uid_validity, imap_last_uid, acting_user_id, notices, created_by, created_at, updated_at";

fn channel_from_row(row: &MySqlRow) -> Result<StoredChannel, AppError> {
    let kind: String = row.try_get("kind")?;
    let Json(config): Json<Value> = row.try_get("config")?;
    Ok(StoredChannel {
        id: uuid_column(row, "id")?,
        kind: ChannelKind::parse(&kind)
            .ok_or_else(|| AppError::Internal(format!("unknown channel kind {kind}")))?,
        name: row.try_get("name")?,
        config,
        is_active: row.try_get("is_active")?,
        status: row.try_get("status")?,
        last_error: row.try_get("last_error")?,
        last_checked_at: row.try_get("last_checked_at")?,
        last_polled_at: row.try_get("last_polled_at")?,
        imap_uid_validity: row.try_get("imap_uid_validity")?,
        imap_last_uid: row.try_get("imap_last_uid")?,
        acting_user_id: optional_uuid_column(row, "acting_user_id")?,
        notices: row
            .try_get::<Option<Json<crate::model::ChannelNotices>>, _>("notices")?
            .map(|Json(notices)| notices)
            .unwrap_or_default(),
        created_by: uuid_column(row, "created_by")?,
        created_at: row.try_get("created_at")?,
        updated_at: row.try_get("updated_at")?,
    })
}

pub(crate) async fn list_channels(pool: &MySqlPool) -> Result<Vec<StoredChannel>, AppError> {
    let rows = sqlx::query(AssertSqlSafe(format!(
        "SELECT {CHANNEL_COLUMNS} FROM messaging_channels ORDER BY name, id"
    )))
    .fetch_all(pool)
    .await?;
    rows.iter().map(channel_from_row).collect()
}

pub(crate) async fn find_channel<'e, E>(
    executor: E,
    id: Uuid,
) -> Result<Option<StoredChannel>, AppError>
where
    E: sqlx::Executor<'e, Database = MySql>,
{
    let row = sqlx::query(AssertSqlSafe(format!(
        "SELECT {CHANNEL_COLUMNS} FROM messaging_channels WHERE id = ?"
    )))
    .bind(id.to_string())
    .fetch_optional(executor)
    .await?;
    row.as_ref().map(channel_from_row).transpose()
}

pub(crate) async fn polling_channels(pool: &MySqlPool) -> Result<Vec<StoredChannel>, AppError> {
    let rows = sqlx::query(AssertSqlSafe(format!(
        "SELECT {CHANNEL_COLUMNS} FROM messaging_channels WHERE kind = 'email' AND is_active = 1"
    )))
    .fetch_all(pool)
    .await?;
    rows.iter().map(channel_from_row).collect()
}

pub(crate) async fn insert_channel(tx: &mut Tx, channel: &StoredChannel) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO messaging_channels (id, kind, name, config, is_active, status, acting_user_id, notices, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(channel.id.to_string())
    .bind(channel.kind.as_str())
    .bind(&channel.name)
    .bind(Json(&channel.config))
    .bind(channel.is_active)
    .bind(&channel.status)
    .bind(optional_id(channel.acting_user_id))
    .bind(Json(&channel.notices))
    .bind(channel.created_by.to_string())
    .bind(channel.created_at)
    .bind(channel.updated_at)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn update_channel(tx: &mut Tx, channel: &StoredChannel) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_channels SET name = ?, config = ?, is_active = ?, status = ?, last_error = ?, acting_user_id = ?, notices = ?, imap_uid_validity = ?, imap_last_uid = ?, updated_at = ? WHERE id = ?",
    )
    .bind(&channel.name)
    .bind(Json(&channel.config))
    .bind(channel.is_active)
    .bind(&channel.status)
    .bind(&channel.last_error)
    .bind(optional_id(channel.acting_user_id))
    .bind(Json(&channel.notices))
    .bind(channel.imap_uid_validity)
    .bind(channel.imap_last_uid)
    .bind(channel.updated_at)
    .bind(channel.id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn notice_channels(pool: &MySqlPool) -> Result<Vec<StoredChannel>, AppError> {
    let sql = format!(
        "SELECT {CHANNEL_COLUMNS} FROM messaging_channels WHERE is_active = 1 AND JSON_EXTRACT(notices, '$.enabled') = TRUE ORDER BY name, id"
    );
    let rows = sqlx::query(sqlx::AssertSqlSafe(sql))
        .fetch_all(pool)
        .await?;
    rows.iter().map(channel_from_row).collect()
}

pub(crate) async fn delete_channel(tx: &mut Tx, id: Uuid) -> Result<(), AppError> {
    sqlx::query("DELETE FROM messaging_ingest_locks WHERE channel_id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    sqlx::query("DELETE FROM messaging_channels WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn count_channels(pool: &MySqlPool) -> Result<u64, AppError> {
    let total: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM messaging_channels")
        .fetch_one(pool)
        .await?;
    Ok(u64::try_from(total).unwrap_or_default())
}

pub(crate) async fn count_channel_conversations(
    pool: &MySqlPool,
    channel_id: Uuid,
) -> Result<u64, AppError> {
    let total: i64 =
        sqlx::query_scalar(
            "SELECT COUNT(*) FROM messaging_conversations c WHERE c.channel_id = ? \
             OR EXISTS (SELECT 1 FROM messaging_messages m WHERE m.conversation_id = c.id AND m.channel_id = ?)",
        )
            .bind(channel_id.to_string())
            .bind(channel_id.to_string())
            .fetch_one(pool)
            .await?;
    Ok(u64::try_from(total).unwrap_or_default())
}

pub(crate) async fn record_channel_check(
    pool: &MySqlPool,
    channel: &StoredChannel,
    error: Option<&str>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_channels SET status = ?, last_error = ?, last_checked_at = ? WHERE id = ?",
    )
    .bind(if error.is_some() { "error" } else { "active" })
    .bind(error)
    .bind(crate::text::now())
    .bind(channel.id.to_string())
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn record_channel_poll(
    pool: &MySqlPool,
    channel: &StoredChannel,
    error: Option<&str>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_channels SET status = ?, last_error = ?, last_polled_at = ? WHERE id = ?",
    )
    .bind(if error.is_some() { "error" } else { "active" })
    .bind(error)
    .bind(crate::text::now())
    .bind(channel.id.to_string())
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn record_channel_error(
    pool: &MySqlPool,
    channel: &StoredChannel,
    error: &str,
) -> Result<(), AppError> {
    sqlx::query("UPDATE messaging_channels SET last_error = ? WHERE id = ?")
        .bind(error)
        .bind(channel.id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn save_imap_state(
    pool: &MySqlPool,
    channel: &StoredChannel,
    uid_validity: Option<u64>,
    last_uid: Option<u64>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_channels SET imap_uid_validity = ?, imap_last_uid = ? WHERE id = ?",
    )
    .bind(uid_validity)
    .bind(last_uid)
    .bind(channel.id.to_string())
    .execute(pool)
    .await?;
    Ok(())
}

const CONVERSATION_COLUMNS: &str = "id, channel_id, peer, peer_name, subject, status, assignee_user_id, handler, unread_count, last_message_at, last_inbound_at, last_message_preview, last_message_direction, created_at, \
     (SELECT JSON_ARRAYAGG(JSON_OBJECT('record_type', l.record_type, 'record_id', l.record_id)) \
      FROM messaging_conversation_links l WHERE l.conversation_id = messaging_conversations.id) AS links";

fn links_from_row(row: &MySqlRow) -> Result<Vec<RecordRef>, AppError> {
    let links: Option<Json<Vec<Value>>> = row.try_get("links")?;
    Ok(links
        .map(|Json(links)| links)
        .unwrap_or_default()
        .iter()
        .filter_map(|link| {
            let record_type = RecordType::parse(link.get("record_type")?.as_str()?).ok()?;
            let id = Uuid::parse_str(link.get("record_id")?.as_str()?).ok()?;
            Some(RecordRef::new(record_type, id))
        })
        .collect())
}

pub(crate) async fn add_link(
    tx: &mut Tx,
    conversation_id: Uuid,
    record: &RecordRef,
) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "INSERT IGNORE INTO messaging_conversation_links (conversation_id, record_type, record_id) VALUES (?, ?, ?)",
    )
    .bind(conversation_id.to_string())
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .execute(&mut **tx)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn remove_link(
    tx: &mut Tx,
    conversation_id: Uuid,
    record: &RecordRef,
) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "DELETE FROM messaging_conversation_links WHERE conversation_id = ? AND record_type = ? AND record_id = ?",
    )
    .bind(conversation_id.to_string())
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .execute(&mut **tx)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn latest_linked_conversation(
    pool: &MySqlPool,
    record: &RecordRef,
) -> Result<Option<Uuid>, AppError> {
    let id: Option<String> = sqlx::query_scalar(
        "SELECT c.id FROM messaging_conversations c JOIN messaging_conversation_links l ON l.conversation_id = c.id \
         WHERE l.record_type = ? AND l.record_id = ? ORDER BY c.last_message_at DESC, c.id DESC LIMIT 1",
    )
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .fetch_optional(pool)
    .await?;
    Ok(id.and_then(|id| Uuid::parse_str(&id).ok()))
}

pub(crate) struct MailboxOf {
    pub(crate) record: RecordRef,
    pub(crate) conversation_id: Uuid,
    pub(crate) received_in: Uuid,
    pub(crate) channel_id: Uuid,
}

pub(crate) const RECEIVED_IN: &str = "COALESCE((SELECT m.channel_id FROM messaging_messages m \
     WHERE m.conversation_id = c.id AND m.direction = 'in' ORDER BY m.created_at, m.id LIMIT 1), c.channel_id)";

pub(crate) async fn mailboxes_of(
    pool: &MySqlPool,
    records: &[RecordRef],
) -> Result<Vec<MailboxOf>, AppError> {
    if records.is_empty() {
        return Ok(Vec::new());
    }
    let marks = vec!["(?, ?)"; records.len()].join(", ");
    let sql = format!(
        "SELECT l.record_type, l.record_id, c.id, {RECEIVED_IN}, c.channel_id FROM messaging_conversation_links l \
         JOIN messaging_conversations c ON c.id = l.conversation_id \
         WHERE (l.record_type, l.record_id) IN ({marks}) ORDER BY l.created_at, c.id"
    );
    let mut query =
        sqlx::query_as::<_, (String, String, String, String, String)>(AssertSqlSafe(sql));
    for record in records {
        query = query
            .bind(record.record_type.as_str())
            .bind(record.record_id.to_string());
    }
    Ok(query
        .fetch_all(pool)
        .await?
        .into_iter()
        .filter_map(|(record_type, id, conversation, received_in, channel)| {
            Some(MailboxOf {
                record: RecordRef::new(
                    RecordType::parse(&record_type).ok()?,
                    Uuid::parse_str(&id).ok()?,
                ),
                conversation_id: Uuid::parse_str(&conversation).ok()?,
                received_in: Uuid::parse_str(&received_in).ok()?,
                channel_id: Uuid::parse_str(&channel).ok()?,
            })
        })
        .collect())
}

pub(crate) async fn received_in(
    pool: &MySqlPool,
    conversation_id: Uuid,
) -> Result<Option<Uuid>, AppError> {
    let id: Option<String> = sqlx::query_scalar(AssertSqlSafe(format!(
        "SELECT {RECEIVED_IN} FROM messaging_conversations c WHERE c.id = ?"
    )))
    .bind(conversation_id.to_string())
    .fetch_optional(pool)
    .await?;
    Ok(id.and_then(|id| Uuid::parse_str(&id).ok()))
}

pub(crate) struct ThreadMessage {
    pub(crate) direction: String,
    pub(crate) sender: String,
    pub(crate) sender_name: Option<String>,
    pub(crate) subject: Option<String>,
    pub(crate) body: String,
    pub(crate) at: chrono::DateTime<chrono::Utc>,
    pub(crate) attachments: Vec<String>,
}

pub(crate) async fn recent_thread(
    pool: &MySqlPool,
    conversation_id: Uuid,
    limit: u32,
) -> Result<Vec<ThreadMessage>, AppError> {
    let rows = sqlx::query(
        "SELECT m.id, m.direction, m.sender, m.sender_name, m.subject, m.body, m.created_at, \
         (SELECT GROUP_CONCAT(COALESCE(a.filename, a.kind) ORDER BY a.created_at SEPARATOR '\\n') \
          FROM messaging_attachments a WHERE a.message_id = m.id) AS attachments \
         FROM messaging_messages m WHERE m.conversation_id = ? \
         AND m.message_type NOT IN ('auto_reply', 'bounce') \
         ORDER BY m.created_at DESC, m.id DESC LIMIT ?",
    )
    .bind(conversation_id.to_string())
    .bind(limit)
    .fetch_all(pool)
    .await?;
    rows.iter()
        .rev()
        .map(|row| {
            let at: NaiveDateTime = row.try_get("created_at")?;
            let attachments: Option<String> = row.try_get("attachments")?;
            Ok(ThreadMessage {
                direction: row.try_get("direction")?,
                sender: row.try_get("sender")?,
                sender_name: row.try_get("sender_name")?,
                subject: row.try_get("subject")?,
                body: row.try_get("body")?,
                at: at.and_utc(),
                attachments: attachments
                    .unwrap_or_default()
                    .lines()
                    .filter(|line| !line.trim().is_empty())
                    .map(str::to_owned)
                    .collect(),
            })
        })
        .collect()
}

pub(crate) async fn delivered_to(
    pool: &MySqlPool,
    record: &RecordRef,
    contact_id: Uuid,
    since: chrono::DateTime<chrono::Utc>,
) -> Result<Vec<(String, chrono::DateTime<chrono::Utc>)>, AppError> {
    let rows = sqlx::query(
        "SELECT m.body, m.created_at FROM messaging_messages m \
         JOIN messaging_conversation_links l ON l.conversation_id = m.conversation_id \
         JOIN messaging_conversation_links p ON p.conversation_id = m.conversation_id \
         AND p.record_type = 'people.person' \
         WHERE l.record_type = ? AND l.record_id = ? AND p.record_id = ? AND m.direction = 'out' \
         AND m.status IN ('sent', 'delivered', 'read') AND m.message_type NOT IN ('auto_reply', 'bounce') \
         AND m.created_at >= ? ORDER BY m.created_at DESC LIMIT 20",
    )
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .bind(contact_id.to_string())
    .bind(since.naive_utc())
    .fetch_all(pool)
    .await?;
    rows.iter()
        .rev()
        .map(|row| {
            let at: chrono::NaiveDateTime = row.try_get("created_at")?;
            Ok((row.try_get("body")?, at.and_utc()))
        })
        .collect()
}

pub(crate) async fn forget_record_links(tx: &mut Tx, record: &RecordRef) -> Result<(), AppError> {
    sqlx::query("DELETE FROM messaging_conversation_links WHERE record_type = ? AND record_id = ?")
        .bind(record.record_type.as_str())
        .bind(record.record_id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

fn conversation_from_row(row: &MySqlRow) -> Result<StoredConversation, AppError> {
    Ok(StoredConversation {
        id: uuid_column(row, "id")?,
        channel_id: uuid_column(row, "channel_id")?,
        peer: row.try_get("peer")?,
        peer_name: row.try_get("peer_name")?,
        subject: row.try_get("subject")?,
        links: links_from_row(row)?,
        status: row.try_get("status")?,
        assignee_user_id: optional_uuid_column(row, "assignee_user_id")?,
        handler: row.try_get("handler")?,
        unread_count: row.try_get("unread_count")?,
        last_message_at: row.try_get("last_message_at")?,
        last_inbound_at: row.try_get("last_inbound_at")?,
        last_message_preview: row.try_get("last_message_preview")?,
        last_message_direction: row.try_get("last_message_direction")?,
        created_at: row.try_get("created_at")?,
    })
}

pub(crate) async fn find_conversation<'e, E>(
    executor: E,
    id: Uuid,
) -> Result<Option<StoredConversation>, AppError>
where
    E: sqlx::Executor<'e, Database = MySql>,
{
    let row = sqlx::query(AssertSqlSafe(format!(
        "SELECT {CONVERSATION_COLUMNS} FROM messaging_conversations WHERE id = ?"
    )))
    .bind(id.to_string())
    .fetch_optional(executor)
    .await?;
    row.as_ref().map(conversation_from_row).transpose()
}

pub(crate) async fn find_conversation_for_update(
    tx: &mut Tx,
    id: Uuid,
) -> Result<Option<StoredConversation>, AppError> {
    let row = sqlx::query(AssertSqlSafe(format!(
        "SELECT {CONVERSATION_COLUMNS} FROM messaging_conversations WHERE id = ? FOR UPDATE"
    )))
    .bind(id.to_string())
    .fetch_optional(&mut **tx)
    .await?;
    row.as_ref().map(conversation_from_row).transpose()
}

pub(crate) async fn latest_conversation_with_peer(
    pool: &MySqlPool,
    channel_id: Uuid,
    peer: &str,
) -> Result<Option<StoredConversation>, AppError> {
    let row = sqlx::query(AssertSqlSafe(format!(
        "SELECT {CONVERSATION_COLUMNS} FROM messaging_conversations WHERE channel_id = ? AND peer = ? ORDER BY last_message_at DESC, id DESC LIMIT 1"
    )))
    .bind(channel_id.to_string())
    .bind(peer)
    .fetch_optional(pool)
    .await?;
    row.as_ref().map(conversation_from_row).transpose()
}

pub(crate) async fn conversation_by_message_ids(
    pool: &MySqlPool,
    channel_id: Uuid,
    external_ids: &[String],
) -> Result<Option<Uuid>, AppError> {
    if external_ids.is_empty() {
        return Ok(None);
    }
    let placeholders = vec!["?"; external_ids.len()].join(", ");
    let mut query = sqlx::query_scalar::<_, String>(AssertSqlSafe(format!(
        "SELECT conversation_id FROM messaging_messages WHERE channel_id = ? AND external_id IN ({placeholders}) ORDER BY created_at DESC LIMIT 1"
    )))
    .bind(channel_id.to_string());
    for id in external_ids {
        query = query.bind(id);
    }
    let found = query.fetch_optional(pool).await?;
    Ok(found.and_then(|id| Uuid::parse_str(&id).ok()))
}

pub(crate) async fn insert_conversation(
    tx: &mut Tx,
    conversation: &StoredConversation,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO messaging_conversations (id, channel_id, peer, peer_name, subject, status, assignee_user_id, handler, unread_count, last_message_at, last_inbound_at, last_message_preview, last_message_direction, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(conversation.id.to_string())
    .bind(conversation.channel_id.to_string())
    .bind(&conversation.peer)
    .bind(&conversation.peer_name)
    .bind(&conversation.subject)
    .bind(&conversation.status)
    .bind(optional_id(conversation.assignee_user_id))
    .bind(&conversation.handler)
    .bind(conversation.unread_count)
    .bind(conversation.last_message_at)
    .bind(conversation.last_inbound_at)
    .bind(&conversation.last_message_preview)
    .bind(&conversation.last_message_direction)
    .bind(conversation.created_at)
    .execute(&mut **tx)
    .await?;
    for record in &conversation.links {
        add_link(tx, conversation.id, record).await?;
    }
    Ok(())
}

pub(crate) async fn save_conversation(
    tx: &mut Tx,
    conversation: &StoredConversation,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_conversations SET peer_name = ?, subject = ?, status = ?, assignee_user_id = ?, handler = ?, unread_count = ?, last_message_at = ?, last_inbound_at = ?, last_message_preview = ?, last_message_direction = ? WHERE id = ?",
    )
    .bind(&conversation.peer_name)
    .bind(&conversation.subject)
    .bind(&conversation.status)
    .bind(optional_id(conversation.assignee_user_id))
    .bind(&conversation.handler)
    .bind(conversation.unread_count)
    .bind(conversation.last_message_at)
    .bind(conversation.last_inbound_at)
    .bind(&conversation.last_message_preview)
    .bind(&conversation.last_message_direction)
    .bind(conversation.id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn lock_channel(tx: &mut Tx, id: Uuid) -> Result<(), AppError> {
    sqlx::query("INSERT IGNORE INTO messaging_ingest_locks (channel_id) VALUES (?)")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    sqlx::query("SELECT channel_id FROM messaging_ingest_locks WHERE channel_id = ? FOR UPDATE")
        .bind(id.to_string())
        .fetch_optional(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn set_message_body(
    tx: &mut Tx,
    message_id: Uuid,
    body: &str,
) -> Result<(), AppError> {
    sqlx::query("UPDATE messaging_messages SET body = ? WHERE id = ?")
        .bind(body)
        .bind(message_id.to_string())
        .execute(&mut **tx)
        .await?;
    sqlx::query(
        "UPDATE messaging_conversations c JOIN messaging_messages m ON m.conversation_id = c.id \
         SET c.last_message_preview = LEFT(?, 255) WHERE m.id = ? AND c.last_message_preview IS NULL",
    )
    .bind(body)
    .bind(message_id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn mark_conversation_read(pool: &MySqlPool, id: Uuid) -> Result<(), AppError> {
    sqlx::query("UPDATE messaging_conversations SET unread_count = 0 WHERE id = ?")
        .bind(id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

fn like_pattern(term: &str) -> String {
    let escaped = term
        .replace('!', "!!")
        .replace('%', "!%")
        .replace('_', "!_");
    format!("%{escaped}%")
}

fn hidden_condition(rules: &aphel_sdk::messaging::SenderRules) -> Option<(String, Vec<String>)> {
    let marks = |count: usize| vec!["?"; count].join(", ");
    let (domains, addresses): (Vec<&String>, Vec<&String>) = rules
        .blocked
        .iter()
        .partition(|pattern| pattern.starts_with('@'));
    let allowed: Vec<&String> = rules
        .allowed
        .iter()
        .filter(|pattern| !pattern.starts_with('@'))
        .collect();
    let mut hidden = Vec::new();
    let mut values = Vec::new();
    if !addresses.is_empty() {
        hidden.push(format!("LOWER(peer) IN ({})", marks(addresses.len())));
        values.extend(addresses.iter().map(|pattern| (*pattern).clone()));
    }
    if !domains.is_empty() {
        let mut domain = format!(
            "(peer LIKE '%@%' AND CONCAT('@', SUBSTRING_INDEX(LOWER(peer), '@', -1)) IN ({})",
            marks(domains.len())
        );
        values.extend(domains.iter().map(|pattern| (*pattern).clone()));
        if !allowed.is_empty() {
            domain.push_str(&format!(
                " AND LOWER(peer) NOT IN ({})",
                marks(allowed.len())
            ));
            values.extend(allowed.iter().map(|pattern| (*pattern).clone()));
        }
        domain.push(')');
        hidden.push(domain);
    }
    (!hidden.is_empty()).then(|| (format!("NOT ({})", hidden.join(" OR ")), values))
}

pub(crate) async fn list_conversations(
    pool: &MySqlPool,
    filter: &ConversationFilter,
    offset: u64,
    limit: u64,
) -> Result<(Vec<StoredConversation>, u64), AppError> {
    let mut conditions = vec!["1 = 1".to_owned()];
    let mut binds: Vec<String> = Vec::new();
    if let Some(channel_id) = filter.channel_id {
        conditions.push("channel_id = ?".to_owned());
        binds.push(channel_id.to_string());
    }
    if let Some(status) = &filter.status {
        conditions.push("status = ?".to_owned());
        binds.push(status.clone());
    }
    match &filter.assignee {
        Some(AssigneeFilter::Unassigned) => conditions.push("assignee_user_id IS NULL".to_owned()),
        Some(AssigneeFilter::User(user)) => {
            conditions.push("assignee_user_id = ?".to_owned());
            binds.push(user.to_string());
        }
        None => {}
    }
    if let Some(record) = &filter.linked {
        conditions.push(
            "EXISTS (SELECT 1 FROM messaging_conversation_links l WHERE l.conversation_id = messaging_conversations.id AND l.record_type = ? AND l.record_id = ?)"
                .to_owned(),
        );
        binds.push(record.record_type.as_str().to_owned());
        binds.push(record.record_id.to_string());
    }
    if filter.unread {
        conditions.push("unread_count > 0".to_owned());
    }
    if let Some((condition, values)) = access::reach_condition(&filter.reach) {
        conditions.push(condition);
        binds.extend(values);
    }
    if let Some((condition, values)) = hidden_condition(&filter.hidden) {
        conditions.push(condition);
        binds.extend(values);
    }
    if let Some(search) = &filter.search {
        conditions.push(
            "(peer LIKE ? ESCAPE '!' OR peer_name LIKE ? ESCAPE '!' OR subject LIKE ? ESCAPE '!' OR last_message_preview LIKE ? ESCAPE '!')"
                .to_owned(),
        );
        let pattern = like_pattern(search);
        binds.extend(std::iter::repeat_n(pattern, 4));
    }
    let clause = conditions.join(" AND ");
    let mut count = sqlx::query_scalar::<_, i64>(AssertSqlSafe(format!(
        "SELECT COUNT(*) FROM messaging_conversations WHERE {clause}"
    )));
    for bind in &binds {
        count = count.bind(bind);
    }
    let total = count.fetch_one(pool).await?;
    let mut query = sqlx::query(AssertSqlSafe(format!(
        "SELECT {CONVERSATION_COLUMNS} FROM messaging_conversations WHERE {clause} ORDER BY last_message_at DESC, id DESC LIMIT ? OFFSET ?"
    )));
    for bind in &binds {
        query = query.bind(bind);
    }
    let rows = query.bind(limit).bind(offset).fetch_all(pool).await?;
    let items = rows
        .iter()
        .map(conversation_from_row)
        .collect::<Result<Vec<_>, AppError>>()?;
    Ok((items, u64::try_from(total).unwrap_or_default()))
}

const MESSAGE_COLUMNS: &str = "id, conversation_id, channel_id, direction, external_id, sender, sender_name, subject, body, message_type, content, option_id, status, error_code, error_message, in_reply_to, thread_references, sent_by_user_id, sent_by_service, provider_timestamp, sent_at, delivered_at, read_at, created_at, (SELECT h.designed FROM messaging_message_html h WHERE h.message_id = messaging_messages.id) AS html_designed";

fn message_from_row(row: &MySqlRow) -> Result<StoredMessage, AppError> {
    Ok(StoredMessage {
        id: uuid_column(row, "id")?,
        conversation_id: uuid_column(row, "conversation_id")?,
        channel_id: uuid_column(row, "channel_id")?,
        direction: row.try_get("direction")?,
        external_id: row.try_get("external_id")?,
        sender: row.try_get("sender")?,
        sender_name: row.try_get("sender_name")?,
        subject: row.try_get("subject")?,
        body: row.try_get("body")?,
        message_type: row.try_get("message_type")?,
        content: row
            .try_get::<Option<Json<Value>>, _>("content")?
            .map(|Json(content)| content),
        option_id: row.try_get("option_id")?,
        status: row.try_get("status")?,
        error_code: row.try_get("error_code")?,
        error_message: row.try_get("error_message")?,
        in_reply_to: row.try_get("in_reply_to")?,
        thread_references: row.try_get("thread_references")?,
        sent_by_user_id: optional_uuid_column(row, "sent_by_user_id")?,
        sent_by_service: row.try_get("sent_by_service")?,
        provider_timestamp: row.try_get("provider_timestamp")?,
        sent_at: row.try_get("sent_at")?,
        delivered_at: row.try_get("delivered_at")?,
        read_at: row.try_get("read_at")?,
        html_designed: row.try_get("html_designed")?,
        created_at: row.try_get("created_at")?,
    })
}

pub(crate) async fn message_exists(
    pool: &MySqlPool,
    channel_id: Uuid,
    external_id: &str,
) -> Result<bool, AppError> {
    let found: Option<String> = sqlx::query_scalar(
        "SELECT id FROM messaging_messages WHERE channel_id = ? AND external_id = ? LIMIT 1",
    )
    .bind(channel_id.to_string())
    .bind(external_id)
    .fetch_optional(pool)
    .await?;
    Ok(found.is_some())
}

pub(crate) async fn inbound_message_id(
    pool: &MySqlPool,
    channel_id: Uuid,
    external_id: &str,
) -> Result<Option<Uuid>, AppError> {
    let found: Option<String> = sqlx::query_scalar(
        "SELECT id FROM messaging_messages WHERE channel_id = ? AND external_id = ? AND direction = 'in' LIMIT 1",
    )
    .bind(channel_id.to_string())
    .bind(external_id)
    .fetch_optional(pool)
    .await?;
    Ok(found.and_then(|id| Uuid::parse_str(&id).ok()))
}

pub(crate) async fn find_message_by_external_id(
    pool: &MySqlPool,
    channel_id: Uuid,
    external_id: &str,
) -> Result<Option<StoredMessage>, AppError> {
    let row = sqlx::query(AssertSqlSafe(format!(
        "SELECT {MESSAGE_COLUMNS} FROM messaging_messages WHERE channel_id = ? AND external_id = ? AND direction = 'out' LIMIT 1"
    )))
    .bind(channel_id.to_string())
    .bind(external_id)
    .fetch_optional(pool)
    .await?;
    row.as_ref().map(message_from_row).transpose()
}

pub(crate) async fn insert_message(tx: &mut Tx, message: &StoredMessage) -> Result<bool, AppError> {
    let result = sqlx::query(
        "INSERT INTO messaging_messages (id, conversation_id, channel_id, direction, external_id, sender, sender_name, subject, body, message_type, content, option_id, status, error_code, error_message, in_reply_to, thread_references, sent_by_user_id, sent_by_service, provider_timestamp, sent_at, delivered_at, read_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(message.id.to_string())
    .bind(message.conversation_id.to_string())
    .bind(message.channel_id.to_string())
    .bind(&message.direction)
    .bind(&message.external_id)
    .bind(&message.sender)
    .bind(&message.sender_name)
    .bind(&message.subject)
    .bind(&message.body)
    .bind(&message.message_type)
    .bind(message.content.as_ref().map(|content| Json(content.clone())))
    .bind(&message.option_id)
    .bind(&message.status)
    .bind(&message.error_code)
    .bind(&message.error_message)
    .bind(&message.in_reply_to)
    .bind(&message.thread_references)
    .bind(optional_id(message.sent_by_user_id))
    .bind(message.sent_by_service.as_deref())
    .bind(message.provider_timestamp)
    .bind(message.sent_at)
    .bind(message.delivered_at)
    .bind(message.read_at)
    .bind(message.created_at)
    .execute(&mut **tx)
    .await;
    match result {
        Ok(_) => Ok(true),
        Err(sqlx::Error::Database(error)) if error.is_unique_violation() => Ok(false),
        Err(error) => Err(error.into()),
    }
}

pub(crate) async fn save_html(
    tx: &mut Tx,
    message_id: Uuid,
    html: &aphel_sdk::messaging::MessageHtml,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO messaging_message_html (message_id, designed, html) VALUES (?, ?, ?) \
         ON DUPLICATE KEY UPDATE designed = VALUES(designed), html = VALUES(html)",
    )
    .bind(message_id.to_string())
    .bind(html.designed)
    .bind(&html.html)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn message_html(
    pool: &MySqlPool,
    conversation_id: Uuid,
    message_id: Uuid,
) -> Result<Option<String>, AppError> {
    Ok(sqlx::query_scalar(
        "SELECT h.html FROM messaging_message_html h JOIN messaging_messages m ON m.id = h.message_id \
         WHERE m.id = ? AND m.conversation_id = ?",
    )
    .bind(message_id.to_string())
    .bind(conversation_id.to_string())
    .fetch_optional(pool)
    .await?)
}

pub(crate) async fn refresh_body(
    tx: &mut Tx,
    message: &StoredMessage,
    body: &str,
    old_preview: Option<&str>,
    preview: Option<&str>,
) -> Result<(), AppError> {
    sqlx::query("UPDATE messaging_messages SET body = ?, updated_at = updated_at WHERE id = ?")
        .bind(body)
        .bind(message.id.to_string())
        .execute(&mut **tx)
        .await?;
    sqlx::query(
        "UPDATE messaging_conversations SET last_message_preview = ?, updated_at = updated_at \
         WHERE id = ? AND last_message_preview <=> ?",
    )
    .bind(preview)
    .bind(message.conversation_id.to_string())
    .bind(old_preview)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn find_message(
    pool: &MySqlPool,
    id: Uuid,
) -> Result<Option<StoredMessage>, AppError> {
    let row = sqlx::query(AssertSqlSafe(format!(
        "SELECT {MESSAGE_COLUMNS} FROM messaging_messages WHERE id = ?"
    )))
    .bind(id.to_string())
    .fetch_optional(pool)
    .await?;
    row.as_ref().map(message_from_row).transpose()
}

pub(crate) async fn list_messages(
    pool: &MySqlPool,
    conversation_id: Uuid,
    limit: u64,
) -> Result<(Vec<StoredMessage>, u64), AppError> {
    let total: i64 =
        sqlx::query_scalar("SELECT COUNT(*) FROM messaging_messages WHERE conversation_id = ?")
            .bind(conversation_id.to_string())
            .fetch_one(pool)
            .await?;
    let rows = sqlx::query(AssertSqlSafe(format!(
        "SELECT {MESSAGE_COLUMNS} FROM messaging_messages WHERE conversation_id = ? ORDER BY created_at DESC, id DESC LIMIT ?"
    )))
    .bind(conversation_id.to_string())
    .bind(limit)
    .fetch_all(pool)
    .await?;
    let mut messages = rows
        .iter()
        .map(message_from_row)
        .collect::<Result<Vec<_>, AppError>>()?;
    messages.reverse();
    Ok((messages, u64::try_from(total).unwrap_or_default()))
}

pub(crate) async fn last_inbound_message(
    pool: &MySqlPool,
    conversation_id: Uuid,
) -> Result<Option<StoredMessage>, AppError> {
    let row = sqlx::query(AssertSqlSafe(format!(
        "SELECT {MESSAGE_COLUMNS} FROM messaging_messages WHERE conversation_id = ? AND direction = 'in' ORDER BY created_at DESC, id DESC LIMIT 1"
    )))
    .bind(conversation_id.to_string())
    .fetch_optional(pool)
    .await?;
    row.as_ref().map(message_from_row).transpose()
}

pub(crate) async fn last_inbound_with_files(
    pool: &MySqlPool,
    conversation_id: Uuid,
) -> Result<Option<Uuid>, AppError> {
    let id: Option<String> = sqlx::query_scalar(
        "SELECT m.id FROM messaging_messages m WHERE m.conversation_id = ? AND m.direction = 'in' \
         AND EXISTS (SELECT 1 FROM messaging_attachments a WHERE a.message_id = m.id) \
         ORDER BY m.created_at DESC, m.id DESC LIMIT 1",
    )
    .bind(conversation_id.to_string())
    .fetch_optional(pool)
    .await?;
    Ok(id.and_then(|id| Uuid::parse_str(&id).ok()))
}

pub(crate) async fn claim_message_for_sending(
    pool: &MySqlPool,
    id: Uuid,
) -> Result<bool, AppError> {
    let result = sqlx::query(
        "UPDATE messaging_messages SET status = 'sending' WHERE id = ? AND direction = 'out' AND status IN ('queued', 'sending')",
    )
    .bind(id.to_string())
    .execute(pool)
    .await?;
    Ok(result.rows_affected() > 0)
}

pub(crate) async fn mark_message_sent(
    tx: &mut Tx,
    message: &StoredMessage,
    external_id: &str,
    in_reply_to: Option<&str>,
    references: Option<&str>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_messages SET status = 'sent', external_id = ?, in_reply_to = ?, thread_references = ?, sent_at = ?, error_code = NULL, error_message = NULL WHERE id = ?",
    )
    .bind(external_id)
    .bind(in_reply_to)
    .bind(references)
    .bind(crate::text::now())
    .bind(message.id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn mark_message_failed(
    tx: &mut Tx,
    message: &StoredMessage,
    code: &str,
    error: &str,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_messages SET status = 'failed', error_code = ?, error_message = ? WHERE id = ?",
    )
    .bind(crate::text::truncate(code, 64))
    .bind(crate::text::truncate(error, 500))
    .bind(message.id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn record_message_attempt(
    pool: &MySqlPool,
    message: &StoredMessage,
    code: &str,
    error: &str,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_messages SET status = 'queued', error_code = ?, error_message = ? WHERE id = ?",
    )
    .bind(crate::text::truncate(code, 64))
    .bind(crate::text::truncate(error, 500))
    .bind(message.id.to_string())
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn apply_delivery_status(
    pool: &MySqlPool,
    channel: &StoredChannel,
    external_id: &str,
    status: &str,
    at: Option<NaiveDateTime>,
    error: Option<&str>,
) -> Result<bool, AppError> {
    let at = at.unwrap_or_else(crate::text::now);
    let (sql, rank_guard) = match status {
        "delivered" => (
            "UPDATE messaging_messages SET status = 'delivered', delivered_at = COALESCE(delivered_at, ?) WHERE channel_id = ? AND external_id = ? AND direction = 'out' AND status IN ",
            "('sending', 'queued', 'sent')",
        ),
        "read" => (
            "UPDATE messaging_messages SET status = 'read', read_at = COALESCE(read_at, ?) WHERE channel_id = ? AND external_id = ? AND direction = 'out' AND status IN ",
            "('sending', 'queued', 'sent', 'delivered')",
        ),
        "sent" => (
            "UPDATE messaging_messages SET status = 'sent', sent_at = COALESCE(sent_at, ?) WHERE channel_id = ? AND external_id = ? AND direction = 'out' AND status IN ",
            "('sending', 'queued')",
        ),
        "failed" => {
            sqlx::query(
                "UPDATE messaging_messages SET status = 'failed', error_code = 'whatsapp_delivery_failed', error_message = ? WHERE channel_id = ? AND external_id = ? AND direction = 'out' AND status <> 'read'",
            )
            .bind(error.map(|error| crate::text::truncate(error, 500)))
            .bind(channel.id.to_string())
            .bind(external_id)
            .execute(pool)
            .await?;
            return Ok(true);
        }
        _ => return Ok(false),
    };
    let result = sqlx::query(AssertSqlSafe(format!("{sql}{rank_guard}")))
        .bind(at)
        .bind(channel.id.to_string())
        .bind(external_id)
        .execute(pool)
        .await?;
    Ok(result.rows_affected() > 0)
}
