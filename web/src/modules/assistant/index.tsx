import { Bot } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { ASSISTANT_KEY, MANAGE_PERMISSION, USE_PERMISSION } from './api'

const assistantModule = defineModule({
  key: ASSISTANT_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.settings('account', {
      group: 'profile',
      path: 'assistant',
      label: 'account.label',
      description: 'account.menuDescription',
      icon: Bot,
      permission: USE_PERMISSION,
      lazy: async () => ({ Component: (await import('./AccountPage')).AccountPage }),
    })
    app.settings('integrations', {
      group: 'connections',
      path: 'assistant',
      label: 'telegram.label',
      description: 'telegram.menuDescription',
      icon: Bot,
      permission: MANAGE_PERMISSION,
      lazy: async () => ({ Component: (await import('./TelegramPage')).TelegramPage }),
    })
  },
})

export default assistantModule
