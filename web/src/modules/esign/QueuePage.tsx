import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton } from '@/components/ui/skeleton'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import type { components } from '@/modules/esign/api-types'
import { ESIGN_KEY, esignKeys, fileDownloadUrl, formatDateTime, getRecordResource, useRecordFormatting, useRecordTypeName } from '@/sdk'

type QueuePageData = components['schemas']['Page_EsignQueueItem']

const GROUPS = ['pending', 'completed', 'failed'] as const

export function QueuePage() {
  const t = useModuleTranslation(ESIGN_KEY)
  const typeName = useRecordTypeName()
  const formatting = useRecordFormatting()
  const [group, setGroup] = useState<(typeof GROUPS)[number]>('pending')
  const [page, setPage] = useState(1)
  const queue = useQuery({
    queryKey: [...esignKeys.all, 'queue', group, page],
    queryFn: () => api.get<QueuePageData>('/v1/esign/queue', { query: { group, page } }),
  })
  const meta = queue.data?.meta
  const pages = meta ? Math.max(1, Math.ceil(meta.total / meta.per_page)) : 1

  return (
    <Page>
      <PageHeader title={t('queue.title')} description={t('queue.description')} />
      <div className="flex flex-wrap gap-2">
        {GROUPS.map((key) => (
          <Button key={key} variant={key === group ? 'default' : 'outline'} aria-pressed={key === group} onClick={() => { setGroup(key); setPage(1) }}>
            {t(`queue.group.${key}`)}
          </Button>
        ))}
      </div>
      {queue.isError ? (
        <ErrorState onRetry={() => void queue.refetch()} />
      ) : !queue.data ? (
        <Skeleton className="h-40" />
      ) : queue.data.data.length === 0 ? (
        <EmptyState title={t('queue.empty')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b text-left">
                <th className="p-2">{t('queue.record')}</th>
                <th className="p-2">{t('queue.file')}</th>
                <th className="p-2">{t('queue.status')}</th>
                <th className="p-2">{t('queue.updated')}</th>
                <th className="p-2" />
              </tr>
            </thead>
            <tbody>
              {queue.data.data.map(({ record_title, request }) => {
                const href = getRecordResource(request.record_type)?.detailPath?.(request.record_id)
                const title = record_title || typeName(request.record_type)
                return (
                  <tr key={request.id} className="border-b">
                    <td className="p-2">{href ? <Link className="underline" to={href}>{title}</Link> : title}</td>
                    <td className="p-2">{request.file_name}</td>
                    <td className="p-2"><Badge variant="outline">{t(`status.${request.status}`, { defaultValue: request.status })}</Badge></td>
                    <td className="p-2">{formatDateTime(request.updated_at, formatting)}</td>
                    <td className="p-2">
                      <a className="underline" href={fileDownloadUrl(request.signed_file_id ?? request.file_id)}>
                        {t(request.signed_file_id ? 'queue.signed' : 'queue.original')}
                      </a>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
      {pages > 1 && (
        <div className="flex items-center gap-3">
          <Button variant="outline" disabled={page <= 1} onClick={() => setPage(page - 1)}>{t('queue.previous')}</Button>
          <span className="text-sm text-muted-foreground">{t('queue.page', { page, pages })}</span>
          <Button variant="outline" disabled={page >= pages} onClick={() => setPage(page + 1)}>{t('queue.next')}</Button>
        </div>
      )}
    </Page>
  )
}
