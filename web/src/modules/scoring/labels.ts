import { useRecordTypeName } from '@/sdk/entities'
import { useCustomObjects } from '@/sdk'
import { SCORING_CORE_RECORD_TYPES } from './types'

type CoreRecordType = (typeof SCORING_CORE_RECORD_TYPES)[number]

export function isCoreScoringType(recordType: string): recordType is CoreRecordType {
  return (SCORING_CORE_RECORD_TYPES as readonly string[]).includes(recordType)
}

export function useScoringRecordTypeLabel() {
  const typeName = useRecordTypeName()
  return (recordType: string): string => typeName(recordType, { plural: true })
}

export function useScoringRecordTypes(current?: string): string[] {
  const objects = useCustomObjects()
  const types: string[] = [...SCORING_CORE_RECORD_TYPES]
  for (const object of objects.data ?? []) types.push(object.record_type)
  if (current && !types.includes(current)) types.push(current)
  return types
}
