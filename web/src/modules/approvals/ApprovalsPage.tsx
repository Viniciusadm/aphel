import { Plus, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { momentKey } from '@/sdk'
import { Link, useSearchParams } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Pagination } from '@/components/ui/pagination'
import { PaginationSummary } from '@/components/ui/pagination-summary'
import { ListSkeleton } from '@/sdk/settings'
import { formatDateTime, NativeSelect, useRecordFormatting } from '@/sdk'
import { cn } from '@/lib/utils'
import { useApprovalInbox, useApprovalMoments } from '@/sdk'
import { ApprovalStatusBadge } from './components/StatusBadge'
import { NewRequestDialog } from './components/NewRequestDialog'
import { RequestActions } from './components/RequestActions'
import {APPROVAL_BOXES, APPROVAL_STATUSES, APPROVALS_MANAGE_PERMISSION, APPROVALS_PER_PAGE, approvalPath} from '@/sdk'
import { useRecordTypeName } from '@/sdk'
import { recordPath } from './lib/record-link'
import type {ApprovalBox, ApprovalRequest, ApprovalStatus} from '@/sdk'
import { PageHeader } from '@/components/ui/page-header'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Page } from '@/components/ui/page'
import { FilterBar } from '@/components/ui/filter-bar'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ApprovalPoliciesPanel } from './settings/ApprovalPoliciesPage'
import { PageAction } from '@/components/ui/page-action'

export function ApprovalsPage() {
  const { t } = useTranslation('approvals')
  const { hasPermission } = useSession()
  const canManage = hasPermission(APPROVALS_MANAGE_PERMISSION)
  const [params, setParams] = useSearchParams()
  const tab = params.get('tab') === 'policies' ? 'policies' : 'requests'
  const selectTab = (next: string) => {
    const query = new URLSearchParams(params)
    if (next === 'requests') query.delete('tab')
    else query.set('tab', next)
    setParams(query)
  }
  const [requesting, setRequesting] = useState(false)
  return (
    <Page>
      <PageHeader
        title={t('inbox.title')}
        description={t('inbox.description')}
        actions={tab === 'requests' && (
          <PageAction icon={<Plus aria-hidden="true" />} label={t('newRequest.action')} onClick={() => setRequesting(true)} />
        )}
      />
      {canManage ? (
        <Tabs value={tab} onValueChange={selectTab} className="flex flex-col gap-6">
          <TabsList variant="line" aria-label={t('inbox.title')}>
            <TabsTrigger value="requests">{t('tabs.requests')}</TabsTrigger>
            <TabsTrigger value="policies">{t('tabs.policies')}</TabsTrigger>
          </TabsList>
          <TabsContent value="requests">
            <ApprovalRequests canManage />
          </TabsContent>
          <TabsContent value="policies">
            <ApprovalPoliciesPanel />
          </TabsContent>
        </Tabs>
      ) : (
        <ApprovalRequests canManage={false} />
      )}
      <NewRequestDialog open={requesting} onOpenChange={setRequesting} />
    </Page>
  )
}

