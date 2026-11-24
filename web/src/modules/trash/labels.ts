import { useCallback } from 'react'
import { useRecordTypeName } from '@/sdk/entities'

export function useTrashTypeLabel() {
  const typeName = useRecordTypeName()
  return useCallback((recordType: string, plural = false): string => typeName(recordType, { plural }), [typeName])
}
