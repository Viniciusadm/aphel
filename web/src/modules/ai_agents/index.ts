import { Bot } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { RECORD_ASSISTANT_OVERRIDE } from '@/sdk'
import { AI_AGENTS_KEY, MANAGE_PERMISSION } from './api'

const CopilotAssistant = lazyComponent(async () => (await import('./CopilotAssistant')).CopilotAssistant)

const aiAgentsModule = defineModule({
  key: AI_AGENTS_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.override(RECORD_ASSISTANT_OVERRIDE, CopilotAssistant)
    app.settings('integrations', {
      group: 'connections',
      path: 'ai-agents',
      label: 'settings.label',
      description: 'settings.description',
      icon: Bot,
      permission: MANAGE_PERMISSION,
      lazy: async () => ({ Component: (await import('./AgentsPage')).AgentsPage }),
    })
  },
})

export default aiAgentsModule
