use std::collections::BTreeSet;
use std::sync::{Arc, RwLock};
use std::time::{Duration, Instant};

use async_trait::async_trait;
use chrono::Utc;
use sqlx::types::Json;
use sqlx::{MySqlPool, Row};
use uuid::Uuid;

use crate::application::access::{AccessRepository, access_catalog_generation, requester_scope};
use crate::domain::access::AccessScope;
use crate::domain::access::{
    AccessGrantView, Permission, PermissionDefinition, PermissionGrant, RecordScope, RoleKey,
};
use crate::domain::custom_objects::{OBJECT_ACTIONS, object_permission, object_record_type};
use crate::domain::{TeamId, UserId};
use crate::errors::AppError;
use crate::infrastructure::api_tokens::MySqlApiTokenRepository;
use crate::infrastructure::repositories::mapper;
use crate::infrastructure::repositories::runtime_permissions::active_runtime_permissions;
use crate::tenancy::TenantLocal;

#[derive(Clone)]
pub struct MySqlAccessRepository {
    pool: MySqlPool,
}

impl MySqlAccessRepository {
    pub fn new(pool: MySqlPool) -> Self {
        Self { pool }
    }
}

pub async fn build_requester_scope(
    pool: &MySqlPool,
    user_id: &UserId,
    api_token_id: Option<Uuid>,
) -> Result<Option<AccessScope>, AppError> {
    requester_scope(
        &MySqlApiTokenRepository::new(pool.clone()),
        &MySqlAccessRepository::new(pool.clone()),
        user_id,
        api_token_id,
        Utc::now(),
    )
    .await
}

fn with_sub_teams(member_of: Vec<String>, parents: &[(String, String)]) -> BTreeSet<String> {
    let mut teams: BTreeSet<String> = BTreeSet::new();
    let mut pending = member_of;
    while let Some(team) = pending.pop() {
        if !teams.contains(&team) {
            pending.extend(
                parents
                    .iter()
                    .filter(|(_, parent)| *parent == team)
                    .map(|(child, _)| child.clone()),
            );
            teams.insert(team);
        }
    }
    teams
}

#[async_trait]
impl AccessRepository for MySqlAccessRepository {
    async fn load_access(&self, user_id: &UserId) -> Result<Option<AccessGrantView>, AppError> {
        let Some(row) = sqlx::query(
            "SELECT r.`key` AS role_key, r.is_system, \
             (SELECT JSON_ARRAYAGG(JSON_ARRAY(rp.permission, rp.scope)) \
              FROM role_permissions rp WHERE rp.role_id = r.id \
                OR rp.role_id IN (SELECT ar.role_id FROM user_additional_roles ar WHERE ar.user_id = u.id)) AS grants, \
             (SELECT JSON_ARRAYAGG(tm.team_id) FROM team_memberships tm WHERE tm.user_id = ?) AS team_ids, \
             (SELECT JSON_ARRAYAGG(JSON_ARRAY(t.id, t.parent_team_id)) \
              FROM teams t WHERE t.parent_team_id IS NOT NULL) AS team_parents \
             FROM users u JOIN roles r ON r.id = u.role_id \
             WHERE u.id = ? AND u.status = 'active'",
        )
        .bind(user_id.as_str())
        .bind(user_id.as_str())
        .fetch_optional(&self.pool)
        .await?
        else {
            return Ok(None);
        };

        let stored_grants: Option<Json<Vec<(String, String)>>> = row.try_get("grants")?;
        let grants = stored_grants
            .map(|grants| grants.0)
            .unwrap_or_default()
            .into_iter()
            .map(|(permission, scope)| {
                Ok(PermissionGrant {
                    permission: Permission::parse(permission.clone()).map_err(|_| {
                        mapper::invalid_column("role_permissions.permission", &permission)
                    })?,
                    scope: RecordScope::parse(&scope)
                        .ok_or_else(|| mapper::invalid_column("role_permissions.scope", &scope))?,
                })
            })
            .collect::<Result<Vec<_>, AppError>>()?;

        let stored_teams: Option<Json<Vec<String>>> = row.try_get("team_ids")?;
        let stored_parents: Option<Json<Vec<(String, String)>>> = row.try_get("team_parents")?;
        let team_ids = with_sub_teams(
            stored_teams.map(|teams| teams.0).unwrap_or_default(),
            &stored_parents.map(|parents| parents.0).unwrap_or_default(),
        )
        .into_iter()
        .map(|id| mapper::typed_id(id, TeamId::new))
        .collect::<Result<Vec<_>, AppError>>()?;

        let catalog = access_catalog(&self.pool).await?;
        let catalog_extension = catalog.permissions.clone();
        let enabled_modules = catalog.enabled_modules.clone();
        let modules = crate::modules::app();
        let grants = grants
            .into_iter()
            .filter(|grant| {
                modules
                    .catalog()
                    .permission_owner(&grant.permission)
                    .is_none_or(|owner| enabled_modules.iter().any(|key| key == owner))
            })
            .collect();

        Ok(Some(AccessGrantView {
            role_key: RoleKey::new(row.try_get::<String, _>("role_key")?)?,
            role_is_system: row.try_get("is_system")?,
            grants,
            team_ids,
            catalog_extension,
            enabled_modules,
        }))
    }
}

