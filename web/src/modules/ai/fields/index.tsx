import { ClipboardCheck } from 'lucide-react'
import { Navigate } from 'react-router'
import type { ModuleApp } from '@/kernel/modules/define'
import { REVIEW_PATH } from './api'

export function registerFields(app: ModuleApp, settingsPath: string) {
  app.routes([
    {
      path: REVIEW_PATH.slice(1),
      lazy: async () => {
        const { ReviewPage } = await import('./ReviewPage')
        return { element: <ReviewPage /> }
      },
    },
    { path: 'integrations/ai-fields', element: <Navigate to={`${settingsPath}?tab=classification`} replace /> },
  ])
  app.nav({ section: 'work', to: REVIEW_PATH, label: 'reviewNav', icon: ClipboardCheck, order: 120 })
}
