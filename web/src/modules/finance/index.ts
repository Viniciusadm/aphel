import { Landmark, ListTree, Receipt, Repeat, Wallet } from 'lucide-react'
import { createElement } from 'react'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { CONFIG_KINDS, FINANCE_KEY, FINANCE_MANAGE, FINANCE_PATH, FINANCE_READ, ENTRY_RECORD_TYPE } from './resource'

const PaymentsSection = lazyComponent(async () => (await import('./PaymentsSection')).PaymentsSection)
const CompanyFinanceSection = lazyComponent(async () => (await import('./PaymentsSection')).CompanyFinanceSection)
const ICONS = { accounts: Landmark, categories: ListTree, plans: Repeat }

const financeModule = defineModule({
  key: FINANCE_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.routes([
      {
        path: FINANCE_PATH.slice(1),
        children: [
          { index: true, lazy: async () => ({ Component: (await import('./FinancePage')).FinancePage }) },
          { path: ':id', lazy: async () => ({ Component: (await import('./EntryDetailPage')).EntryDetailPage }) },
        ],
      },
    ])
    app.nav({ section: 'records', to: FINANCE_PATH, label: 'nav.finance', icon: Receipt, permission: [FINANCE_READ], order: 70 })
    app.recordSection(ENTRY_RECORD_TYPE, { key: 'finance.payments', label: 'payment.list', icon: Wallet, permission: [FINANCE_READ], render: PaymentsSection })
    app.recordSection('organizations.organization', { key: 'finance.company', label: 'company.title', icon: Receipt, permission: [FINANCE_READ], render: CompanyFinanceSection })
    CONFIG_KINDS.forEach((kind, index) => {
      app.settings('data', {
        group: 'finance',
        path: `finance-${kind.key}`,
        label: `config.${kind.key}.title`,
        description: `config.${kind.key}.description`,
        icon: ICONS[kind.key],
        permission: FINANCE_MANAGE,
        order: 200 + index,
        lazy: async () => {
          const { ConfigPage } = await import('./ConfigPage')
          return { Component: () => createElement(ConfigPage, { kind }) }
        },
      })
    })
  },
})

export default financeModule
