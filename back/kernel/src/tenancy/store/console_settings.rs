use crate::database::Db;

#[derive(Debug, Clone, Default)]
pub(crate) struct ConsoleSettings {
    pub product_name: Option<String>,
    pub primary_color: Option<String>,
    pub logo_mime: Option<String>,
    pub version: i64,
}

type SettingsRow = (
    Option<String>,
    Option<String>,
    Option<String>,
    chrono::NaiveDateTime,
);

pub(crate) async fn find(pool: &Db) -> Result<ConsoleSettings, sqlx::Error> {
    let row: Option<SettingsRow> = sqlx::query_as(
            "SELECT product_name, primary_color, logo_mime, updated_at FROM console_settings WHERE id = 1",
        )
        .fetch_optional(pool)
        .await?;
    Ok(row
        .map(
            |(product_name, primary_color, logo_mime, updated_at)| ConsoleSettings {
                product_name,
                primary_color,
                logo_mime,
                version: updated_at.and_utc().timestamp_micros(),
            },
        )
        .unwrap_or_default())
}

pub(crate) async fn logo(pool: &Db) -> Result<Option<(Vec<u8>, String)>, sqlx::Error> {
    let row: Option<(Option<Vec<u8>>, Option<String>)> =
        sqlx::query_as("SELECT logo, logo_mime FROM console_settings WHERE id = 1")
            .fetch_optional(pool)
            .await?;
    Ok(row.and_then(|(logo, mime)| logo.zip(mime)))
}

pub(crate) async fn save_texts(
    pool: &Db,
    product_name: Option<&str>,
    primary_color: Option<&str>,
) -> Result<(), sqlx::Error> {
    sqlx::query(
        "INSERT INTO console_settings (id, product_name, primary_color) VALUES (1, ?, ?) \
         ON DUPLICATE KEY UPDATE product_name = VALUES(product_name), primary_color = VALUES(primary_color)",
    )
    .bind(product_name)
    .bind(primary_color)
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn save_logo(pool: &Db, logo: Option<(&[u8], &str)>) -> Result<(), sqlx::Error> {
    let (bytes, mime) = match logo {
        Some((bytes, mime)) => (Some(bytes), Some(mime)),
        None => (None, None),
    };
    sqlx::query(
        "INSERT INTO console_settings (id, logo, logo_mime) VALUES (1, ?, ?) \
         ON DUPLICATE KEY UPDATE logo = VALUES(logo), logo_mime = VALUES(logo_mime)",
    )
    .bind(bytes)
    .bind(mime)
    .execute(pool)
    .await?;
    Ok(())
}
