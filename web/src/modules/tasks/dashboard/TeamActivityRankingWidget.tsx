import { Chart, type ChartDatum } from '@/components/ui/chart'
import { formatNumber, useRecordFormatting } from '@/sdk'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import type { RankingRow, TeamActivityRankingData } from './ranking-types'

interface RankingBar {
  key: string
  label: string
  count: number
}

function RankingTooltip({ bar }: { bar: RankingBar }) {
  const t = useModuleTranslation('tasks')
  return (
    <>
      <p className="font-medium">{bar.label}</p>
      <p>{t('ranking.tasks', { count: bar.count })}</p>
    </>
  )
}

export function TeamActivityRankingWidget({ data }: { data: TeamActivityRankingData }) {
  const t = useModuleTranslation('tasks')
  const formatting = useRecordFormatting()
  const nameOf = (row: RankingRow) => row.name ?? (row.user_id ? t('ranking.unknownUser') : t('ranking.unassigned'))
  const bars: RankingBar[] = data.rows.map((row) => ({
    key: row.user_id ?? `none-${row.position}`,
    label: nameOf(row),
    count: row.count,
  }))
  const chartLabel = t('ranking.chartLabel')
  const height = Math.max(120, bars.length * 32 + 24)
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
        series={[{ key: 'count', label: t('ranking.count'), tone: 'primary' }]}
        renderTooltip={(datum) => <RankingTooltip bar={datum as unknown as RankingBar} />}
      />
      <figcaption className="sr-only">{chartLabel}</figcaption>
      <ol className="grid gap-1.5" aria-label={t('ranking.listLabel')}>
        {data.rows.map((row) => (
          <li key={row.user_id ?? `none-${row.position}`} className="grid min-w-0 gap-1 rounded-md border px-3 py-2 text-sm">
            <div className="flex min-w-0 items-center gap-2">
              <span className="min-w-6 shrink-0 text-xs font-medium text-muted-foreground tabular-nums">{t('ranking.position', { position: row.position })}</span>
              <span className="truncate font-medium">{nameOf(row)}</span>
              <span className="ml-auto shrink-0 tabular-nums">{t('ranking.tasks', { count: row.count })}</span>
            </div>
            {data.by_type && row.types.length > 0 && (
              <ul className="flex flex-wrap gap-1 pl-7" aria-label={t('ranking.byTypeLabel', { name: nameOf(row) })}>
                {row.types.map((type) => (
                  <li key={type.id ?? 'none'} className="rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                    {type.name ?? t('ranking.noType')}: <span className="tabular-nums">{formatNumber(type.count, formatting)}</span>
                  </li>
                ))}
              </ul>
            )}
          </li>
        ))}
      </ol>
      <p className="text-xs text-muted-foreground">{t('ranking.total', { count: data.total })}</p>
    </figure>
  )
}
