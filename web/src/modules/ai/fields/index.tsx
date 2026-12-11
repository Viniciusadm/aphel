import { ClipboardCheck } from 'lucide-react'
import { Navigate } from 'react-router'
import type { ModuleApp } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { AI_KEY } from '../api'
import { AiReviewNavBadge } from '../ReviewHub'
import { REVIEW_PATH, REVIEW_PERMISSION, usePendingExamplesCount, useSuggestions } from './api'

const Suggestions = lazyComponent(async () => (await import('./ReviewTabs')).Suggestions)
const Examples = lazyComponent(async () => (await import('./ReviewTabs')).Examples)

export function registerFields(app: ModuleApp, settingsPath: string) {
  app.routes([
    {
      path: REVIEW_PATH.slice(1),
      lazy: async () => {
        const { AiReviewPage } = await import('../ReviewHub')
        return { element: <AiReviewPage /> }
      },
    },
    { path: 'integrations/ai-fields', element: <Navigate to={`${settingsPath}?tab=classification`} replace /> },
  ])
  app.filter('ai.review.tabs', (tabs) => [
    ...tabs,
    {
      key: 'uncertain',
      order: 30,
      label: { ns: AI_KEY, key: 'review.tabs.uncertain' },
      actionable: true,
      Content: Suggestions,
      useCount: () => useSuggestions().data?.length,
    },
    {
      key: 'corrections',
      order: 40,
      label: { ns: AI_KEY, key: 'review.tabs.corrections' },
      permission: REVIEW_PERMISSION,
      actionable: false,
      Content: Examples,
      useCount: () => usePendingExamplesCount().data,
    },
  ])
  app.nav({ section: 'work', to: REVIEW_PATH, label: 'reviewNav', icon: ClipboardCheck, order: 120, badge: AiReviewNavBadge })
}
