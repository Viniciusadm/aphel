import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Pagination } from '@/components/ui/pagination'
import { APPROVALS_PATH, APPROVALS_PER_PAGE, useApprovalInbox } from '@/sdk'
import { ListSkeleton } from '@/sdk/settings'
import { RequestsTable } from '../ApprovalsPage'
import { AGENT_ACTION_MOMENT } from './AgentActionsCount'

export function AgentActionsTab() {
  const { t } = useTranslation('approvals')
  const [page, setPage] = useState(1)
  const inbox = useApprovalInbox({ box: 'pending_for_me', moment: AGENT_ACTION_MOMENT, page })
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">{t('agentActions.help')}</p>
        <Link to={`${APPROVALS_PATH}?moment=${AGENT_ACTION_MOMENT}`} className="text-sm text-primary underline-offset-4 hover:underline">
          {t('agentActions.all')}
        </Link>
      </div>
      {inbox.isPending ? (
        <ListSkeleton />
      ) : inbox.isError ? (
        <ErrorState onRetry={() => void inbox.refetch()} />
      ) : inbox.data.data.length === 0 ? (
        <EmptyState icon={ShieldCheck} title={t('agentActions.emptyTitle')} description={t('agentActions.emptyDescription')} />
      ) : (
        <>
          <RequestsTable requests={inbox.data.data} showComment />
          <Pagination page={page} perPage={APPROVALS_PER_PAGE} total={inbox.data.meta.total} onPageChange={setPage} />
        </>
      )}
    </div>
  )
}
