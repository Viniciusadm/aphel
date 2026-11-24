import { LifeBuoy, PhoneIncoming, Plus } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import i18n from '@/i18n'
import { CreateTicketDialog } from './CreateTicketDialog'
import { PhoneTicketDialog } from './PhoneTicketDialog'
import { TICKET_RECORD_TYPE, TICKETS_CREATE, TICKETS_PATH, TICKETS_READ } from './resource'
import { ticketsRoutes } from './routes'

const ticketsModule = defineModule({
  key: 'tickets',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.ruleError('ticket_parent_closed', () => i18n.t('errors.parentClosed', { ns: 'tickets' }))
    app.ruleError('ticket_parent_locked', () => i18n.t('errors.parentLocked', { ns: 'tickets' }))
    app.routes(ticketsRoutes)
    app.nav({ section: 'records', to: TICKETS_PATH, label: 'nav', icon: LifeBuoy, permission: [TICKETS_READ], order: 5 })
    app.keybinding({ id: 'tickets.go', label: 'nav', to: TICKETS_PATH, keys: ['g k'], permission: [TICKETS_READ] })
    app.createAction({
      id: 'ticket',
      label: 'createAction.label',
      icon: Plus,
      permission: TICKETS_CREATE,
      recordType: TICKET_RECORD_TYPE,
      order: 5,
      render: CreateTicketDialog,
    })
    app.createAction({
      id: 'ticket-phone',
      label: 'phone.action',
      icon: PhoneIncoming,
      permission: TICKETS_CREATE,
      recordType: TICKET_RECORD_TYPE,
      order: 6,
      render: PhoneTicketDialog,
    })
  },
})

export default ticketsModule
