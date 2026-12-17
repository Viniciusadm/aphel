use std::sync::LazyLock;

use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use regex::{Captures, Regex};

use crate::domain::EmailAccess;
use crate::{
    EmailAttachmentContent, EmailAttachmentView, EmailBody, EmailMessageView, ParticipantView,
    RecordLinkView, ThreadView,
};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::access::PERMISSION_DENIED;
use aphel_sdk::platform::application::shared::{ByteStream, RecordRef, RecordType};

pub(crate) const EMAIL_THREAD_NOT_FOUND: &str = "email_thread_not_found";
pub(crate) const EMAIL_ATTACHMENT_NOT_FOUND: &str = "email_attachment_not_found";
pub(crate) const EMAIL_THREAD_VISIBILITY_CHANGED: &str = "email_thread.visibility_changed";
pub(crate) const EMAIL_THREAD_RECORD_TYPE: RecordType =
    RecordType::from_static("email.email_thread");

pub(crate) fn thread_not_found() -> AppError {
    AppError::not_found_code(EMAIL_THREAD_NOT_FOUND, "e-mail conversation was not found")
}

pub(crate) fn attachment_not_found() -> AppError {
    AppError::not_found_code(EMAIL_ATTACHMENT_NOT_FOUND, "attachment was not found")
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct ThreadSummary {
    pub(crate) thread: ThreadView,
    pub(crate) access: EmailAccess,
    pub(crate) is_owner: bool,
    pub(crate) participants: Vec<ParticipantView>,
    pub(crate) records: Vec<RecordLinkView>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct MessageDetail {
    pub(crate) message: EmailMessageView,
    pub(crate) body: Option<EmailBody>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct ThreadDetail {
    pub(crate) summary: ThreadSummary,
    pub(crate) messages: Vec<MessageDetail>,
}

pub(crate) struct AttachmentDownload {
    pub(crate) attachment: EmailAttachmentView,
    pub(crate) content: ByteStream,
}

pub(crate) fn sanitize_email_html(html: &str) -> String {
    ammonia::Builder::default()
        .add_tags(["font", "center"])
        .add_clean_content_tags(["title"])
        .add_generic_attributes(["style", "align", "valign", "bgcolor", "width", "height"])
        .add_tag_attributes("font", ["color", "face", "size"])
        .add_tag_attributes("td", ["colspan", "rowspan"])
        .add_tag_attributes("th", ["colspan", "rowspan"])
        .add_tag_attributes("table", ["cellpadding", "cellspacing", "border"])
        .add_url_schemes(["cid"])
        .link_rel(Some("noopener noreferrer nofollow"))
        .clean(html)
        .to_string()
}

const MAX_INLINE_IMAGE_BYTES: usize = 512 * 1024;
const MAX_HTML_BYTES: usize = 2 * 1024 * 1024;
const INLINE_IMAGE_TYPES: [&str; 4] = ["image/png", "image/jpeg", "image/gif", "image/webp"];

static INLINE_IMAGES: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(r#"(?i)<img\b[^>]*\bsrc="cid:([^"]*)"[^>]*>"#).expect("valid regex")
});

pub(crate) fn displayable_html(
    html: &str,
    attachments: &[EmailAttachmentContent],
) -> Option<String> {
    let clean = sanitize_email_html(html);
    let embedded = |limit: usize| {
        INLINE_IMAGES
            .replace_all(&clean, |captures: &Captures| {
                let wanted = &captures[1];
                attachments
                    .iter()
                    .find(|file| {
                        file.content_id.as_deref().is_some_and(|id| {
                            id.trim()
                                .trim_matches(|edge| edge == '<' || edge == '>')
                                .eq_ignore_ascii_case(wanted)
                        }) && file.content.len() <= limit
                            && INLINE_IMAGE_TYPES.contains(&file.mime_type.as_str())
                    })
                    .map(|file| {
                        captures[0].replace(
                            &format!("cid:{wanted}"),
                            &format!(
                                "data:{};base64,{}",
                                file.mime_type,
                                STANDARD.encode(&file.content)
                            ),
                        )
                    })
                    .unwrap_or_default()
            })
            .into_owned()
    };
    [MAX_INLINE_IMAGE_BYTES, 0]
        .into_iter()
        .map(embedded)
        .find(|html| html.len() <= MAX_HTML_BYTES)
        .filter(|html| !html.trim().is_empty())
}

pub(crate) fn record_access_denied(record: &RecordRef) -> AppError {
    AppError::forbidden_code(
        PERMISSION_DENIED,
        format!(
            "missing permission to access {} records",
            record.record_type
        ),
    )
}
