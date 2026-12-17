import type { ReactNode } from 'react'

export const TEACH_SLOT = 'ai.teach'
export const TEACH_SERVICE_SLOT = 'ai.teach.service'

export interface TeachSlotProps {
  recordType: string | null
  recordId: string | null
  about: string | null
  text: string
  label?: ReactNode
}

export interface TeachServiceSlotProps {
  recordType: string
  recordId: string
  gap: string
  open: boolean
  onOpenChange: (open: boolean) => void
}

declare module '@/kernel/modules/slots' {
  interface SlotPropsMap {
    'ai.teach': TeachSlotProps
    'ai.teach.service': TeachServiceSlotProps
  }
}
