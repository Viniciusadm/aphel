use std::collections::HashMap;

use aphel_sdk::calendar::working_time::{WeeklyHoursEntry, entries, from_entries};
use chrono::NaiveDate;
use chrono_tz::Tz;
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use sqlx::{MySql, MySqlPool, QueryBuilder, Row};
use uuid::Uuid;

use crate::domain::{BusinessCalendar, Closure};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper;

const COLUMNS: &str = "id, name, timezone, weekly_hours, is_default, created_at, updated_at";
const MAX_TEAM_DEPTH: i64 = 32;

#[derive(Clone)]
pub(crate) struct CalendarStore {
    pool: MySqlPool,
}

fn calendar_from(row: &MySqlRow) -> Result<BusinessCalendar, AppError> {
    let timezone: String = row.try_get("timezone")?;
    let Json(weekly): Json<Vec<WeeklyHoursEntry>> = row.try_get("weekly_hours")?;
    Ok(BusinessCalendar {
        id: mapper::parse_uuid(&row.try_get::<String, _>("id")?, "business_calendars.id")?,
        name: row.try_get("name")?,
        timezone: timezone
            .parse::<Tz>()
            .map_err(|_| mapper::invalid_column("business_calendars.timezone", &timezone))?,
        weekly: from_entries(&weekly),
        closures: Vec::new(),
        team_ids: Vec::new(),
        is_default: row.try_get("is_default")?,
        created_at: mapper::instant(row, "created_at")?,
        updated_at: mapper::instant(row, "updated_at")?,
    })
}

impl CalendarStore {
    pub(crate) fn of(ctx: &Ctx<'_>) -> Self {
        Self {
            pool: ctx.pool().clone(),
        }
    }

    pub(crate) fn new(pool: MySqlPool) -> Self {
        Self { pool }
    }

    pub(crate) async fn names(&self) -> Result<Vec<(Uuid, String)>, AppError> {
        sqlx::query("SELECT id, name FROM business_calendars ORDER BY created_at, id")
            .fetch_all(&self.pool)
            .await?
            .iter()
            .map(|row| {
                Ok((
                    mapper::parse_uuid(&row.try_get::<String, _>("id")?, "business_calendars.id")?,
                    row.try_get("name")?,
                ))
            })
            .collect()
    }

    pub(crate) async fn list(&self) -> Result<Vec<BusinessCalendar>, AppError> {
        let rows = sqlx::query(sqlx::AssertSqlSafe(format!(
            "SELECT {COLUMNS} FROM business_calendars ORDER BY is_default DESC, name, id"
        )))
        .fetch_all(&self.pool)
        .await?;
        let mut calendars = rows
            .iter()
            .map(calendar_from)
            .collect::<Result<Vec<_>, _>>()?;
        self.attach(&mut calendars).await?;
        Ok(calendars)
    }

    pub(crate) async fn find(&self, id: Uuid) -> Result<Option<BusinessCalendar>, AppError> {
        let Some(row) = sqlx::query(sqlx::AssertSqlSafe(format!(
            "SELECT {COLUMNS} FROM business_calendars WHERE id = ?"
        )))
        .bind(id.to_string())
        .fetch_optional(&self.pool)
        .await?
        else {
            return Ok(None);
        };
        let mut calendars = vec![calendar_from(&row)?];
        self.attach(&mut calendars).await?;
        Ok(calendars.pop())
    }

    pub(crate) async fn find_default(&self) -> Result<Option<BusinessCalendar>, AppError> {
        let id: Option<String> =
            sqlx::query_scalar("SELECT id FROM business_calendars WHERE is_default = TRUE LIMIT 1")
                .fetch_optional(&self.pool)
                .await?;
        match id {
            Some(id) => {
                self.find(mapper::parse_uuid(&id, "business_calendars.id")?)
                    .await
            }
            None => Ok(None),
        }
    }

    pub(crate) async fn for_team(&self, team_id: Uuid) -> Result<Option<Uuid>, AppError> {
        let id: Option<String> = sqlx::query_scalar(
            "WITH RECURSIVE chain (id, parent_team_id, depth) AS ( \
               SELECT id, parent_team_id, 0 FROM teams WHERE id = ? \
               UNION ALL \
               SELECT t.id, t.parent_team_id, c.depth + 1 FROM teams t JOIN chain c ON t.id = c.parent_team_id WHERE c.depth < ? \
             ) SELECT bt.calendar_id FROM chain c \
               JOIN business_calendar_teams bt ON bt.team_id = c.id \
             ORDER BY c.depth LIMIT 1",
        )
        .bind(team_id.to_string())
        .bind(MAX_TEAM_DEPTH)
        .fetch_optional(&self.pool)
        .await?;
        id.map(|id| mapper::parse_uuid(&id, "business_calendar_teams.calendar_id"))
            .transpose()
    }

    pub(crate) async fn existing_teams(&self, ids: &[Uuid]) -> Result<Vec<Uuid>, AppError> {
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        let mut builder = QueryBuilder::<MySql>::new("SELECT id FROM teams WHERE id");
        mapper::push_ids(&mut builder, ids);
        builder
            .build_query_scalar::<String>()
            .fetch_all(&self.pool)
            .await?
            .iter()
            .map(|id| mapper::parse_uuid(id, "teams.id"))
            .collect()
    }

