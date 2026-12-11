use chrono::Utc;
use sha2::{Digest, Sha256};
use uuid::Uuid;

use crate::store::{self, StoredBot};
use crate::telegram::Telegram;
use crate::{KEY, WEBHOOK_PATH};
use aphel_kernel::Ctx;
use aphel_kernel::domain::Secret;
use aphel_kernel::errors::AppError;
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::module::module_secret_key;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::domain::access::AccessScope;
use serde_json::{Value, json};

const TOKEN: &str = "telegram_token";
const WEBHOOK_SECRET: &str = "telegram_webhook_secret";
const BOT_RECORD_TYPE: RecordType = RecordType::from_static("assistant.telegram");
const INVALID_TOKEN: &str = "assistant_telegram_token_invalid";

async fn reveal(ctx: &Ctx<'_>, name: &str) -> Result<Option<String>, AppError> {
    Ok(ctx
        .secrets()?
        .reveal(&AccessScope::system(), &module_secret_key(KEY, name))
        .await?
        .map(|secret| secret.expose().to_owned()))
}

pub(crate) async fn token(ctx: &Ctx<'_>) -> Result<Option<String>, AppError> {
    if store::bot(ctx.pool()).await?.is_none() {
        return Ok(None);
    }
    reveal(ctx, TOKEN).await
}

pub(crate) async fn accepts(ctx: &Ctx<'_>, header: Option<&str>) -> Result<bool, AppError> {
    let (Some(header), Some(secret)) = (header, reveal(ctx, WEBHOOK_SECRET).await?) else {
        return Ok(false);
    };
    Ok(Sha256::digest(header.as_bytes()) == Sha256::digest(secret.as_bytes()))
}

fn webhook_url(ctx: &Ctx<'_>) -> String {
    format!(
        "{}/api/v1{WEBHOOK_PATH}",
        ctx.runtime().public_base_url().get().trim_end_matches('/')
    )
}

pub(crate) async fn connect(ctx: &Ctx<'_>, token: &str) -> Result<StoredBot, AppError> {
    let token = token.trim();
    if token.is_empty() || token.chars().any(char::is_whitespace) || !token.contains(':') {
        return Err(AppError::validation_code(
            INVALID_TOKEN,
            "paste the token @BotFather showed when the bot was created",
        ));
    }
    let telegram = Telegram::new(token);
    let me = telegram.me().await.map_err(|error| {
        AppError::validation_code(
            INVALID_TOKEN,
            format!("Telegram refused the token: {error}"),
        )
    })?;
    let secret = Uuid::new_v4().simple().to_string();
    telegram.set_webhook(&webhook_url(ctx), &secret).await?;
    let bot = StoredBot {
        bot_id: me.id,
        username: me.username,
        name: me.name,
        connected_at: Utc::now(),
    };
    let previous = store::bot(ctx.pool()).await?;
    let vault = ctx.secrets()?;
    let mut tx = ctx.begin().await?;
    store::save_bot(&mut tx, &bot, ctx.scope.user_id().as_str()).await?;
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        &mut tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(BOT_RECORD_TYPE, Uuid::nil()),
            event_type: "assistant.telegram_connected",
            payload: json!({ "username": bot.username }),
            changes: vec![
                FieldChange::new(
                    "username",
                    previous.map_or(Value::Null, |previous| json!(previous.username)),
                    json!(bot.username),
                ),
                FieldChange::redacted(TOKEN),
            ],
            ip: None,
        },
    )
    .await?;
    vault
        .store(
            &mut tx,
            ctx.scope,
            &module_secret_key(KEY, TOKEN),
            &Secret::new(token.to_owned()),
        )
        .await?;
    vault
        .store(
            &mut tx,
            ctx.scope,
            &module_secret_key(KEY, WEBHOOK_SECRET),
            &Secret::new(secret),
        )
        .await?;
    tx.commit().await?;
    Ok(bot)
}

pub(crate) async fn disconnect(ctx: &Ctx<'_>) -> Result<(), AppError> {
    if let Some(token) = token(ctx).await?
        && let Err(error) = Telegram::new(&token).delete_webhook().await
    {
        tracing::warn!(%error, "assistant could not remove the Telegram webhook");
    }
    let Some(previous) = store::bot(ctx.pool()).await? else {
        return Ok(());
    };
    let vault = ctx.secrets()?;
    let mut tx = ctx.begin().await?;
    store::delete_bot(&mut tx).await?;
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        &mut tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(BOT_RECORD_TYPE, Uuid::nil()),
            event_type: "assistant.telegram_disconnected",
            payload: json!({ "username": previous.username }),
            changes: vec![FieldChange::new(
                "username",
                json!(previous.username),
                Value::Null,
            )],
            ip: None,
        },
    )
    .await?;
    vault
        .remove(&mut tx, ctx.scope, &module_secret_key(KEY, TOKEN))
        .await?;
    vault
        .remove(&mut tx, ctx.scope, &module_secret_key(KEY, WEBHOOK_SECRET))
        .await?;
    tx.commit().await?;
    Ok(())
}