const ACCESS_CATALOG_TTL: Duration = Duration::from_secs(2);

struct AccessCatalog {
    loaded_at: Instant,
    generation: u64,
    permissions: Vec<PermissionDefinition>,
    enabled_modules: Vec<String>,
}

static ACCESS_CATALOG: TenantLocal<RwLock<Option<Arc<AccessCatalog>>>> =
    TenantLocal::new(RwLock::default);

async fn access_catalog(pool: &MySqlPool) -> Result<Arc<AccessCatalog>, AppError> {
    let generation = access_catalog_generation();
    let cache = ACCESS_CATALOG.try_get()?;
    let cached = cache.read().ok().and_then(|cache| cache.clone());
    if let Some(cached) = cached
        && cached.generation == generation
        && cached.loaded_at.elapsed() < ACCESS_CATALOG_TTL
    {
        return Ok(cached);
    }
    let mut permissions: Vec<_> = custom_object_definitions(pool).await?;
    permissions.extend(active_runtime_permissions(pool).await?);
    let catalog = Arc::new(AccessCatalog {
        loaded_at: Instant::now(),
        generation,
        permissions,
        enabled_modules: enabled_modules(pool).await?,
    });
    if access_catalog_generation() == generation
        && let Ok(mut cache) = cache.write()
    {
        *cache = Some(catalog.clone());
    }
    Ok(catalog)
}

pub async fn enabled_modules(pool: &MySqlPool) -> Result<Vec<String>, AppError> {
    let app = crate::modules::app();
    let mut keys: Vec<String> = crate::modules::enabled::stored_enabled(pool)
        .await?
        .into_iter()
        .filter(|key| app.has_module(key))
        .collect();
    for entry in app.modules() {
        if entry.manifest.required
            && entry.is_compatible()
            && !keys.iter().any(|key| key == entry.key())
        {
            keys.push(entry.key().to_owned());
        }
    }
    keys.sort();
    Ok(keys)
}

type ObjectNeedsRow = (String, Option<String>, Option<Json<Vec<String>>>);

async fn custom_object_definitions(
    pool: &MySqlPool,
) -> Result<Vec<PermissionDefinition>, AppError> {
    let objects: Vec<ObjectNeedsRow> = sqlx::query_as(
        "SELECT `key`, module_key, JSON_EXTRACT(entity_definition, '$.needs') FROM custom_objects WHERE is_active ORDER BY position, `key`",
    )
    .fetch_all(pool)
    .await?;
    Ok(objects
        .iter()
        .flat_map(|(key, module_key, needs)| {
            let record_type = object_record_type_of(key, module_key.as_deref());
            let needs = needs
                .as_ref()
                .map(|needs| super::runtime_permissions::parse_needs(&needs.0))
                .unwrap_or_default();
            OBJECT_ACTIONS
                .iter()
                .filter_map(move |action| object_permission(&record_type, action))
                .map(move |permission| {
                    PermissionDefinition::record(permission).with_needs(needs.clone())
                })
        })
        .collect())
}

fn object_record_type_of(key: &str, module_key: Option<&str>) -> String {
    match module_key {
        Some(owner) => format!(
            "{owner}.{}",
            key.strip_prefix(&format!("{owner}_")).unwrap_or(key)
        ),
        None => object_record_type(key),
    }
}
