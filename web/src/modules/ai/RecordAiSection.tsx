import { useQueryClient } from '@tanstack/react-query'
import { Sparkles } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { useLocation } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { EmptyState } from '@/components/ui/empty-state'
import type { RecordTabRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { Slot } from '@/kernel/modules/Slot'
import { useRecordApprovalRequests } from '@/sdk'
import { AI_KEY, USE_PERMISSION } from './api'
import { agentsKeys } from './agents/api'
import { AGENT_ACTION_MOMENT, AGENT_APPROVALS_ANCHOR } from './agents/slots'
import { DecisionsSection } from './fields/DecisionsSection'
import { useRecordDecisions } from './fields/api'
import { UsedHere } from './knowledge/UsedHere'
import { RecordAssistant } from './RecordAiTab'

export function RecordAiSection(props: RecordTabRenderProps) {
  const { recordType, recordId } = props
  const t = useModuleTranslation(AI_KEY)
  const { hasPermission } = useSession()
  const canUse = hasPermission(USE_PERMISSION)
  const decisions = useRecordDecisions(recordType, recordId)
  const hasDecisions = (decisions.data?.length ?? 0) > 0
  const agentRequests = useAgentRequests(recordType, recordId)
  const hasAgentRequests = (agentRequests.data?.length ?? 0) > 0

  if (!canUse && !hasDecisions) {
    return <EmptyState icon={Sparkles} title={t('tab.emptyTitle')} description={t('tab.emptyDescription')} />
  }

  return (
    <div className="flex flex-col gap-6">
      {hasAgentRequests && (
        <AnchoredBlock id={AGENT_APPROVALS_ANCHOR}>
          <Slot
            name="ai.record.agentApprovals"
            props={{ recordType, recordId, moment: AGENT_ACTION_MOMENT, title: t('blocks.agentApprovals') }}
          />
        </AnchoredBlock>
      )}
      {canUse && (
        <AnchoredBlock id="copilot" separated={hasAgentRequests}>
          <RecordAssistant {...props} />
        </AnchoredBlock>
      )}
      {hasDecisions && (
        <AnchoredBlock id="fields" separated={hasAgentRequests || canUse}>
          <DecisionsSection {...props} />
        </AnchoredBlock>
      )}
      <UsedHere recordType={recordType} recordId={recordId} />
    </div>
  )
}

function useAgentRequests(recordType: string, recordId: string) {
  const requests = useRecordApprovalRequests(recordType, recordId, AGENT_ACTION_MOMENT)
  const queryClient = useQueryClient()
  const pending = requests.data?.filter((request) => request.status === 'pending').length
  const previous = useRef(pending)
  useEffect(() => {
    if (previous.current !== undefined && pending !== undefined && pending < previous.current) {
      void queryClient.invalidateQueries({ queryKey: agentsKeys.copilot(recordType, recordId) })
    }
    previous.current = pending
  }, [pending, queryClient, recordType, recordId])
  return requests
}

function AnchoredBlock({ id, separated = false, children }: { id: string; separated?: boolean; children: React.ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const { hash } = useLocation()
  useEffect(() => {
    if (hash === `#${id}`) ref.current?.scrollIntoView({ block: 'start', behavior: 'smooth' })
  }, [hash, id])
  return (
    <div id={id} ref={ref} className={separated ? 'scroll-mt-4 border-t pt-6' : 'scroll-mt-4'}>
      {children}
    </div>
  )
}
