import { Bot } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { ASSISTANT_KEY, MANAGE_PERMISSION, USE_PERMISSION } from './api'

const ChannelsSection = lazyComponent(async () => (await import('./ChannelsSection')).ChannelsSection)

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
    app.slot('messaging.channels.sections', { key: 'assistant', permission: [MANAGE_PERMISSION], render: () => <ChannelsSection /> })
  },
})

export default assistantModule
