use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{OperationFuture, OperationSpec, operation_input, operation_output};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::mail::EmailMessage;
use aphel_sdk::platform::application::organization_profile::OrganizationRepository;
use aphel_sdk::platform::domain::access::Permission;
use aphel_sdk::platform::infrastructure::repositories::mysql_organization_profile::MySqlOrganizationRepository;
use aphel_sdk::{OperationKey, operation};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::customers::{self, SignUpError, TokenPurpose};

pub(crate) static CUSTOMERS_INVITE: Permission = Permission::from_static("site.customers.invite");
const INVALID_INVITE: &str = "site_invalid_invite";
const OP_INVITE: OperationKey<Value, Value> = operation!("site.customers.invite");

#[derive(Deserialize)]
struct InviteInput {
    email: String,
    name: String,
    #[serde(default)]
    person_id: Option<String>,
    #[serde(default)]
    title: Option<String>,
    #[serde(default)]
    message: Option<String>,
}

fn escape(value: &str) -> String {
    value
        .replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
        .replace('"', "&quot;")
}

fn texts(portuguese: bool) -> (&'static str, &'static str, &'static str) {
    if portuguese {
        (
            "Seu acesso à área do cliente",
            "Você recebeu acesso à área do cliente. Use o link abaixo para criar sua senha e entrar. Ele vale por 7 dias.",
            "Se o link expirar, use \"Esqueci a senha\" na tela de entrada.",
        )
    } else {
        (
            "Your access to the customer area",
            "You were given access to the customer area. Use the link below to create your password and sign in. It is valid for 7 days.",
            "If the link expires, use \"Forgot password\" on the sign-in page.",
        )
    }
}

fn invite<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        ctx.scope.require(&CUSTOMERS_INVITE)?;
        let input: InviteInput = operation_input(input)?;
        let runtime = ctx.runtime();
        let state: &aphel_sdk::platform::api::state::AppState = runtime.as_ref();
        let pool = state.db()?;
        let email = customers::normalize_email(&input.email).ok_or_else(|| {
            AppError::validation_code(INVALID_INVITE, "the email to invite is not valid")
        })?;
        let customer = match customers::find_by_email(&pool, &email).await? {
            Some(customer) => customer,
            None => match customers::sign_up(state, &input.name, &email, None, None).await {
                Ok(customer) => customer,
                Err(SignUpError::EmailTaken) => customers::find_by_email(&pool, &email)
                    .await?
                    .ok_or_else(|| {
                        AppError::Internal("the invited customer vanished".to_owned())
                    })?,
                Err(SignUpError::Invalid(field)) => {
                    return Err(AppError::validation_code(
                        INVALID_INVITE,
                        format!("the {field} to invite is not valid"),
                    ));
                }
                Err(SignUpError::Failed(error)) => return Err(error),
            },
        };
        if let Some(person_id) = input
            .person_id
            .as_deref()
            .map(str::trim)
            .filter(|id| uuid::Uuid::parse_str(id).is_ok())
        {
            crate::store::customers::link_person(&pool, &customer.id, person_id).await?;
        }
        let token = customers::issue_token(&pool, &customer.id, TokenPurpose::Invite).await?;
        let config = state.organization_config.snapshot();
        let organization: Option<aphel_sdk::platform::domain::organization_profile::Organization> =
            MySqlOrganizationRepository::new(pool.clone())
                .find()
                .await?;
        let locale = organization
            .as_ref()
            .map_or("pt-BR", |organization| organization.locale.as_str());
        let site_name = organization
            .as_ref()
            .map_or("", |organization| organization.name.as_str());
        let paths = crate::account::paths(locale);
        let link = format!(
            "{}/{}/{}/{token}",
            config.site_base_url().trim_end_matches('/'),
            paths.root,
            paths.password_segment()
        );
        let (subject, body, footer) = texts(locale.starts_with("pt"));
        let subject = input
            .title
            .as_deref()
            .map(str::trim)
            .filter(|title| !title.is_empty())
            .unwrap_or(subject);
        let message = input
            .message
            .as_deref()
            .map(str::trim)
            .filter(|message| !message.is_empty());
        let intro = message.map_or(String::new(), |message| format!("{message}\n\n"));
        let mail = EmailMessage {
            to: email.clone(),
            subject: format!("{subject} · {site_name}"),
            text: format!("{intro}{body}\n\n{link}\n\n{footer}\n\n{site_name}"),
            html: format!(
                "{}<p>{}</p><p><a href=\"{}\">{}</a></p><p>{}</p><p>{}</p>",
                message.map_or(String::new(), |message| format!(
                    "<p>{}</p>",
                    escape(message)
                )),
                escape(body),
                escape(&link),
                escape(&link),
                escape(footer),
                escape(site_name)
            ),
            calendar: None,
        };
        let sent = match state.mailer().send(mail).await {
            Ok(()) => true,
            Err(error) => {
                tracing::warn!(%error, "could not send a customer invitation");
                false
            }
        };
        operation_output(json!({ "customer_id": customer.id, "email": email, "sent": sent }))
    })
}

pub(crate) fn register(app: &mut aphel_kernel::modules::AppBuilder) {
    app.operation(
        OP_INVITE,
        OperationSpec::write(
            "Create a site customer account for an email when missing, link it to a person and email an invitation to set the password (valid 7 days): { email, name, person_id?, title?, message? } -> { customer_id, email, sent }",
        ),
        invite,
    );
}
