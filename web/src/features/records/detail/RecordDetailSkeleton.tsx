import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useLocation, useSearchParams } from 'react-router'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { tabsListVariants, tabsTriggerVariants } from '@/components/ui/tabs-variants'
import { cn } from '@/lib/utils'
import { recordsKeys } from '../api'
import { activeFields, findField, getFieldValue, isReadOnlyField } from '../fields'
import type { RecordItem } from '../types'
import { readCachedSchema } from '../schema-cache'
import type { RecordBackLink } from './RecordHeader'
import { DEFAULT_READ_ONLY_FIELD_KEYS } from './types'
import { readRecordShape, type RecordShapeField } from './record-shape'

const DEFAULT_FIELDS = 8
const MAX_FIELDS = 16
const WIDE_TYPES = new Set(['long_text', 'rich_text', 'multi_select'])

interface SkeletonField {
  wide: boolean
  readOnly: boolean
}
const TABS = ['w-16', 'w-12', 'w-14', 'w-18']

export interface RecordDetailSkeletonProps {
  recordType: string
  recordId: string
  back?: RecordBackLink
  fieldKeys?: string[]
  readOnlyFieldKeys?: string[]
  buttons: number
}

function isEmpty(value: unknown): boolean {
  return value === null || value === undefined || value === '' || (Array.isArray(value) && value.length === 0)
}

function skeletonFields(
  recordType: string,
  fieldKeys: string[] | undefined,
  readOnlyKeys: string[],
  record: RecordItem | undefined,
): SkeletonField[] {
  const schema = readCachedSchema(recordType)
  if (!schema) return Array.from({ length: Math.min(fieldKeys?.length ?? DEFAULT_FIELDS, MAX_FIELDS) }, () => ({ wide: false, readOnly: false }))
  const fields = fieldKeys
    ? fieldKeys.flatMap((key) => {
        const field = findField(schema, key)
        return field && field.is_active ? [field] : []
      })
    : activeFields(schema)
  return fields
    .filter((field) => !(record && readOnlyKeys.includes(field.key) && isEmpty(getFieldValue(record, field))))
    .slice(0, MAX_FIELDS)
    .map((field) => ({
      wide: WIDE_TYPES.has(field.field_type),
      readOnly: readOnlyKeys.includes(field.key) || isReadOnlyField(field),
    }))
}

function FieldItemSkeleton({ field, columns }: { field: RecordShapeField; columns: 1 | 2 }) {
  return (
    <div className={cn('grid min-w-0 gap-1', columns === 2 && field.wide && 'md:col-span-2')}>
      <SkeletonLine line="h-4" className="h-3 w-24" />
      <div className="flex min-w-0 items-center" style={{ height: Math.max(field.height - 20, 16) }}>
        <Skeleton className={cn('h-4 max-w-full', field.wide ? 'w-96' : 'w-40')} />
      </div>
    </div>
  )
}

function OverviewSectionSkeleton({ height }: { height: number }) {
  return (
    <section className="grid min-w-0 content-start gap-4 overflow-hidden rounded-xl border bg-card p-4 sm:p-5" style={{ height }}>
      <div className="flex min-h-11 items-center justify-between gap-3">
        <SkeletonLine line="h-6" className="h-4 w-36" />
        <SkeletonLine line="h-5" className="h-3.5 w-16" />
      </div>
      <Skeleton className="min-h-0 w-full" style={{ height: Math.max(height - 110, 0) }} />
    </section>
  )
}

