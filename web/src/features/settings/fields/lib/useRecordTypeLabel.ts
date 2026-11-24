import { useRecordTypeName } from '@/sdk/entities'

export function useRecordTypeLabel(recordType: string): string {
  return useRecordTypeName()(recordType, { plural: true })
}
