import { PageHeader } from '@/components/ui/page-header'
import { BarChart3, Building2, Plus, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { EmptyStateSkeleton, SkeletonLine } from '@/components/ui/skeleton'
import { readStorage, writeStorage } from '@/lib/storage'
import { formatDateTime, NativeSelect, useRecordFormatting } from '@/sdk'
import { useReports, useReportEntities } from './api'

const CARDS_KEY = 'aphel.reports.saved-cards'
const DEFAULT_CARDS = 3
const MAX_CARDS = 12

export function SavedReportsPage() {
  const { t } = useTranslation('reports', { keyPrefix: 'builder' })
  const entities = useReportEntities()
  const formatting = useRecordFormatting()
  const reports = useReports()
  const [recordType, setRecordType] = useState('')
  const allowedTypes = entities.data ?? []
  const loadedCards = reports.data?.length
  useEffect(() => {
    if (loadedCards !== undefined) writeStorage(CARDS_KEY, String(loadedCards))
  }, [loadedCards])
  const storedCards = Number(readStorage(CARDS_KEY) ?? DEFAULT_CARDS)
  const skeletonCards = Math.min(Number.isFinite(storedCards) ? storedCards : DEFAULT_CARDS, MAX_CARDS)
  const visible = (reports.data ?? []).filter((report) => !recordType || report.record_type === recordType)

  return (
    <>
      <PageHeader title={t('list.title')} description={t('list.description')} back={{ to: '/reports', label: t('list.back') }} actions={
        entities.isPending ? (
          <Button size="sm" disabled>
            <Plus aria-hidden="true" />
            {t('list.create')}
          </Button>
        ) : allowedTypes.length > 0 ? (
          <Button asChild size="sm">
            <Link to="/reports/saved/new">
              <Plus aria-hidden="true" />
              {t('list.create')}
            </Link>
          </Button>
        ) : undefined
      } />
      <div className="max-w-xs">
        <NativeSelect className="w-full" aria-label={t('list.filter')} value={recordType} onChange={(event) => setRecordType(event.target.value)}>
          <option value="">{t('list.allModules')}</option>
          {allowedTypes.map((type) => (
            <option key={type.recordType} value={type.recordType}>
              {type.label}
            </option>
          ))}
        </NativeSelect>
      </div>
      {reports.isPending &&
        (skeletonCards === 0 ? (
          <EmptyStateSkeleton action={entities.isPending || allowedTypes.length > 0} descriptionLines={2} />
        ) : (
          <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" aria-busy="true">
            {Array.from({ length: skeletonCards }, (_, index) => (
              <li key={index}>
                <Card className="grid h-full gap-2 p-4">
                  <SkeletonLine line="h-6" className="h-4 w-48 max-w-full" />
                  <SkeletonLine line="h-5" className="h-3.5 w-3/4" />
                  <SkeletonLine line="mt-auto h-4" className="h-3 w-56 max-w-full" />
                </Card>
              </li>
            ))}
          </ul>
        ))}
      {reports.isError && <ErrorState onRetry={() => reports.refetch()} />}
      {reports.isSuccess && visible.length === 0 && (
        <EmptyState
          icon={BarChart3}
          title={t('list.emptyTitle')}
          description={t('list.emptyDescription')}
          action={
            allowedTypes.length > 0 ? (
              <Button asChild size="sm">
                <Link to="/reports/saved/new">{t('list.create')}</Link>
              </Button>
            ) : undefined
          }
        />
      )}
      {reports.isSuccess && visible.length > 0 && (
        <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {visible.map((report) => (
            <li key={report.id}>
              <Card className="h-full transition-colors hover:bg-accent/40">
                <Link to={`/reports/saved/${report.id}`} className="grid h-full gap-2 p-4 outline-none focus-visible:ring-2 focus-visible:ring-ring">
                  <div className="flex items-start justify-between gap-2">
                    <p className="min-w-0 font-medium break-words">{report.name}</p>
                    {report.visibility === 'team' && <Users className="size-4 shrink-0 text-muted-foreground" aria-label={t('visibility.team')} />}
                    {report.visibility === 'organization' && (
                      <Building2 className="size-4 shrink-0 text-muted-foreground" aria-label={t('visibility.organization')} />
                    )}
                  </div>
                  {report.description && <p className="line-clamp-2 text-sm text-muted-foreground">{report.description}</p>}
                  <p className="mt-auto text-xs text-muted-foreground">
                    {t('list.meta', {
                      module: allowedTypes.find((entity) => entity.recordType === report.record_type)?.label ?? report.record_type,
                      visualization: t(`visualizations.${report.visualization}`),
                      date: formatDateTime(report.updated_at, formatting),
                    })}
                  </p>
                </Link>
              </Card>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
