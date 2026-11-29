import { KeyRound } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { CERTIFICATES_KEY, MANAGE_PERMISSION, VIEW_PERMISSION } from './api'

const CertificateSection = lazyComponent(async () => (await import('./CertificateSection')).CertificateSection)

const certificatesModule = defineModule({
  key: CERTIFICATES_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    for (const [name, recordType] of [['company', 'organizations.organization'], ['contact', 'people.person']] as const) {
      app.recordSection(recordType, {
        key: `${CERTIFICATES_KEY}.${name}`,
        label: 'section.title',
        icon: KeyRound,
        permission: [VIEW_PERMISSION, MANAGE_PERMISSION],
        render: CertificateSection,
      })
    }
    app.routes([
      {
        path: 'certificates',
        lazy: async () => ({ Component: (await import('./CertificatesPage')).CertificatesPage }),
      },
    ])
    app.nav({
      to: '/certificates',
      label: 'page.title',
      icon: KeyRound,
      permission: [VIEW_PERMISSION, MANAGE_PERMISSION],
      order: 197,
    })
  },
})

export default certificatesModule
