use std::collections::{BTreeMap, BTreeSet};

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::domain::RoleId;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::check_key;
use aphel_sdk::configuration::{
    ApplyContext, ConfigPackage, ConfigSection, Decisions, PackageIssue, PlanAction, PlanChange,
    PlanItem, parse_section,
};
use aphel_sdk::platform::application::organization_admin::{
    GrantInput, ListWindow, RoleChanges, RoleRepository, RoleView, bounded_name, is_reserved_key,
    name_message, organization_catalog, validate_grants,
};
use aphel_sdk::platform::application::organization_profile::NewRole;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{AccessScope, PermissionGrant, RecordScope, RoleKey};
use aphel_sdk::text::fold;

pub const ROLES_SECTION: &str = "roles";
const ROLE_ITEM: &str = "role";
const MAX_PACKAGE_ROLES: usize = 50;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct PackageRole {
    pub key: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub name: Option<String>,
    #[serde(default)]
    pub grants: BTreeMap<String, String>,
}

struct RolePlan {
    item: PlanItem,
    current: Option<RoleView>,
    key: RoleKey,
    name: String,
    grants: Vec<PermissionGrant>,
}

pub struct RolesSection<R> {
    roles: R,
}

fn parse(content: &Value) -> Result<Vec<PackageRole>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

fn inputs(role: &PackageRole) -> Vec<GrantInput> {
    role.grants
        .iter()
        .map(|(permission, scope)| GrantInput {
            permission: permission.clone(),
            scope: RecordScope::parse(scope).unwrap_or(RecordScope::Organization),
        })
        .collect()
}

fn merged(current: &[PermissionGrant], overrides: &[PermissionGrant]) -> Vec<PermissionGrant> {
    let mut grants: Vec<PermissionGrant> = current
        .iter()
        .filter(|grant| {
            !overrides
                .iter()
                .any(|other| other.permission == grant.permission)
        })
        .cloned()
        .collect();
    grants.extend(overrides.iter().cloned());
    grants.sort_by(|left, right| left.permission.as_str().cmp(right.permission.as_str()));
    grants
}

fn scope_of(grants: &[PermissionGrant], permission: &str) -> Value {
    grants
        .iter()
        .find(|grant| grant.permission.as_str() == permission)
        .map_or(Value::Null, |grant| json!(grant.scope.as_str()))
}

impl<R> RolesSection<R>
where
    R: RoleRepository<Tx = Tx>,
{
    pub fn new(roles: R) -> Self {
        Self { roles }
    }

    async fn existing(&self) -> Result<Vec<RoleView>, AppError> {
        Ok(self.roles.list(ListWindow::all()).await?.items)
    }

    async fn reconcile(
        &self,
        scope: &AccessScope,
        package: &[PackageRole],
    ) -> Result<Vec<RolePlan>, AppError> {
        let catalog = organization_catalog(scope);
        let existing = self.existing().await?;
        let mut plans = Vec::new();
        for entry in package {
            let key = RoleKey::new(entry.key.clone())
                .map_err(|_| AppError::Validation(format!("invalid role key {}", entry.key)))?;
            let mut violations = Vec::new();
            let overrides = validate_grants(&catalog, inputs(entry), &mut violations);
            let current = existing.iter().find(|role| role.role.key == key);
            let name = entry
                .name
                .as_deref()
                .and_then(bounded_name)
                .or_else(|| current.map(|role| role.role.name.clone()))
                .unwrap_or_else(|| entry.key.clone());
            let item = PlanItem::new(ROLES_SECTION, ROLE_ITEM, entry.key.clone(), name.clone());
            let name_owner = existing
                .iter()
                .any(|role| role.role.key != key && fold(&role.role.name) == fold(&name));
            let (item, grants) = match current {
                None => {
                    let mut changes = vec![PlanChange::new("name", Value::Null, json!(name))];
                    changes.extend(overrides.iter().map(|grant| {
                        PlanChange::new(
                            grant.permission.as_str(),
                            Value::Null,
                            json!(grant.scope.as_str()),
                        )
                    }));
                    let item = if name_owner {
                        item.conflicting(
                            changes,
                            "role_name_taken",
                            format!("the organization already has another role named {name}"),
                            false,
                        )
                    } else {
                        item.created(changes)
                    };
                    (item, overrides)
                }
                Some(current) => {
                    let mut changes = Vec::new();
                    if current.role.name != name {
                        changes.push(PlanChange::new(
                            "name",
                            json!(current.role.name),
                            json!(name),
                        ));
                    }
                    for grant in &overrides {
                        let before = scope_of(&current.grants, grant.permission.as_str());
                        let after = json!(grant.scope.as_str());
                        if before != after {
                            changes.push(PlanChange::new(grant.permission.as_str(), before, after));
                        }
                    }
                    let item = if name_owner && current.role.name != name {
                        item.conflicting(
                            changes,
                            "role_name_taken",
                            format!("the organization already has another role named {name}"),
                            false,
                        )
                    } else {
                        item.compared(changes)
                    };
                    (item, merged(&current.grants, &overrides))
                }
            };
            plans.push(RolePlan {
                item,
                current: current.cloned(),
                key,
                name,
                grants,
            });
        }
        Ok(plans)
    }
}

