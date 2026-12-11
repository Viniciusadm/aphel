use std::io::Cursor;

use bytes::Bytes;
use futures::StreamExt;
use serde::Serialize;
use serde_json::json;
use uuid::Uuid;

use crate::application::access::Authorizer;
use crate::application::audit::{DiffOptions, diff_changes};
use crate::application::files::{FileDownload, FileRepository};
use crate::application::organization_profile::{
    OrganizationChanges, OrganizationPorts, OrganizationSettingsRepository,
    UpdateOrganizationCommand, normalize_branding_texts, normalize_primary_color,
    validate_organization_name, validate_preferences,
};
use crate::application::public_events::{
    PreviousValues, PublicEventDefinition, PublicResource, changed,
};
use crate::application::security::Clock;
use crate::application::shared::{
    Actor, AuditEntry, AuditLog, DomainEvent, EventPublisher, FileStorage, RecordRef,
    TransactionManager,
};
use crate::domain::NonEmptyString;
use crate::domain::access::{AccessScope, Permission};
use crate::domain::organization_profile::{BrandImage, BrandingTexts, Organization};
use crate::errors::{AppError, FieldViolation};

pub const ORGANIZATION_UPDATED: &str = "organization.updated";
pub const ORGANIZATION_RESOURCE: PublicResource = PublicResource::payload("organization");
pub const ORGANIZATION_PUBLIC_EVENTS: &[PublicEventDefinition] = &[changed(
    ORGANIZATION_UPDATED,
    ORGANIZATION_RESOURCE,
    "The organization settings changed (`data` has `changed_fields` and the current `currency`; `previous_currency` when the base currency changed)",
    PreviousValues::Fields(&[("currency", "previous_currency")]),
)];
pub const BRAND_IMAGE_NOT_FOUND: &str = "brand_image_not_found";
pub const MAX_LOGO_BYTES: u64 = 2 * 1024 * 1024;
pub const LOGO_MIME_TYPES: [&str; 4] = ["image/png", "image/jpeg", "image/webp", "image/gif"];
pub const MIN_ICON_SIZE: u32 = 192;
pub const ICON_SIZES: [u32; 5] = [32, 180, 192, 256, 512];

pub struct OrganizationUseCases<P> {
    ports: P,
}

#[derive(Debug, Serialize)]
struct SettingsSnapshot<'a> {
    name: &'a str,
    primary_color: Option<&'a str>,
    locale: &'a str,
    timezone: &'a str,
    currency: &'a str,
    logo_file_id: Option<&'a str>,
    logo_dark_file_id: Option<&'a str>,
    icon_file_id: Option<&'a str>,
    login_image_file_id: Option<&'a str>,
    branding: &'a BrandingTexts,
}

impl<'a> SettingsSnapshot<'a> {
    fn of(organization: &'a Organization) -> Self {
        Self {
            name: organization.name.as_str(),
            primary_color: organization.primary_color.as_deref(),
            locale: &organization.locale,
            timezone: &organization.timezone,
            currency: &organization.currency,
            logo_file_id: organization.images.logo_file_id.as_deref(),
            logo_dark_file_id: organization.images.logo_dark_file_id.as_deref(),
            icon_file_id: organization.images.icon_file_id.as_deref(),
            login_image_file_id: organization.images.login_image_file_id.as_deref(),
            branding: &organization.branding,
        }
    }

    fn changes(changes: &'a OrganizationChanges) -> Self {
        Self {
            name: changes.name.as_str(),
            primary_color: changes.primary_color.as_deref(),
            locale: &changes.locale,
            timezone: &changes.timezone,
            currency: &changes.currency,
            logo_file_id: changes.images.logo_file_id.as_deref(),
            logo_dark_file_id: changes.images.logo_dark_file_id.as_deref(),
            icon_file_id: changes.images.icon_file_id.as_deref(),
            login_image_file_id: changes.images.login_image_file_id.as_deref(),
            branding: &changes.branding,
        }
    }
}

