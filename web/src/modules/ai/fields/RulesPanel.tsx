import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, RotateCcw, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { ToggleField } from '@/components/ui/toggle-field'
import { notifyError, notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { AI_FIELDS_KEY, aiFieldsApi, aiFieldsKeys, type AiRule } from './api'

interface Draft {
  recordType: string
  fieldKey: string
  kind: string
  instructions: string
  threshold: string
  enabled: boolean
}

function RuleDialog({ rule, onClose }: { rule: AiRule | null; onClose: () => void }) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const queryClient = useQueryClient()
  const choices = useQuery({ queryKey: aiFieldsKeys.choices(), queryFn: aiFieldsApi.choices })
  const [draft, setDraft] = useState<Draft>(() => ({
    recordType: rule?.record_type ?? '',
    fieldKey: rule?.field_key ?? '',
    kind: rule?.kind ?? '',
    instructions: rule?.instructions ?? '',
    threshold: String(rule?.threshold ?? 75),
    enabled: rule?.enabled ?? true,
  }))
  const [error, setError] = useState<string | null>(null)
  const types = choices.data ?? []
  const recordType = draft.recordType || types[0]?.record_type || ''
  const fields = types.find((type) => type.record_type === recordType)?.fields ?? []
  const field = fields.find((item) => item.key === draft.fieldKey)
  const kind = draft.kind && field?.kinds.includes(draft.kind) ? draft.kind : (field?.kinds[0] ?? '')
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((current) => ({ ...current, [key]: value }))
  const save = useMutation({
    mutationFn: () =>
      aiFieldsApi.saveRule({
        record_type: recordType,
        field_key: draft.fieldKey,
        kind,
        instructions: draft.instructions.trim() || null,
        threshold: Number.parseInt(draft.threshold, 10),
        enabled: draft.enabled,
      }),
    onSuccess: (rules) => {
      queryClient.setQueryData(aiFieldsKeys.rules(), rules)
      notifySuccess(t('rules.saved'))
      onClose()
    },
    onError: () => setError(t('rules.errors.generic')),
  })
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="lg">
        <DialogForm
          noValidate
          title={t('rules.editTitle')}
          description={t('rules.formDescription')}
          cancelLabel={t('rules.cancel')}
          submitLabel={save.isPending ? t('rules.saving') : t('rules.save')}
          onCancel={onClose}
          pending={save.isPending}
          onSubmit={() => {
            setError(null)
            const threshold = Number.parseInt(draft.threshold, 10)
            if (!draft.fieldKey || !kind) return setError(t('rules.errors.field'))
            if (!Number.isFinite(threshold) || threshold < 0 || threshold > 100) return setError(t('rules.errors.threshold'))
            save.mutate()
          }}
        >
          {error && <Alert className="text-destructive">{error}</Alert>}
          {choices.isPending ? (
            <Skeleton className="h-20 w-full" />
          ) : (
            <div className="grid gap-3 sm:grid-cols-3">
              <Field label={t('rules.recordType')}>
                {(control) => (
                  <NativeSelect
                    {...control}
                    value={recordType}
                    disabled={Boolean(rule)}
                    onValueChange={(value) => setDraft((current) => ({ ...current, recordType: value, fieldKey: '', kind: '' }))}
                  >
                    {types.map((type) => (
                      <option key={type.record_type} value={type.record_type}>
                        {type.label}
                      </option>
                    ))}
                  </NativeSelect>
                )}
              </Field>
              <Field label={t('rules.field')} required>
                {(control) => (
                  <NativeSelect {...control} value={draft.fieldKey} disabled={Boolean(rule)} onValueChange={(value) => set('fieldKey', value)}>
                    <option value="">—</option>
                    {fields.map((item) => (
                      <option key={item.key} value={item.key}>
                        {item.label}
                      </option>
                    ))}
                  </NativeSelect>
                )}
              </Field>
              <Field label={t('rules.kind')}>
                {(control) => (
                  <NativeSelect {...control} value={kind} onValueChange={(value) => set('kind', value)}>
                    {(field?.kinds ?? []).map((item) => (
                      <option key={item} value={item}>
                        {t(`kinds.${item}`, { defaultValue: item })}
                      </option>
                    ))}
                  </NativeSelect>
                )}
              </Field>
            </div>
          )}
          <Field label={t('rules.instructions')}>
            {(control) => (
              <Textarea {...control} rows={4} maxLength={2000} value={draft.instructions} onChange={(event) => set('instructions', event.target.value)} />
            )}
          </Field>
          <Field label={t('rules.thresholdLabel')} description={t('rules.thresholdHelp')}>
            {(control) => (
              <Input {...control} className="w-28" inputMode="numeric" value={draft.threshold} onChange={(event) => set('threshold', event.target.value.replace(/\D/g, '').slice(0, 3))} />
            )}
          </Field>
          <ToggleField type="switch" label={t('rules.enabled')} checked={draft.enabled} onCheckedChange={(checked) => set('enabled', checked)} />
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}

export function RulesPanel() {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const queryClient = useQueryClient()
  const rules = useQuery({ queryKey: aiFieldsKeys.rules(), queryFn: aiFieldsApi.rules })
  const [editing, setEditing] = useState<{ rule: AiRule | null } | null>(null)
  const reset = useMutation({
    mutationFn: (rule: AiRule) => aiFieldsApi.resetRule(rule.record_type, rule.field_key),
    onSuccess: () => {
      notifySuccess(t('rules.resetDone'))
      void queryClient.invalidateQueries({ queryKey: aiFieldsKeys.rules() })
    },
    onError: (error) => notifyError(error),
  })
  const newButton = (
    <Button size="sm" onClick={() => setEditing({ rule: null })}>
      <Plus aria-hidden="true" />
      {t('rules.new')}
    </Button>
  )
  return (
    <section className="grid gap-3" aria-label={t('rules.title')}>
      <div className="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('rules.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('rules.description')}</p>
        </div>
        {newButton}
      </div>
      {rules.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : rules.isError ? (
        <ErrorState onRetry={() => void rules.refetch()} />
      ) : rules.data.length === 0 ? (
        <EmptyState icon={Sparkles} title={t('rules.emptyTitle')} description={t('rules.emptyDescription')} action={newButton} />
      ) : (
        <ul className="grid gap-2">
          {rules.data.map((rule) => (
            <li key={`${rule.record_type}:${rule.field_key}`} className="flex flex-wrap items-center gap-3 rounded-md border bg-card px-3 py-2">
              <button type="button" className="grid min-w-0 flex-1 gap-0.5 text-left" onClick={() => setEditing({ rule })}>
                <span className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-medium">{rule.field_label}</span>
                  <Badge variant="outline">{rule.record_label}</Badge>
                  <Badge variant="secondary">{t(`kinds.${rule.kind}`, { defaultValue: rule.kind })}</Badge>
                  {!rule.enabled && <Badge variant="secondary">{t('rules.off')}</Badge>}
                  <span className="text-xs text-muted-foreground">{rule.customized ? t('rules.custom') : t('rules.default')}</span>
                </span>
                <span className="text-xs text-muted-foreground">{t('rules.threshold', { value: rule.threshold })}</span>
              </button>
              {rule.customized && (
                <Button size="sm" variant="ghost" disabled={reset.isPending} onClick={() => reset.mutate(rule)}>
                  <RotateCcw aria-hidden="true" />
                  {rule.has_default ? t('rules.reset') : t('rules.remove')}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {editing && <RuleDialog rule={editing.rule} onClose={() => setEditing(null)} />}
    </section>
  )
}