#[async_trait]
impl<R> ConfigSection<Tx> for RolesSection<R>
where
    R: RoleRepository<Tx = Tx>,
{
    fn key(&self) -> &'static str {
        ROLES_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let roles: Vec<PackageRole> = self
            .existing()
            .await?
            .into_iter()
            .filter(|role| !role.role.is_system_admin())
            .map(|role| PackageRole {
                key: role.role.key.as_str().to_owned(),
                name: Some(role.role.name),
                grants: role
                    .grants
                    .iter()
                    .map(|grant| {
                        (
                            grant.permission.as_str().to_owned(),
                            grant.scope.as_str().to_owned(),
                        )
                    })
                    .collect(),
            })
            .collect();
        Ok((!roles.is_empty()).then(|| json!(roles)))
    }

    async fn validate(
        &self,
        scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let roles: Vec<PackageRole> = match parse_section(content) {
            Ok(roles) => roles,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if roles.len() > MAX_PACKAGE_ROLES {
            issues.push(PackageIssue::new(
                "",
                "too_many_roles",
                format!("a package can have at most {MAX_PACKAGE_ROLES} roles"),
            ));
        }
        let catalog = organization_catalog(scope);
        let existing = self.existing().await?;
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        for (index, role) in roles.iter().enumerate() {
            let path = |field: &str| format!("{index}.{field}");
            check_key(&role.key, &path("key"), &mut keys, &mut issues);
            let key = RoleKey::new(role.key.clone()).ok();
            let current = key
                .as_ref()
                .and_then(|key| existing.iter().find(|view| &view.role.key == key));
            if key
                .as_ref()
                .is_some_and(|key| key.as_str() == RoleKey::SYSTEM || is_reserved_key(key))
                || current.is_some_and(|view| view.role.is_system_admin())
            {
                issues.push(PackageIssue::new(
                    path("key"),
                    "role_locked",
                    "the administrator role cannot be changed by a package",
                ));
            }
            match role.name.as_deref() {
                Some(name) if bounded_name(name).is_none() => {
                    issues.push(PackageIssue::new(
                        path("name"),
                        "invalid_name",
                        name_message(),
                    ));
                }
                Some(name) if !names.insert(fold(name.trim())) => {
                    issues.push(PackageIssue::new(
                        path("name"),
                        "duplicated_name",
                        "is declared more than once",
                    ));
                }
                None if current.is_none() => {
                    issues.push(PackageIssue::new(
                        path("name"),
                        "name_required",
                        "a new role needs a name",
                    ));
                }
                _ => {}
            }
            for (permission, scope_value) in &role.grants {
                let grant_path = format!("{index}.grants.{permission}");
                if RecordScope::parse(scope_value).is_none() {
                    issues.push(PackageIssue::new(
                        &grant_path,
                        "invalid_scope",
                        "use own, team or organization",
                    ));
                }
                let mut violations = Vec::new();
                validate_grants(
                    &catalog,
                    vec![GrantInput {
                        permission: permission.clone(),
                        scope: RecordScope::Organization,
                    }],
                    &mut violations,
                );
                if !violations.is_empty() {
                    issues.push(PackageIssue::new(
                        &grant_path,
                        "unknown_permission",
                        "is not a permission of this organization; enable the module that provides it",
                    ));
                }
            }
        }
        Ok(issues)
    }

    async fn plan(
        &self,
        scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PlanItem>, AppError> {
        Ok(self
            .reconcile(scope, &parse(content)?)
            .await?
            .into_iter()
            .map(|plan| plan.item)
            .collect())
    }

    async fn apply(
        &self,
        tx: &mut Tx,
        scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
        decisions: &Decisions,
        _context: &mut ApplyContext,
    ) -> Result<(), AppError> {
        for plan in self.reconcile(scope, &parse(content)?).await? {
            if !decisions.executes(&plan.item) || plan.item.action == PlanAction::Unchanged {
                continue;
            }
            match plan.current {
                None => {
                    let id = RoleId::new(Uuid::now_v7().to_string())
                        .map_err(|_| AppError::Validation("invalid role id".to_owned()))?;
                    self.roles
                        .create(
                            tx,
                            NewRole {
                                id,
                                key: plan.key,
                                name: plan.name,
                                is_system: false,
                                grants: plan.grants,
                            },
                        )
                        .await?;
                }
                Some(current) => {
                    self.roles
                        .update(
                            tx,
                            &current.role.id,
                            RoleChanges {
                                name: plan.name,
                                key: plan.key,
                                grants: Some(plan.grants),
                            },
                        )
                        .await?;
                }
            }
        }
        Ok(())
    }
}
