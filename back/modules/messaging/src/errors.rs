use aphel_kernel::errors::AppError;

pub(crate) const CHANNEL_NOT_FOUND: &str = "messaging_channel_not_found";
pub(crate) const CHANNEL_INVALID: &str = "messaging_channel_invalid";
pub(crate) const CHANNEL_IN_USE: &str = "messaging_channel_in_use";
pub(crate) const CHANNEL_INACTIVE: &str = "messaging_channel_inactive";
pub(crate) const CHANNEL_LIMIT_REACHED: &str = "messaging_channel_limit_reached";
pub(crate) const CONVERSATION_NOT_FOUND: &str = "messaging_conversation_not_found";
pub(crate) const INVALID_QUERY: &str = "messaging_invalid_query";
pub(crate) const INVALID_REPLY: &str = "messaging_invalid_reply";
pub(crate) const TRANSFER_INVALID: &str = "messaging_transfer_invalid";
pub(crate) const TRANSFER_UNDO_UNAVAILABLE: &str = "messaging_transfer_undo_unavailable";
pub(crate) const INVALID_ASSIGNEE: &str = "messaging_invalid_assignee";
pub(crate) const RECORD_NOT_ACCESSIBLE: &str = "messaging_record_not_accessible";
pub(crate) const NO_PHONE_CHANNEL: &str = "messaging_no_phone_channel";
pub(crate) const RECIPIENT_WITHOUT_PHONE: &str = "messaging_recipient_without_phone";
pub(crate) const ACTING_USER_UNAVAILABLE: &str = "messaging_acting_user_unavailable";

pub(crate) fn channel_not_found() -> AppError {
    AppError::not_found_code(CHANNEL_NOT_FOUND, "messaging channel not found")
}

pub(crate) fn conversation_not_found() -> AppError {
    AppError::not_found_code(CONVERSATION_NOT_FOUND, "conversation not found")
}
pub(crate) const ATTACHMENT_NOT_FOUND: &str = "messaging_attachment_not_found";
