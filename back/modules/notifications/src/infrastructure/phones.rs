use aphel_kernel::domain::UserId;
use aphel_sdk::platform::application::auth::UserRepository;
use aphel_sdk::platform::infrastructure::repositories::mysql_users::MySqlUserRepository;
use sqlx::MySqlPool;

use aphel_kernel::errors::AppError;

pub async fn notification_phone(
    pool: &MySqlPool,
    user_id: &str,
) -> Result<Option<String>, AppError> {
    Ok(
        sqlx::query_scalar("SELECT phone FROM notification_phones WHERE user_id = ?")
            .bind(user_id)
            .fetch_optional(pool)
            .await?,
    )
}

pub(crate) struct Phones;

#[async_trait::async_trait]
impl aphel_sdk::notifications::UserPhones for Phones {
    async fn phone(
        &self,
        ctx: &aphel_sdk::Ctx<'_>,
        user_id: &str,
    ) -> Result<Option<String>, AppError> {
        let id = UserId::new(user_id.to_owned())?;
        let active = MySqlUserRepository::new(ctx.pool().clone())
            .find_by_id(&id)
            .await?
            .is_some_and(|user| user.is_active());
        if !active {
            return Ok(None);
        }
        notification_phone(ctx.pool(), user_id).await
    }
}

pub async fn save_notification_phone(
    pool: &MySqlPool,
    user_id: &str,
    phone: Option<&str>,
) -> Result<(), AppError> {
    match phone {
        Some(phone) => {
            sqlx::query(
                "INSERT INTO notification_phones (user_id, phone) VALUES (?, ?) ON DUPLICATE KEY UPDATE phone = VALUES(phone), updated_at = CURRENT_TIMESTAMP(6)",
            )
            .bind(user_id)
            .bind(phone)
            .execute(pool)
            .await?;
        }
        None => {
            sqlx::query("DELETE FROM notification_phones WHERE user_id = ?")
                .bind(user_id)
                .execute(pool)
                .await?;
        }
    }
    Ok(())
}