impl<P> OrganizationUseCases<P>
where
    P: OrganizationPorts,
{
    pub fn new(ports: P) -> Self {
        Self { ports }
    }

    pub async fn current(&self) -> Result<Organization, AppError> {
        self.ports
            .organization_profile()
            .find()
            .await?
            .ok_or_else(|| AppError::NotFound("organization was not found".to_owned()))
    }

    pub async fn update(
        &self,
        scope: &AccessScope,
        command: UpdateOrganizationCommand,
    ) -> Result<Organization, AppError> {
        scope.require(&Permission::SETTINGS_MANAGE)?;
        let current = self.current().await?;

        let mut violations = Vec::new();
        let name = validate_organization_name(&command.name, "name", &mut violations);
        let primary_color = normalize_primary_color(command.primary_color, &mut violations);
        let preferences = validate_preferences(
            &command.locale,
            &command.timezone,
            &command.currency,
            &mut violations,
        );
        let branding = match command.branding {
            None => current.branding.clone(),
            Some(texts) => normalize_branding_texts(texts, &mut violations),
        };
        let mut images = current.images.clone();
        for image in BrandImage::ALL {
            match command.images.get(image) {
                None => {}
                Some(None) => *images.slot(image) = None,
                Some(Some(file_id)) => {
                    *images.slot(image) = self.brand_file(image, file_id, &mut violations).await?;
                }
            }
        }
        let (Some(name), Some(preferences), true) = (name, preferences, violations.is_empty())
        else {
            return Err(AppError::invalid_fields(
                "invalid organization settings",
                violations,
            ));
        };

        let changes = OrganizationChanges {
            name: NonEmptyString::new(name, "name")?,
            primary_color,
            locale: preferences.locale,
            timezone: preferences.timezone,
            currency: preferences.currency,
            images,
            branding,
        };
        let diff = diff_changes(
            &SettingsSnapshot::of(&current),
            &SettingsSnapshot::changes(&changes),
            &DiffOptions::default(),
        )?;
        if diff.is_empty() {
            return Ok(current);
        }

        let record = RecordRef::organization();
        let actor = Actor::from_scope(scope);
        let now = self.ports.clock().now();
        let changed_fields: Vec<&str> = diff.iter().map(|change| change.field.as_str()).collect();
        let mut payload = json!({
            "changed_fields": changed_fields,
            "currency": changes.currency,
        });
        if current.currency != changes.currency {
            payload["previous_currency"] = json!(current.currency);
        }
        let event = DomainEvent::new(actor.clone(), ORGANIZATION_UPDATED, now)
            .with_record(record.clone())
            .with_payload(payload);
        let entry = AuditEntry::new(actor, ORGANIZATION_UPDATED, now)
            .with_record(record)
            .with_changes(diff)
            .with_ip(command.ip);

        let transactions = self.ports.transactions();
        let mut tx = transactions.begin().await?;
        self.ports
            .organization_profile()
            .update(&mut tx, &changes)
            .await?;
        self.ports.events().publish(&mut tx, event).await?;
        self.ports.audit().record(&mut tx, entry).await?;
        transactions.commit(tx).await?;

        self.current().await
    }

    pub async fn brand_image(&self, image: BrandImage) -> Result<FileDownload, AppError> {
        let organization = self.current().await?;
        let file_id = organization
            .images
            .get(image)
            .and_then(|file_id| Uuid::parse_str(file_id).ok())
            .ok_or_else(brand_image_not_found)?;
        let file = self
            .ports
            .files()
            .find_file(file_id)
            .await?
            .ok_or_else(brand_image_not_found)?;
        let content = self.ports.storage().get_stream(&file.storage_key).await?;
        Ok(FileDownload { file, content })
    }

    pub async fn brand_icon(&self, size: u32) -> Result<Bytes, AppError> {
        if !ICON_SIZES.contains(&size) {
            return Err(brand_image_not_found());
        }
        let download = self.brand_image(BrandImage::Icon).await?;
        let bytes = read_all(download.content).await?;
        let decoded = image::ImageReader::new(Cursor::new(bytes))
            .with_guessed_format()
            .map_err(|error| AppError::Internal(format!("cannot read the icon: {error}")))?
            .decode()
            .map_err(|error| AppError::Internal(format!("cannot decode the icon: {error}")))?;
        let resized = decoded.resize_exact(size, size, image::imageops::FilterType::Lanczos3);
        let mut output = Cursor::new(Vec::new());
        resized
            .write_to(&mut output, image::ImageFormat::Png)
            .map_err(|error| AppError::Internal(format!("cannot encode the icon: {error}")))?;
        Ok(Bytes::from(output.into_inner()))
    }

    async fn brand_file(
        &self,
        image: BrandImage,
        file_id: &str,
        violations: &mut Vec<FieldViolation>,
    ) -> Result<Option<String>, AppError> {
        let field = image.field();
        let file = match Uuid::parse_str(file_id.trim()) {
            Ok(id) => self.ports.files().find_file(id).await?,
            Err(_) => None,
        };
        let file = match file {
            None => {
                violations.push(FieldViolation::new(field, "file was not found"));
                return Ok(None);
            }
            Some(file) if !LOGO_MIME_TYPES.contains(&file.mime_type.as_str()) => {
                violations.push(FieldViolation::new(
                    field,
                    "must be a PNG, JPEG, WebP or GIF image",
                ));
                return Ok(None);
            }
            Some(file) if file.size > MAX_LOGO_BYTES => {
                violations.push(FieldViolation::new(
                    field,
                    format!("must have at most {MAX_LOGO_BYTES} bytes"),
                ));
                return Ok(None);
            }
            Some(file) => file,
        };
        if image == BrandImage::Icon {
            let content = self.ports.storage().get_stream(&file.storage_key).await?;
            let bytes = read_all(content).await?;
            let dimensions = image::ImageReader::new(Cursor::new(bytes))
                .with_guessed_format()
                .ok()
                .and_then(|reader| reader.into_dimensions().ok());
            match dimensions {
                Some((width, height)) if width == height && width >= MIN_ICON_SIZE => {}
                _ => {
                    violations.push(FieldViolation::new(
                        field,
                        format!("must be a square image of at least {MIN_ICON_SIZE} pixels"),
                    ));
                    return Ok(None);
                }
            }
        }
        Ok(Some(file.id.to_string()))
    }
}

async fn read_all(
    mut content: crate::application::shared::ByteStream,
) -> Result<Vec<u8>, AppError> {
    let mut buffer = Vec::new();
    while let Some(chunk) = content.next().await {
        buffer.extend_from_slice(&chunk?);
        if buffer.len() as u64 > MAX_LOGO_BYTES {
            return Err(AppError::Internal(
                "brand image is larger than allowed".to_owned(),
            ));
        }
    }
    Ok(buffer)
}

fn brand_image_not_found() -> AppError {
    AppError::not_found_code(
        BRAND_IMAGE_NOT_FOUND,
        "the organization has no such brand image",
    )
}
