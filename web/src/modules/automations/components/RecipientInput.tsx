import { useTranslation } from 'react-i18next'
import { useSession } from '@/app/session/session-context'
import { Input } from '@/components/ui/input'
import { activeFields, type FieldDefinition, type FieldSchema, NativeSelect, useFieldSchema, useOrganizationUsers } from '@/sdk'
import type { JsonObject } from '../types'

type RecipientType = 'record' | 'field' | 'user' | 'phone'

const RECIPIENT_FIELD_TYPES = new Set(['user', 'phone', 'record'])

function specOf(value: unknown): JsonObject {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? (value as JsonObject) : {}
}

function recipientFields(schema: FieldSchema | undefined): FieldDefinition[] {
  return schema ? activeFields(schema).filter((field) => RECIPIENT_FIELD_TYPES.has(field.field_type)) : []
}

function targetOf(field: FieldDefinition | undefined): string {
  if (field?.field_type !== 'record') return ''
  return (field.config as { target_record_type?: string | null } | undefined)?.target_record_type ?? ''
}

export interface RecipientInputProps {
  id?: string
  value: unknown
  onChange: (value: JsonObject) => void
  schema: FieldSchema | undefined
  invalid?: boolean
}

export function RecipientInput({ id, value, onChange, schema, invalid }: RecipientInputProps) {
  const { t } = useTranslation('automations')
  const { me } = useSession()
  const users = useOrganizationUsers()
  const spec = specOf(value)
  const type = (typeof spec.type === 'string' ? spec.type : '') as RecipientType | ''
  const fields = recipientFields(schema)
  const path = typeof spec.field === 'string' ? spec.field : ''
  const [first = '', second = ''] = path.split('.')
  const target = targetOf(fields.find((field) => field.key === first))
  const related = useFieldSchema(target, Boolean(target))
  const relatedFields = target ? recipientFields(related.data) : []

  const changeType = (next: RecipientType) => {
    if (next === 'record') onChange({ type: next })
    else if (next === 'user') onChange({ type: next, user_id: me.user.id })
    else if (next === 'field') onChange({ type: next, field: fields[0]?.key ?? '' })
    else onChange({ type: next, phone: '' })
  }

  return (
    <div className="flex min-w-0 flex-wrap gap-2">
      <NativeSelect
        id={id}
        value={type}
        onChange={(event) => changeType(event.target.value as RecipientType)}
        aria-invalid={invalid ? true : undefined}
        aria-label={t('recipient.type')}
        className="min-w-40 flex-1"
      >
        <option value="" disabled>
          {t('form.choose')}
        </option>
        {fields.length > 0 && <option value="field">{t('recipient.field')}</option>}
        <option value="record">{t('recipient.record')}</option>
        <option value="user">{t('recipient.user')}</option>
        <option value="phone">{t('recipient.phone')}</option>
      </NativeSelect>
      {type === 'phone' && (
        <Input
          type="tel"
          value={typeof spec.phone === 'string' ? spec.phone : ''}
          onChange={(event) => onChange({ type, phone: event.target.value })}
          placeholder={t('recipient.phonePlaceholder')}
          aria-label={t('recipient.phone')}
          aria-invalid={invalid ? true : undefined}
          className="min-w-40 flex-1"
        />
      )}
      {type === 'user' && (
        <NativeSelect
          value={typeof spec.user_id === 'string' ? spec.user_id : ''}
          onChange={(event) => onChange({ type, user_id: event.target.value })}
          aria-label={t('recipient.user')}
          className="min-w-40 flex-1"
        >
          <option value="" disabled>
            {t('userSpec.pickUser')}
          </option>
          {(users.data ?? []).map((user) => (
            <option key={user.id} value={user.id}>
              {user.id === me.user.id ? t('userSpec.me', { name: user.display_name }) : user.display_name}
            </option>
          ))}
        </NativeSelect>
      )}
      {type === 'field' && (
        <NativeSelect
          value={first}
          onChange={(event) => onChange({ type, field: event.target.value })}
          aria-label={t('recipient.field')}
          className="min-w-40 flex-1"
        >
          {fields.map((field) => (
            <option key={field.key} value={field.key}>
              {field.label}
            </option>
          ))}
        </NativeSelect>
      )}
      {type === 'field' && target && (
        <NativeSelect
          value={second}
          onChange={(event) => onChange({ type, field: event.target.value ? `${first}.${event.target.value}` : first })}
          aria-label={t('recipient.related')}
          className="min-w-40 flex-1"
        >
          <option value="">{t('recipient.ownPhone')}</option>
          {relatedFields.map((field) => (
            <option key={field.key} value={field.key}>
              {field.label}
            </option>
          ))}
        </NativeSelect>
      )}
    </div>
  )
}
