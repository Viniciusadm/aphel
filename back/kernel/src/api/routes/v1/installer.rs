use axum::Json;
use axum::extract::State;
use axum::http::{StatusCode, header};
use axum::response::{IntoResponse, Response};
use chrono::Utc;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::api::dto::auth::MeResponse;
use crate::api::dto::common::Data;
use crate::api::dto::common::ErrorEnvelope;
use crate::api::dto::installer::{InstallRequest, InstallerStatusResponse};
use crate::api::error::ApiError;
use crate::api::extractors::{AuthContext, ClientInfo, JsonBody};
use crate::api::session_cookie;
use crate::api::state::AppState;
use crate::application::access::Authorizer;
use crate::application::auth::LoginCommand;
use crate::application::installer::{InstallCommand, InstallerUseCases};
use crate::domain::Secret;
use crate::errors::AppError;
use crate::infrastructure::installer::{MySqlInstallerPorts, blueprint};

pub const TAG: &str = "installer";

pub fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(installer_status, install))
        .routes(routes!(validate_modules))
        .routes(routes!(installed_blueprint))
        .routes(routes!(reapply_blueprint))
}

#[utoipa::path(
    get,
    path = "/installer",
    tag = TAG,
    operation_id = "installer_status",
    description = "Returns installer availability, compiled module metadata and profile recommendations. Only available before the company is installed. Secret values are never returned.",
    responses(
        (status = 200, description = "The installer is available", body = InstallerStatusResponse),
        (status = 404, description = "The instance is already installed (`not_found`)", body = ErrorEnvelope),
        (status = 503, description = "Database is not configured (`configuration_error`)", body = ErrorEnvelope),
    )
)]
async fn installer_status(
    State(state): State<AppState>,
) -> Result<Json<InstallerStatusResponse>, ApiError> {
    use_cases(&state)?.status().await?;
    Ok(Json(InstallerStatusResponse {
        available: true,
        modules: state
            .app
            .modules()
            .iter()
            .map(
                |entry| crate::api::dto::installer::InstallerModuleResponse {
                    key: entry.key().to_owned(),
                    name: entry.manifest.name.to_owned(),
                    description: entry.manifest.description.to_owned(),
                    required: entry.manifest.required,
                    compatible: entry.is_compatible(),
                    dependencies: entry
                        .manifest
                        .dependencies
                        .iter()
                        .map(|dependency| dependency.key.to_owned())
                        .collect(),
                    settings_schema: entry
                        .manifest
                        .settings
                        .iter()
                        .map(|field| {
                            let mut schema =
                                crate::api::dto::modules::ModuleSettingFieldResponse::from(field);
                            if field.is_secret() {
                                schema.default = None;
                            }
                            schema
                        })
                        .collect(),
                },
            )
            .collect(),
        profiles: crate::application::installer::modules::profiles(),
    }))
}

#[utoipa::path(
    post,
    path = "/installer",
    tag = TAG,
    operation_id = "installer_install",
    description = "Creates the organization with its administrator (email already verified), marks the instance as installed in the same transaction and starts a session (sets the `aphel_session` cookie). `public_base_url` is the address the browser used (its origin); it is saved as the public address used in email links and decides the `Secure` cookie flag, and stays editable in the settings. `business` holds the answers about the business (`business_type` is a key from `GET /installer` `profiles`, `offering` any of `product`, `service`, `recurring`, `team_size` one of `solo`, `small`, `medium`, `large`); they are kept in the organization settings so later setup steps reuse them instead of asking again. Optional modules default to disabled. The selected modules, their transitive dependencies and validated settings are stored in the installation transaction; secret settings go to the secret vault. Works only once.",
    request_body = InstallRequest,
    responses(
        (status = 201, description = "Instance installed, session started", body = MeResponse),
        (status = 403, description = "Missing `X-Requested-With: aphel` (`csrf_header_missing`)", body = ErrorEnvelope),
        (status = 404, description = "The instance is already installed (`not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Email already registered (`email_taken`)", body = ErrorEnvelope),
        (status = 413, description = "Request body too large (`payload_too_large`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields (`validation_error` with `details.fields`: organization name, timezone, currency, locale, administrator name, email, password of 8 to 128 characters, public address, business answers, modules and module settings)", body = ErrorEnvelope),
        (status = 503, description = "Database is not configured (`configuration_error`)", body = ErrorEnvelope),
    )
)]
async fn install(
    State(state): State<AppState>,
    ClientInfo(client): ClientInfo,
    JsonBody(request): JsonBody<InstallRequest>,
) -> Result<Response, ApiError> {
    let password = Secret::new(request.admin_password);
    let installation = install_organization(
        &state,
        InstallCommand {
            modules: request.modules,
            module_settings: request.module_settings,
            organization_name: request.organization_name,
            timezone: request.timezone,
            currency: request.currency,
            locale: request.locale,
            admin_name: request.admin_name,
            admin_email: request.admin_email,
            admin_password: password.clone(),
            business: request.business,
            public_base_url: request.public_base_url,
            ip: client.ip.clone(),
        },
    )
    .await?;
    let session = state
        .auth_use_cases()?
        .login(LoginCommand {
            email: installation.admin_email,
            password,
            client,
        })
        .await?
        .into_session()?;
    let cookie = session_cookie::issue(
        &session.token,
        session.expires_at,
        Utc::now(),
        state.secure_cookies(),
    )?;
    let mut response =
        (StatusCode::CREATED, Json(MeResponse::from(session.account))).into_response();
    response.headers_mut().insert(header::SET_COOKIE, cookie);
    Ok(response)
}

