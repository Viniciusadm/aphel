import { ClipboardCheck, Sparkles } from 'lucide-react'
import type { RouteObject } from 'react-router'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { AI_FIELDS_KEY, MANAGE_PERMISSION, REVIEW_PATH, useDecisionsVisible } from './api'

const DecisionsSection = lazyComponent(async () => (await import('./DecisionsSection')).DecisionsSection)

const routes: RouteObject[] = [
  {
    path: REVIEW_PATH.slice(1),
    lazy: async () => {
      const { ReviewPage } = await import('./ReviewPage')
      return { element: <ReviewPage /> }
    },
  },
]

const aiFieldsModule = defineModule({
  key: AI_FIELDS_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.routes(routes)
    app.nav({ section: 'work', to: REVIEW_PATH, label: 'nav', icon: ClipboardCheck, order: 120 })
    app.recordSection(() => true, {
      key: `${AI_FIELDS_KEY}.decisions`,
      label: 'section.title',
      icon: Sparkles,
      group: 'insights',
      order: 5,
      useVisible: useDecisionsVisible,
      render: DecisionsSection,
    })
    app.settings('integrations', {
      group: 'connections',
      path: 'ai-fields',
      label: 'settings.label',
      description: 'settings.description',
      icon: Sparkles,
      permission: MANAGE_PERMISSION,
      lazy: async () => ({ Component: (await import('./RulesPage')).RulesPage }),
    })
  },
})

export default aiFieldsModule
