use serde::{Deserialize, Serialize};
use utoipa::ToSchema;

use crate::api::dto::common::double_option;
use crate::application::organization_profile::{BrandImageChanges, UpdateOrganizationCommand};
use crate::domain::organization_profile::{
    BrandImage, Branding, BrandingTexts, DEFAULT_PRODUCT_NAME, Organization,
};

#[derive(Debug, Clone, Default, Serialize, Deserialize, ToSchema)]
pub struct BrandingTextsBody {
    #[schema(example = "Acme")]
    pub product_name: Option<String>,
    pub short_name: Option<String>,
    pub login_tagline: Option<String>,
    pub login_subline: Option<String>,
    pub email_signature: Option<String>,
    #[serde(default)]
    pub hide_powered_by: bool,
    #[serde(default)]
    pub hide_docs: bool,
}

impl From<BrandingTexts> for BrandingTextsBody {
    fn from(texts: BrandingTexts) -> Self {
        Self {
            product_name: texts.product_name,
            short_name: texts.short_name,
            login_tagline: texts.login_tagline,
            login_subline: texts.login_subline,
            email_signature: texts.email_signature,
            hide_powered_by: texts.hide_powered_by,
            hide_docs: texts.hide_docs,
        }
    }
}

impl From<BrandingTextsBody> for BrandingTexts {
    fn from(body: BrandingTextsBody) -> Self {
        Self {
            product_name: body.product_name,
            short_name: body.short_name,
            login_tagline: body.login_tagline,
            login_subline: body.login_subline,
            email_signature: body.email_signature,
            hide_powered_by: body.hide_powered_by,
            hide_docs: body.hide_docs,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub struct BrandResponse {
    #[schema(example = "Aphel")]
    pub product_name: String,
    pub short_name: String,
    pub organization_name: String,
    #[schema(example = "#4f46e5")]
    pub primary_color: Option<String>,
    pub login_tagline: Option<String>,
    pub login_subline: Option<String>,
    pub show_powered_by: bool,
    pub show_docs: bool,
    pub logo_url: Option<String>,
    pub logo_dark_url: Option<String>,
    pub icon_url: Option<String>,
    pub login_image_url: Option<String>,
    pub custom: bool,
}

impl From<&Branding> for BrandResponse {
    fn from(branding: &Branding) -> Self {
        Self {
            product_name: branding.product_name().to_owned(),
            short_name: branding.short_name().to_owned(),
            organization_name: branding.organization_name.clone(),
            primary_color: branding.primary_color.clone(),
            login_tagline: branding.texts.login_tagline.clone(),
            login_subline: branding.texts.login_subline.clone(),
            show_powered_by: branding.show_powered_by(),
            show_docs: branding.show_docs(),
            logo_url: branding.image_path(BrandImage::Logo),
            logo_dark_url: branding.image_path(BrandImage::LogoDark),
            icon_url: branding.image_path(BrandImage::Icon),
            login_image_url: branding.image_path(BrandImage::LoginImage),
            custom: branding.product_name() != DEFAULT_PRODUCT_NAME,
        }
    }
}

#[derive(Debug, Serialize, ToSchema)]
pub struct OrganizationResponse {
    pub name: String,
    pub logo_file_id: Option<String>,
    pub logo_dark_file_id: Option<String>,
    pub icon_file_id: Option<String>,
    pub login_image_file_id: Option<String>,
    #[schema(example = "#4f46e5")]
    pub primary_color: Option<String>,
    #[schema(example = "pt-BR")]
    pub locale: String,
    #[schema(example = "America/Sao_Paulo")]
    pub timezone: String,
    #[schema(example = "BRL")]
    pub currency: String,
    pub branding: BrandingTextsBody,
    pub brand: BrandResponse,
}

impl From<Organization> for OrganizationResponse {
    fn from(organization: Organization) -> Self {
        let brand = BrandResponse::from(&organization.branding());
        Self {
            name: organization.name.as_str().to_owned(),
            logo_file_id: organization.images.logo_file_id,
            logo_dark_file_id: organization.images.logo_dark_file_id,
            icon_file_id: organization.images.icon_file_id,
            login_image_file_id: organization.images.login_image_file_id,
            primary_color: organization.primary_color,
            locale: organization.locale,
            timezone: organization.timezone,
            currency: organization.currency,
            branding: organization.branding.into(),
            brand,
        }
    }
}

#[derive(Debug, Deserialize, ToSchema)]
pub struct UpdateOrganizationRequest {
    pub name: String,
    pub primary_color: Option<String>,
    pub locale: String,
    pub timezone: String,
    pub currency: String,
    #[serde(default, deserialize_with = "double_option")]
    #[schema(value_type = Option<String>, nullable = true)]
    pub logo_file_id: Option<Option<String>>,
    #[serde(default, deserialize_with = "double_option")]
    #[schema(value_type = Option<String>, nullable = true)]
    pub logo_dark_file_id: Option<Option<String>>,
    #[serde(default, deserialize_with = "double_option")]
    #[schema(value_type = Option<String>, nullable = true)]
    pub icon_file_id: Option<Option<String>>,
    #[serde(default, deserialize_with = "double_option")]
    #[schema(value_type = Option<String>, nullable = true)]
    pub login_image_file_id: Option<Option<String>>,
    pub branding: Option<BrandingTextsBody>,
}

impl UpdateOrganizationRequest {
    pub fn into_command(self, ip: Option<String>) -> UpdateOrganizationCommand {
        UpdateOrganizationCommand {
            name: self.name,
            primary_color: self.primary_color,
            locale: self.locale,
            timezone: self.timezone,
            currency: self.currency,
            images: BrandImageChanges {
                logo: self.logo_file_id,
                logo_dark: self.logo_dark_file_id,
                icon: self.icon_file_id,
                login_image: self.login_image_file_id,
            },
            branding: self.branding.map(Into::into),
            ip,
        }
    }
}
