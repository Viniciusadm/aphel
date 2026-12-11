import { useSession } from '@/app/session/session-context'
import type { RecordTabVisibilityProps } from '@/kernel/modules/define'
import { USE_PERMISSION, useAiStatus } from './api'
import { useRecordDecisions } from './fields/api'

export function useRecordAiVisible({ recordType, recordId }: RecordTabVisibilityProps): boolean {
  const { hasPermission } = useSession()
  const configured = useAiStatus().data?.configured ?? false
  const decisions = useRecordDecisions(recordType, recordId)
  return (configured && hasPermission(USE_PERMISSION)) || (decisions.data?.length ?? 0) > 0
}
