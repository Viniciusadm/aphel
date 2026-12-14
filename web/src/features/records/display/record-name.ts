import { useMemo } from 'react'
import { useFieldSchema } from '../api'
import { fieldConfig } from '../fields'
import { getRecordResource, recordTitle } from '../resources'
import type { RecordItem } from '../types'

export function useTitleCodeField(recordType: string | undefined): string | undefined {
  const schema = useFieldSchema(recordType ?? '', Boolean(recordType))
  return useMemo(
    () => schema.data?.fields.find((field) => field.is_active && fieldConfig(field).title_code === true)?.key,
    [schema.data],
  )
}

export function recordCode(record: RecordItem | undefined, key: string | undefined): string | undefined {
  if (!record || !key) return undefined
  const value = record[key] ?? record.custom_fields?.[key]
  if (typeof value === 'number') return String(value)
  if (typeof value === 'string' && value.trim()) return value.trim()
  return undefined
}

export function recordNameText(title: string, code?: string | null): string {
  return code ? `${code} · ${title}` : title
}

export function useRecordName(recordType: string, record: RecordItem | undefined) {
  const codeKey = useTitleCodeField(recordType)
  const resource = getRecordResource(recordType)
  const title = record ? (resource ? recordTitle(resource, record) : record.id) : ''
  const code = recordCode(record, codeKey)
  return { title, code, text: recordNameText(title, code) }
}
