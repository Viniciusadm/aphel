use std::collections::HashSet;

use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use chrono::Utc;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::identity;
use crate::pkcs12::{self, CertificateInfo};
use crate::store::{self, CertificateRow};
use crate::{MANAGE, USE, VIEW};
use aphel_kernel::Ctx;
use aphel_kernel::domain::Secret;
use aphel_kernel::errors::AppError;
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{ArchivedFilter, RecordQuery};
use aphel_sdk::platform::application::secrets::SecretKey;
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const NOT_FOUND: &str = "certificate_not_found";
pub(crate) const RECORD_NOT_FOUND: &str = "certificate_record_not_found";
pub(crate) const HOLDER_MISMATCH: &str = "certificate_holder_mismatch";
const IDENTITY_UNAVAILABLE: &str = "certificate_identity_unavailable";
pub(crate) const RECORD_WITHOUT_DOCUMENT: &str = "certificate_record_without_document";
pub(crate) const EXPIRED: &str = "certificate_expired";
const SECRET_OWNER: &str = "certificate";
const SECRET_NAME: &str = "private_key";
pub(crate) const THRESHOLDS: [i64; 5] = [30, 15, 7, 1, 0];

fn secret_key(id: Uuid) -> SecretKey {
    SecretKey::new(SECRET_OWNER, id.to_string(), SECRET_NAME)
}

pub(crate) fn not_found() -> AppError {
    AppError::not_found_code(NOT_FOUND, "este registro não tem certificado digital")
}

fn digits(value: &str) -> String {
    value.chars().filter(char::is_ascii_digit).collect()
}

pub(crate) async fn load_record(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
) -> Result<Value, AppError> {
    ctx.load_record(record_type, record_id)
        .await
        .ok()
        .flatten()
        .ok_or_else(|| AppError::not_found_code(RECORD_NOT_FOUND, "registro não encontrado"))
}

fn record_document(
    ctx: &Ctx<'_>,
    record_type: &str,
    record: &Value,
    scheme: &str,
) -> Option<String> {
    let definition = ctx.registry().require(record_type).ok()?;
    let points = aphel_sdk::party::PartyTraits::contact_points(&definition.capabilities)?;
    points
        .identifier_fields(scheme)
        .filter_map(|field| record.get(field).and_then(Value::as_str))
        .map(digits)
        .find(|value| !value.is_empty())
}

fn actor(scope: &AccessScope) -> Option<Uuid> {
    (!scope.is_system())
        .then(|| Uuid::parse_str(scope.user_id().as_str()).ok())
        .flatten()
}

async fn publish(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::transaction::Tx,
    record: RecordRef,
    event_type: &'static str,
    payload: Value,
    ip: Option<String>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record,
            event_type,
            payload,
            changes: Vec::new(),
            ip,
        },
    )
    .await
}

fn summary(row: &CertificateRow) -> Value {
    json!({
        "certificate_id": row.id,
        "record_type": row.record_type,
        "record_id": row.record_id,
        "kind": row.kind,
        "holder_name": row.holder_name,
        "holder_document": row.holder_document,
        "issuer": row.issuer,
        "not_after": row.not_after.to_rfc3339(),
        "fingerprint": row.fingerprint,
    })
}

fn record_ref(record_type: &str, record_id: Uuid) -> Result<RecordRef, AppError> {
    Ok(RecordRef::new(RecordType::parse(record_type)?, record_id))
}

