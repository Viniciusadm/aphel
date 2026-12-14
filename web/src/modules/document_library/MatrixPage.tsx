import { AlertCircle, ArrowLeft, CheckCircle2, ChevronLeft, ChevronRight, Clock, Download, ExternalLink, FileCheck2, type LucideIcon } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { PageShapeSkeleton } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { NativeSelect } from '@/components/ui/native-select'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { PaginationSummary } from '@/components/ui/pagination-summary'
import { SearchInput } from '@/components/ui/search-input'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { ListSkeleton } from '@/sdk/settings'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { cn } from '@/lib/utils'
import { formatDate, recordDetailHref, useRecordFormatting, useRecordTypeName } from '@/sdk'
import { DOCUMENT_LIBRARY_KEY, documentFileUrl, useDocumentTypes, useMatrix, useMatrixCount, type DocumentType, type MatrixRow } from './api'
import { UnstyledButton } from '@/components/ui/unstyled-button'

type Filter = '' | 'expired' | 'expiring' | 'missing'
type Cell = MatrixRow['cells'][number]
type Tone = 'danger' | 'warning' | 'success' | 'muted'
type Group = 'attention' | 'valid' | 'missing'

interface Entry {
  kind: DocumentType
  cell: Cell
  tone: Tone
  days: number | null
}

const FILTERS: Filter[] = ['', 'expired', 'expiring', 'missing']
const DAY = 86_400_000
const DOCUMENTS_TAB = 'document_library.documents'
const ORDER: Record<string, number> = { expired: 0, due_5: 1, due_15: 2, expiring: 3, valid: 4, missing: 5 }

const FILTER_TONES: Record<Filter, string> = {
  '': 'border-primary/40 bg-primary/5',
  expired: 'border-destructive/50 bg-destructive/5',
  expiring: 'border-warning/60 bg-warning/10',
  missing: 'border-foreground/30 bg-muted/60',
}

const FILTER_NUMBERS: Record<Filter, string> = {
  '': 'text-foreground',
  expired: 'text-destructive',
  expiring: 'text-warning',
  missing: 'text-foreground',
}

const TONE_TEXT: Record<Tone, string> = {
  danger: 'text-destructive',
  warning: 'text-warning',
  success: 'text-success',
  muted: 'text-muted-foreground',
}

const TONE_BACKGROUND: Record<Tone, string> = {
  danger: 'bg-destructive/10 text-destructive',
  warning: 'bg-warning/15 text-warning',
  success: 'bg-success/10 text-success',
  muted: 'bg-muted text-muted-foreground',
}

function daysUntil(date: string | null | undefined): number | null {
  if (!date) return null
  const [year, month, day] = date.split('-').map(Number)
  const today = new Date()
  return Math.round((Date.UTC(year, month - 1, day) - Date.UTC(today.getFullYear(), today.getMonth(), today.getDate())) / DAY)
}

function toneOf(situation: string): Tone {
  if (situation === 'expired' || situation === 'due_5') return 'danger'
  if (situation === 'due_15' || situation === 'expiring') return 'warning'
  if (situation === 'valid') return 'success'
  return 'muted'
}

const TONE_ICONS: Record<Tone, LucideIcon> = {
  danger: AlertCircle,
  warning: Clock,
  success: CheckCircle2,
  muted: FileCheck2,
}

function groupOf(entry: Entry): Group {
  if (entry.tone === 'success') return 'valid'
  if (entry.tone === 'muted') return 'missing'
  return 'attention'
}

function entriesOf(row: MatrixRow, columns: DocumentType[]): Entry[] {
  return columns
    .flatMap((kind) => {
      const cell = row.cells.find((item) => item.document_type_id === kind.id)
      return cell ? [{ kind, cell, tone: toneOf(cell.situation), days: daysUntil(cell.expires_on) }] : []
    })
    .sort((left, right) => (ORDER[left.cell.situation] ?? 9) - (ORDER[right.cell.situation] ?? 9) || (left.days ?? 0) - (right.days ?? 0))
}

function tally(entries: Entry[]): Record<Group, number> {
  const counts: Record<Group, number> = { attention: 0, valid: 0, missing: 0 }
  for (const entry of entries) counts[groupOf(entry)] += 1
  return counts
}

