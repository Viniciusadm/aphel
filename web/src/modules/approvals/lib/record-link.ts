import { customObjectKey, customRecordPath, getRecordResource, isCustomRecordType } from '@/sdk'

export function recordPath(recordType: string, recordId: string): string | null {
  if (isCustomRecordType(recordType)) return customRecordPath(customObjectKey(recordType), recordId)
  return getRecordResource(recordType)?.detailPath?.(recordId) ?? null
}
