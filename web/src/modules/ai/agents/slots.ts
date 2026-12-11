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

export const AGENT_APPROVER_SLOT = 'ai.agent.approver'

export interface AgentApproverSave {
  current: (() => Promise<void>) | null
}

export interface AgentApproverSlotProps {
  recordType: string
  moment: string
  required: boolean
  saveRef: AgentApproverSave
}

declare module '@/kernel/modules/slots' {
  interface SlotPropsMap {
    'ai.agent.approver': AgentApproverSlotProps
  }
}

export interface AgentContextSlotProps {
  recordType: string
}

declare module '@/kernel/modules/slots' {
  interface SlotPropsMap {
    'ai.agent.context': AgentContextSlotProps
  }
}

export interface RecordTeachSlotProps {
  recordType: string
  recordId: string
  serviceMissing: boolean
  doubtfulFields: string[]
  gap: string | null
}

declare module '@/kernel/modules/slots' {
  interface SlotPropsMap {
    'ai.record.teach': RecordTeachSlotProps
  }
}
