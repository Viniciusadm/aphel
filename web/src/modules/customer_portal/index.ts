import { DoorOpen } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { CUSTOMER_PORTAL_KEY, MANAGE_PERMISSION } from './api'

const CompanyAccessSection = lazyComponent(async () => (await import('./AccessSection')).CompanyAccessSection)
const PersonAccessSection = lazyComponent(async () => (await import('./AccessSection')).PersonAccessSection)

const customerPortalModule = defineModule({
  key: CUSTOMER_PORTAL_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.recordSection('organizations.organization', {
      key: `${CUSTOMER_PORTAL_KEY}.company`,
      label: 'section.title',
      icon: DoorOpen,
      permission: [MANAGE_PERMISSION],
      render: CompanyAccessSection,
    })
    app.recordSection('people.person', {
      key: `${CUSTOMER_PORTAL_KEY}.person`,
      label: 'section.title',
      icon: DoorOpen,
      permission: [MANAGE_PERMISSION],
      render: PersonAccessSection,
    })
  },
})

export default customerPortalModule
