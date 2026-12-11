import { useApprovalInbox } from '@/sdk'

export const AGENT_ACTION_MOMENT = 'ai_agent_action'

export function useAgentActionsCount() {
  return useApprovalInbox({ box: 'pending_for_me', moment: AGENT_ACTION_MOMENT, page: 1 }).data?.meta.total
}
