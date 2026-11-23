import { Timer } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { SETTINGS_MANAGE } from '@/sdk'
import { SlaIcon, SlaSection, useSlaVisible } from './SlaSection'

const slaModule = defineModule({
  key: 'sla',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.settings('organization', {
      group: 'records',
      path: 'sla',
      label: 'settings.label',
      description: 'settings.description',
      icon: Timer,
      permission: SETTINGS_MANAGE,
      order: 120,
      lazy: async () => ({ Component: (await import('./PoliciesPage')).PoliciesPage }),
    })
    app.recordSection(() => true, {
      key: 'sla.clocks',
      label: 'section.title',
      icon: SlaIcon,
      group: 'insights',
      order: 10,
      useVisible: useSlaVisible,
      render: SlaSection,
    })
  },
})

export default slaModule
