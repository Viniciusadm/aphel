use crate::application::mail::MailLocale;
use crate::domain::organization_profile::{
    BrandImage, Branding, DEFAULT_PRODUCT_NAME, DEFAULT_THEME_COLOR,
};

const APP_TOKEN: &str = "{app}";

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct MailBrand {
    pub product_name: String,
    pub signature: Option<String>,
    pub color: String,
    pub logo_url: Option<String>,
}

impl Default for MailBrand {
    fn default() -> Self {
        Self {
            product_name: DEFAULT_PRODUCT_NAME.to_owned(),
            signature: None,
            color: DEFAULT_THEME_COLOR.to_owned(),
            logo_url: None,
        }
    }
}

impl MailBrand {
    pub fn from_branding(branding: &Branding, public_base_url: &str) -> Self {
        let base = public_base_url.trim_end_matches('/');
        let logo = branding
            .image_path(BrandImage::Logo)
            .or_else(|| branding.icon_path(192));
        Self {
            product_name: branding.product_name().to_owned(),
            signature: branding.texts.email_signature.clone(),
            color: branding.theme_color().to_owned(),
            logo_url: logo.map(|path| format!("{base}{path}")),
        }
    }

    pub fn name(&self) -> &str {
        &self.product_name
    }

    pub fn apply(&self, text: &str) -> String {
        text.replace(APP_TOKEN, &self.product_name)
    }

    pub fn signature(&self, locale: MailLocale) -> String {
        match &self.signature {
            Some(signature) => signature.clone(),
            None => self.apply(locale.pick("— Equipe {app}", "— The {app} team")),
        }
    }

    pub fn open_label(&self, locale: MailLocale) -> String {
        self.apply(locale.pick("Abrir no {app}", "Open in {app}"))
    }
}
