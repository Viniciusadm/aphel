use std::sync::Arc;

use uuid::Uuid;

use crate::application::access::Authorizer;
use crate::application::fields::{FieldDefinitionRepository, FieldSet, RecordTypeRegistry};
use crate::application::organization_admin::ListWindow;
use crate::application::query::{ArchivedFilter, RecordQuery, RecordQueryEngine};
use crate::application::shared::RecordType;
use crate::database::Db;
use crate::domain::access::AccessScope;
use crate::errors::{AppError, FieldViolation};
use crate::infrastructure::query::MySqlRecordQueryPorts;

use super::{permission_denied, visible_record_labels};

pub const REFERENCE_FIELD_NOT_FOUND: &str = "reference_field_not_found";
pub const REFERENCE_OPTIONS_INVALID: &str = "reference_options_invalid";
const MAX_IDS: usize = 200;
const MAX_LIMIT: u64 = 50;

#[derive(Debug, Clone, serde::Serialize, utoipa::ToSchema)]
pub struct ReferenceOption {
    pub id: String,
    pub title: Option<String>,
    pub code: Option<String>,
}

pub struct ReferenceOptionsQuery<'a> {
    pub record_type: &'a str,
    pub field: &'a str,
    pub search: Option<&'a str>,
    pub ids: &'a [Uuid],
    pub limit: u64,
}

fn invalid(message: &str) -> AppError {
    AppError::invalid_fields_code(
        REFERENCE_OPTIONS_INVALID,
        "invalid reference options request",
        vec![FieldViolation::new("ids", message)],
    )
}

pub async fn reference_options<D: FieldDefinitionRepository>(
    pool: &Db,
    registry: &Arc<RecordTypeRegistry>,
    definitions: &D,
    scope: &AccessScope,
    query: ReferenceOptionsQuery<'_>,
) -> Result<Vec<ReferenceOption>, AppError> {
    if query.ids.len() > MAX_IDS {
        return Err(invalid("at most 200 identities may be requested"));
    }
    let source = registry.require(query.record_type)?;
    let fields = FieldSet::for_scope(definitions, source, scope).await?;
    let not_found =
        || AppError::not_found_code(REFERENCE_FIELD_NOT_FOUND, "reference field not found");
    let field = fields.find_active(query.field).ok_or_else(not_found)?;
    let target = field
        .definition
        .config
        .target_record_type
        .as_deref()
        .ok_or_else(not_found)?;
    let target = RecordType::parse(target).map_err(|_| not_found())?;
    let choosing = query.ids.is_empty();
    if choosing {
        let can_write = ["update", "create"].iter().any(|action| {
            source
                .action_permission(action)
                .is_some_and(|permission| scope.require(&permission).is_ok())
        });
        if !can_write || !field.is_editable() {
            return Err(permission_denied());
        }
    } else if scope.scope_for(&source.read_permission).is_none() {
        return Err(permission_denied());
    }
    let system = AccessScope::system().with_enabled_modules(scope.enabled_modules().to_vec());
    let ids: Vec<Uuid> = if choosing {
        let ports = MySqlRecordQueryPorts::new(pool.clone(), registry.clone());
        RecordQueryEngine::new(&ports)
            .query(
                &system,
                target.as_str(),
                RecordQuery {
                    search: query
                        .search
                        .map(str::trim)
                        .filter(|term| !term.is_empty())
                        .map(str::to_owned),
                    archived: ArchivedFilter::Exclude,
                    window: ListWindow {
                        offset: 0,
                        limit: query.limit.clamp(1, MAX_LIMIT),
                    },
                    ..RecordQuery::default()
                },
            )
            .await?
            .items
    } else {
        query.ids.to_vec()
    };
    let mut labels =
        visible_record_labels(pool, registry, definitions, &system, &target, &ids).await?;
    Ok(ids
        .into_iter()
        .filter_map(|id| {
            labels.remove(&id).map(|label| ReferenceOption {
                id: id.to_string(),
                title: label.title,
                code: label.code,
            })
        })
        .collect())
}
