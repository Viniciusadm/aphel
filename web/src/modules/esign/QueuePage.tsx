import { useQuery } from '@tanstack/react-query'
import { Download, FileSignature } from 'lucide-react'
import { useDeferredValue, useState } from 'react'
import { Link } from 'react-router'
import { api } from '@/api'
import { useSession } from '@/app/session/session-context'
import { ConfirmDialog, notifySuccess } from '@/components/feedback'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { SearchInput } from '@/components/ui/search-input'
import { Pagination } from '@/components/ui/pagination'
import { PaginationSummary } from '@/components/ui/pagination-summary'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ListSkeleton } from '@/features/settings/components/ListSkeleton'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import type { components } from '@/modules/esign/api-types'
import { ESIGN_KEY, SEND_PERMISSION, esignApi, esignKeys, fileDownloadUrl, formatDateTime, getRecordResource, useInvalidateEsign, useRecordFormatting, useRecordTypeName, type EsignRequest, type EsignRequestStatus } from '@/sdk'
import { EmailSignedDialog } from './EmailSignedDialog'
import { REQUEST_TONES } from './status'

type QueuePageData = components['schemas']['Page_EsignQueueItem']

const GROUPS = ['pending', 'completed', 'failed'] as const

export function QueuePage() {
  const t = useModuleTranslation(ESIGN_KEY)
  const typeName = useRecordTypeName()
  const formatting = useRecordFormatting()
  const [group, setGroup] = useState<(typeof GROUPS)[number]>('pending')
  const [page, setPage] = useState(1)
  const [search, setSearch] = useState('')
  const term = useDeferredValue(search.trim())
  const { hasPermission } = useSession()
  const canSend = hasPermission(SEND_PERMISSION)
  const invalidate = useInvalidateEsign()
  const [cancelling, setCancelling] = useState<EsignRequest | null>(null)
  const [emailing, setEmailing] = useState<EsignRequest | null>(null)
  const queue = useQuery({
    queryKey: [...esignKeys.all, 'queue', group, term, page],
    queryFn: () => api.get<QueuePageData>('/v1/esign/queue', { query: { group, search: term || undefined, page } }),
  })
  const meta = queue.data?.meta

  return (
    <Page>
      <PageHeader title={t('queue.title')} description={t('queue.description')} />
      <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
        <SegmentedControl
          aria-label={t('queue.status')}
          size="sm"
          value={group}
          onValueChange={(key) => { setGroup(key); setPage(1) }}
          options={GROUPS.map((key) => ({ value: key, label: t(`queue.group.${key}`) }))}
        />
        <SearchInput
          value={search}
          onValueChange={(value) => { setSearch(value); setPage(1) }}
          aria-label={t('queue.search')}
          placeholder={t('queue.search')}
          clearLabel={t('queue.clearSearch')}
          wrapperClassName="w-full md:max-w-sm"
        />
      </div>
      {queue.isError ? (
        <ErrorState onRetry={() => void queue.refetch()} />
      ) : !queue.data || !meta ? (
        <ListSkeleton />
      ) : queue.data.data.length === 0 ? (
        <EmptyState icon={FileSignature} title={t('queue.empty')} />
      ) : (
        <>
          <PaginationSummary page={page} perPage={meta.per_page} total={meta.total} />
          <Table>
            <caption className="sr-only">{t('queue.title')}</caption>
            <TableHeader>
              <TableRow>
                <TableHead scope="col">{t('queue.record')}</TableHead>
                <TableHead scope="col" className="hidden md:table-cell">{t('queue.file')}</TableHead>
                <TableHead scope="col">{t('queue.status')}</TableHead>
                <TableHead scope="col" className="hidden lg:table-cell">{t('queue.updated')}</TableHead>
                <TableHead scope="col"><span className="sr-only">{t('queue.actions')}</span></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {queue.data.data.map(({ record_title, request }) => {
                const href = getRecordResource(request.record_type)?.detailPath?.(request.record_id)
                const title = record_title || typeName(request.record_type)
                return (
                  <TableRow key={request.id}>
                    <TableCell>
                      <div className="grid gap-0.5">
                        {href ? <Link className="font-medium underline-offset-2 hover:underline" to={href}>{title}</Link> : <span className="font-medium">{title}</span>}
                        <span className="text-xs break-all text-muted-foreground md:hidden">{request.file_name}</span>
                      </div>
                    </TableCell>
                    <TableCell className="hidden break-all md:table-cell">{request.file_name}</TableCell>
                    <TableCell><Badge tone={REQUEST_TONES[request.status as EsignRequestStatus] ?? 'neutral'}>{t(`status.${request.status}`, { defaultValue: request.status })}</Badge></TableCell>
                    <TableCell className="hidden whitespace-nowrap text-muted-foreground lg:table-cell">{formatDateTime(request.updated_at, formatting)}</TableCell>
                    <TableCell>
                      <div className="flex flex-wrap items-center justify-end gap-2">
                        <Button asChild size="sm" variant="ghost">
                          <a href={fileDownloadUrl(request.signed_file_id ?? request.file_id)}>
                            <Download aria-hidden />
                            {t(request.signed_file_id ? 'queue.signed' : 'queue.original')}
                          </a>
                        </Button>
                        {canSend && request.signed_file_id && (
                          <Button size="sm" variant="outline" onClick={() => setEmailing(request as EsignRequest)}>{t('email.action')}</Button>
                        )}
                        {canSend && ['sent', 'queued'].includes(request.status) && (
                          <Button size="sm" variant="outline" onClick={() => setCancelling(request as EsignRequest)}>{t('deal.cancel')}</Button>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
          <Pagination page={page} perPage={meta.per_page} total={meta.total} onPageChange={setPage} />
        </>
      )}
      {emailing && <EmailSignedDialog request={emailing} onClose={() => setEmailing(null)} />}
      <ConfirmDialog
        open={cancelling !== null}
        onOpenChange={(open) => !open && setCancelling(null)}
        title={t('confirmCancel.title')}
        description={t('confirmCancel.description', { name: cancelling?.file_name ?? '' })}
        confirmLabel={t('confirmCancel.confirm')}
        variant="destructive"
        onConfirm={async () => {
          if (!cancelling) return
          await esignApi.cancel(cancelling.id)
          notifySuccess(t('deal.cancelled'))
          await invalidate()
        }}
      />
    </Page>
  )
}
