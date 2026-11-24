import type { ComponentType } from 'react'
import type { RecordTabRenderProps } from '@/kernel/modules/define'

export const RECORD_ASSISTANT_OVERRIDE = 'records.ai_assistant'

export interface RecordAssistantProps extends RecordTabRenderProps {
  fallback: ComponentType<RecordTabRenderProps>
}
