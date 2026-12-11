use serde::{Deserialize, Serialize};

pub const DEFAULT_PRODUCT_NAME: &str = "Aphel";
pub const DEFAULT_THEME_COLOR: &str = "#4f46e5";

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct BrandingTexts {
    pub product_name: Option<String>,
    pub short_name: Option<String>,
    pub login_tagline: Option<String>,
    pub login_subline: Option<String>,
    pub email_signature: Option<String>,
    pub hide_powered_by: bool,
    pub hide_docs: bool,
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct BrandingImages {
    pub logo_file_id: Option<String>,
    pub logo_dark_file_id: Option<String>,
    pub icon_file_id: Option<String>,
    pub login_image_file_id: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum BrandImage {
    Logo,
    LogoDark,
    Icon,
    LoginImage,
}

impl BrandImage {
    pub const ALL: [Self; 4] = [Self::Logo, Self::LogoDark, Self::Icon, Self::LoginImage];

    pub fn slug(self) -> &'static str {
        match self {
            Self::Logo => "logo",
            Self::LogoDark => "logo-dark",
            Self::Icon => "icon",
            Self::LoginImage => "login-image",
        }
    }

    pub fn field(self) -> &'static str {
        match self {
            Self::Logo => "logo_file_id",
            Self::LogoDark => "logo_dark_file_id",
            Self::Icon => "icon_file_id",
            Self::LoginImage => "login_image_file_id",
        }
    }

    pub fn parse(slug: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|image| image.slug() == slug)
    }
}

impl BrandingImages {
    pub fn get(&self, image: BrandImage) -> Option<&str> {
        match image {
            BrandImage::Logo => self.logo_file_id.as_deref(),
            BrandImage::LogoDark => self.logo_dark_file_id.as_deref(),
            BrandImage::Icon => self.icon_file_id.as_deref(),
            BrandImage::LoginImage => self.login_image_file_id.as_deref(),
        }
    }

    pub fn slot(&mut self, image: BrandImage) -> &mut Option<String> {
        match image {
            BrandImage::Logo => &mut self.logo_file_id,
            BrandImage::LogoDark => &mut self.logo_dark_file_id,
            BrandImage::Icon => &mut self.icon_file_id,
            BrandImage::LoginImage => &mut self.login_image_file_id,
        }
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Branding {
    pub organization_name: String,
    pub primary_color: Option<String>,
    pub texts: BrandingTexts,
    pub images: BrandingImages,
}

impl Branding {
    pub fn product_name(&self) -> &str {
        self.texts
            .product_name
            .as_deref()
            .unwrap_or(DEFAULT_PRODUCT_NAME)
    }

    pub fn short_name(&self) -> &str {
        self.texts
            .short_name
            .as_deref()
            .unwrap_or_else(|| self.product_name())
    }

    pub fn theme_color(&self) -> &str {
        self.primary_color.as_deref().unwrap_or(DEFAULT_THEME_COLOR)
    }

    pub fn show_docs(&self) -> bool {
        !self.texts.hide_docs
    }

    pub fn show_powered_by(&self) -> bool {
        !self.texts.hide_powered_by
    }

    pub fn image_path(&self, image: BrandImage) -> Option<String> {
        self.images
            .get(image)
            .map(|file_id| format!("/api/v1/public/brand/{}?v={file_id}", image.slug()))
    }

    pub fn icon_path(&self, size: u32) -> Option<String> {
        self.images
            .icon_file_id
            .as_deref()
            .map(|file_id| format!("/api/v1/public/brand/icon/{size}?v={file_id}"))
    }
}
