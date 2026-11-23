import { usePipelines, DEAL_RECORD_TYPE } from '@/sdk'
import { NativeSelect } from '@/components/ui/native-select'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSession } from '@/app/session/session-context'
import { notifyError, notifySuccess, PageLoader, UnsavedChangesGuard } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { ErrorState } from '@/components/ui/error-state'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { useQuoteMutations, useQuoteSettings } from './api'
import type { QuoteSettings } from './types'
import { PageHeader } from '@/components/ui/page-header'
import { Page } from '@/components/ui/page'
import { Field } from '@/components/ui/field'
import { SettingsCard, WIDE_FIELD } from '@/sdk/settings'

const NO_MOVE = '__none__'

export function QuoteSettingsPage() {
  const { t } = useTranslation('quotes')
  const query = useQuoteSettings()
  if (query.isPending || query.isError) {
    return (
      <Page>
        <PageHeader title={t('settings.title')} description={t('settings.description')} />
        {query.isPending ? <PageLoader /> : <ErrorState onRetry={() => void query.refetch()} />}
      </Page>
    )
  }
  return <SettingsForm key={query.data.updated_at ?? 'default'} settings={query.data} />
}

function SettingsForm({ settings }: { settings: QuoteSettings }) {
  const { t } = useTranslation('quotes')
  const { hasPermission } = useSession()
  const canEdit = hasPermission('settings.manage')
  const workflow = usePipelines(DEAL_RECORD_TYPE)
  const mutations = useQuoteMutations()
  const [days, setDays] = useState(settings.default_valid_days?.toString() ?? '')
  const [terms, setTerms] = useState(settings.default_terms ?? '')
  const [stages, setStages] = useState<Record<string, string>>(settings.accept_stages)
  const [dirty, setDirty] = useState(false)

  const save = async () => {
    const parsed = days.trim() === '' ? null : Number.parseInt(days, 10)
    try {
      await mutations.updateSettings.mutateAsync({
        request: {
          default_valid_days: Number.isNaN(parsed) ? null : parsed,
          default_terms: terms.trim() || null,
          accept_stages: stages,
        },
        version: settings.updated_at,
      })
      setDirty(false)
      notifySuccess(t('settings.saved'))
    } catch (error) {
      notifyError(error)
    }
  }

  return (
    <Page>
      <PageHeader
        title={t('settings.title')}
        description={t('settings.description')}
        actions={
          canEdit && (
            <Button onClick={() => void save()} disabled={!dirty || mutations.updateSettings.isPending}>
              {t('settings.save')}
            </Button>
          )
        }
      />
      <div className="grid gap-6">
      <UnsavedChangesGuard when={dirty} />
      <SettingsCard title={t('settings.sections.defaults')} description={t('settings.sections.defaultsHint')} disabled={!canEdit}>
        <Field label={t('settings.validDays')} description={t('settings.validDaysHint')}>
          {(control) => (
            <Input
              placeholder={t('placeholders.days')}
              {...control}
              className="w-32"
              inputMode="numeric"
              maxLength={4}
              value={days}
              onChange={(event) => {
                setDays(String(Math.min(3650, Number(event.target.value.replace(/\D/g, '')) || 0) || ''))
                setDirty(true)
              }}
            />
          )}
        </Field>
        <Field label={t('settings.terms')} className={WIDE_FIELD}>
          {(control) => (
            <Textarea
              placeholder={t('placeholders.terms')}
              {...control}
              rows={4}
              value={terms}
              onChange={(event) => {
                setTerms(event.target.value)
                setDirty(true)
              }}
            />
          )}
        </Field>
      </SettingsCard>
      <SettingsCard title={t('settings.acceptStages')} description={t('settings.acceptStagesHint')} disabled={!canEdit}>
        {(workflow.data ?? []).map((pipeline) => (
          <Field key={pipeline.id} label={pipeline.name}>
            {(control) => (
              <NativeSelect
                id={control.id}
                value={stages[pipeline.id] ?? NO_MOVE}
                onValueChange={(value) => {
                  setStages((current) => {
                    const next = { ...current }
                    if (value === NO_MOVE) delete next[pipeline.id]
                    else next[pipeline.id] = value
                    return next
                  })
                  setDirty(true)
                }}
              >
                <option value={NO_MOVE}>{t('settings.noMove')}</option>
                {pipeline.stages
                  .filter((stage) => stage.kind === 'open')
                  .map((stage) => (
                    <option key={stage.id} value={stage.id}>
                      {stage.name}
                    </option>
                  ))}
              </NativeSelect>
            )}
          </Field>
        ))}
      </SettingsCard>
    </div>
    </Page>
  )
}