    pub(crate) async fn name_taken(
        &self,
        name: &str,
        except: Option<Uuid>,
    ) -> Result<bool, AppError> {
        let id: Option<String> =
            sqlx::query_scalar("SELECT id FROM business_calendars WHERE name = ? LIMIT 1")
                .bind(name)
                .fetch_optional(&self.pool)
                .await?;
        Ok(id.is_some_and(|id| except.is_none_or(|except| except.to_string() != id)))
    }

    pub(crate) async fn count(&self) -> Result<usize, AppError> {
        let count: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM business_calendars")
            .fetch_one(&self.pool)
            .await?;
        Ok(usize::try_from(count).unwrap_or(usize::MAX))
    }

    async fn attach(&self, calendars: &mut [BusinessCalendar]) -> Result<(), AppError> {
        if calendars.is_empty() {
            return Ok(());
        }
        let ids: Vec<Uuid> = calendars.iter().map(|calendar| calendar.id).collect();
        let mut closures: HashMap<String, Vec<Closure>> = HashMap::new();
        let mut builder = QueryBuilder::<MySql>::new(
            "SELECT calendar_id, closed_on, name, yearly FROM business_calendar_closures WHERE calendar_id",
        );
        mapper::push_ids(&mut builder, &ids);
        builder.push(" ORDER BY closed_on");
        for row in builder.build().fetch_all(&self.pool).await? {
            closures
                .entry(row.try_get("calendar_id")?)
                .or_default()
                .push(Closure {
                    date: row.try_get::<NaiveDate, _>("closed_on")?,
                    name: row.try_get("name")?,
                    yearly: row.try_get("yearly")?,
                });
        }
        let mut teams: HashMap<String, Vec<Uuid>> = HashMap::new();
        let mut builder = QueryBuilder::<MySql>::new(
            "SELECT calendar_id, team_id FROM business_calendar_teams WHERE calendar_id",
        );
        mapper::push_ids(&mut builder, &ids);
        builder.push(" ORDER BY team_id");
        for row in builder.build().fetch_all(&self.pool).await? {
            let team: String = row.try_get("team_id")?;
            teams
                .entry(row.try_get("calendar_id")?)
                .or_default()
                .push(mapper::parse_uuid(
                    &team,
                    "business_calendar_teams.team_id",
                )?);
        }
        for calendar in calendars {
            let key = calendar.id.to_string();
            calendar.closures = closures.remove(&key).unwrap_or_default();
            calendar.team_ids = teams.remove(&key).unwrap_or_default();
        }
        Ok(())
    }

    pub(crate) async fn save(
        &self,
        tx: &mut Tx,
        calendar: &BusinessCalendar,
    ) -> Result<(), AppError> {
        sqlx::query(
            "INSERT INTO business_calendars (id, name, timezone, weekly_hours, is_default, created_at, updated_at) \
             VALUES (?, ?, ?, ?, ?, ?, ?) \
             ON DUPLICATE KEY UPDATE name = VALUES(name), timezone = VALUES(timezone), \
               weekly_hours = VALUES(weekly_hours), is_default = VALUES(is_default), updated_at = VALUES(updated_at)",
        )
        .bind(calendar.id.to_string())
        .bind(&calendar.name)
        .bind(calendar.timezone.name())
        .bind(Json(entries(&calendar.weekly)))
        .bind(calendar.is_default)
        .bind(mapper::naive(calendar.created_at))
        .bind(mapper::naive(calendar.updated_at))
        .execute(&mut **tx)
        .await?;
        if calendar.is_default {
            sqlx::query("UPDATE business_calendars SET is_default = FALSE WHERE id <> ? AND is_default = TRUE")
                .bind(calendar.id.to_string())
                .execute(&mut **tx)
                .await?;
        }
        sqlx::query("DELETE FROM business_calendar_closures WHERE calendar_id = ?")
            .bind(calendar.id.to_string())
            .execute(&mut **tx)
            .await?;
        if !calendar.closures.is_empty() {
            let mut builder = QueryBuilder::<MySql>::new(
                "INSERT INTO business_calendar_closures (calendar_id, closed_on, name, yearly) ",
            );
            builder.push_values(&calendar.closures, |mut row, closure| {
                row.push_bind(calendar.id.to_string())
                    .push_bind(closure.date)
                    .push_bind(&closure.name)
                    .push_bind(closure.yearly);
            });
            builder.build().execute(&mut **tx).await?;
        }
        sqlx::query("DELETE FROM business_calendar_teams WHERE calendar_id = ?")
            .bind(calendar.id.to_string())
            .execute(&mut **tx)
            .await?;
        if !calendar.team_ids.is_empty() {
            let mut builder = QueryBuilder::<MySql>::new(
                "INSERT INTO business_calendar_teams (team_id, calendar_id) ",
            );
            builder.push_values(&calendar.team_ids, |mut row, team_id| {
                row.push_bind(team_id.to_string())
                    .push_bind(calendar.id.to_string());
            });
            builder.push(" ON DUPLICATE KEY UPDATE calendar_id = VALUES(calendar_id)");
            builder.build().execute(&mut **tx).await?;
        }
        Ok(())
    }

    pub(crate) async fn delete(&self, tx: &mut Tx, id: Uuid) -> Result<(), AppError> {
        sqlx::query("DELETE FROM business_calendars WHERE id = ?")
            .bind(id.to_string())
            .execute(&mut **tx)
            .await?;
        Ok(())
    }
}