pub async fn install_organization(
    state: &AppState,
    command: InstallCommand,
) -> Result<crate::application::installer::Installation, AppError> {
    let business = command.business.clone();
    let installation = use_cases(state)?.install(command).await?;
    let user_id = installation.user_id.clone();
    let state = state.clone();
    crate::tenancy::spawn(async move { configure_installation(&state, &user_id, business).await })
        .await
        .map_err(|error| AppError::Internal(format!("installation setup stopped: {error}")))??;
    Ok(installation)
}

async fn configure_installation(
    state: &AppState,
    user_id: &crate::domain::value_objects::UserId,
    business: Option<serde_json::Value>,
) -> Result<(), AppError> {
    state.app.enabled().refresh(&state.db()?).await?;
    let pool = state.db()?;
    let scope = crate::infrastructure::repositories::mysql_access::build_requester_scope(
        &pool, user_id, None,
    )
    .await?
    .ok_or_else(|| {
        AppError::Internal("the installation administrator has no access scope".to_owned())
    })?;
    for entry in state
        .app
        .modules()
        .iter()
        .filter(|entry| !entry.manifest.required && state.app.is_enabled(entry.key()))
    {
        let mut context = crate::modules::ModuleCtx {
            pool: &pool,
            scope: &scope,
            services: state.app.services(),
            module: entry.key(),
        };
        if let Err(error) = entry.module.on_enable(&mut context).await {
            tracing::error!(module = entry.key(), "on_enable failed: {error}");
        }
    }
    state.organization_config.refresh().await;
    let outcome = apply_blueprint(state, &scope, business.as_ref()).await;
    record_configuration(state, outcome).await;
    Ok(())
}

fn use_cases(state: &AppState) -> Result<InstallerUseCases<MySqlInstallerPorts>, AppError> {
    Ok(InstallerUseCases::new(MySqlInstallerPorts::new(
        state.db()?,
        state.record_types.builtin(),
        state.events.clone(),
        state.audit.clone(),
        state.secrets.clone(),
    )))
}

#[utoipa::path(
    post,
    path = "/installer/modules/validate",
    tag = TAG,
    operation_id = "installer_validate_modules",
    description = "Validates module selection, dependencies and settings without storing credentials or changing the installation.",
    request_body = crate::api::dto::installer::InstallerModulesRequest,
    responses(
        (status = 204, description = "Module selection is valid"),
        (status = 404, description = "The instance is already installed", body = ErrorEnvelope),
        (status = 422, description = "Invalid modules or settings", body = ErrorEnvelope),
    )
)]
async fn validate_modules(
    State(state): State<AppState>,
    JsonBody(request): JsonBody<crate::api::dto::installer::InstallerModulesRequest>,
) -> Result<StatusCode, ApiError> {
    use_cases(&state)?.status().await?;
    crate::application::installer::modules::prepare(
        &state.app,
        &request.modules,
        &request.module_settings,
        None,
    )?;
    Ok(StatusCode::NO_CONTENT)
}

#[derive(Debug, serde::Serialize, utoipa::ToSchema)]
pub struct BlueprintResponse {
    pub blueprint: Option<crate::application::installer::modules::InstallerIdentity>,
    pub configuration_error: Option<String>,
}

#[utoipa::path(
    get,
    path = "/blueprint",
    tag = TAG,
    operation_id = "installed_blueprint",
    security(("session_cookie" = [])),
    description = "The blueprint the instance was installed from (key, name and navigation home), or `null` for a blank system.",
    responses(
        (status = 200, description = "The installed blueprint", body = Data<BlueprintResponse>),
        (status = 401, description = "Missing or invalid credentials", body = ErrorEnvelope),
    )
)]
async fn installed_blueprint(
    State(state): State<AppState>,
    _tenant: AuthContext,
) -> Result<Json<Data<BlueprintResponse>>, ApiError> {
    let installer = installer_settings(&state).await?;
    let key = installer
        .as_ref()
        .and_then(|value| value.get("business_type"))
        .and_then(serde_json::Value::as_str)
        .map(str::to_owned);
    let blueprint = key.and_then(|key| {
        state
            .app
            .contributions::<dyn crate::application::installer::InstallerBlueprintSource>()
            .into_iter()
            .find_map(|source| source.identity(&key))
    });
    let configuration_error = installer
        .as_ref()
        .and_then(|value| value.get("configuration_error"))
        .and_then(serde_json::Value::as_str)
        .map(str::to_owned);
    Ok(Json(Data::new(BlueprintResponse {
        blueprint,
        configuration_error,
    })))
}

