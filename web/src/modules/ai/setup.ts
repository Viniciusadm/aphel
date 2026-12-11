export const AI_SETUP_SLOT = 'ai.setup.steps'
export const AI_INBOUND_SLOT = 'ai.settings.inbound'

export interface AiSetupSlotProps {
  approvalRecordTypes: string[]
}

declare module '@/kernel/modules/slots' {
  interface SlotPropsMap {
    'ai.setup.steps': AiSetupSlotProps
    'ai.settings.inbound': Record<string, never>
  }
}
