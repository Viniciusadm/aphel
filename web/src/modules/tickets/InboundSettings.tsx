import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { notifySuccess } from '@/components/feedback'
import { RecordFieldInput } from '@/components/fields/RecordFieldInput'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { NumberMaskInput } from '@/components/ui/number-mask-input'
import { SetupStep } from '@/components/ui/setup-step'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { ToggleField } from '@/components/ui/toggle-field'
import { modulesApi, modulesKeys } from '@/kernel/modules/api'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { useIsModuleActive } from '@/kernel/modules/registry'
import { Slot } from '@/kernel/modules/Slot'
import { SettingsCard, WIDE_FIELD } from '@/sdk'
import { TRIAGE_PATH } from './triage-api'
import { COMPANY_RECORD_TYPE, TICKET_RECORD_TYPE } from './resource'

const MODULE = 'tickets'
const MAX_REOPEN_DAYS = 90

interface InboundValues {
  create_from_messages: boolean
  triage_messages: boolean
  automatic_senders: string
  own_company_id: string | null
  office_addresses: string
  reopen_days: string
  create_from_calls: boolean
  assignment_rule_id: string | null
}

const inboundKeys = [...modulesKeys.all, 'detail', MODULE] as const

function useTicketsModule() {
  return useQuery({ queryKey: inboundKeys, queryFn: () => modulesApi.get(MODULE) })
}

function valuesOf(settings: Record<string, unknown>): InboundValues {
  return {
    create_from_messages: settings.create_from_messages !== false,
    triage_messages: settings.triage_messages !== false,
    automatic_senders: typeof settings.automatic_senders === 'string' ? settings.automatic_senders : '',
    own_company_id: typeof settings.own_company_id === 'string' && settings.own_company_id ? settings.own_company_id : null,
    office_addresses: typeof settings.office_addresses === 'string' ? settings.office_addresses : '',
    reopen_days: settings.reopen_days == null ? '7' : String(settings.reopen_days),
    create_from_calls: settings.create_from_calls !== false,
    assignment_rule_id: typeof settings.assignment_rule_id === 'string' && settings.assignment_rule_id ? settings.assignment_rule_id : null,
  }
}

export function InboundSettings() {
  const module = useTicketsModule()
  if (module.isPending) return <Skeleton className="h-64 w-full" />
  if (module.isError) return <ErrorState onRetry={() => void module.refetch()} />
  return <InboundForm key={JSON.stringify(module.data.settings)} initial={valuesOf(module.data.settings as Record<string, unknown>)} />
}

