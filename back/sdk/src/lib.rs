pub mod administration;
pub mod formulas;
pub mod leads;
pub mod merges;
pub mod notes;
pub mod platform;
pub mod reference_cleanup;
pub mod sso;
pub mod trash;
pub use aphel_contract::{
    Catalog as ContractCatalog, Contract, ContractDescriptor, EventKey, ExtensionPoint, HookKey,
    HookKind, KeyEntry, KeyKind, OperationKey, ReferenceKind, action, contract, event,
    extension_point, filter, operation, reference, veto,
};
pub use aphel_kernel::Ctx;
pub use aphel_kernel::errors::{AppError, CodedKind, FieldViolation};
pub use aphel_kernel::state::{Runtime, runtime};

pub mod module {
    pub use aphel_kernel::modules::builder::APHEL_VERSION;
    pub use aphel_kernel::modules::{
        AppBuilder, AutomationBinding, BoxFuture, CommandResult, Effect, Exposure, Hook, HookCtx,
        HookRef, Manifest, Migration, Module, ModuleCommand, OperationEntry, OperationFuture,
        OperationSpec, PluginOperation, ReferenceCheck, SettingField, SettingKind, TargetSelector,
        WorkerEnv, WorkerParts, connect_with_modules, module_secret_key, module_settings,
        operation_input, operation_output,
    };
    pub use aphel_kernel::modules::{PublicAppPath, public_app_paths, site_enabled};
}

pub mod access {
    pub use aphel_kernel::domain::access::{
        AccessScope, Permission, PermissionDefinition, RecordScopeFilter,
    };
    pub fn require_organization_record_scope(
        scope: &AccessScope,
        permission: &Permission,
    ) -> Result<(), crate::AppError> {
        use aphel_kernel::application::access::Authorizer;
        match scope.record_filter(permission)? {
            RecordScopeFilter::Organization => Ok(()),
            _ => Err(aphel_kernel::records::permission_denied()),
        }
    }
}

pub mod shared {
    pub use aphel_kernel::application::shared::{
        Actor, DomainEvent, EventCausation, EventOrigin, JobContext, JobHandler, RecordRef,
        RecordType,
    };
}

pub mod catalog {
    pub use aphel_kernel::modules::unified_catalog::{
        CatalogContributor, CatalogDocument, HookEntry,
    };
}

pub mod automation {
    pub use aphel_contract_automation::application::actions::{ADD_TAG, REMOVE_TAG};
}

pub mod points {
    pub use aphel_kernel::application::files::GeneratedFileKind;
    pub use aphel_kernel::application::system::{FailureEntry, FailureSource};
    pub use aphel_kernel::domain::UserId;
    pub use aphel_kernel::modules::{
        FileReferenceSource, HealthSource, ModuleSettingsTester, RecordTeamAccess,
        ReferenceProvider, SettingsTestOutcome, SetupHint, lookup_exists,
    };
}

pub mod fields {
    pub use aphel_kernel::application::fields::{
        DeletePolicy, EntityDeclaration, EntityDefinition, EntityIndex, EntityStorage,
        EntityTraits, ExtensionColumn, FieldDef, FieldSpec, FieldTypeDefinition, FieldValidator,
        LocalizedLabels, RecordTypeRegistry, ReferenceTarget, SoftReference, SystemField,
        managed_table,
    };
    pub use aphel_kernel::application::query::FilterOperator;
    pub use aphel_kernel::domain::fields::{
        FieldConfig, FieldDefinition, FieldKey, FieldType, FieldValue, FieldValueError, RawValue,
        ValueColumn, validate_native_value,
    };
}

mod record_includes;

mod record_access;
mod record_creation;

pub mod records {
    pub use crate::record_access::{RecordAccess, accessible_record};
    pub use crate::record_creation::{RecordCreationGuard, creation_reserved_by};
    pub use crate::record_includes::{RecordIncludeSource, RecordIncludes, record_includes};
    pub use aphel_kernel::records::{
        ChangedRecord, EntityWriteBehavior, GenericRecordHandler, PendingCommit, RecordCtx,
        RecordDeleting, RecordTypeHandler, RecordValidating, RemovedRecord, StoredTextField,
        TextAssignment, TextComparison, archive_entity, backdate_dataset_history,
        cleanup_dataset_files, copy_custom_columns, existing_entity_ids, existing_tables,
        inspect_entity, lock_entity_version, mark_entity_deleted, matching_entity_text_ids,
        move_core_references, optional_record, purge_entity, query_ports, retire_custom,
        update_entity_text,
    };
    pub use aphel_kernel::records::{
        VisibleRecordLabel, visible_record_ids, visible_record_label, visible_record_labels,
    };
    pub fn enabled(
        ctx: &aphel_kernel::Ctx<'_>,
        record_type: &aphel_kernel::application::shared::RecordType,
    ) -> bool {
        ctx.app()
            .record_contributions()
            .iter()
            .find(|contribution| contribution.registers.as_ref() == Some(record_type))
            .is_none_or(|contribution| ctx.app().is_enabled(contribution.module))
    }
}

pub mod party;

pub mod workflow;

pub mod calendar;

pub mod messaging;

pub mod assignment;

pub mod money;

pub mod documents;

pub mod line_items;

pub mod deals;

pub mod dashboard;

pub mod timeline;

pub mod privacy;

pub mod provisioning;

pub mod favorites;

pub mod followers;

pub mod imports;

mod file_store;
mod generated_files;
pub mod files {
    pub use crate::file_store::{
        delete_objects, discard, find, public_url, put_bytes, read_all, register, release,
    };
    pub use crate::generated_files::*;
    pub use aphel_kernel::application::files::NewFile;
    pub use aphel_kernel::infrastructure::storage::references::delete_unreferenced_files;
}

pub mod ai;
pub mod ai_agents;
pub mod ai_fields;
pub mod ai_knowledge;
pub mod approvals;
pub mod dependencies;
pub mod email;
pub mod pricing;
pub mod publication;
pub mod service_catalog;
pub mod sla;
pub mod tickets;

pub mod tokens;

pub mod notifications;

pub mod configuration;

pub mod certificates;
pub mod connectors;
pub mod customer_portal;

pub mod exports;

pub mod search;
pub mod text;
pub mod transcription;

pub use aphel_contract_tagging as tagging;

pub mod views;

pub mod telephony;

pub mod objects;

pub mod conditions;

pub mod tasks;
pub mod reminders {
    pub use aphel_contract_reminders::*;
}

pub mod record_context;

pub mod sequences;

pub mod organizations;
pub mod people;
pub use aphel_contract_booking as booking;

pub mod catalog_items;

pub mod segments;
