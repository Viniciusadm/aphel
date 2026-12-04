import { Navigate } from 'react-router'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { BOTS_KEY, READ_PERMISSION } from './api'

const BotsPanel = lazyComponent(async () => (await import('./BotsPanel')).BotsPanel)

const botsModule = defineModule({
  key: BOTS_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.slot('messaging.channels.sections', { key: 'bots', permission: [READ_PERMISSION], render: () => <BotsPanel /> })
    app.routes([{ path: 'integrations/bots', element: <Navigate to="/integrations/channels" replace /> }])
  },
})

export default botsModule