pub(crate) async fn upload(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
    file: &[u8],
    password: &str,
    ip: Option<String>,
) -> Result<CertificateRow, AppError> {
    ctx.scope.require(&MANAGE)?;
    let record = load_record(ctx, record_type, record_id).await?;
    let profiles = identity::profiles(ctx);
    if profiles.is_empty() {
        return Err(AppError::validation_code(
            IDENTITY_UNAVAILABLE,
            "nenhum plugin instalado sabe ler o titular deste tipo de certificado",
        ));
    }
    let opened = pkcs12::open(file, password, &profiles)?;
    let info: &CertificateInfo = &opened.info;
    let unreadable = || {
        AppError::validation_code(
            HOLDER_MISMATCH,
            format!(
                "o certificado de {} não traz um documento que identifique o titular",
                info.holder_name
            ),
        )
    };
    let profile = profiles
        .iter()
        .find(|profile| profile.kind == info.kind)
        .ok_or_else(unreadable)?;
    let scheme = info.identifier.as_deref().ok_or_else(unreadable)?;
    let expected = record_document(ctx, record_type, &record, scheme).ok_or_else(|| {
        AppError::validation_code(
            RECORD_WITHOUT_DOCUMENT,
            format!(
                "cadastre o {} do registro antes de enviar o certificado {}",
                profile.document, profile.kind
            ),
        )
    })?;
    if info.holder_document.as_deref() != Some(expected.as_str()) {
        return Err(AppError::validation_code(
            HOLDER_MISMATCH,
            format!(
                "o certificado é de {} ({}), que não é o documento deste registro",
                info.holder_name,
                info.holder_document.clone().unwrap_or_default()
            ),
        ));
    }
    let now = Utc::now();
    if info.not_after <= now {
        return Err(AppError::validation_code(
            EXPIRED,
            "este certificado já venceu",
        ));
    }
    let current = store::of_record(ctx.pool(), record_type, record_id).await?;
    let row = CertificateRow {
        id: current.as_ref().map_or_else(Uuid::now_v7, |row| row.id),
        record_type: record_type.to_owned(),
        record_id,
        kind: info.kind.chars().take(16).collect(),
        holder_name: info.holder_name.chars().take(255).collect(),
        holder_document: info.holder_document.clone(),
        responsible_name: info
            .responsible_name
            .clone()
            .map(|name| name.chars().take(255).collect()),
        responsible_document: info.responsible_document.clone(),
        responsible_birth: info.responsible_birth,
        issuer: info.issuer.chars().take(255).collect(),
        serial: info.serial.chars().take(100).collect(),
        fingerprint: info.fingerprint.clone(),
        not_before: info.not_before,
        not_after: info.not_after,
        chain: opened
            .chain
            .iter()
            .map(|der| STANDARD.encode(der))
            .collect(),
        notified_days: None,
        created_at: current.as_ref().map_or(now, |row| row.created_at),
        updated_at: now,
    };
    let mut tx = ctx.begin().await?;
    store::upsert(&mut tx, &row, actor(ctx.scope)).await?;
    ctx.secrets()?
        .store(
            &mut tx,
            ctx.scope,
            &secret_key(row.id),
            &Secret::new(opened.key_pem),
        )
        .await?;
    let event = if current.is_some() {
        "certificate.replaced"
    } else {
        "certificate.added"
    };
    let mut payload = summary(&row);
    if let Some(previous) = &current {
        payload["previous_fingerprint"] = json!(previous.fingerprint);
    }
    publish(
        ctx,
        &mut tx,
        record_ref(record_type, record_id)?,
        event,
        payload,
        ip,
    )
    .await?;
    tx.commit().await?;
    Ok(row)
}

