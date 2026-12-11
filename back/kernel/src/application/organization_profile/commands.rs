use crate::domain::organization_profile::{BrandImage, BrandingTexts};

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct BrandImageChanges {
    pub logo: Option<Option<String>>,
    pub logo_dark: Option<Option<String>>,
    pub icon: Option<Option<String>>,
    pub login_image: Option<Option<String>>,
}

impl BrandImageChanges {
    pub fn get(&self, image: BrandImage) -> Option<Option<&str>> {
        let change = match image {
            BrandImage::Logo => &self.logo,
            BrandImage::LogoDark => &self.logo_dark,
            BrandImage::Icon => &self.icon,
            BrandImage::LoginImage => &self.login_image,
        };
        change.as_ref().map(Option::as_deref)
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UpdateOrganizationCommand {
    pub name: String,
    pub primary_color: Option<String>,
    pub locale: String,
    pub timezone: String,
    pub currency: String,
    pub images: BrandImageChanges,
    pub branding: Option<BrandingTexts>,
    pub ip: Option<String>,
}
