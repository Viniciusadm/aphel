import { useTranslation } from 'react-i18next'
import { Chart, type ChartDatum } from '@/components/ui/chart'
import { formatCurrency, formatNumber, useRecordFormatting } from '@/sdk'
import type { DealsByStageData, StageBar } from './types'
import { Table } from '@/components/ui/table'

function StageTooltip({ stage, currency }: { stage: StageBar; currency: string }) {
  const { t } = useTranslation('deals', { keyPrefix: 'dashboard' })
  const formatting = useRecordFormatting()
  return (
    <>
      <p className="font-medium">{stage.name}</p>
      <p>{t('widgets.deals_by_stage.deals', { count: stage.count })}</p>
      <p className="text-muted-foreground">{stage.amount !== undefined ? formatCurrency(stage.amount, formatting, currency) : t('states.noData')}</p>
    </>
  )
}

export function DealsByStageWidget({ data }: { data: DealsByStageData }) {
  const { t } = useTranslation('deals', { keyPrefix: 'dashboard' })
  const formatting = useRecordFormatting()
  if (!data.pipeline) {
    return <p className="text-sm text-muted-foreground">{t('widgets.deals_by_stage.noPipeline')}</p>
  }
  const label = t('widgets.deals_by_stage.chartLabel', { pipeline: data.pipeline.name })
  const height = Math.max(160, data.stages.length * 40 + 32)
  return (
    <figure className="grid gap-2">
      <Chart
        kind="bar"
        layout="rows"
        label={label}
        height={height}
        data={data.stages as unknown as ChartDatum[]}
        categoryKey="name"
        categoryWidth={120}
        integer
        series={[{ key: 'count', label: t('widgets.deals_by_stage.count'), tone: 'primary' }]}
        renderTooltip={(datum) => <StageTooltip stage={datum as unknown as StageBar} currency={data.currency} />}
      />
      <div className="sr-only">
        <Table bare>
          <caption>{label}</caption>
          <thead>
            <tr>
              <th scope="col">{t('widgets.deals_by_stage.title')}</th>
              <th scope="col">{t('widgets.deals_by_stage.count')}</th>
              <th scope="col">{t('widgets.deals_by_stage.amount')}</th>
            </tr>
          </thead>
          <tbody>
            {data.stages.map((stage) => (
              <tr key={stage.id}>
                <th scope="row">{stage.name}</th>
                <td>{formatNumber(stage.count, formatting)}</td>
                <td>{stage.amount !== undefined ? formatCurrency(stage.amount, formatting, data.currency) : t('states.noData')}</td>
              </tr>
            ))}
          </tbody>
        </Table>
      </div>
    </figure>
  )
}
