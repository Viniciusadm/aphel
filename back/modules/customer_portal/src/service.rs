use chrono::Utc;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::store::{self, AccessRow};
use crate::{MANAGE, roles};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::{OperationKey, operation};

pub(crate) const ACCESS_NOT_FOUND: &str = "customer_portal_access_not_found";
pub(crate) const ACCESS_EXISTS: &str = "customer_portal_access_exists";
pub(crate) const NOT_LINKED: &str = "customer_portal_not_linked";
pub(crate) const NO_EMAIL: &str = "customer_portal_person_without_email";
pub(crate) const INVALID_ROLE: &str = "customer_portal_invalid_role";
pub(crate) const RECORD_NOT_FOUND: &str = "customer_portal_record_not_found";
const OP_INVITE: OperationKey<Value, Value> = operation!("site.customers.invite");

pub(crate) struct Party {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) email: Option<String>,
}

pub(crate) fn not_found() -> AppError {
    AppError::not_found_code(ACCESS_NOT_FOUND, "acesso à área do cliente não encontrado")
}

fn person_type() -> &'static str {
    aphel_sdk::people::RECORD_TYPE
}

fn company_type() -> &'static str {
    aphel_sdk::organizations::RECORD_TYPE
}

pub(crate) async fn load_party(
    ctx: &Ctx<'_>,
    record_type: &str,
    id: Uuid,
) -> Result<Party, AppError> {
    let record = ctx
        .load_record(record_type, id)
        .await
        .ok()
        .flatten()
        .ok_or_else(|| AppError::not_found_code(RECORD_NOT_FOUND, "registro não encontrado"))?;
    let text = |key: &str| {
        record
            .get(key)
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|value| !value.is_empty())
            .map(str::to_owned)
    };
    Ok(Party {
        id,
        name: text("name").unwrap_or_default(),
        email: text("email"),
    })
}

pub(crate) async fn linked_companies(
    ctx: &Ctx<'_>,
    person_id: Uuid,
) -> Result<Vec<Uuid>, AppError> {
    let person = RecordType::parse(person_type())?;
    let mut companies = Vec::new();
    for source in ctx
        .app()
        .contributions::<dyn aphel_sdk::party::PartyAssociationSource>()
        .into_iter()
        .filter(|source| source.target_type() == company_type())
    {
        companies.extend(source.linked_ids(ctx, &person, &[person_id]).await?);
    }
    companies.sort();
    companies.dedup();
    Ok(companies)
}

pub(crate) fn validate_role(ctx: &Ctx<'_>, role: &str) -> Result<String, AppError> {
    let role = role.trim();
    if roles::catalog(ctx).iter().any(|known| known.key == role) {
        Ok(role.to_owned())
    } else {
        Err(AppError::invalid_fields_code(
            INVALID_ROLE,
            "papel desconhecido",
            vec![FieldViolation::new(
                "role",
                "escolha um dos papéis da área do cliente",
            )],
        ))
    }
}

async fn publish(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::transaction::Tx,
    access: &AccessRow,
    event_type: &'static str,
    changes: Vec<FieldChange>,
    ip: Option<String>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(RecordType::parse(company_type())?, access.company_id),
            event_type,
            payload: json!({
                "access_id": access.id,
                "person_id": access.person_id,
                "company_id": access.company_id,
                "role": access.role,
            }),
            changes,
            ip,
        },
    )
    .await
}

fn actor(scope: &AccessScope) -> Option<Uuid> {
    (!scope.is_system())
        .then(|| Uuid::parse_str(scope.user_id().as_str()).ok())
        .flatten()
}