export function RecordDetailSkeleton({ recordType, recordId, back, fieldKeys, readOnlyFieldKeys = DEFAULT_READ_ONLY_FIELD_KEYS, buttons }: RecordDetailSkeletonProps) {
  const { t } = useTranslation('records-detail')
  const queryClient = useQueryClient()
  const listed = queryClient
    .getQueriesData<{ data?: unknown }>({ queryKey: recordsKeys.list(recordType) })
    .flatMap(([, page]) => (Array.isArray(page?.data) ? (page.data as RecordItem[]) : []))
    .find((item) => item.id === recordId)
  const fields = skeletonFields(recordType, fieldKeys, readOnlyFieldKeys, listed)
  const location = useLocation()
  const [params] = useSearchParams()
  const shape = readRecordShape(recordType)
  const activeTab = params.get('tab')
  const onOverview = activeTab === null || activeTab === 'overview'
  const returnTo = (location.state as { returnTo?: unknown } | null)?.returnTo
  const link = back && typeof returnTo === 'string' && returnTo.startsWith('/') && !returnTo.startsWith('//') ? { ...back, to: returnTo } : back
  return (
    <Page aria-busy="true">
      <span className="sr-only">{t('states.loading')}</span>
      <PageHeader
        back={link && { ...link, label: link.label ?? t('header.back') }}
        title={<span className="inline-block h-5 w-64 max-w-full animate-pulse rounded-md bg-muted align-middle" />}
        description={
          shape?.subtitleHeight === 0 ? undefined : (
            <div className="flex items-center" style={{ height: shape?.subtitleHeight ?? 24 }}>
              <Skeleton className="h-4 w-40" />
            </div>
          )
        }
        actions={
          shape
            ? shape.buttons.map((width, index) => <Skeleton key={index} className="h-(--control-height-sm)" style={{ width }} />)
            : Array.from({ length: buttons }, (_, index) => (
                <Skeleton key={index} className={cn('h-(--control-height-sm)', index === 0 ? 'w-24' : 'w-20')} />
              ))
        }
      />
      {shape ? (
        <div
          className={cn(
            'grid min-w-0 items-start gap-4 sm:gap-6',
            shape.sidebar && 'lg:grid-cols-[minmax(0,1fr)_17rem] xl:grid-cols-[minmax(0,1fr)_20rem]',
          )}
        >
          <div className="grid min-w-0 gap-5">
            <div className={cn(tabsListVariants({ variant: 'line' }), 'flex-wrap items-center')} style={{ height: shape.tabsHeight }}>
              {shape.tabs.map((width, index) => (
                <span key={index} className={cn(tabsTriggerVariants({ variant: 'line' }), 'justify-center')} style={{ width }}>
                  <Skeleton className="h-4 w-3/4" />
                </span>
              ))}
            </div>
            {onOverview &&
              (shape.sections.length > 0 ? (
                <div className="grid min-w-0 gap-6">
                  {shape.sections.map((height, index) => (
                    <OverviewSectionSkeleton key={index} height={height} />
                  ))}
                </div>
              ) : (
                <div className="grid content-start gap-3 rounded-lg border bg-card p-4">
                  <div className={cn('grid gap-3', shape.columns === 2 && 'md:grid-cols-2 md:gap-x-8')}>
                    {shape.fields.map((field, index) => (
                      <FieldItemSkeleton key={index} field={field} columns={shape.columns} />
                    ))}
                  </div>
                </div>
              ))}
          </div>
          {shape.sidebar && (
            <aside className="min-w-0 lg:sticky lg:top-20">
              <div className="grid content-start gap-3 rounded-lg border bg-card p-4">
                <SkeletonLine line="h-5" className="h-3.5 w-16" />
                <div className="grid gap-3">
                  {shape.sidebar.map((field, index) => (
                    <FieldItemSkeleton key={index} field={field} columns={1} />
                  ))}
                </div>
              </div>
            </aside>
          )}
        </div>
      ) : (
      <div className="grid min-w-0 gap-5">
        <div className={cn(tabsListVariants({ variant: 'line' }), 'flex-wrap items-center')}>
          {TABS.map((width, index) => (
            <span key={index} className={tabsTriggerVariants({ variant: 'line' })}>
              <SkeletonLine line="h-6" className={cn('h-4', width)} />
            </span>
          ))}
        </div>
        <div className="grid content-start gap-3 rounded-lg border bg-card p-4">
          <div className="grid gap-3 md:grid-cols-2 md:gap-x-8">
            {fields.map((field, index) => (
              <div key={index} className={cn('grid min-w-0 gap-1', field.wide && 'md:col-span-2')}>
                <SkeletonLine line="h-4" className="h-3 w-24" />
                <SkeletonLine line={field.readOnly ? 'h-6' : 'h-8'} className={cn('h-4 max-w-full', field.wide ? 'w-96' : 'w-40')} />
              </div>
            ))}
          </div>
        </div>
      </div>
      )}
    </Page>
  )
}
