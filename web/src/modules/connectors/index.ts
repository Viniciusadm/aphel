import { PlugZap } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { CONNECTORS_KEY, SETTINGS_MANAGE } from './api'

const connectorsModule = defineModule({
  key: CONNECTORS_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.settings('integrations', {
      group: 'connections',
      path: 'connectors',
      label: 'settings.label',
      description: 'settings.description',
      icon: PlugZap,
      permission: SETTINGS_MANAGE,
      lazy: async () => ({ Component: (await import('./ConnectorsPage')).ConnectorsPage }),
    })
  },
})

export default connectorsModule