pub(crate) async fn remove(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
    ip: Option<String>,
) -> Result<(), AppError> {
    ctx.scope.require(&MANAGE)?;
    load_record(ctx, record_type, record_id).await?;
    let row = store::of_record(ctx.pool(), record_type, record_id)
        .await?
        .ok_or_else(not_found)?;
    let mut tx = ctx.begin().await?;
    store::delete(&mut tx, row.id).await?;
    ctx.secrets()?
        .remove(&mut tx, ctx.scope, &secret_key(row.id))
        .await?;
    publish(
        ctx,
        &mut tx,
        record_ref(record_type, record_id)?,
        "certificate.removed",
        summary(&row),
        ip,
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn of_record(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
) -> Result<Option<CertificateRow>, AppError> {
    if ctx.scope.scope_for(&VIEW).is_none() {
        ctx.scope.require(&MANAGE)?;
    }
    load_record(ctx, record_type, record_id).await?;
    store::of_record(ctx.pool(), record_type, record_id).await
}

pub(crate) struct WithoutCertificate {
    pub(crate) record_id: Uuid,
    pub(crate) name: String,
    pub(crate) document: Option<String>,
}

const MISSING_PAGE: u64 = 200;
const MISSING_SCANNED: u64 = 20_000;

pub(crate) async fn without_certificate(
    ctx: &Ctx<'_>,
    record_type: &str,
) -> Result<Vec<WithoutCertificate>, AppError> {
    if ctx.scope.scope_for(&VIEW).is_none() {
        ctx.scope.require(&MANAGE)?;
    }
    let title = ctx
        .registry()
        .require(record_type)?
        .title_field
        .clone()
        .unwrap_or_else(|| "name".into());
    let held: HashSet<String> = store::record_ids(ctx.pool(), record_type)
        .await?
        .into_iter()
        .collect();
    let schemes: Vec<String> = identity::profiles(ctx)
        .into_iter()
        .map(|profile| profile.identifier)
        .collect();
    let mut found = Vec::new();
    let mut offset = 0;
    loop {
        let listing = ctx
            .list_records(
                record_type,
                RecordQuery {
                    filter: None,
                    sort: Vec::new(),
                    search: None,
                    archived: ArchivedFilter::Exclude,
                    window: ListWindow {
                        offset,
                        limit: MISSING_PAGE,
                    },
                },
            )
            .await?;
        for record in &listing.items {
            let Some(raw) = record.get("id").and_then(Value::as_str) else {
                continue;
            };
            if held.contains(raw) {
                continue;
            }
            let Ok(record_id) = Uuid::parse_str(raw) else {
                continue;
            };
            found.push(WithoutCertificate {
                record_id,
                name: record
                    .get(title.as_str())
                    .and_then(Value::as_str)
                    .unwrap_or_default()
                    .to_owned(),
                document: schemes
                    .iter()
                    .find_map(|scheme| record_document(ctx, record_type, record, scheme)),
            });
        }
        offset += MISSING_PAGE;
        if offset >= listing.total || offset >= MISSING_SCANNED {
            break;
        }
    }
    found.sort_by_key(|item| item.name.to_lowercase());
    Ok(found)
}

pub(crate) struct Signed {
    pub(crate) signature: Vec<u8>,
    pub(crate) chain: Vec<String>,
    pub(crate) row: CertificateRow,
}

pub(crate) async fn sign(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
    algorithm: &str,
    data: &[u8],
    purpose: Option<&str>,
) -> Result<Signed, AppError> {
    ctx.scope.require(&USE)?;
    let row = store::of_record(ctx.pool(), record_type, record_id)
        .await?
        .ok_or_else(not_found)?;
    if row.not_after <= Utc::now() {
        return Err(AppError::validation_code(
            EXPIRED,
            "o certificado deste registro venceu",
        ));
    }
    let key = ctx
        .secrets()?
        .reveal(&AccessScope::system(), &secret_key(row.id))
        .await?
        .ok_or_else(not_found)?;
    let signature = pkcs12::sign(key.expose(), algorithm, data)?;
    let mut payload = summary(&row);
    payload["algorithm"] = json!(algorithm);
    payload["purpose"] = json!(purpose.map(|text| text.chars().take(200).collect::<String>()));
    let mut tx = ctx.begin().await?;
    publish(
        ctx,
        &mut tx,
        record_ref(record_type, record_id)?,
        "certificate.used",
        payload,
        None,
    )
    .await?;
    tx.commit().await?;
    Ok(Signed {
        signature,
        chain: row.chain.clone(),
        row,
    })
}

pub(crate) async fn client_identity(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
    purpose: &str,
) -> Result<Secret, AppError> {
    ctx.scope.require(&USE)?;
    let row = store::of_record(ctx.pool(), record_type, record_id)
        .await?
        .ok_or_else(not_found)?;
    if row.not_after <= Utc::now() {
        return Err(AppError::validation_code(
            EXPIRED,
            "o certificado deste registro venceu",
        ));
    }
    let key = ctx
        .secrets()?
        .reveal(&AccessScope::system(), &secret_key(row.id))
        .await?
        .ok_or_else(not_found)?;
    let chain: Vec<Vec<u8>> = row
        .chain
        .iter()
        .filter_map(|der| STANDARD.decode(der).ok())
        .collect();
    let mut pem = pkcs12::pem_chain(&chain)?;
    pem.push_str(key.expose());
    let mut payload = summary(&row);
    payload["algorithm"] = json!("tls_client");
    payload["purpose"] = json!(purpose.chars().take(200).collect::<String>());
    let mut tx = ctx.begin().await?;
    publish(
        ctx,
        &mut tx,
        record_ref(record_type, record_id)?,
        "certificate.used",
        payload,
        None,
    )
    .await?;
    tx.commit().await?;
    Ok(Secret::new(pem))
}

pub(crate) async fn export_pkcs12(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
    purpose: &str,
) -> Result<(Vec<u8>, Secret), AppError> {
    ctx.scope.require(&USE)?;
    let row = store::of_record(ctx.pool(), record_type, record_id)
        .await?
        .ok_or_else(not_found)?;
    if row.not_after <= Utc::now() {
        return Err(AppError::validation_code(
            EXPIRED,
            "o certificado deste registro venceu",
        ));
    }
    let key = ctx
        .secrets()?
        .reveal(&AccessScope::system(), &secret_key(row.id))
        .await?
        .ok_or_else(not_found)?;
    let chain: Vec<Vec<u8>> = row
        .chain
        .iter()
        .filter_map(|der| STANDARD.decode(der).ok())
        .collect();
    let (file, password) = pkcs12::build(key.expose(), &chain)?;
    let mut payload = summary(&row);
    payload["algorithm"] = json!("pkcs12_export");
    payload["purpose"] = json!(purpose.chars().take(200).collect::<String>());
    let mut tx = ctx.begin().await?;
    publish(
        ctx,
        &mut tx,
        record_ref(record_type, record_id)?,
        "certificate.used",
        payload,
        None,
    )
    .await?;
    tx.commit().await?;
    Ok((file, Secret::new(password)))
}

pub(crate) async fn notify_expiring(ctx: &Ctx<'_>) -> Result<(), AppError> {
    let now = Utc::now();
    let horizon = now + chrono::Duration::days(THRESHOLDS[0]);
    for row in store::expiring(ctx.pool(), horizon).await? {
        let days_left = (row.not_after - now).num_days().max(0);
        let Some(threshold) = THRESHOLDS
            .iter()
            .copied()
            .filter(|threshold| days_left <= *threshold)
            .min()
        else {
            continue;
        };
        let threshold = i32::try_from(threshold).unwrap_or(0);
        if row
            .notified_days
            .is_some_and(|notified| notified <= threshold)
        {
            continue;
        }
        let mut payload = summary(&row);
        payload["days_left"] = json!(days_left);
        let mut tx = ctx.begin().await?;
        publish(
            ctx,
            &mut tx,
            record_ref(&row.record_type, row.record_id)?,
            if days_left == 0 {
                "certificate.expired"
            } else {
                "certificate.expiring"
            },
            payload,
            None,
        )
        .await?;
        tx.commit().await?;
        store::mark_notified(ctx.pool(), row.id, threshold).await?;
    }
    Ok(())
}

pub(crate) async fn forget_record(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::transaction::Tx,
    record_type: &str,
    record_id: &str,
) -> Result<(), AppError> {
    if let Some(id) = store::delete_record(tx, record_type, record_id).await? {
        let key = SecretKey::new(SECRET_OWNER, id, SECRET_NAME);
        ctx.secrets()?
            .remove(tx, &AccessScope::system(), &key)
            .await?;
    }
    Ok(())
}

pub(crate) fn status(row: &CertificateRow) -> &'static str {
    let days_left = (row.not_after - Utc::now()).num_days();
    if row.not_after <= Utc::now() {
        "expired"
    } else if days_left <= THRESHOLDS[0] {
        "expiring"
    } else {
        "ok"
    }
}
