import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import type { RecordItem } from './types'

export interface ManagedRecordPolicy {
  owner: string
  owner_name: string
  record_type: string
  when_field?: string | null
  create: 'anyone' | 'owner'
  delete: 'anyone' | 'owner'
  archive: 'anyone' | 'owner'
  fields: string[]
}

export interface RecordManagement {
  ownerName: string
  create: boolean
  delete: boolean
  archive: boolean
  allFields: boolean
  lockedFields: string[]
}

const MANAGED_RECORDS_KEY = ['wasm-runtime', 'managed-records'] as const
const ALL_FIELDS = '*'

export function useManagedRecordPolicies(): ManagedRecordPolicy[] {
  const query = useQuery({
    queryKey: MANAGED_RECORDS_KEY,
    queryFn: () => api.get<ManagedRecordPolicy[]>('/v1/wasm-runtime/managed-records'),
    staleTime: 5 * 60 * 1000,
    retry: false,
  })
  return query.data ?? []
}

function filled(value: unknown): boolean {
  if (value === null || value === undefined) return false
  if (typeof value === 'string') return value.trim() !== ''
  if (Array.isArray(value)) return value.length > 0
  return true
}

function fieldValue(record: RecordItem, field: string): unknown {
  return record.custom_fields?.[field] ?? record[field]
}

function applies(policy: ManagedRecordPolicy, record?: RecordItem): boolean {
  if (!policy.when_field) return true
  return record ? filled(fieldValue(record, policy.when_field)) : false
}

export function recordManagement(
  policies: ManagedRecordPolicy[],
  recordType: string,
  record?: RecordItem,
): RecordManagement | null {
  const matching = policies.filter((policy) => policy.record_type === recordType && applies(policy, record))
  if (matching.length === 0) return null
  const lockedFields = new Set<string>()
  for (const policy of matching) {
    for (const field of policy.fields) lockedFields.add(field)
    if (policy.when_field) lockedFields.add(policy.when_field)
  }
  return {
    ownerName: matching[0].owner_name,
    create: matching.some((policy) => !policy.when_field && policy.create === 'owner'),
    delete: matching.some((policy) => policy.delete === 'owner'),
    archive: matching.some((policy) => policy.archive === 'owner'),
    allFields: lockedFields.has(ALL_FIELDS),
    lockedFields: [...lockedFields].filter((field) => field !== ALL_FIELDS),
  }
}

export function useRecordManagement(recordType: string, record?: RecordItem): RecordManagement | null {
  return recordManagement(useManagedRecordPolicies(), recordType, record)
}

export function useCreateReserved(recordType: string): boolean {
  return useRecordManagement(recordType)?.create ?? false
}
