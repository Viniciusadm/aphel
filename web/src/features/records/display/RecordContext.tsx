import { Building2 } from 'lucide-react'
import { useFieldSchema } from '../api'
import { fieldConfig } from '../fields'
import type { RecordResource } from '../resources'
import { recordContextId } from './record-context'
import type { RecordItem } from '../types'
import { RecordValue } from './FieldValueDisplay'

export function RecordContext({ resource, record }: { resource: RecordResource; record: RecordItem }) {
  const schema = useFieldSchema(resource.recordType, Boolean(resource.contextField))
  const id = recordContextId(resource, record)
  const field = schema.data?.fields.find((candidate) => candidate.key === resource.contextField)
  const target = field ? fieldConfig(field).target_record_type : undefined
  if (!id || !target || field?.access === 'hidden') return null
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
      <Building2 className="size-3.5 shrink-0" aria-label={field?.label} />
      <RecordValue recordType={target} recordId={id} />
    </span>
  )
}
