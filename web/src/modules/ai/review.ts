import type { ComponentType } from 'react'

export const AI_REVIEW_PATH = '/ai-review'

export interface AiReviewTab {
  key: string
  order: number
  label: { ns: string; key: string }
  permission?: string
  actionable: boolean
  Content: ComponentType
  useCount: () => number | undefined
}

export const NO_REVIEW_TABS: AiReviewTab[] = []

declare module '@/kernel/modules/filters' {
  interface FilterMap {
    'ai.review.tabs': { value: AiReviewTab[]; context: Record<string, never> }
  }
}

export interface ReviewDecisionSlotProps {
  recordType: string
  recordId: string
  fieldKey: string
}

declare module '@/kernel/modules/slots' {
  interface SlotPropsMap {
    'ai.review.decision': ReviewDecisionSlotProps
  }
}
