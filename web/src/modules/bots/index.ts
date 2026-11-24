import { Bot } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { BOTS_KEY, READ_PERMISSION } from './api'

const botsModule = defineModule({
  key: BOTS_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.settings('integrations', {
      group: 'connections',
      path: 'bots',
      label: 'settings.label',
      description: 'settings.description',
      icon: Bot,
      permission: READ_PERMISSION,
      lazy: async () => ({ Component: (await import('./BotsPage')).BotsPage }),
    })
  },
})

export default botsModule
