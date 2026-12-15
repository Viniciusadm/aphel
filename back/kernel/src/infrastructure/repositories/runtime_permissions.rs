use sqlx::MySqlPool;

use crate::database::transaction::Tx;
use crate::domain::access::{Permission, PermissionDefinition};
use crate::errors::AppError;

pub struct RuntimeGrant<'a> {
    pub permission: &'a Permission,
    pub roles: &'a [String],
    pub label: &'a str,
    pub description: Option<&'a str>,
    pub area: Option<&'a str>,
    pub replaces: &'a [String],
    pub follows: &'a [String],
    pub needs: &'a [String],
}

pub async fn grant_where_held(tx: &mut Tx, permission: &str, held: &str) -> Result<(), AppError> {
    sqlx::query(
        "INSERT IGNORE INTO role_permissions (role_id, permission, scope) \
         SELECT role_id, ?, scope FROM role_permissions WHERE permission = ?",
    )
    .bind(permission)
    .bind(held)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

type RuntimePermissionRow = (
    String,
    Option<String>,
    Option<String>,
    Option<String>,
    Option<sqlx::types::Json<Vec<String>>>,
);

pub(crate) fn parse_needs(needs: &[String]) -> Vec<Permission> {
    needs
        .iter()
        .filter_map(|need| Permission::parse(need.clone()).ok())
        .collect()
}

pub async fn active_runtime_permissions(
    pool: &MySqlPool,
) -> Result<Vec<PermissionDefinition>, AppError> {
    let keys: Vec<RuntimePermissionRow> = sqlx::query_as(
        "SELECT permission, label, description, area, needs FROM runtime_permissions WHERE is_active ORDER BY permission",
    )
    .fetch_all(pool)
    .await?;
    Ok(keys
        .into_iter()
        .filter_map(|(key, label, description, area, needs)| {
            Permission::parse(key)
                .ok()
                .map(|permission| PermissionDefinition {
                    label,
                    description,
                    area,
                    needs: needs.map(|needs| parse_needs(&needs.0)).unwrap_or_default(),
                    ..PermissionDefinition::record(permission)
                })
        })
        .collect())
}

pub async fn replace_runtime_permissions(
    tx: &mut Tx,
    owner: &str,
    grants: &[RuntimeGrant<'_>],
    active: bool,
) -> Result<(), AppError> {
    let previous: Vec<String> =
        sqlx::query_scalar("SELECT permission FROM runtime_permissions WHERE owner = ?")
            .bind(owner)
            .fetch_all(&mut **tx)
            .await?;
    for grant in grants {
        if previous
            .iter()
            .any(|permission| permission == grant.permission.as_str())
        {
            continue;
        }
        for held in grant.replaces.iter().chain(grant.follows) {
            grant_where_held(tx, grant.permission.as_str(), held).await?;
        }
    }
    for permission in previous.iter().filter(|permission| {
        !grants
            .iter()
            .any(|grant| grant.permission.as_str() == *permission)
    }) {
        sqlx::query("DELETE FROM role_permissions WHERE permission = ?")
            .bind(permission)
            .execute(&mut **tx)
            .await?;
    }
    sqlx::query("DELETE FROM runtime_permissions WHERE owner = ?")
        .bind(owner)
        .execute(&mut **tx)
        .await?;
    for grant in grants {
        let taken: Option<String> =
            sqlx::query_scalar("SELECT owner FROM runtime_permissions WHERE permission = ?")
                .bind(grant.permission.as_str())
                .fetch_optional(&mut **tx)
                .await?;
        if taken.is_some() {
            return Err(AppError::conflict_code(
                "permission_already_registered",
                format!(
                    "the permission {} is already registered by another owner",
                    grant.permission.as_str()
                ),
            ));
        }
        sqlx::query(
            "INSERT INTO runtime_permissions (permission, owner, is_active, label, description, area, needs) VALUES (?, ?, ?, ?, ?, ?, ?)",
        )
        .bind(grant.permission.as_str())
        .bind(owner)
        .bind(active)
        .bind(grant.label)
        .bind(grant.description)
        .bind(grant.area)
        .bind((!grant.needs.is_empty()).then_some(sqlx::types::Json(grant.needs)))
        .execute(&mut **tx)
        .await?;
        let newly_registered = !previous
            .iter()
            .any(|permission| permission == grant.permission.as_str());
        if newly_registered {
            for role in grant.roles {
                sqlx::query(
                    "INSERT IGNORE INTO role_permissions (role_id, permission, scope) \
                     SELECT id, ?, 'organization' FROM roles WHERE `key` = ?",
                )
                .bind(grant.permission.as_str())
                .bind(role)
                .execute(&mut **tx)
                .await?;
            }
        }
    }
    Ok(())
}

pub async fn set_runtime_permissions_active(
    tx: &mut Tx,
    owner: &str,
    active: bool,
) -> Result<(), AppError> {
    sqlx::query("UPDATE runtime_permissions SET is_active = ? WHERE owner = ?")
        .bind(active)
        .bind(owner)
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub async fn remove_runtime_permissions(tx: &mut Tx, owner: &str) -> Result<(), AppError> {
    sqlx::query(
        "DELETE rp FROM role_permissions rp \
         JOIN runtime_permissions p ON p.permission = rp.permission WHERE p.owner = ?",
    )
    .bind(owner)
    .execute(&mut **tx)
    .await?;
    sqlx::query("DELETE FROM runtime_permissions WHERE owner = ?")
        .bind(owner)
        .execute(&mut **tx)
        .await?;
    Ok(())
}
