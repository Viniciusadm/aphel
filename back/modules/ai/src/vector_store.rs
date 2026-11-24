use sqlx::Row;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;

pub(crate) struct StoredItem {
    pub(crate) item_id: String,
    pub(crate) model: String,
    pub(crate) text_hash: String,
}

pub(crate) struct NewVector<'a> {
    pub(crate) item_id: &'a str,
    pub(crate) text_hash: &'a str,
    pub(crate) vector: &'a [f32],
}

pub(crate) struct StoredVector {
    pub(crate) group_id: String,
    pub(crate) item_id: String,
    pub(crate) vector: Vec<f32>,
}

fn encode(vector: &[f32]) -> Vec<u8> {
    vector
        .iter()
        .flat_map(|value| value.to_le_bytes())
        .collect()
}

fn decode(bytes: &[u8]) -> Vec<f32> {
    bytes
        .as_chunks::<4>()
        .0
        .iter()
        .map(|chunk| f32::from_le_bytes(*chunk))
        .collect()
}

pub(crate) async fn group_items(
    pool: &Db,
    collection: &str,
    group: &str,
) -> Result<Vec<StoredItem>, AppError> {
    sqlx::query(
        "SELECT item_id, model, text_hash FROM ai_embeddings WHERE collection = ? AND group_id = ?",
    )
    .bind(collection)
    .bind(group)
    .fetch_all(pool)
    .await?
    .iter()
    .map(|row| {
        Ok(StoredItem {
            item_id: row.try_get("item_id")?,
            model: row.try_get("model")?,
            text_hash: row.try_get("text_hash")?,
        })
    })
    .collect()
}

pub(crate) async fn save_group(
    pool: &Db,
    collection: &str,
    group: &str,
    model: &str,
    keep: &[String],
    vectors: &[NewVector<'_>],
) -> Result<(), AppError> {
    let mut tx = pool.begin().await?;
    let mut delete = sqlx::QueryBuilder::new("DELETE FROM ai_embeddings WHERE collection = ");
    delete
        .push_bind(collection)
        .push(" AND group_id = ")
        .push_bind(group);
    if !keep.is_empty() {
        delete.push(" AND item_id NOT IN (");
        let mut separated = delete.separated(", ");
        for item in keep {
            separated.push_bind(item);
        }
        separated.push_unseparated(")");
    }
    delete.build().execute(&mut *tx).await?;
    for vector in vectors {
        sqlx::query(
            "INSERT INTO ai_embeddings (collection, group_id, item_id, model, text_hash, dimensions, vector, updated_at) \
             VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP(6)) \
             ON DUPLICATE KEY UPDATE model = VALUES(model), text_hash = VALUES(text_hash), \
             dimensions = VALUES(dimensions), vector = VALUES(vector), updated_at = VALUES(updated_at)",
        )
        .bind(collection)
        .bind(group)
        .bind(vector.item_id)
        .bind(model)
        .bind(vector.text_hash)
        .bind(u16::try_from(vector.vector.len()).unwrap_or(u16::MAX))
        .bind(encode(vector.vector))
        .execute(&mut *tx)
        .await?;
    }
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn remove_group(pool: &Db, collection: &str, group: &str) -> Result<(), AppError> {
    sqlx::query("DELETE FROM ai_embeddings WHERE collection = ? AND group_id = ?")
        .bind(collection)
        .bind(group)
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn vectors(
    pool: &Db,
    collection: &str,
    model: &str,
    groups: Option<&[String]>,
) -> Result<Vec<StoredVector>, AppError> {
    let mut query = sqlx::QueryBuilder::new(
        "SELECT group_id, item_id, vector FROM ai_embeddings WHERE collection = ",
    );
    query
        .push_bind(collection)
        .push(" AND model = ")
        .push_bind(model);
    if let Some(groups) = groups {
        if groups.is_empty() {
            return Ok(Vec::new());
        }
        query.push(" AND group_id IN (");
        let mut separated = query.separated(", ");
        for group in groups {
            separated.push_bind(group);
        }
        separated.push_unseparated(")");
    }
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(|row| {
            let bytes: Vec<u8> = row.try_get("vector")?;
            Ok(StoredVector {
                group_id: row.try_get("group_id")?,
                item_id: row.try_get("item_id")?,
                vector: decode(&bytes),
            })
        })
        .collect()
}