pub(crate) async fn grant(
    ctx: &Ctx<'_>,
    person_id: Uuid,
    company_id: Uuid,
    role: &str,
    invite_now: bool,
    ip: Option<String>,
) -> Result<AccessRow, AppError> {
    ctx.scope.require(&MANAGE)?;
    let role = validate_role(ctx, role)?;
    load_party(ctx, person_type(), person_id).await?;
    load_party(ctx, company_type(), company_id).await?;
    if !linked_companies(ctx, person_id)
        .await?
        .contains(&company_id)
    {
        return Err(AppError::validation_code(
            NOT_LINKED,
            "a pessoa não está vinculada a esta empresa; vincule-a primeiro",
        ));
    }
    if store::find_pair(ctx.pool(), person_id, company_id)
        .await?
        .is_some()
    {
        return Err(AppError::conflict_code(
            ACCESS_EXISTS,
            "esta pessoa já tem acesso a esta empresa na área do cliente",
        ));
    }
    let now = Utc::now();
    let row = AccessRow {
        id: Uuid::now_v7(),
        person_id,
        company_id,
        role,
        invited_at: None,
        created_at: now,
        updated_at: now,
    };
    let mut tx = ctx.begin().await?;
    store::insert(&mut tx, &row, actor(ctx.scope)).await?;
    publish(
        ctx,
        &mut tx,
        &row,
        "customer_portal.access_granted",
        vec![
            FieldChange::new("person_id", Value::Null, json!(person_id)),
            FieldChange::new("role", Value::Null, json!(row.role)),
        ],
        ip,
    )
    .await?;
    tx.commit().await?;
    if invite_now {
        return invite(ctx, row.id).await;
    }
    Ok(row)
}

pub(crate) async fn change_role(
    ctx: &Ctx<'_>,
    id: Uuid,
    role: &str,
    ip: Option<String>,
) -> Result<AccessRow, AppError> {
    ctx.scope.require(&MANAGE)?;
    let role = validate_role(ctx, role)?;
    let mut row = store::find(ctx.pool(), id).await?.ok_or_else(not_found)?;
    load_party(ctx, company_type(), row.company_id).await?;
    if row.role == role {
        return Ok(row);
    }
    let previous = std::mem::replace(&mut row.role, role);
    row.updated_at = Utc::now();
    let mut tx = ctx.begin().await?;
    store::set_role(&mut tx, row.id, &row.role, row.updated_at).await?;
    publish(
        ctx,
        &mut tx,
        &row,
        "customer_portal.access_changed",
        vec![FieldChange::new("role", json!(previous), json!(row.role))],
        ip,
    )
    .await?;
    tx.commit().await?;
    Ok(row)
}

pub(crate) async fn revoke(ctx: &Ctx<'_>, id: Uuid, ip: Option<String>) -> Result<(), AppError> {
    ctx.scope.require(&MANAGE)?;
    let row = store::find(ctx.pool(), id).await?.ok_or_else(not_found)?;
    load_party(ctx, company_type(), row.company_id).await?;
    let mut tx = ctx.begin().await?;
    store::delete(&mut tx, row.id).await?;
    publish(
        ctx,
        &mut tx,
        &row,
        "customer_portal.access_revoked",
        vec![FieldChange::new("role", json!(row.role), Value::Null)],
        ip,
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn invite(ctx: &Ctx<'_>, id: Uuid) -> Result<AccessRow, AppError> {
    ctx.scope.require(&MANAGE)?;
    let mut row = store::find(ctx.pool(), id).await?.ok_or_else(not_found)?;
    let person = load_party(ctx, person_type(), row.person_id).await?;
    let company = load_party(ctx, company_type(), row.company_id).await?;
    let email = person.email.clone().ok_or_else(|| {
        AppError::validation_code(
            NO_EMAIL,
            "a pessoa não tem e-mail; cadastre o e-mail para convidá-la",
        )
    })?;
    let service = AccessScope::system().acting_as(crate::KEY, "invitations");
    let result: Value = ctx
        .with_scope(&service)
        .call(
            OP_INVITE,
            json!({
                "email": email,
                "name": if person.name.is_empty() { email.clone() } else { person.name.clone() },
                "person_id": person.id,
                "message": format!("Acesso de {} à área do cliente de {}.", person.name, company.name).trim().to_owned(),
            }),
        )
        .await?;
    if result.get("sent").and_then(Value::as_bool) != Some(true) {
        return Err(AppError::unavailable_code(
            "customer_portal_invite_not_sent",
            "o convite não pôde ser enviado; confira o envio de e-mail (SMTP) nas configurações",
        ));
    }
    let now = Utc::now();
    store::mark_invited(ctx.pool(), row.id, now).await?;
    row.invited_at = Some(now);
    Ok(row)
}
