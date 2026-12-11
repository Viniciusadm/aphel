import { BookOpen } from 'lucide-react'
import type { RouteObject } from 'react-router'
import { defineModule } from '@/kernel/modules/define'
import { KNOWLEDGE_KEY, KNOWLEDGE_PATH, READ_PERMISSION } from './api'
import { KnowledgeStep } from './SetupStep'

const routes: RouteObject[] = [
  {
    path: KNOWLEDGE_PATH.slice(1),
    children: [
      {
        index: true,
        lazy: async () => {
          const { KnowledgePage } = await import('./KnowledgePage')
          return { element: <KnowledgePage /> }
        },
      },
      {
        path: ':id',
        lazy: async () => {
          const { ArticlePage } = await import('./ArticlePage')
          return { element: <ArticlePage /> }
        },
      },
    ],
  },
]

const knowledgeModule = defineModule({
  key: KNOWLEDGE_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.routes(routes)
    app.slot('ai.setup.steps', { key: 'knowledge', order: 80, permission: [READ_PERMISSION], render: KnowledgeStep })
    app.nav({ section: 'records', to: KNOWLEDGE_PATH, label: 'nav', icon: BookOpen, permission: [READ_PERMISSION], order: 40 })
    app.keybinding({ id: 'knowledge.go', label: 'nav', to: KNOWLEDGE_PATH, keys: ['g b'], permission: [READ_PERMISSION] })
  },
})

export default knowledgeModule
