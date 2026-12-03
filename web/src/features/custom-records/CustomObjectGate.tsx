import { SearchX } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { Button } from '@/components/ui/button'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { useEntities } from '@/sdk/entities'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { useCustomObjects } from './api'
import { registerCustomObjectResources, type CustomObject } from './resources'

export interface CustomObjectGateProps {
  children: (object: CustomObject) => ReactNode
}

export function CustomObjectGate({ children }: CustomObjectGateProps) {
  const { t } = useTranslation('objects')
  const { key = '' } = useParams()
  const objects = useCustomObjects()
  const entities = useEntities()

  if (objects.isPending || entities.isPending) {
    return (
      <Page aria-busy="true">
        <span className="sr-only">{t('records.loading')}</span>
        <PageHeader
          icon={<Skeleton className="mt-0.5 size-9 shrink-0 rounded-md" />}
          title={<span className="inline-block h-5 w-48 animate-pulse rounded-md bg-muted align-middle" />}
          description={<SkeletonLine line="h-5" className="h-3.5 w-72" />}
        />
        <div className="grid min-w-0 gap-3">
        <div className="flex h-9 items-center gap-2">
          <Skeleton className="h-(--control-height-sm) w-32" />
          <Skeleton className="h-(--control-height-sm) w-56" />
          <Skeleton className="h-(--control-height-sm) w-20" />
          <span className="flex-1" />
          <Skeleton className="h-(--control-height-sm) w-48" />
        </div>
        <SkeletonLine line="h-4" className="h-3 w-16" />
        <div className="overflow-hidden rounded-lg border">
          <div className="h-11.25 bg-muted/50" />
          {Array.from({ length: 8 }, (_, index) => (
            <div key={index} className="flex h-11.75 items-center gap-8 border-t px-4">
              <Skeleton className="size-4 rounded-sm" />
              <Skeleton className="h-4 w-60" />
              <Skeleton className="h-4 w-28" />
              <Skeleton className="h-4 w-20" />
            </div>
          ))}
        </div>
        </div>
      </Page>
    )
  }
  if (objects.isError) return <ErrorState title={t('records.loadError')} onRetry={() => void objects.refetch()} />

  registerCustomObjectResources(objects.data, entities.data ?? [])
  const object = objects.data.find((item) => item.key === key)
  if (!object) {
    return (
      <EmptyState
        icon={SearchX}
        title={t('records.notFoundTitle')}
        description={t('records.notFoundDescription')}
        action={
          <Button variant="outline" asChild>
            <Link to="/">{t('records.goHome')}</Link>
          </Button>
        }
      />
    )
  }
  return <>{children(object)}</>
}
