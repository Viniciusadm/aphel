import { CalendarClock, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router'
import { isApiError } from '@/api'
import { DateFieldInput, MultiSelectFieldInput } from '@/components/fields'
import { TimeZoneInput } from '@/components/fields/TimeZoneInput'
import { WeeklyHoursInput, type WeeklyHoursIssues } from '@/components/fields/WeeklyHoursInput'
import { notifyError, notifySuccess, PageLoader, UnsavedChangesGuard } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { ToggleField } from '@/components/ui/toggle-field'
import {
  browserTimeZone,
  isValidTimeZone,
  sortWeeklyHours,
  weeklyHoursSchema,
  type WeeklyHoursEntry,
} from '@/lib/working-hours'
import { fieldViolations, RequirePermission, SETTINGS_MANAGE, SettingsCard, useTeams, WIDE_FIELD } from '@/sdk'
import {
  businessCalendarsApi,
  useBusinessCalendars,
  useInvalidateBusinessCalendars,
  type BusinessCalendar,
  type BusinessCalendarClosure,
} from './api'
import { BUSINESS_CALENDARS_PATH } from './routes'

const NAME_MAX_LENGTH = 120
const FORM_ID = 'business-calendar-form'
const DEFAULT_WEEK: WeeklyHoursEntry[] = [1, 2, 3, 4, 5].map((weekday) => ({ weekday, start: '09:00', end: '18:00' }))

export function CalendarPage() {
  return (
    <RequirePermission permission={SETTINGS_MANAGE}>
      <CalendarLoader />
    </RequirePermission>
  )
}

function CalendarLoader() {
  const { t } = useTranslation('business_calendar')
  const { calendarId = '' } = useParams()
  const calendars = useBusinessCalendars()
  const back = { to: BUSINESS_CALENDARS_PATH, label: t('edit.back') }

  if (calendarId === 'new' && calendars.data)
    return <CalendarEditor key="new" calendar={null} first={calendars.data.length === 0} />
  if (calendars.isPending)
    return (
      <Page>
        <PageHeader title={t('list.title')} back={back} />
        <PageLoader />
      </Page>
    )
  if (calendars.isError)
    return (
      <Page>
        <PageHeader title={t('list.title')} back={back} />
        <ErrorState onRetry={() => void calendars.refetch()} />
      </Page>
    )
  const calendar = calendars.data.find((item) => item.id === calendarId)
  if (!calendar)
    return (
      <Page>
        <PageHeader title={t('list.title')} back={back} />
        <EmptyState icon={CalendarClock} title={t('edit.notFoundTitle')} description={t('edit.notFoundDescription')} />
      </Page>
    )
  return <CalendarEditor key={calendar.updated_at} calendar={calendar} first={false} />
}

interface Values {
  name: string
  timezone: string
  isDefault: boolean
  weeklyHours: WeeklyHoursEntry[]
  closures: BusinessCalendarClosure[]
  teamIds: string[]
}

function initialValues(calendar: BusinessCalendar | null, first: boolean): Values {
  return {
    name: calendar?.name ?? '',
    timezone: calendar?.timezone ?? browserTimeZone(),
    isDefault: calendar?.is_default ?? first,
    weeklyHours: calendar ? calendar.weekly_hours.map((interval) => ({ ...interval })) : DEFAULT_WEEK,
    closures: calendar ? calendar.closures.map((closure) => ({ ...closure })) : [],
    teamIds: calendar?.team_ids ?? [],
  }
}

function weeklyIssues(values: Values, server: Record<string, string>): WeeklyHoursIssues | undefined {
  const parsed = weeklyHoursSchema.safeParse(values.weeklyHours)
  if (parsed.success) return server.weekly_hours ? { root: server.weekly_hours } : undefined
  const items: { start?: string; end?: string }[] = []
  let root: string | undefined
  for (const issue of parsed.error.issues) {
    const [index, key] = issue.path
    if (typeof index !== 'number') {
      root ??= issue.message
      continue
    }
    items[index] = { ...items[index], [key === 'end' ? 'end' : 'start']: issue.message }
  }
  return { root, items }
}

function CalendarEditor({ calendar, first }: { calendar: BusinessCalendar | null; first: boolean }) {
  const { t } = useTranslation('business_calendar')
  const navigate = useNavigate()
  const invalidate = useInvalidateBusinessCalendars()
  const teams = useTeams()
  const initial = useMemo(() => initialValues(calendar, first), [calendar, first])
  const [values, setValues] = useState(initial)
  const [submitted, setSubmitted] = useState(false)
  const [saving, setSaving] = useState(false)
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({})
  const dirty = JSON.stringify(values) !== JSON.stringify(initial)
  const patch = (next: Partial<Values>) => setValues((current) => ({ ...current, ...next }))
  const teamOptions = (teams.data ?? []).map((team, position) => ({
    id: team.id,
    value: team.id,
    label: team.name,
    is_active: true,
    position,
  }))

  const hoursIssues = submitted || Object.keys(serverErrors).length > 0 ? weeklyIssues(values, serverErrors) : undefined
  const nameError = submitted && !values.name.trim() ? t('edit.required') : serverErrors.name
  const timezoneError =
    submitted && !isValidTimeZone(values.timezone.trim()) ? t('edit.invalidTimezone') : serverErrors.timezone
  const closureError = (index: number, key: 'date' | 'name') => {
    const closure = values.closures[index]
    if (submitted && key === 'date' && !closure.date) return t('edit.required')
    if (submitted && key === 'name' && !closure.name.trim()) return t('edit.required')
    if (
      submitted &&
      key === 'date' &&
      closure.date &&
      values.closures.findIndex((other) => other.date === closure.date) !== index
    )
      return t('edit.duplicateDate')
    return serverErrors[`closures.${index}.${key}`]
  }
  const changeClosure = (index: number, next: Partial<BusinessCalendarClosure>) =>
    patch({ closures: values.closures.map((closure, position) => (position === index ? { ...closure, ...next } : closure)) })

  const valid = () =>
    values.name.trim() &&
    isValidTimeZone(values.timezone.trim()) &&
    weeklyHoursSchema.safeParse(values.weeklyHours).success &&
    values.closures.every(
      (closure, index) =>
        closure.date && closure.name.trim() && values.closures.findIndex((other) => other.date === closure.date) === index,
    )

  const submit = async () => {
    setSubmitted(true)
    if (!valid()) return
    setSaving(true)
    setServerErrors({})
    const body = {
      name: values.name.trim(),
      timezone: values.timezone.trim(),
      weekly_hours: sortWeeklyHours(values.weeklyHours),
      closures: values.closures.map((closure) => ({ ...closure, name: closure.name.trim() })),
      team_ids: values.teamIds,
      ...(calendar?.is_default ? {} : { is_default: values.isDefault }),
    }
    try {
      if (calendar) {
        await businessCalendarsApi.update(calendar.id, body, calendar.updated_at)
        await invalidate()
        notifySuccess(t('toasts.updated'))
      } else {
        await businessCalendarsApi.create(body)
        await invalidate()
        notifySuccess(t('toasts.created'))
        void navigate(BUSINESS_CALENDARS_PATH)
      }
    } catch (error) {
      if (isApiError(error) && error.code === 'business_calendar_name_taken') {
        setServerErrors({ name: t('edit.nameTaken') })
      } else if (isApiError(error) && error.status === 409) {
        notifyError(error, { title: t('toasts.conflict') })
      } else {
        const violations = fieldViolations(isApiError(error) ? error.details : null)
        const mapped: Record<string, string> = {}
        for (const violation of violations) mapped[violation.field] ??= violation.message
        setServerErrors(mapped)
        if (violations.length === 0) notifyError(error)
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <Page>
      <UnsavedChangesGuard when={dirty && !saving} />
      <PageHeader
        title={calendar ? calendar.name : t('edit.newTitle')}
        description={t('edit.description')}
        back={{ to: BUSINESS_CALENDARS_PATH, label: t('edit.back') }}
        actions={
          <Button type="submit" form={FORM_ID} disabled={saving || (Boolean(calendar) && !dirty)}>
            {t('edit.save')}
          </Button>
        }
      />
      <form
        id={FORM_ID}
        className="grid gap-6"
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          void submit()
        }}
      >
        <SettingsCard title={t('edit.calendarTitle')} description={t('edit.calendarDescription')} disabled={saving}>
          <Field label={t('edit.name')} error={nameError}>
            {(control) => (
              <Input
                {...control}
                value={values.name}
                maxLength={NAME_MAX_LENGTH}
                placeholder={t('edit.namePlaceholder')}
                onChange={(event) => patch({ name: event.target.value })}
              />
            )}
          </Field>
          <Field label={t('edit.timezone')} description={t('edit.timezoneHint')} error={timezoneError}>
            {(control) => (
              <TimeZoneInput {...control} value={values.timezone} onChange={(event) => patch({ timezone: event.target.value })} />
            )}
          </Field>
          <ToggleField
            type="switch"
            label={t('edit.default')}
            description={calendar?.is_default ? t('edit.defaultLocked') : t('edit.defaultHint')}
            checked={values.isDefault}
            disabled={calendar?.is_default || first}
            onCheckedChange={(isDefault) => patch({ isDefault })}
          />
        </SettingsCard>

        <SettingsCard title={t('edit.hoursTitle')} description={t('edit.hoursDescription')} disabled={saving}>
          <div className={WIDE_FIELD}>
            <WeeklyHoursInput
              label={t('edit.hours')}
              value={values.weeklyHours}
              onChange={(weeklyHours) => patch({ weeklyHours })}
              issues={hoursIssues}
            />
          </div>
        </SettingsCard>

        <SettingsCard title={t('edit.closuresTitle')} description={t('edit.closuresDescription')} disabled={saving}>
          <div className={`${WIDE_FIELD} grid gap-3`}>
            {values.closures.length === 0 && <p className="text-sm text-muted-foreground">{t('edit.noClosures')}</p>}
            {values.closures.map((closure, index) => (
              <div key={index} className="grid items-start gap-3 rounded-lg border p-3 sm:grid-cols-[11rem_1fr_auto_auto]">
                <Field label={t('edit.closureDate')} error={closureError(index, 'date')}>
                  {(control) => (
                    <DateFieldInput
                      {...control}
                      value={closure.date}
                      onChange={(date) => changeClosure(index, { date: date ?? '' })}
                    />
                  )}
                </Field>
                <Field label={t('edit.closureName')} error={closureError(index, 'name')}>
                  {(control) => (
                    <Input
                      {...control}
                      value={closure.name}
                      maxLength={NAME_MAX_LENGTH}
                      placeholder={t('edit.closureNamePlaceholder')}
                      onChange={(event) => changeClosure(index, { name: event.target.value })}
                    />
                  )}
                </Field>
                <ToggleField
                  type="checkbox"
                  className="sm:pt-7"
                  label={t('edit.closureYearly')}
                  checked={closure.yearly ?? false}
                  onCheckedChange={(yearly) => changeClosure(index, { yearly })}
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="sm:mt-6"
                  aria-label={t('edit.removeClosure', { name: closure.name || closure.date })}
                  onClick={() => patch({ closures: values.closures.filter((_, position) => position !== index) })}
                >
                  <Trash2 aria-hidden="true" />
                </Button>
              </div>
            ))}
            <div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => patch({ closures: [...values.closures, { date: '', name: '', yearly: false }] })}
              >
                <Plus aria-hidden="true" />
                {t('edit.addClosure')}
              </Button>
            </div>
          </div>
        </SettingsCard>

        <SettingsCard title={t('edit.teamsTitle')} description={t('edit.teamsDescription')} disabled={saving}>
          <Field label={t('edit.teams')} error={serverErrors.team_ids} className={WIDE_FIELD}>
            {(control) => (
              <MultiSelectFieldInput
                id={control.id}
                options={teamOptions}
                value={values.teamIds}
                onChange={(teamIds) => patch({ teamIds: teamIds ?? [] })}
              />
            )}
          </Field>
        </SettingsCard>
      </form>
    </Page>
  )
}
