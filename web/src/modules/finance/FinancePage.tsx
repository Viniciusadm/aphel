import { Plus } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { Button } from '@/components/ui/button'
import { ErrorState } from '@/components/ui/error-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { SkeletonLine } from '@/components/ui/skeleton'
import { readStorage, writeStorage } from '@/lib/storage'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { type FilterNode, type RecordListPreset, RecordFormDialog, RecordListView, formatCurrency, useRecordFormatting } from '@/sdk'
import { useSummary } from './api'
import { ENTRY_LAYOUT, ENTRY_RECORD_TYPE, FINANCE_KEY, FINANCE_MANAGE, entryPath } from './resource'
import { PageAction } from '@/components/ui/page-action'

const OPEN: FilterNode = { field: 'status', operator: 'in', value: ['open', 'partial'] }

const PRESETS: Record<string, FilterNode | null> = {
  receivable: { op: 'and', conditions: [OPEN, { field: 'direction', operator: 'eq', value: 'in' }] },
  overdue: { op: 'and', conditions: [OPEN, { field: 'overdue', operator: 'eq', value: true }] },
  payable: { op: 'and', conditions: [OPEN, { field: 'direction', operator: 'eq', value: 'out' }] },
  paid: { field: 'status', operator: 'eq', value: 'paid' },
  all: null,
}

function year(offset = 0) {
  return new Date().getFullYear() + offset
}

const MONTHS_KEY = 'aphel.finance.summary-months'
const DEFAULT_MONTHS = 4

export function FinancePage() {
  const t = useModuleTranslation(FINANCE_KEY)
  const navigate = useNavigate()
  const { hasPermission } = useSession()
  const formatting = useRecordFormatting()
  const [creating, setCreating] = useState(false)
  const summary = useSummary(`${year()}-01`, `${year()}-12`)
  const loadedMonths = summary.data?.length
  useEffect(() => {
    if (loadedMonths !== undefined) writeStorage(MONTHS_KEY, String(loadedMonths))
  }, [loadedMonths])
  const skeletonMonths = Number(readStorage(MONTHS_KEY) ?? DEFAULT_MONTHS) || 0
  const presets: RecordListPreset[] = Object.entries(PRESETS).map(([key, filter]) => ({
    key,
    label: t(`presets.${key}`),
    filter,
    emptyTitle: t('list.emptyTitle'),
    emptyDescription: t('list.emptyDescription'),
  }))
  const money = (value: number) => formatCurrency(value, formatting)
  const totals = useMemo(
    () =>
      (summary.data ?? []).reduce(
        (sum, month) => ({
          receivable: sum.receivable + month.receivable,
          received: sum.received + month.received,
          overdue: sum.overdue + month.receivable_overdue,
          payable: sum.payable + month.payable,
          paid: sum.paid + month.paid,
        }),
        { receivable: 0, received: 0, overdue: 0, payable: 0, paid: 0 },
      ),
    [summary.data],
  )
  const canManage = hasPermission(FINANCE_MANAGE)
  const newButton = canManage ? (
    <Button size="sm" onClick={() => setCreating(true)}>
      <Plus aria-hidden="true" />
      {t('list.new')}
    </Button>
  ) : undefined
  const newAction = canManage ? <PageAction icon={<Plus aria-hidden="true" />} label={t('list.new')} onClick={() => setCreating(true)} /> : undefined
  return (
    <Page>
      <PageHeader title={t('page.title')} description={t('page.description')} actions={newAction} />
      <section aria-label={t('summary.title')} className="grid gap-2">
        <h2 className="text-base font-semibold">{t('summary.title', { year: year() })}</h2>
        {summary.isError ? (
          <ErrorState onRetry={() => void summary.refetch()} />
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead scope="col">{t('summary.month')}</TableHead>
                  <TableHead scope="col" className="text-right">{t('summary.receivable')}</TableHead>
                  <TableHead scope="col" className="text-right">{t('summary.received')}</TableHead>
                  <TableHead scope="col" className="text-right">{t('summary.overdue')}</TableHead>
                  <TableHead scope="col" className="text-right">{t('summary.payable')}</TableHead>
                  <TableHead scope="col" className="text-right">{t('summary.paid')}</TableHead>
                  <TableHead scope="col" className="text-right">{t('summary.balance')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {summary.isPending &&
                  Array.from({ length: skeletonMonths }, (_, index) => (
                    <TableRow key={index} aria-hidden>
                      <TableCell>
                        <SkeletonLine line="h-5" className="h-3.5 w-14" />
                      </TableCell>
                      {Array.from({ length: 6 }, (_, cell) => (
                        <TableCell key={cell}>
                          <SkeletonLine line="h-5 justify-end" className="h-3.5 w-20" />
                        </TableCell>
                      ))}
                    </TableRow>
                  ))}
                {(summary.data ?? []).map((month) => (
                  <TableRow key={month.month}>
                    <TableCell>{month.month}</TableCell>
                    <TableCell className="text-right">{money(month.receivable)}</TableCell>
                    <TableCell className="text-right">{money(month.received)}</TableCell>
                    <TableCell className="text-right">{money(month.receivable_overdue)}</TableCell>
                    <TableCell className="text-right">{money(month.payable)}</TableCell>
                    <TableCell className="text-right">{money(month.paid)}</TableCell>
                    <TableCell className="text-right">{money(month.received - month.paid)}</TableCell>
                  </TableRow>
                ))}
                <TableRow>
                  <TableHead scope="row">{t('summary.total')}</TableHead>
                  {summary.isPending ? (
                    Array.from({ length: 6 }, (_, cell) => (
                      <TableCell key={cell}>
                        <SkeletonLine line="h-5 justify-end" className="h-3.5 w-24" />
                      </TableCell>
                    ))
                  ) : (
                    <>
                      <TableCell className="text-right font-semibold">{money(totals.receivable)}</TableCell>
                      <TableCell className="text-right font-semibold">{money(totals.received)}</TableCell>
                      <TableCell className="text-right font-semibold">{money(totals.overdue)}</TableCell>
                      <TableCell className="text-right font-semibold">{money(totals.payable)}</TableCell>
                      <TableCell className="text-right font-semibold">{money(totals.paid)}</TableCell>
                      <TableCell className="text-right font-semibold">{money(totals.received - totals.paid)}</TableCell>
                    </>
                  )}
                </TableRow>
              </TableBody>
            </Table>
          </div>
        )}
      </section>
      <RecordListView
        recordType={ENTRY_RECORD_TYPE}
        presets={presets}
        defaultColumns={['name', 'direction', 'company_id', 'amount', 'paid_amount', 'due_on', 'status', 'overdue']}
        calendar={false}
        emptyAction={newButton}
        onRowClick={(record) => navigate(entryPath(record.id))}
      />
      {canManage && (
        <RecordFormDialog
          recordType={ENTRY_RECORD_TYPE}
          open={creating}
          onOpenChange={setCreating}
          layout={ENTRY_LAYOUT}
          defaultValues={{ direction: 'in' }}
          title={t('dialog.title')}
          description={t('dialog.description')}
          onCreated={(record) => navigate(entryPath(record.id))}
        />
      )}
    </Page>
  )
}
