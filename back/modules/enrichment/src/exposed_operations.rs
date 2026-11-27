use aphel_kernel::modules::OperationSpec;
use aphel_sdk::{OperationKey, operation};

use serde::Deserialize;
use serde_json::Value;
use uuid::Uuid;

use crate::http::{
    ApplyEnrichmentLookup, CreateEnrichmentLookup, EnrichmentApplied, EnrichmentLookup, parse_uuid,
};
use crate::service;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{OperationFuture, operation_input, operation_output};

const MAX_APPLY_ITEMS: usize = 64;

#[derive(Deserialize)]
struct ApplyInput {
    lookup_id: String,
    #[serde(flatten)]
    request: ApplyEnrichmentLookup,
}

fn lookup<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let request: CreateEnrichmentLookup = operation_input(input)?;
        let company_id = parse_uuid(&request.company_id, "company_id")?;
        let lookup = service::lookup(ctx, company_id, request.cnpj).await?;
        operation_output(EnrichmentLookup::from(lookup))
    })
}

fn apply<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: ApplyInput = operation_input(input)?;
        let lookup_id = Uuid::parse_str(input.lookup_id.trim()).map_err(|_| {
            AppError::not_found_code(service::LOOKUP_NOT_FOUND, "consulta não encontrada")
        })?;
        if input.request.items.len() > MAX_APPLY_ITEMS {
            return Err(AppError::validation_code(
                "enrichment_invalid_request",
                "too many items",
            ));
        }
        let applied = service::apply(
            ctx,
            lookup_id,
            &input.request.items,
            input.request.only_blank,
        )
        .await?;
        operation_output(EnrichmentApplied::from(applied))
    })
}

#[derive(Deserialize)]
struct CnpjInput {
    cnpj: String,
}

fn cnpj<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: CnpjInput = operation_input(input)?;
        let found = service::company_data(ctx, &input.cnpj).await?;
        operation_output(serde_json::json!({
            "cnpj": found.cnpj,
            "source": found.source,
            "data": found.data,
        }))
    })
}

#[derive(Deserialize)]
struct PostalCodeInput {
    postal_code: String,
}

fn postal_code<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: PostalCodeInput = operation_input(input)?;
        let address = service::postal_code(ctx, &input.postal_code).await?;
        operation_output(crate::http::EnrichmentPostalAddress::from(address))
    })
}

const OP_ENRICHMENT_POSTAL_CODE: OperationKey<Value, Value> = operation!("enrichment.postal_code");
const OP_ENRICHMENT_LOOKUP: OperationKey<Value, Value> = operation!("enrichment.lookup");
const OP_ENRICHMENT_CNPJ: OperationKey<Value, Value> = operation!("enrichment.cnpj");
const OP_ENRICHMENT_APPLY: OperationKey<Value, Value> = operation!("enrichment.apply");

pub(crate) fn register(app: &mut aphel_kernel::modules::AppBuilder) {
    app.operation(OP_ENRICHMENT_LOOKUP, OperationSpec::external("Look up a company's CNPJ in the sources contributed by plugins and cache the field-by-field proposal without changing the company: { company_id, cnpj? } -> { id, company_id, cnpj, source, fetched_at, items: [{ data_key, label, field_key, current, proposed, changed }] }"), lookup);
    app.operation(OP_ENRICHMENT_POSTAL_CODE, OperationSpec::external("Look up the address of a Brazilian postal code (CEP) in the sources contributed by plugins; nothing is stored: { postal_code } -> { postal_code, source, address: { address_street?, address_complement?, address_district?, address_city?, address_city_code?, address_state?, address_postal_code } }"), postal_code);
    app.operation(OP_ENRICHMENT_CNPJ, OperationSpec::external("Look up a CNPJ in the sources contributed by plugins and return every item the source gave, nothing stored or applied: { cnpj } -> { cnpj (14 digits), source, data: { legal_name?, trade_name?, activity?, cnae_main? (7 digits), cnae_secondary? (7-digit codes separated by commas), address_*?, ... } }. Needs enrichment.use"), cnpj);
    app.operation(OP_ENRICHMENT_APPLY, OperationSpec::write("Apply chosen items of a lookup (within 60 minutes) to the company: { lookup_id, items: [data_key], only_blank? } -> { company_id, source, cnpj, fields }").durable(), apply);
}
