pub mod aphel {
    pub mod plugin {
        pub mod types {
            use serde::{Deserialize, Serialize};
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct FieldError {
                pub field: String,
                pub message: String,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct PluginError {
                pub code: String,
                pub message: String,
                pub status: Option<u16>,
                pub fields: Vec<FieldError>,
            }
            #[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
            #[serde(rename_all = "kebab-case")]
            pub enum ActorKind {
                User,
                ApiToken,
                Automation,
                Plugin,
                System,
                Anonymous,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Actor {
                pub kind: ActorKind,
                pub id: Option<String>,
                pub user_id: Option<String>,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Change {
                pub field: String,
                pub old_json: String,
                pub new_json: String,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct HookCall {
                pub hook: String,
                pub record_type: String,
                pub record_id: String,
                pub mode: Option<String>,
                pub actor: Actor,
                pub changes: Vec<Change>,
                pub values_json: String,
                pub custom_fields_json: String,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct HookOutcome {
                pub values_json: String,
                pub custom_fields_json: String,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Event {
                pub id: String,
                pub event_type: String,
                pub record_type: Option<String>,
                pub record_id: Option<String>,
                pub actor: Actor,
                pub occurred_at: String,
                pub payload_json: String,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Customer {
                pub id: String,
                pub email: String,
                pub name: String,
                pub email_verified: bool,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Request {
                pub method: String,
                pub path: String,
                pub route: String,
                pub params: Vec<(String, String)>,
                pub query: Vec<(String, String)>,
                pub headers: Vec<(String, String)>,
                pub body_json: String,
                #[serde(with = "crate::codec::bytes")]
                pub body_raw: Vec<u8>,
                pub actor: Actor,
                pub customer: Option<Customer>,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Response {
                pub status: u16,
                pub body_json: String,
                pub headers: Vec<(String, String)>,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct ListQuery {
                pub filter_json: Option<String>,
                pub sort: Option<String>,
                pub search: Option<String>,
                pub page: Option<u32>,
                pub per_page: Option<u32>,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Page {
                pub records_json: Vec<String>,
                pub total: u64,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct RecordMutation {
                pub record_type: String,
                pub id: Option<String>,
                pub expected_updated_at: Option<String>,
                pub values_json: String,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct ActionCall {
                pub name: String,
                pub input_json: String,
                pub record_type: String,
                pub record_id: String,
                pub record_json: String,
                pub automation_id: String,
                pub run_id: String,
                pub actor: Actor,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Notification {
                pub kind: String,
                pub recipient_user_id: String,
                pub title: String,
                pub body: Option<String>,
                pub record_type: Option<String>,
                pub record_id: Option<String>,
                pub link: Option<String>,
                pub data_json: String,
                pub dedupe_key: Option<String>,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct WidgetRequest {
                pub settings_json: String,
                pub period_from: String,
                pub period_to: String,
                pub timezone: String,
                pub actor: Actor,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Signature {
                #[serde(with = "crate::codec::bytes")]
                pub value: Vec<u8>,
                #[serde(with = "crate::codec::list_of_bytes")]
                pub certificates: Vec<Vec<u8>>,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct HttpRequest {
                pub client_identity: Option<String>,
                pub authentication: Option<String>,
                pub method: String,
                pub url: String,
                pub headers: Vec<(String, String)>,
                #[serde(with = "crate::codec::optional_bytes")]
                pub body: Option<Vec<u8>>,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct HttpResponse {
                pub status: u16,
                pub headers: Vec<(String, String)>,
                #[serde(with = "crate::codec::bytes")]
                pub body: Vec<u8>,
            }
            #[derive(Debug, Clone, Serialize, Deserialize)]
            pub struct Contribution {
                pub plugin: String,
                pub name: String,
                pub title: Option<String>,
                pub data_json: String,
            }
        }
        pub mod host {
            use super::types;
            use crate::codec;
            pub fn get_record(
                record_type: &str,
                id: &str,
            ) -> Result<Option<String>, types::PluginError> {
                codec::fallible("get-record", &(record_type, id))
            }
            pub fn list_records(
                record_type: &str,
                query: &types::ListQuery,
            ) -> Result<types::Page, types::PluginError> {
                codec::fallible("list-records", &(record_type, query))
            }
            pub fn aggregate_records(query_json: &str) -> Result<String, types::PluginError> {
                codec::fallible("aggregate-records", &(query_json,))
            }
            pub fn iterate_records(
                record_type: &str,
                query: &types::ListQuery,
                cursor: Option<&str>,
            ) -> Result<(Vec<String>, Option<String>), types::PluginError> {
                codec::fallible("iterate-records", &(record_type, query, cursor))
            }
            pub fn create_record(
                record_type: &str,
                values_json: &str,
            ) -> Result<String, types::PluginError> {
                codec::fallible("create-record", &(record_type, values_json))
            }
            pub fn update_record(
                record_type: &str,
                id: &str,
                values_json: &str,
            ) -> Result<String, types::PluginError> {
                codec::fallible("update-record", &(record_type, id, values_json))
            }
            pub fn delete_record(record_type: &str, id: &str) -> Result<(), types::PluginError> {
                codec::fallible("delete-record", &(record_type, id))
            }
            pub fn update_record_if(
                record_type: &str,
                id: &str,
                expected_updated_at: &str,
                values_json: &str,
            ) -> Result<String, types::PluginError> {
                codec::fallible(
                    "update-record-if",
                    &(record_type, id, expected_updated_at, values_json),
                )
            }
            pub fn apply_records(
                mutations: &[types::RecordMutation],
            ) -> Result<Vec<String>, types::PluginError> {
                codec::fallible("apply-records", &(mutations,))
            }
            pub fn set_audit_reason(reason: Option<&str>) {
                codec::infallible("set-audit-reason", &(reason,))
            }
            pub fn upload_file(
                record_type: &str,
                record_id: &str,
                filename: &str,
                body: &[u8],
            ) -> Result<String, types::PluginError> {
                codec::fallible(
                    "upload-file",
                    &(record_type, record_id, filename, codec::Bytes(body)),
                )
            }
            pub fn read_file(file_id: &str) -> Result<(String, Vec<u8>), types::PluginError> {
                let (head, body): (String, codec::OwnedBytes) =
                    codec::fallible("read-file", &(file_id,))?;
                Ok((head, body.0))
            }
            pub fn list_files(
                record_type: &str,
                record_id: &str,
            ) -> Result<String, types::PluginError> {
                codec::fallible("list-files", &(record_type, record_id))
            }
            pub fn detach_file(
                record_type: &str,
                record_id: &str,
                file_id: &str,
            ) -> Result<(), types::PluginError> {
                codec::fallible("detach-file", &(record_type, record_id, file_id))
            }
            pub fn respond_bytes(
                content_type: &str,
                filename: Option<&str>,
                body: &[u8],
            ) -> Result<(), types::PluginError> {
                codec::fallible(
                    "respond-bytes",
                    &(content_type, filename, codec::Bytes(body)),
                )
            }
            pub fn can(permission: &str) -> bool {
                codec::infallible("can", &(permission,))
            }
            pub fn permissions() -> Vec<String> {
                codec::infallible("permissions", &())
            }
            pub fn kv_get(
                collection: &str,
                id: &str,
            ) -> Result<Option<String>, types::PluginError> {
                codec::fallible("kv-get", &(collection, id))
            }
            pub fn kv_set(
                collection: &str,
                id: &str,
                value_json: &str,
            ) -> Result<(), types::PluginError> {
                codec::fallible("kv-set", &(collection, id, value_json))
            }
            pub fn kv_delete(collection: &str, id: &str) -> Result<(), types::PluginError> {
                codec::fallible("kv-delete", &(collection, id))
            }
            pub fn kv_list(collection: &str) -> Result<Vec<(String, String)>, types::PluginError> {
                codec::fallible("kv-list", &(collection,))
            }
            pub fn kv_increment(
                collection: &str,
                id: &str,
                delta: i64,
            ) -> Result<i64, types::PluginError> {
                codec::fallible("kv-increment", &(collection, id, delta))
            }
            pub fn kv_set_if_absent(
                collection: &str,
                id: &str,
                value_json: &str,
            ) -> Result<bool, types::PluginError> {
                codec::fallible("kv-set-if-absent", &(collection, id, value_json))
            }
            pub fn next_number(sequence: &str) -> Result<u64, types::PluginError> {
                codec::fallible("next-number", &(sequence,))
            }
            pub fn sign_bytes(
                identity: &str,
                algorithm: &str,
                data: &[u8],
            ) -> Result<types::Signature, types::PluginError> {
                codec::fallible("sign-bytes", &(identity, algorithm, codec::Bytes(data)))
            }
            pub fn effect_result(id: &str) -> Result<Option<String>, types::PluginError> {
                codec::fallible("effect-result", &(id,))
            }
            pub fn http_fetch(
                request: &types::HttpRequest,
            ) -> Result<types::HttpResponse, types::PluginError> {
                codec::fallible("http-fetch", &(request,))
            }
            pub fn send_certificate(
                certificate: &str,
                file_field: &str,
                password_field: &str,
                request: &types::HttpRequest,
            ) -> Result<types::HttpResponse, types::PluginError> {
                codec::fallible(
                    "send-certificate",
                    &(certificate, file_field, password_field, request),
                )
            }
            pub fn notify(notification: &types::Notification) -> Result<(), types::PluginError> {
                codec::fallible("notify", &(notification,))
            }
            pub fn emit(
                name: &str,
                record_type: Option<&str>,
                record_id: Option<&str>,
                payload_json: &str,
            ) -> Result<(), types::PluginError> {
                codec::fallible("emit", &(name, record_type, record_id, payload_json))
            }
            pub fn invoke(operation: &str, input_json: &str) -> Result<String, types::PluginError> {
                codec::fallible("invoke", &(operation, input_json))
            }
            pub fn contract_available(contract: &str) -> bool {
                codec::infallible("contract-available", &(contract,))
            }
            pub fn define_field(
                record_type: &str,
                field_json: &str,
            ) -> Result<String, types::PluginError> {
                codec::fallible("define-field", &(record_type, field_json))
            }
            pub fn run_hook(
                key: &str,
                record_type: Option<&str>,
                record_id: Option<&str>,
                values_json: &str,
            ) -> Result<String, types::PluginError> {
                codec::fallible("run-hook", &(key, record_type, record_id, values_json))
            }
            pub fn contributions(
                point: &str,
            ) -> Result<Vec<types::Contribution>, types::PluginError> {
                codec::fallible("contributions", &(point,))
            }
            pub fn call_contribution(
                point: &str,
                plugin: &str,
                name: &str,
                input_json: &str,
            ) -> Result<String, types::PluginError> {
                codec::fallible("call-contribution", &(point, plugin, name, input_json))
            }
            pub fn defer_effect(
                key: &str,
                command_json: &str,
            ) -> Result<String, types::PluginError> {
                codec::fallible("defer-effect", &(key, command_json))
            }
            pub fn hook_state_json() -> String {
                codec::infallible("hook-state-json", &())
            }
            pub fn execution_context_json() -> String {
                codec::infallible("execution-context-json", &())
            }
            pub fn settings_json() -> String {
                codec::infallible("settings-json", &())
            }
            pub fn organization_json() -> Result<String, types::PluginError> {
                codec::fallible("organization-json", &())
            }
            pub fn list_users(query_json: &str) -> Result<String, types::PluginError> {
                codec::fallible("list-users", &(query_json,))
            }
            pub fn list_roles() -> Result<String, types::PluginError> {
                codec::fallible("list-roles", &())
            }
            pub fn list_teams() -> Result<String, types::PluginError> {
                codec::fallible("list-teams", &())
            }
            pub fn secret(key: &str) -> Result<Option<String>, types::PluginError> {
                codec::fallible("secret", &(key,))
            }
            pub fn now() -> String {
                codec::infallible("now", &())
            }
            pub fn log(level: &str, message: &str) {
                codec::infallible("log", &(level, message))
            }
        }
    }
}
pub use aphel::plugin::types::*;
pub trait Guest {
    fn on_hook(call: HookCall) -> Result<HookOutcome, PluginError>;
    fn on_event(event: Event) -> Result<(), PluginError>;
    fn on_route(request: Request) -> Result<Response, PluginError>;
    fn on_schedule(name: String, slot: String) -> Result<(), PluginError>;
    fn on_action(call: ActionCall) -> Result<String, PluginError>;
    fn on_widget(name: String, request: WidgetRequest) -> Result<String, PluginError>;
    fn on_operation(key: String, input_json: String) -> Result<String, PluginError>;
    fn on_contribution(
        point: String,
        name: String,
        input_json: String,
    ) -> Result<String, PluginError>;
}
pub fn dispatch<G: Guest>(name: &str, input: &[u8]) -> Vec<u8> {
    match name {
        "on-hook" => crate::codec::serve(input, |(call,)| G::on_hook(call)),
        "on-event" => crate::codec::serve(input, |(event,)| G::on_event(event)),
        "on-route" => crate::codec::serve(input, |(request,)| G::on_route(request)),
        "on-schedule" => crate::codec::serve(input, |(name, slot)| G::on_schedule(name, slot)),
        "on-action" => crate::codec::serve(input, |(call,)| G::on_action(call)),
        "on-widget" => crate::codec::serve(input, |(name, request)| G::on_widget(name, request)),
        "on-operation" => {
            crate::codec::serve(input, |(key, input_json)| G::on_operation(key, input_json))
        }
        "on-contribution" => crate::codec::serve(input, |(point, name, input_json)| {
            G::on_contribution(point, name, input_json)
        }),
        _ => crate::codec::unknown_export(name),
    }
}
