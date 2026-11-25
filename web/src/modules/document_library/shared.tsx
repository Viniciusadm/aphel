import { Badge, type BadgeTone } from '@/components/ui/badge'
import { Field } from '@/components/ui/field'
import { FieldError } from '@/components/ui/field-error'
import { Input } from '@/components/ui/input'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { DOCUMENT_LIBRARY_KEY, type DocumentMetadata } from './api'

const STATUS_TONE: Record<string, BadgeTone> = { valid: 'success', expired: 'destructive', replaced: 'neutral' }

export function StatusBadge({ status }: { status: string }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  return <Badge tone={STATUS_TONE[status] ?? 'neutral'}>{t(`status.${status}`, { defaultValue: status })}</Badge>
}

export function MetadataFields({
  value,
  onChange,
  errors,
}: {
  value: DocumentMetadata
  onChange: (value: DocumentMetadata) => void
  errors?: Record<string, string>
}) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const set = (patch: Partial<DocumentMetadata>) => onChange({ ...value, ...patch })
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <Field label={t('metadata.issued')}>
        {(control) => <Input {...control} type="date" value={value.issued_on ?? ''} onChange={(event) => set({ issued_on: event.target.value || null })} />}
      </Field>
      <Field label={t('metadata.expires')}>
        {(control) => <Input {...control} type="date" value={value.expires_on ?? ''} onChange={(event) => set({ expires_on: event.target.value || null })} />}
      </Field>
      <Field label={t('metadata.period')} description={t('metadata.periodHelp')}>
        {(control) => (
          <Input
            {...control}
            type="month"
            value={value.period ? value.period.slice(0, 7) : ''}
            onChange={(event) => set({ period: event.target.value ? `${event.target.value}-01` : null })}
          />
        )}
      </Field>
      <Field label={t('metadata.identifier')} description={t('metadata.identifierHelp')}>
        {(control) => <Input {...control} maxLength={64} value={value.identifier ?? ''} onChange={(event) => set({ identifier: event.target.value || null })} />}
      </Field>
      {errors?.metadata && <FieldError className="sm:col-span-2">{errors.metadata}</FieldError>}
    </div>
  )
}
