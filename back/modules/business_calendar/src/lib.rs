mod config_references;
mod domain;
mod dto;
mod http;
mod section;
mod service;
mod store;

use std::sync::Arc;

use async_trait::async_trait;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, Manifest, Migration, Module};
use aphel_sdk::calendar::working_time::WorkingTime;
use aphel_sdk::calendar::{BusinessCalendars, CalendarSelector};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

pub(crate) const KEY: &str = "business_calendar";
const DESCRIPTION: &str =
    "Working hours and closed days of the organization and its teams, used to count business time";

pub struct BusinessCalendarModule;

struct Calendars;

#[async_trait]
impl BusinessCalendars for Calendars {
    async fn working_time(
        &self,
        ctx: &Ctx<'_>,
        selector: CalendarSelector,
    ) -> Result<WorkingTime, AppError> {
        service::working_time(ctx, selector).await
    }
}

impl Module for BusinessCalendarModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Business calendars", APHEL_VERSION)
            .description(DESCRIPTION)
            .owned_tables(&[
                "business_calendars",
                "business_calendar_closures",
                "business_calendar_teams",
            ])
            .migration(Migration::new(
                1,
                "create business calendars",
                include_str!("../migrations/0001_create_business_calendars.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contribute::<dyn BusinessCalendars>(Arc::new(Calendars));
        app.contribute::<dyn aphel_sdk::configuration::ConfigurationReferences>(Arc::new(
            config_references::References,
        ));
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(10, |pool, _registry| {
                Arc::new(section::CalendarsSection::new(pool.clone()))
            }),
        ));
        app.openapi_tag(http::TAG, DESCRIPTION)
            .routes(|_| http::router());
        Ok(())
    }
}
