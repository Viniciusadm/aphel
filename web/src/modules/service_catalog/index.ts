import { ConciergeBell } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import './resource'
import { SERVICE_MANAGE } from './resource'
import { ServicesStep } from './SetupStep'

const serviceCatalogModule = defineModule({
  key: 'service_catalog',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.slot('ai.setup.steps', { key: 'services', order: 50, permission: [SERVICE_MANAGE], render: ServicesStep })
    app.settings('organization', {
      group: 'records',
      path: 'services',
      label: 'settings.label',
      description: 'settings.description',
      icon: ConciergeBell,
      permission: SERVICE_MANAGE,
      order: 110,
      lazy: async () => ({ Component: (await import('./ServicesPage')).ServicesPage }),
    })
  },
})

export default serviceCatalogModule