function SummaryCard({ filter, active, count, onSelect }: { filter: Filter; active: boolean; count: number | undefined; onSelect: () => void }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  return (
    <UnstyledButton
      aria-pressed={active}
      onClick={onSelect}
      className={cn(
        'grid gap-1 rounded-xl border bg-card px-4 py-3 text-left transition-colors outline-none hover:bg-accent/40 focus-visible:ring-[3px] focus-visible:ring-ring/50',
        active && FILTER_TONES[filter],
      )}
    >
      <span className="text-sm text-muted-foreground">{t(`matrix.cards.${filter || 'all'}`)}</span>
      {count === undefined ? (
        <SkeletonLine line="h-9" className="h-7 w-12" />
      ) : (
        <span className={cn('text-3xl leading-9 font-semibold tabular-nums', count > 0 && FILTER_NUMBERS[filter])}>{count}</span>
      )}
    </UnstyledButton>
  )
}

function CountChip({ tone, children }: { tone: Tone; children: string }) {
  return <span className={cn('inline-flex h-5 items-center rounded px-1.5 text-xs font-medium whitespace-nowrap', TONE_BACKGROUND[tone])}>{children}</span>
}

function RowCounts({ entries }: { entries: Entry[] }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const expired = entries.filter((entry) => entry.tone === 'danger').length
  const expiring = entries.filter((entry) => entry.tone === 'warning').length
  const counts = tally(entries)
  return (
    <span className="flex flex-wrap gap-1">
      {expired > 0 && <CountChip tone="danger">{t('matrix.count.expired', { count: expired })}</CountChip>}
      {expiring > 0 && <CountChip tone="warning">{t('matrix.count.expiring', { count: expiring })}</CountChip>}
      {counts.valid > 0 && <CountChip tone="success">{t('matrix.count.valid', { count: counts.valid })}</CountChip>}
      {counts.missing > 0 && <CountChip tone="muted">{t('matrix.count.missing', { count: counts.missing })}</CountChip>}
    </span>
  )
}

function statusText(entry: Entry, t: ReturnType<typeof useModuleTranslation>, date: string | null): string {
  if (entry.cell.situation === 'missing') return t('matrix.cell.missing')
  if (entry.cell.situation === 'expired' || (entry.days !== null && entry.days < 0)) return date ? t('matrix.menu.expiredOn', { date }) : t('matrix.cell.expired')
  if (entry.tone !== 'success' && entry.days !== null) {
    const when = entry.days === 0 ? t('matrix.cell.today') : t('matrix.cell.dueIn', { count: entry.days })
    return date ? `${when} · ${date}` : when
  }
  return date ? t('matrix.menu.validUntil', { date }) : t('matrix.cell.valid')
}

function CertificateRow({ entry, recordTitle }: { entry: Entry; recordTitle: string }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const formatting = useRecordFormatting()
  const Icon = TONE_ICONS[entry.tone]
  const date = entry.cell.expires_on ? formatDate(entry.cell.expires_on, formatting) : null
  const documentId = entry.cell.document_id
  return (
    <li className="flex flex-wrap items-center gap-3 px-4 py-3">
      <span className={cn('inline-flex size-8 shrink-0 items-center justify-center rounded-full', TONE_BACKGROUND[entry.tone])}>
        <Icon className="size-4" aria-hidden="true" />
      </span>
      <div className="grid min-w-0 flex-1 gap-0.5">
        <span className="font-medium">{entry.kind.name}</span>
        <span className={cn('text-sm', TONE_TEXT[entry.tone])}>{statusText(entry, t, date)}</span>
      </div>
      {documentId && (
        <div className="flex items-center gap-2">
          <Button asChild size="sm" variant="outline">
            <a href={documentFileUrl(documentId)} target="_blank" rel="noreferrer" aria-label={t('matrix.actions.open', { name: entry.kind.name, record: recordTitle })}>
              <ExternalLink aria-hidden="true" />
              {t('matrix.menu.open')}
            </a>
          </Button>
          <Button asChild size="sm" variant="outline">
            <a href={documentFileUrl(documentId)} download aria-label={t('matrix.actions.download', { name: entry.kind.name, record: recordTitle })}>
              <Download aria-hidden="true" />
              {t('matrix.menu.download')}
            </a>
          </Button>
        </div>
      )}
    </li>
  )
}

