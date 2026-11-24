import { useCallback } from 'react'
import { useRecordTypeName } from '@/sdk/entities'

export function useRecordTypeLabel() {
  const typeName = useRecordTypeName()
  return useCallback((recordType: string) => typeName(recordType, { plural: true }), [typeName])
}