function ApprovalRequests({ canManage }: { canManage: boolean }) {
  const { t } = useTranslation('approvals')
  const boxes = APPROVAL_BOXES.filter((box) => box !== 'all' || canManage)
  const [box, setBox] = useState<ApprovalBox>('pending_for_me')
  const [status, setStatus] = useState<ApprovalStatus | ''>('pending')
  const [page, setPage] = useState(1)
  const [params, setParams] = useSearchParams()
  const moment = params.get('moment') ?? ''
  const moments = useApprovalMoments()
  const selectMoment = (next: string) => {
    const query = new URLSearchParams(params)
    if (next) query.set('moment', next)
    else query.delete('moment')
    setParams(query, { replace: true })
    setPage(1)
  }
  const inbox = useApprovalInbox({ box, status: status || undefined, moment: moment || undefined, page })

  let body
  if (inbox.isPending) {
    body = <ListSkeleton />
  } else if (inbox.isError) {
    body = <ErrorState onRetry={() => void inbox.refetch()} />
  } else if (inbox.data.data.length === 0) {
    body = <EmptyState icon={ShieldCheck} title={t('inbox.emptyTitle')} description={t(`inbox.empty.${box}`)} />
  } else {
    body = (
      <>
        <PaginationSummary page={page} perPage={APPROVALS_PER_PAGE} total={inbox.data.meta.total} />
        <RequestsTable requests={inbox.data.data} />
        <Pagination page={page} perPage={APPROVALS_PER_PAGE} total={inbox.data.meta.total} onPageChange={setPage} />
      </>
    )
  }

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <FilterBar
        shortcutsLabel={t('inbox.boxLabel')}
        shortcuts={boxes.map((item) => ({
          key: item,
          label: t(`inbox.boxes.${item}`),
          active: item === box,
          onSelect: () => {
            setBox(item)
            setPage(1)
          },
        }))}
        filters={[
          {
            key: 'status',
            label: t('inbox.status'),
            active: status !== 'pending',
            showLabel: true,
            control: (
              <NativeSelect
                aria-label={t('inbox.status')}
                className="w-full md:w-44"
                value={status}
                onChange={(event) => {
                  setStatus(event.target.value as ApprovalStatus | '')
                  setPage(1)
                }}
              >
                <option value="">{t('inbox.allStatuses')}</option>
                {APPROVAL_STATUSES.map((item) => (
                  <option key={item} value={item}>
                    {t(`status.${item}`)}
                  </option>
                ))}
              </NativeSelect>
            ),
          },
          {
            key: 'moment',
            label: t('inbox.moment'),
            active: moment !== '',
            showLabel: true,
            control: (
              <NativeSelect
                aria-label={t('inbox.moment')}
                className="w-full md:w-52"
                value={moment}
                onChange={(event) => selectMoment(event.target.value)}
              >
                <option value="">{t('inbox.allMoments')}</option>
                {(moments.data ?? []).map((item) => (
                  <option key={item.moment} value={item.moment}>
                    {t(`moments.${momentKey(item.moment)}`, { defaultValue: item.label })}
                  </option>
                ))}
              </NativeSelect>
            ),
          },
        ]}
      />
      {body}
    </div>
  )
}

export function RequestsTable({ requests, showComment = false }: { requests: ApprovalRequest[]; showComment?: boolean }) {
  const { t } = useTranslation('approvals')
  const formatting = useRecordFormatting()
  const recordTypeLabel = useRecordTypeName()
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead scope="col">
            {t('columns.record')}
          </TableHead>
          <TableHead scope="col">
            {t('columns.policy')}
          </TableHead>
          <TableHead scope="col" className="hidden md:table-cell">
            {t('columns.requestedBy')}
          </TableHead>
          <TableHead scope="col" className="hidden sm:table-cell">
            {t('columns.dueAt')}
          </TableHead>
          <TableHead scope="col">
            {t('columns.status')}
          </TableHead>
          <TableHead scope="col">
            <span className="sr-only">{t('columns.actions')}</span>
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {requests.map((request) => {
          const link = recordPath(request.record_type, request.record_id)
          const title = request.record_title?.trim() || t('request.untitledRecord')
          const overdue = request.is_overdue && request.status === 'pending'
          return (
            <TableRow key={request.id} className="align-top">
              <TableCell>
                {link ? (
                  <Link to={link} className="font-medium hover:underline">
                    {title}
                  </Link>
                ) : (
                  <span className="font-medium">{title}</span>
                )}
                <div className="text-xs text-muted-foreground">{recordTypeLabel(request.record_type)}</div>
                {showComment && request.comment && <p className="mt-1 whitespace-pre-line text-sm">{request.comment}</p>}
              </TableCell>
              <TableCell>
                <Link to={approvalPath(request.id)} className="hover:underline">
                  {request.policy_name}
                </Link>
                <div className="text-xs text-muted-foreground">
                  {t(`moments.${momentKey(request.moment)}`, { defaultValue: request.moment })}
                  {request.target_name && ` · ${request.target_name}`}
                </div>
              </TableCell>
              <TableCell className="hidden md:table-cell">
                {request.requested_by?.display_name ?? t('request.system')}
                <div className="text-xs text-muted-foreground">
                  {formatDateTime(request.requested_at, formatting)}
                </div>
              </TableCell>
              <TableCell className={cn('hidden sm:table-cell', overdue && 'font-medium text-destructive')}>
                {request.due_at ? formatDateTime(request.due_at, formatting) : '—'}
                {overdue && <div className="text-xs">{t('request.overdue')}</div>}
              </TableCell>
              <TableCell>
                <ApprovalStatusBadge status={request.status} />
              </TableCell>
              <TableCell className="text-right">
                <div className="flex justify-end">
                  <RequestActions request={request} />
                </div>
              </TableCell>
            </TableRow>
          )
        })}
      </TableBody>
    </Table>
  )
}
