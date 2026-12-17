import { ExternalLink, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Slot } from '@/kernel/modules/Slot'
import { Link } from 'react-router'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { ExpandableText } from '@/components/ui/expandable-text'
import { ItemList } from '@/components/ui/item-list'
import { Pagination } from '@/components/ui/pagination'
import { PaginationSummary } from '@/components/ui/pagination-summary'
import { ReviewCard, ReviewListSkeleton, ReviewReason } from '@/components/ui/review-card'
import { APPROVALS_PATH, APPROVALS_PER_PAGE, approvalPath, formatDateTime, useApprovalInbox, useRecordFormatting, useRecordTypeName, type ApprovalRequest } from '@/sdk'
import { recordPath } from '../lib/record-link'
import { AGENT_ACTION_MOMENT } from './AgentActionsCount'
import { RequestActions } from './RequestActions'
import { OverdueBadge } from './StatusBadge'

function AgentAction({ request }: { request: ApprovalRequest }) {
  const { t } = useTranslation('approvals')
  const formatting = useRecordFormatting()
  const recordTypeLabel = useRecordTypeName()
  const link = recordPath(request.record_type, request.record_id)
  const title = request.record_title?.trim() || t('request.untitledRecord')
  const [action, ...rest] = (request.comment ?? '').split('\n\n')
  const content = rest.join('\n\n').trim()
  const due = request.due_at ? t('agentActions.due', { date: formatDateTime(request.due_at, formatting) }) : null
  return (
    <ReviewCard
      badge={recordTypeLabel(request.record_type)}
      title={
        link ? (
          <Link to={link} className="hover:underline">
            {title}
          </Link>
        ) : (
          title
        )
      }
      meta={[formatDateTime(request.requested_at, formatting), due].filter(Boolean).join(' · ')}
      origin={<Slot name="record.mailbox" props={{ recordType: request.record_type, recordId: request.record_id }} />}
      action={
        link && (
          <Button asChild size="sm" variant="ghost">
            <Link to={link}>
              <ExternalLink aria-hidden="true" />
              {t('agentActions.open')}
            </Link>
          </Button>
        )
      }
    >
      <p className="flex flex-wrap items-center gap-2 text-sm font-semibold">
        {action.trim() || request.policy_name}
        {request.is_overdue && <OverdueBadge />}
      </p>
      {content && <ExpandableText label={t('agentActions.wants')} text={content} />}
      <ReviewReason label={t('agentActions.policy')}>
        <Link to={approvalPath(request.id)} className="hover:underline">
          {request.policy_name}
        </Link>
      </ReviewReason>
      <RequestActions request={request} />
    </ReviewCard>
  )
}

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
        <ReviewListSkeleton />
      ) : inbox.isError ? (
        <ErrorState onRetry={() => void inbox.refetch()} />
      ) : inbox.data.data.length === 0 ? (
        <EmptyState icon={ShieldCheck} title={t('agentActions.emptyTitle')} description={t('agentActions.emptyDescription')} />
      ) : (
        <>
          <PaginationSummary page={page} perPage={APPROVALS_PER_PAGE} total={inbox.data.meta.total} />
          <ItemList aria-label={t('agentActions.tab')}>
            {inbox.data.data.map((request) => (
              <AgentAction key={request.id} request={request} />
            ))}
          </ItemList>
          <Pagination page={page} perPage={APPROVALS_PER_PAGE} total={inbox.data.meta.total} onPageChange={setPage} />
        </>
      )}
    </div>
  )
}
