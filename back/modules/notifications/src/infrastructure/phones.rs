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