function Section({ title, count, children }: { title: string; count: number; children: ReactNode }) {
  if (count === 0) return null
  return (
    <section className="grid gap-2" aria-label={title}>
      <h3 className="flex items-center gap-2 px-1 text-sm font-semibold">
        {title}
        <span className="text-muted-foreground tabular-nums">{count}</span>
      </h3>
      {children}
    </section>
  )
}

function RecordPanel({ row, columns, recordType, onBack }: { row: MatrixRow; columns: DocumentType[]; recordType: string; onBack: () => void }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const entries = entriesOf(row, columns)
  const groups = { attention: entries.filter((entry) => groupOf(entry) === 'attention'), valid: entries.filter((entry) => groupOf(entry) === 'valid'), missing: entries.filter((entry) => groupOf(entry) === 'missing') }
  const href = recordDetailHref(recordType, row.record_id)
  return (
    <div className="grid content-start gap-5">
      <Button variant="ghost" size="sm" className="w-fit md:hidden" onClick={onBack}>
        <ArrowLeft aria-hidden="true" />
        {t('matrix.back')}
      </Button>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="grid min-w-0 gap-1">
          <h2 className="text-lg font-semibold">{row.title}</h2>
          <p className="text-sm text-muted-foreground">{t('matrix.progress', { valid: groups.valid.length, total: entries.length })}</p>
        </div>
        {href && (
          <Button asChild size="sm" variant="outline">
            <Link to={`${href}?tab=${DOCUMENTS_TAB}`}>{t('matrix.openRecord')}</Link>
          </Button>
        )}
      </div>
      <Section title={t('matrix.groups.attention')} count={groups.attention.length}>
        <ul className="divide-y rounded-xl border bg-card">
          {groups.attention.map((entry) => (
            <CertificateRow key={entry.kind.id} entry={entry} recordTitle={row.title} />
          ))}
        </ul>
      </Section>
      <Section title={t('matrix.groups.valid')} count={groups.valid.length}>
        <ul className="divide-y rounded-xl border bg-card">
          {groups.valid.map((entry) => (
            <CertificateRow key={entry.kind.id} entry={entry} recordTitle={row.title} />
          ))}
        </ul>
      </Section>
      <Section title={t('matrix.groups.missing')} count={groups.missing.length}>
        <ul className="grid gap-x-4 rounded-xl border bg-card px-4 py-2 sm:grid-cols-2">
          {groups.missing.map((entry) => (
            <li key={entry.kind.id} className="flex items-center gap-2 py-1.5 text-sm text-muted-foreground">
              <span aria-hidden="true">—</span>
              <span className="min-w-0">{entry.kind.name}</span>
            </li>
          ))}
        </ul>
      </Section>
    </div>
  )
}

function ListSkeletonRows({ rows }: { rows: number }) {
  return (
    <div aria-busy="true" className="divide-y">
      {Array.from({ length: rows }, (_, index) => (
        <div key={index} className="grid gap-1.5 px-4 py-3">
          <SkeletonLine line="h-5" className="h-3.5 w-48" />
          <div className="flex gap-1">
            <Skeleton className="h-5 w-16" />
            <Skeleton className="h-5 w-20" />
          </div>
        </div>
      ))}
    </div>
  )
}

