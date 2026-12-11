import { ShieldCheck } from 'lucide-react'
import { createElement } from 'react'
import { defineModule } from '@/kernel/modules/define'
import { AgentApprovalStep } from './components/AgentApprovalStep'
import { useAgentActionsCount } from './components/AgentActionsCount'
import { lazyComponent } from '@/lib/lazy-component'
import { AgentApproverField } from './components/AgentApproverField'
import { ApprovalRequestsPanel } from './components/ApprovalRequestsPanel'
import { ApprovalsNavBadge } from './components/ApprovalsNavBadge'
import { QuoteApprovalsCard } from './components/QuoteApprovalsCard'
import { APPROVALS_MANAGE_PERMISSION, APPROVALS_PATH, APPROVALS_TAB_KEY, DEAL_RECORD_TYPE } from '@/sdk'
import { approvalsRoutes } from './routes'

export { ApprovalRequestsPanel } from './components/ApprovalRequestsPanel'
export type { ApprovalRequestsPanelProps } from './components/ApprovalRequestsPanel'
export { ApprovalsNavBadge } from './components/ApprovalsNavBadge'

const AgentActionsTab = lazyComponent(async () => (await import('./components/AgentActionsTab')).AgentActionsTab)

const approvalsModule = defineModule({
  key: 'approvals',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.routes(approvalsRoutes)
    app.nav({
      to: APPROVALS_PATH,
      label: 'nav.approvals',
      icon: ShieldCheck,
      badge: ApprovalsNavBadge,
      order: 190,
    })
    app.slot('quotes.editor.sidebar', {
      key: 'approvals',
      render: QuoteApprovalsCard,
    })
    app.slot('ai.record.agentApprovals', {
      key: 'approvals',
      render: ({ recordType, recordId, moment, title }) =>
        createElement(ApprovalRequestsPanel, { recordType, recordId, moment, title, canRequest: false }),
    })
    app.slot('ai.agent.approver', { key: 'approvals', render: AgentApproverField })
    app.filter('ai.review.tabs', (tabs) => [
      ...tabs,
      {
        key: 'agent-actions',
        order: 10,
        label: { ns: 'approvals', key: 'agentActions.tab' },
        actionable: true,
        Content: AgentActionsTab,
        useCount: useAgentActionsCount,
      },
    ])
    app.slot('ai.setup.steps', { key: 'approvals', order: 70, permission: [APPROVALS_MANAGE_PERMISSION], render: AgentApprovalStep })
    app.recordSection(DEAL_RECORD_TYPE, {
      key: APPROVALS_TAB_KEY,
      label: 'panel.tab',
      icon: ShieldCheck,
      order: 90,
      render: ApprovalRequestsPanel,
    })
  },
})

export default approvalsModule
