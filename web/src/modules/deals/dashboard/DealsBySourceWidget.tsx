import { Chart, type ChartDatum } from '@/components/ui/chart'
import { formatCurrency, formatNumber, useRecordFormatting } from '@/sdk'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import type { DealsBySourceData } from './by-source-types'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

interface SourceBar {
  key: string
  label: string
  count: number
  amount: string | null
}

function SourceTooltip({ bar, currency }: { bar: SourceBar; currency: string }) {
  const t = useModuleTranslation('deals')
  const formatting = useRecordFormatting()
  return (
    <>
      <p className="font-medium">{bar.label}</p>
      <p>{t('dealsBySource.deals', { count: bar.count })}</p>
      {bar.amount !== null && <p className="text-muted-foreground">{formatCurrency(bar.amount, formatting, currency)}</p>}
    </>
  )
}

export function DealsBySourceWidget({ data }: { data: DealsBySourceData }) {
  const t = useModuleTranslation('deals')
  const formatting = useRecordFormatting()
  if (data.status === 'source_hidden') {
    return <p className="text-sm text-muted-foreground">{t('dealsBySource.sourceHidden')}</p>
  }
  const bars: SourceBar[] = data.rows.map((row, index) => ({
    key: row.source ?? `none-${index}`,
    label: row.source ?? t('dealsBySource.noSource'),
    count: row.count,
    amount: row.amount,
  }))
  if (data.other) {
    bars.push({ key: 'other', label: t('dealsBySource.other'), count: data.other.count, amount: data.other.amount })
  }
  const chartLabel = t(data.only_won ? 'dealsBySource.chartLabelWon' : 'dealsBySource.chartLabel')
  const height = Math.max(140, bars.length * 32 + 24)
  return (
    <figure className="grid gap-3">
      <Chart
        kind="bar"
        layout="rows"
        label={chartLabel}
        height={height}
        data={bars as unknown as ChartDatum[]}
        categoryKey="label"
        categoryWidth={110}
        integer
        series={[{ key: 'count', label: t('dealsBySource.count'), tone: 'primary' }]}
        renderTooltip={(datum) => <SourceTooltip bar={datum as unknown as SourceBar} currency={data.currency} />}
      />
      <figcaption className="sr-only">{chartLabel}</figcaption>
      <Table>
        <TableHeader>
          <TableRow className="text-left text-xs text-muted-foreground">
            <TableHead scope="col" className="py-1.5 pr-2">
              {t('dealsBySource.source')}
            </TableHead>
            <TableHead scope="col" className="py-1.5 pr-2 text-right">
              {t('dealsBySource.count')}
            </TableHead>
            {data.amount_visible && (
              <TableHead scope="col" className="py-1.5 text-right">
                {t('dealsBySource.amount')}
              </TableHead>
            )}
          </TableRow>
        </TableHeader>
        <TableBody>
          {bars.map((bar) => (
            <TableRow key={bar.key} className="last:border-b-0">
              <TableHead scope="row" className="max-w-0 truncate py-1.5 pr-2 text-left font-normal">
                {bar.label}
              </TableHead>
              <TableCell className="py-1.5 pr-2 text-right tabular-nums">{formatNumber(bar.count, formatting)}</TableCell>
              {data.amount_visible && (
                <TableCell className="py-1.5 text-right tabular-nums">{formatCurrency(bar.amount, formatting, data.currency)}</TableCell>
              )}
            </TableRow>
          ))}
        </TableBody>
        <tfoot>
          <TableRow className="font-medium">
            <TableHead scope="row" className="py-1.5 pr-2 text-left">
              {t('dealsBySource.total')}
            </TableHead>
            <TableCell className="py-1.5 pr-2 text-right tabular-nums">{formatNumber(data.total.count, formatting)}</TableCell>
            {data.amount_visible && (
              <TableCell className="py-1.5 text-right tabular-nums">{formatCurrency(data.total.amount, formatting, data.currency)}</TableCell>
            )}
          </TableRow>
        </tfoot>
      </Table>
      {!data.amount_visible && <p className="text-xs text-muted-foreground">{t('dealsBySource.amountHidden')}</p>}
    </figure>
  )
}