export function MatrixPage() {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const typeName = useRecordTypeName()
  const types = useDocumentTypes()
  const expected = (types.data ?? []).filter((kind) => kind.is_active && kind.is_expected)
  const recordTypes = [...new Set(expected.flatMap((kind) => kind.record_types))]
  const [chosen, setChosen] = useState('')
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState<Filter>('')
  const [page, setPage] = useState(1)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [showDetail, setShowDetail] = useState(false)
  const recordType = chosen || recordTypes[0] || ''
  const matrix = useMatrix(recordType, search, filter, page)
  const counts = {
    '': useMatrixCount(recordType, search, '').data,
    expired: useMatrixCount(recordType, search, 'expired').data,
    expiring: useMatrixCount(recordType, search, 'expiring').data,
    missing: useMatrixCount(recordType, search, 'missing').data,
  } satisfies Record<Filter, number | undefined>
  const columns = expected.filter((kind) => kind.record_types.includes(recordType))
  const meta = matrix.data?.meta
  const rows = matrix.data?.data ?? []
  const selected = rows.find((row) => row.record_id === selectedId) ?? rows[0]
  const pages = meta ? Math.max(1, Math.ceil(meta.total / meta.per_page)) : 1

  const reset = () => {
    setPage(1)
    setSelectedId(null)
  }

  return (
    <Page>
      <PageHeader title={t('matrix.title')} description={t('matrix.description')} />
      {types.isPending ? (
        <ListSkeleton />
      ) : types.isError ? (
        <ErrorState onRetry={() => void types.refetch()} />
      ) : expected.length === 0 ? (
        <EmptyState icon={FileCheck2} title={t('matrix.empty')} />
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4" role="group" aria-label={t('matrix.filter')}>
            {FILTERS.map((value) => (
              <SummaryCard
                key={value || 'all'}
                filter={value}
                active={filter === value}
                count={counts[value]}
                onSelect={() => {
                  setFilter(filter === value ? '' : value)
                  reset()
                }}
              />
            ))}
          </div>
          <div className="grid min-w-0 items-start gap-4 md:grid-cols-[22rem_minmax(0,1fr)]">
            <div className={cn('min-w-0 overflow-hidden rounded-xl border bg-card md:sticky md:top-4 md:block', showDetail && selected ? 'hidden' : 'block')}>
              <div className="grid gap-2 border-b p-3">
                <SearchInput
                  value={search}
                  placeholder={t('matrix.search')}
                  aria-label={t('matrix.search')}
                  onValueChange={(value) => {
                    setSearch(value)
                    reset()
                  }}
                />
                {recordTypes.length > 1 && (
                  <NativeSelect
                    aria-label={t('matrix.kind')}
                    value={recordType}
                    onValueChange={(value) => {
                      setChosen(value)
                      reset()
                    }}
                  >
                    {recordTypes.map((key) => (
                      <option key={key} value={key}>
                        {typeName(key)}
                      </option>
                    ))}
                  </NativeSelect>
                )}
              </div>
              {matrix.isError ? (
                <ErrorState className="p-4" onRetry={() => void matrix.refetch()} />
              ) : !matrix.data || !meta ? (
                <ListSkeletonRows rows={8} />
              ) : rows.length === 0 ? (
                <p className="p-6 text-center text-sm text-muted-foreground">{t(filter ? `matrix.none.${filter}` : 'matrix.noRows')}</p>
              ) : (
                <>
                  <ul className="scroll-smooth-thin max-h-[calc(100dvh-22rem)] divide-y overflow-y-auto" aria-label={typeName(recordType)}>
                    {rows.map((row) => {
                      const active = row.record_id === selected?.record_id
                      return (
                        <li key={row.record_id}>
                          <UnstyledButton
                            aria-current={active ? 'true' : undefined}
                            onClick={() => {
                              setSelectedId(row.record_id)
                              setShowDetail(true)
                            }}
                            className={cn(
                              'grid w-full gap-1.5 px-4 py-3 text-left outline-none hover:bg-accent/40 focus-visible:bg-accent/40 focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset',
                              active && 'bg-accent hover:bg-accent',
                            )}
                          >
                            <span className="truncate font-medium">{row.title}</span>
                            <RowCounts entries={entriesOf(row, columns)} />
                          </UnstyledButton>
                        </li>
                      )
                    })}
                  </ul>
                  <div className="flex items-center justify-between gap-2 border-t px-3 py-2">
                    <PaginationSummary page={page} perPage={meta.per_page} total={meta.total} />
                    {pages > 1 && (
                      <div className="flex gap-1">
                        <Button size="icon" variant="ghost" className="size-8" disabled={page <= 1} aria-label={t('matrix.previousPage')} onClick={() => { setPage(page - 1); setSelectedId(null) }}>
                          <ChevronLeft />
                        </Button>
                        <Button size="icon" variant="ghost" className="size-8" disabled={page >= pages} aria-label={t('matrix.nextPage')} onClick={() => { setPage(page + 1); setSelectedId(null) }}>
                          <ChevronRight />
                        </Button>
                      </div>
                    )}
                  </div>
                </>
              )}
            </div>
            <div className={cn('min-w-0 md:block', showDetail && selected ? 'block' : 'hidden')}>
              {selected ? (
                <RecordPanel row={selected} columns={columns} recordType={recordType} onBack={() => setShowDetail(false)} />
              ) : !matrix.data ? (
                <PageShapeSkeleton>
                  <Skeleton className="h-96 w-full rounded-xl" />
                </PageShapeSkeleton>
              ) : null}
            </div>
          </div>
        </>
      )}
    </Page>
  )
}
