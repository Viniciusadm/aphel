import { useCallback } from 'react'
import { useRecordTypeName } from '@/sdk/entities'
import { recordDetailHref } from '@/sdk'
export function useRecordTypeLabel() {
  const typeName = useRecordTypeName()
  return useCallback((recordType: string) => typeName(recordType, { plural: true }), [typeName])
}

export function followedRecordHref(recordType: string, recordId: string): string | undefined {
  return recordDetailHref(recordType, recordId)
}
