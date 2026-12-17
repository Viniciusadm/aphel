import { GraduationCap } from 'lucide-react'
import type { ModuleApp } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { KNOWLEDGE_PATH, TEACH_PERMISSION } from './api'
import './slots'

const TeachSlotButton = lazyComponent(async () => (await import('./TeachSlotButton')).TeachSlotButton)

export function registerKnowledge(app: ModuleApp) {
  app.routes([
    {
      path: KNOWLEDGE_PATH.slice(1),
      lazy: async () => {
        const { KnowledgePage } = await import('./KnowledgePage')
        return { element: <KnowledgePage /> }
      },
    },
  ])
  app.nav({ section: 'work', to: KNOWLEDGE_PATH, label: 'knowledgeNav', icon: GraduationCap, permission: [TEACH_PERMISSION], order: 121 })
  app.slot('ai.teach', { key: 'ai.knowledge', permission: [TEACH_PERMISSION], render: TeachSlotButton })
}