function InboundForm({ initial }: { initial: InboundValues }) {
  const t = useModuleTranslation(MODULE)
  const queryClient = useQueryClient()
  const telephony = useIsModuleActive('telephony')
  const assignment = useIsModuleActive('assignment')
  const [values, setValues] = useState(initial)
  const [error, setError] = useState<string | null>(null)
  const set = <K extends keyof InboundValues>(key: K, value: InboundValues[K]) => setValues((current) => ({ ...current, [key]: value }))
  const save = useMutation({
    mutationFn: () => {
      const days = Number(values.reopen_days)
      if (!Number.isInteger(days) || days < 0 || days > MAX_REOPEN_DAYS) throw new Error(t('inbound.errors.reopenDays'))
      return modulesApi.updateSettings(MODULE, {
        create_from_messages: values.create_from_messages,
        triage_messages: values.triage_messages,
        automatic_senders: values.automatic_senders.trim() || null,
        own_company_id: values.own_company_id,
        office_addresses: values.office_addresses.trim() || null,
        reopen_days: days,
        create_from_calls: values.create_from_calls,
        assignment_rule_id: values.assignment_rule_id,
      })
    },
    onSuccess: () => {
      notifySuccess(t('inbound.saved'))
      void queryClient.invalidateQueries({ queryKey: modulesKeys.all })
    },
    onError: (failure) => setError(failure instanceof Error && failure.message ? failure.message : t('inbound.errors.generic')),
  })

  return (
    <form
      className="grid gap-4"
      noValidate
      onSubmit={(event) => {
        event.preventDefault()
        setError(null)
        save.mutate()
      }}
    >
      {error && <Alert className="text-destructive">{error}</Alert>}
      <SettingsCard title={t('inbound.messages.title')} description={t('inbound.messages.description')} disabled={save.isPending}>
        <ToggleField
          type="switch"
          className={WIDE_FIELD}
          label={t('inbound.messages.create')}
          description={t('inbound.messages.createHelp')}
          checked={values.create_from_messages}
          onCheckedChange={(checked) => set('create_from_messages', checked)}
        />
        <Field label={t('inbound.messages.reopenDays')} description={t('inbound.messages.reopenDaysHelp')}>
          {(control) => (
            <NumberMaskInput
              {...control}
              kind="integer"
              maxLength={2}
              value={values.reopen_days}
              onValueChange={(value) => set('reopen_days', value)}
            />
          )}
        </Field>
        {telephony && (
          <ToggleField
            type="switch"
            className={WIDE_FIELD}
            label={t('inbound.messages.calls')}
            description={t('inbound.messages.callsHelp')}
            checked={values.create_from_calls}
            onCheckedChange={(checked) => set('create_from_calls', checked)}
          />
        )}
      </SettingsCard>
      {assignment && (
        <SettingsCard title={t('inbound.distribution.title')} description={t('inbound.distribution.description')} disabled={save.isPending}>
          <div className={`${WIDE_FIELD} grid gap-2`}>
            <Slot
              name="assignment.ruleSelect"
              props={{
                recordType: TICKET_RECORD_TYPE,
                value: values.assignment_rule_id,
                onChange: (ruleId) => set('assignment_rule_id', ruleId),
                disabled: save.isPending,
              }}
            />
            <p className="text-sm text-muted-foreground">
              {t('inbound.distribution.rules')}{' '}
              <Link to="/settings/assignment" className="text-primary underline-offset-4 hover:underline">
                {t('inbound.distribution.open')}
              </Link>
            </p>
          </div>
        </SettingsCard>
      )}
      <SettingsCard title={t('inbound.triage.title')} description={t('inbound.triage.description')} disabled={save.isPending}>
        <ToggleField
          type="switch"
          className={WIDE_FIELD}
          label={t('inbound.triage.enabled')}
          description={t('inbound.triage.enabledHelp')}
          checked={values.triage_messages}
          onCheckedChange={(checked) => set('triage_messages', checked)}
        />
        <Field className={WIDE_FIELD} label={t('inbound.triage.automatic')} description={t('inbound.triage.automaticHelp')}>
          {(control) => (
            <Textarea
              {...control}
              rows={4}
              disabled={!values.triage_messages}
              value={values.automatic_senders}
              onChange={(event) => set('automatic_senders', event.target.value)}
            />
          )}
        </Field>
        <Field className={WIDE_FIELD} label={t('inbound.triage.ownCompany')} description={t('inbound.triage.ownCompanyHelp')}>
          <RecordFieldInput
            targetRecordType={COMPANY_RECORD_TYPE}
            value={values.own_company_id}
            onChange={(value) => set('own_company_id', value)}
          />
        </Field>
        <Field className={WIDE_FIELD} label={t('inbound.triage.officeAddresses')} description={t('inbound.triage.officeAddressesHelp')}>
          {(control) => (
            <Textarea
              {...control}
              rows={4}
              value={values.office_addresses}
              onChange={(event) => set('office_addresses', event.target.value)}
            />
          )}
        </Field>
        <p className={`${WIDE_FIELD} text-sm text-muted-foreground`}>
          {t('inbound.triage.senders')}{' '}
          <Link to={TRIAGE_PATH} className="text-primary underline-offset-4 hover:underline">
            {t('inbound.triage.open')}
          </Link>
        </p>
      </SettingsCard>
      <div className="flex justify-end">
        <Button type="submit" disabled={save.isPending} aria-busy={save.isPending}>
          {save.isPending ? t('inbound.saving') : t('inbound.save')}
        </Button>
      </div>
    </form>
  )
}

export function InboundStep() {
  const t = useModuleTranslation(MODULE)
  const module = useTicketsModule()
  if (module.isPending) return <SetupStep state="loading" title={t('inbound.step.title')} />
  if (module.isError) return null
  const values = valuesOf(module.data.settings as Record<string, unknown>)
  const state = values.create_from_messages ? 'done' : 'todo'
  const detail = !values.create_from_messages
    ? t('inbound.step.off')
    : values.triage_messages
      ? t('inbound.step.triage')
      : t('inbound.step.noTriage')
  return (
    <SetupStep
      state={state}
      title={t('inbound.step.title')}
      detail={detail}
      action={
        <Button asChild size="sm" variant="outline">
          <Link to="?tab=inbound">{t(state === 'done' ? 'inbound.step.review' : 'inbound.step.configure')}</Link>
        </Button>
      }
    />
  )
}
