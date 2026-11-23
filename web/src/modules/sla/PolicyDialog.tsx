import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { api, isApiError } from '@/api'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { ToggleField } from '@/components/ui/toggle-field'
import { RecordFieldInput } from '@/components/fields/RecordFieldInput'
import { notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { useIsModuleActive } from '@/kernel/modules/registry'
import {
  FieldValueDisplay,
  useFieldSchema,
  useOrganizationTeams,
  usePipelines,
  useStagedRecordTypes,
  type FieldDefinition,
} from '@/sdk'
import { METRICS, slaApi, slaKeys, type Metric, type SlaPolicy } from './api'

const RULE_TYPES = new Set(['select', 'team', 'record', 'user'])

interface TargetDraft {
  enabled: boolean
  hours: string
  minutes: string
  warning: string
  critical: string
}

interface Draft {
  name: string
  recordType: string
  rules: Record<string, string[]>
  calendarId: string
  paused: string[]
  targets: Record<Metric, TargetDraft>
  position: string
  active: boolean
}

function targetDraft(policy: SlaPolicy | null, metric: Metric): TargetDraft {
  const target = policy?.targets.find((item) => item.metric === metric)
  return {
    enabled: Boolean(target) || (!policy && metric === 'resolution'),
    hours: String(Math.floor((target?.minutes ?? 480) / 60)),
    minutes: String((target?.minutes ?? 480) % 60),
    warning: String(target?.warning_percent ?? 70),
    critical: String(target?.critical_percent ?? 90),
  }
}

function draftFrom(policy: SlaPolicy | null, recordType: string): Draft {
  return {
    name: policy?.name ?? '',
    recordType: policy?.record_type ?? recordType,
    rules: policy?.match_rules ?? {},
    calendarId: policy?.calendar_id ?? '',
    paused: policy?.paused_stage_ids ?? [],
    targets: { first_response: targetDraft(policy, 'first_response'), resolution: targetDraft(policy, 'resolution') },
    position: String(policy?.position ?? 0),
    active: policy?.is_active ?? true,
  }
}

function number(value: string): number {
  const parsed = Number.parseInt(value, 10)
  return Number.isFinite(parsed) ? parsed : 0
}

function RuleValues({ field, values, onChange }: { field: FieldDefinition; values: string[]; onChange: (values: string[]) => void }) {
  const teams = useOrganizationTeams()
  const toggle = (value: string, checked: boolean) =>
    onChange(checked ? [...values.filter((item) => item !== value), value] : values.filter((item) => item !== value))
  const choices =
    field.field_type === 'select'
      ? field.options.filter((option) => option.is_active).map((option) => ({ value: option.value, label: option.label }))
      : field.field_type === 'team'
        ? (teams.data ?? []).map((team) => ({ value: team.id, label: team.name }))
        : null
  if (choices) {
    return (
      <div className="flex flex-wrap gap-x-4 gap-y-1">
        {choices.map((choice) => (
          <label key={choice.value} className="flex items-center gap-2 text-sm">
            <Checkbox checked={values.includes(choice.value)} onCheckedChange={(checked) => toggle(choice.value, checked === true)} />
            {choice.label}
          </label>
        ))}
      </div>
    )
  }
  return (
    <div className="grid gap-1.5">
      <ul className="flex flex-wrap gap-1.5">
        {values.map((value) => (
          <li key={value} className="flex items-center gap-1 rounded-md border px-2 py-0.5 text-sm">
            <FieldValueDisplay field={field} value={value} />
            <button type="button" className="text-muted-foreground" onClick={() => toggle(value, false)}>
              <X className="size-3.5" aria-hidden="true" />
            </button>
          </li>
        ))}
      </ul>
      {field.field_type === 'record' && (
        <RecordFieldInput
          targetRecordType={(field.config as { target_record_type?: string }).target_record_type}
          value={null}
          onChange={(value) => value && toggle(value, true)}
        />
      )}
    </div>
  )
}

export function PolicyDialog({ policy, onClose }: { policy: SlaPolicy | null; onClose: () => void }) {
  const t = useModuleTranslation('sla')
  const queryClient = useQueryClient()
  const staged = useStagedRecordTypes()
  const [draft, setDraft] = useState<Draft>(() => draftFrom(policy, staged.data[0]?.recordType ?? ''))
  const [error, setError] = useState<string | null>(null)
  const recordType = draft.recordType || staged.data[0]?.recordType || ''
  const schema = useFieldSchema(recordType, recordType !== '')
  const pipelines = usePipelines(recordType)
  const calendarsActive = useIsModuleActive('business_calendar')
  const calendars = useQuery({
    queryKey: ['business-calendars', 'sla-picker'],
    queryFn: () => api.get<{ id: string; name: string }[]>('/v1/business-calendars'),
    enabled: calendarsActive,
  })
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((current) => ({ ...current, [key]: value }))
  const setTarget = (metric: Metric, patch: Partial<TargetDraft>) =>
    set('targets', { ...draft.targets, [metric]: { ...draft.targets[metric], ...patch } })
  const ruleFields = useMemo(
    () => (schema.data?.fields ?? []).filter((field) => field.is_active && RULE_TYPES.has(field.field_type)),
    [schema.data],
  )
  const openStages = (pipelines.data ?? []).flatMap((pipeline) =>
    pipeline.stages
      .filter((stage) => stage.kind === 'open' && stage.is_active)
      .map((stage) => ({ ...stage, pipeline: pipeline.name, many: (pipelines.data ?? []).length > 1 })),
  )
  const unusedFields = ruleFields.filter((field) => !(field.key in draft.rules))

  const save = useMutation({
    mutationFn: () => {
      const body = {
        name: draft.name.trim(),
        record_type: recordType,
        match_rules: Object.fromEntries(Object.entries(draft.rules).filter(([, values]) => values.length > 0)),
        calendar_id: draft.calendarId || null,
        paused_stage_ids: draft.paused,
        targets: METRICS.filter((metric) => draft.targets[metric].enabled).map((metric) => ({
          metric,
          minutes: number(draft.targets[metric].hours) * 60 + number(draft.targets[metric].minutes),
          warning_percent: number(draft.targets[metric].warning),
          critical_percent: number(draft.targets[metric].critical),
        })),
        position: number(draft.position),
        is_active: draft.active,
      }
      return policy ? slaApi.update(policy.id, body, policy.updated_at) : slaApi.create(body)
    },
    onSuccess: () => {
      notifySuccess(t('policies.saved'))
      void queryClient.invalidateQueries({ queryKey: slaKeys.all })
      onClose()
    },
    onError: (failure) => {
      if (isApiError(failure) && failure.code === 'sla_policy_name_taken') setError(t('policies.errors.nameTaken'))
      else if (isApiError(failure) && failure.code === 'version_conflict') setError(t('policies.errors.conflict'))
      else if (isApiError(failure) && failure.code === 'validation_error') setError(failure.message)
      else setError(t('policies.errors.generic'))
    },
  })

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="xl">
        <DialogForm
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            setError(null)
            if (!draft.name.trim()) return setError(t('policies.errors.name'))
            if (!METRICS.some((metric) => draft.targets[metric].enabled)) return setError(t('policies.errors.target'))
            save.mutate()
          }}
          title={t(policy ? 'policies.editTitle' : 'policies.createTitle')}
          description={t('policies.formDescription')}
          cancelLabel={t('policies.cancel')}
          submitLabel={save.isPending ? t('policies.saving') : t('policies.save')}
          onCancel={onClose}
          pending={save.isPending}
          submitDisabled={save.isPending}
        >
          {error && <Alert className="text-destructive">{error}</Alert>}
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('policies.name')} required>
              {(control) => <Input {...control} autoFocus maxLength={140} value={draft.name} onChange={(event) => set('name', event.target.value)} />}
            </Field>
            <Field label={t('policies.recordType')}>
              {(control) => (
                <NativeSelect
                  {...control}
                  value={recordType}
                  disabled={Boolean(policy)}
                  onValueChange={(value) => setDraft((current) => ({ ...current, recordType: value, rules: {}, paused: [] }))}
                >
                  {staged.data.map((type) => (
                    <option key={type.recordType} value={type.recordType}>
                      {type.label}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            {calendarsActive && (
              <Field label={t('policies.calendar')} description={t('policies.calendarHelp')}>
                {(control) => (
                  <NativeSelect {...control} value={draft.calendarId} onValueChange={(value) => set('calendarId', value)}>
                    <option value="">{t('policies.calendarDefault')}</option>
                    {(calendars.data ?? []).map((calendar) => (
                      <option key={calendar.id} value={calendar.id}>
                        {calendar.name}
                      </option>
                    ))}
                  </NativeSelect>
                )}
              </Field>
            )}
            <Field label={t('policies.position')} description={t('policies.positionHelp')}>
              {(control) => (
                <Input {...control} inputMode="numeric" value={draft.position} onChange={(event) => set('position', event.target.value.replace(/[^\d-]/g, ''))} />
              )}
            </Field>
          </div>
          <ToggleField type="switch" label={t('policies.active')} checked={draft.active} onCheckedChange={(checked) => set('active', checked)} />

          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">{t('policies.targets')}</legend>
            {METRICS.map((metric) => {
              const target = draft.targets[metric]
              return (
                <div key={metric} className="grid gap-2 rounded-md border p-3">
                  <ToggleField
                    label={t(`metrics.${metric}`)}
                    description={t(`metricHelp.${metric}`)}
                    checked={target.enabled}
                    onCheckedChange={(checked) => setTarget(metric, { enabled: checked })}
                  />
                  {target.enabled && (
                    <div className="grid gap-2 sm:grid-cols-4">
                      {(['hours', 'minutes', 'warning', 'critical'] as const).map((key) => (
                        <Field key={key} label={t(`policies.${key}`)}>
                          {(control) => (
                            <Input
                              {...control}
                              inputMode="numeric"
                              value={target[key]}
                              onChange={(event) => setTarget(metric, { [key]: event.target.value.replace(/\D/g, '') })}
                            />
                          )}
                        </Field>
                      ))}
                    </div>
                  )}
                </div>
              )
            })}
          </fieldset>

          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">{t('policies.rules')}</legend>
            <p className="text-xs text-muted-foreground">{t('policies.rulesHelp')}</p>
            {Object.keys(draft.rules).map((key) => {
              const field = ruleFields.find((item) => item.key === key)
              if (!field) return null
              return (
                <div key={key} className="grid gap-2 rounded-md border p-3">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-medium">{field.label}</span>
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      aria-label={t('policies.removeRule')}
                      onClick={() => set('rules', Object.fromEntries(Object.entries(draft.rules).filter(([name]) => name !== key)))}
                    >
                      <X aria-hidden="true" />
                    </Button>
                  </div>
                  <RuleValues field={field} values={draft.rules[key]} onChange={(values) => set('rules', { ...draft.rules, [key]: values })} />
                </div>
              )
            })}
            {unusedFields.length > 0 && (
              <NativeSelect
                value=""
                className="w-full sm:w-72"
                aria-label={t('policies.addRule')}
                onValueChange={(key) => key && set('rules', { ...draft.rules, [key]: [] })}
              >
                <option value="">{t('policies.addRule')}</option>
                {unusedFields.map((field) => (
                  <option key={field.key} value={field.key}>
                    {field.label}
                  </option>
                ))}
              </NativeSelect>
            )}
          </fieldset>

          {openStages.length > 0 && (
            <fieldset className="grid gap-2">
              <legend className="mb-1 text-sm font-medium">{t('policies.paused')}</legend>
              <p className="text-xs text-muted-foreground">{t('policies.pausedHelp')}</p>
              <div className="flex flex-wrap gap-x-4 gap-y-1">
                {openStages.map((stage) => (
                  <label key={stage.id} className="flex items-center gap-2 text-sm">
                    <Checkbox
                      checked={draft.paused.includes(stage.id)}
                      onCheckedChange={(checked) =>
                        set(
                          'paused',
                          checked === true ? [...draft.paused, stage.id] : draft.paused.filter((id) => id !== stage.id),
                        )
                      }
                    />
                    {stage.many ? `${stage.pipeline} · ${stage.name}` : stage.name}
                  </label>
                ))}
              </div>
            </fieldset>
          )}
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
