import type { RecordResource } from '../resources'
import type { RecordItem } from '../types'

export function recordContextId(resource: RecordResource, record: RecordItem): string | undefined {
  const key = resource.contextField
  if (!key) return undefined
  const value = record[key] ?? record.custom_fields?.[key]
  return typeof value === 'string' && value ? value : undefined
}
