import { LifeBuoy, PhoneIncoming, Plus } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import i18n from '@/i18n'
import { CreateTicketDialog } from './CreateTicketDialog'
import { PhoneTicketDialog } from './PhoneTicketDialog'
import { TICKET_RECORD_TYPE, TICKETS_CREATE, TICKETS_PATH, TICKETS_READ, TICKETS_UPDATE } from './resource'
import { ticketsRoutes } from './routes'
import { AWAITING_CONTACT, NOT_TICKET, TICKETS_TRIAGE, useTriageCount } from './triage-api'
import { lazyComponent } from '@/lib/lazy-component'
import { InboundSettings, InboundStep } from './InboundSettings'
import { AgentServicesNote } from './AgentServicesNote'
import { SETTINGS_MANAGE } from '@/sdk'
import { createElement } from 'react'
import { TicketPendingSections, type TicketPendingData } from './dashboard/PendingSections'
import {
  AttentionWidget,
  AttentionWidgetSkeleton,
  BriefWidgetSkeleton,
  ByTeamWidgetSkeleton,
  QueueWidgetSkeleton,
  BriefWidget,
  ByTeamWidget,
  QueueWidget,
  type AttentionData,
  type BriefData,
  type ByTeamData,
  type QueueData,
} from './widgets'

const TeachCard = lazyComponent(async () => (await import('./TeachDialog')).TeachCard)
const TeachReviewButton = lazyComponent(async () => (await import('./TeachDialog')).TeachReviewButton)
const TeachService = lazyComponent(async () => (await import('./TeachDialog')).TeachService)
const IdentifyCard = lazyComponent(async () => (await import('./IdentifyDialog')).IdentifyCard)
const SeparatedMessages = lazyComponent(async () => (await import('./TriageTabs')).SeparatedMessages)
const RequestsWithoutContact = lazyComponent(async () => (await import('./TriageTabs')).RequestsWithoutContact)

const ticketsModule = defineModule({
  key: 'tickets',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.ruleError('ticket_parent_closed', () => i18n.t('errors.parentClosed', { ns: 'tickets' }))
    app.ruleError('ticket_internal_without_company', () => i18n.t('errors.internalWithoutCompany', { ns: 'tickets' }))
    app.ruleError('ticket_parent_locked', () => i18n.t('errors.parentLocked', { ns: 'tickets' }))
    app.routes(ticketsRoutes)
    app.slot('ai.record.teach', { key: 'tickets.teach', recordTypes: TICKET_RECORD_TYPE, permission: [TICKETS_UPDATE], render: TeachCard })
    app.slot('ai.teach.service', { key: 'tickets.teach', recordTypes: TICKET_RECORD_TYPE, permission: [TICKETS_UPDATE], render: TeachService })
    app.slot('record.detail.header', { key: 'tickets.identify', recordTypes: TICKET_RECORD_TYPE, permission: [TICKETS_UPDATE], render: IdentifyCard })
    app.slot('ai.review.decision', { key: 'tickets.teach', recordTypes: TICKET_RECORD_TYPE, permission: [TICKETS_UPDATE], render: TeachReviewButton })
    app.slot('ai.agent.context', { key: 'services', recordTypes: TICKET_RECORD_TYPE, render: AgentServicesNote })
    app.slot('ai.settings.inbound', { key: 'tickets', permission: [SETTINGS_MANAGE], render: InboundSettings })
    app.slot('ai.setup.steps', { key: 'tickets.inbound', order: 30, permission: [SETTINGS_MANAGE], render: InboundStep })
    app.slot('dashboard.source', { key: 'tickets.pending', render: ({ collection, source, data }) => collection === 'pending' && source === 'tickets.pending' ? createElement(TicketPendingSections, { data: data as TicketPendingData }) : null })
    app.widget('tickets_queue', {
      render: (data) => createElement(QueueWidget, { data: data as QueueData }),
      skeleton: () => createElement(QueueWidgetSkeleton),
    })
    app.widget('tickets_by_team', {
      render: (data) => createElement(ByTeamWidget, { data: data as ByTeamData }),
      skeleton: () => createElement(ByTeamWidgetSkeleton),
      isEmpty: (data) => (data as ByTeamData).teams.length === 0,
    })
    app.widget('tickets_attention', {
      render: (data) => createElement(AttentionWidget, { data: data as AttentionData }),
      skeleton: (settings) => createElement(AttentionWidgetSkeleton, { limit: typeof settings.limit === 'number' ? settings.limit : 8 }),
      isEmpty: (data) => (data as AttentionData).items.length === 0,
      settings: [{ kind: 'integer', key: 'limit', label: 'widgets.attention.limit', min: 3, max: 30 }],
    })
    app.widget('tickets_operations_brief', {
      render: (data) => createElement(BriefWidget, { data: data as BriefData }),
      skeleton: () => createElement(BriefWidgetSkeleton),
    })
    app.nav({ section: 'records', to: TICKETS_PATH, label: 'nav', icon: LifeBuoy, permission: [TICKETS_READ], order: 5 })
    app.filter('ai.review.tabs', (tabs) => [
      ...tabs,
      {
        key: 'no-contact',
        order: 20,
        label: { ns: 'tickets', key: 'triage.tabs.awaitingContact' },
        permission: TICKETS_TRIAGE,
        actionable: true,
        Content: RequestsWithoutContact,
        useCount: () => useTriageCount(AWAITING_CONTACT).data,
      },
      {
        key: 'separated',
        order: 50,
        label: { ns: 'tickets', key: 'triage.tabs.notTicket' },
        permission: TICKETS_TRIAGE,
        actionable: false,
        Content: SeparatedMessages,
        useCount: () => useTriageCount(NOT_TICKET).data,
      },
    ])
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
