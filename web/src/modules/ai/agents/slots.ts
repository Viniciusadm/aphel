export const AGENT_APPROVALS_SLOT = 'ai.record.agentApprovals'
export const AGENT_ACTION_MOMENT = 'ai_agent_action'
export const AGENT_APPROVALS_ANCHOR = 'agent-approvals'

export interface AgentApprovalsSlotProps {
  recordType: string
  recordId: string
  moment: string
  title: string
}

declare module '@/kernel/modules/slots' {
  interface SlotPropsMap {
    'ai.record.agentApprovals': AgentApprovalsSlotProps
  }
}
