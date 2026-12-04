import { ClipboardCheck, Sparkles } from 'lucide-react'
import { Navigate } from 'react-router'
import type { ModuleApp } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { AI_FIELDS_KEY, REVIEW_PATH, useDecisionsVisible } from './api'

const DecisionsSection = lazyComponent(async () => (await import('./DecisionsSection')).DecisionsSection)

export function registerFields(app: ModuleApp, settingsPath: string) {
  app.routes([
    {
      path: REVIEW_PATH.slice(1),
      lazy: async () => {
        const { ReviewPage } = await import('./ReviewPage')
        return { element: <ReviewPage /> }
      },
    },
    { path: 'integrations/ai-fields', element: <Navigate to={`${settingsPath}?tab=triage`} replace /> },
  ])
  app.nav({ section: 'work', to: REVIEW_PATH, label: 'reviewNav', icon: ClipboardCheck, order: 120 })
  app.recordSection(() => true, {
    key: `${AI_FIELDS_KEY}.decisions`,
    label: 'decisionsSection',
    icon: Sparkles,
    group: 'insights',
    order: 5,
    useVisible: useDecisionsVisible,
    render: DecisionsSection,
  })
}