#[utoipa::path(
    post,
    path = "/blueprint/configuration",
    tag = TAG,
    operation_id = "installed_blueprint_reapply",
    security(("session_cookie" = [])),
    description = "Applies the installed blueprint's roles and configuration packages again, for example after the first attempt failed. Needs `settings.manage`. Configuration packages reconcile by stable key, so applying twice changes nothing.",
    responses(
        (status = 200, description = "Applied", body = Data<BlueprintResponse>),
        (status = 401, description = "Missing or invalid credentials", body = ErrorEnvelope),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    )
)]
async fn reapply_blueprint(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<BlueprintResponse>>, ApiError> {
    tenant
        .scope
        .require(&crate::domain::access::Permission::SETTINGS_MANAGE)?;
    let business = installer_settings(&state).await?;
    let task_state = state.clone();
    let scope = tenant.scope.clone();
    crate::tenancy::spawn(async move {
        let outcome = apply_blueprint(&task_state, &scope, business.as_ref()).await;
        record_configuration(&task_state, outcome).await;
    })
    .await
    .map_err(|error| AppError::Internal(format!("blueprint setup stopped: {error}")))?;
    installed_blueprint(State(state), tenant).await
}

async fn installer_settings(state: &AppState) -> Result<Option<serde_json::Value>, AppError> {
    Ok(blueprint::installer_answers(&state.db()?).await?)
}

async fn apply_blueprint(
    state: &AppState,
    scope: &crate::domain::access::AccessScope,
    business: Option<&serde_json::Value>,
) -> Result<(), AppError> {
    install_blueprint_roles(state, business).await?;
    let plugins = install_blueprint_plugins(state, scope, business).await;
    let context = crate::Ctx::from_state(state, scope).await?;
    crate::application::installer::apply_blueprint_configuration(&context, business).await?;
    plugins
}

async fn install_blueprint_plugins(
    state: &AppState,
    scope: &crate::domain::access::AccessScope,
    business: Option<&serde_json::Value>,
) -> Result<(), AppError> {
    let wanted: Vec<_> = state
        .app
        .contributions::<dyn crate::application::installer::InstallerBlueprintSource>()
        .into_iter()
        .flat_map(|source| source.runtime_plugins(business))
        .filter(|plugin| {
            plugin
                .with
                .as_deref()
                .is_none_or(|module| state.app.is_enabled(module))
        })
        .collect();
    if wanted.is_empty() {
        return Ok(());
    }
    let administration = crate::modules::runtime_catalog::plugin_administration()?;
    let mut failures = Vec::new();
    for plugin in wanted {
        if let Err(error) = administration
            .install_bundled(state, scope, &plugin.key)
            .await
        {
            tracing::error!(
                plugin = plugin.key,
                "blueprint plugin install failed: {error}"
            );
            failures.push(format!("{}: {error}", plugin.key));
        }
    }
    if failures.is_empty() {
        Ok(())
    } else {
        Err(AppError::conflict_code(
            "blueprint_plugins_failed",
            format!(
                "some plugins of the blueprint were not installed ({})",
                failures.join("; ")
            ),
        ))
    }
}

async fn install_blueprint_roles(
    state: &AppState,
    business: Option<&serde_json::Value>,
) -> Result<(), AppError> {
    let pool = state.db()?;
    let known: std::collections::HashSet<String> =
        crate::domain::access::permission::permission_catalog()
            .into_iter()
            .map(|definition| definition.permission.as_str().to_owned())
            .collect();
    for source in state
        .app
        .contributions::<dyn crate::application::installer::InstallerBlueprintSource>()
    {
        for role in source.roles(business) {
            let id = blueprint::ensure_role(&pool, &role.key, &role.label).await?;
            for permission in role
                .permissions
                .iter()
                .filter(|permission| known.contains(*permission))
            {
                blueprint::grant_permission(&pool, &id, permission).await?;
            }
        }
    }
    Ok(())
}

async fn record_configuration(state: &AppState, outcome: Result<(), AppError>) {
    let Ok(pool) = state.db() else {
        return;
    };
    let error = outcome.err().map(|error| {
        tracing::error!("blueprint configuration failed: {error}");
        error.to_string()
    });
    let result = blueprint::record_configuration_error(&pool, error.as_deref()).await;
    if let Err(error) = result {
        tracing::error!("could not record the blueprint configuration state: {error}");
    }
}
