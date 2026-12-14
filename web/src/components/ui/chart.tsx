import type { ReactNode } from 'react'
import {
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  LabelList,
  Legend,
  Line,
  LineChart,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { cn } from '@/lib/utils'
import { chartColor, type ChartTone } from './chart-color'


export interface ChartSeries {
  key: string
  label: string
  tone?: ChartTone
  faded?: boolean
  dashed?: boolean
  showValues?: boolean
}

export type ChartDatum = Record<string, string | number | null | undefined>

export interface ChartProps {
  kind: 'bar' | 'line' | 'pie'
  data: ChartDatum[]
  categoryKey: string
  series: ChartSeries[]
  label: string
  layout?: 'columns' | 'rows'
  height?: number | string
  legend?: boolean
  categoryWidth?: number
  formatValue?: (value: number) => string
  formatAxis?: (value: number) => string
  className?: string
}

const AXIS_TICK = { fill: 'var(--muted-foreground)', fontSize: 12 }


interface TooltipEntry {
  name?: string | number
  value?: number | string | null
  color?: string
  payload?: { fill?: string }
}

function ChartTooltip({
  active,
  payload,
  label,
  formatValue,
}: {
  active?: boolean
  payload?: TooltipEntry[]
  label?: ReactNode
  formatValue?: (value: number) => string
}) {
  if (!active || !payload || payload.length === 0) return null
  return (
    <div className="max-w-64 rounded-md border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md">
      {label !== undefined && label !== '' && <p className="mb-1 font-medium">{label}</p>}
      <ul className="grid gap-0.5">
        {payload.map((item, index) => {
          const value = typeof item.value === 'number' ? item.value : Number(item.value)
          return (
            <li key={`${item.name ?? index}`} className="flex items-center gap-2">
              <span className="size-2 shrink-0 rounded-full" style={{ background: item.color ?? item.payload?.fill }} aria-hidden />
              <span className="min-w-0 flex-1 truncate text-muted-foreground">{item.name}</span>
              <span className="font-medium tabular-nums">
                {item.value === null || item.value === undefined || Number.isNaN(value)
                  ? '—'
                  : formatValue
                    ? formatValue(value)
                    : value.toLocaleString()}
              </span>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

export function Chart({
  kind,
  data,
  categoryKey,
  series,
  label,
  layout = 'columns',
  height = 288,
  legend,
  categoryWidth = 110,
  formatValue,
  formatAxis,
  className,
}: ChartProps) {
  const showLegend = legend ?? (kind === 'pie' || series.length > 1)
  const tooltip = <Tooltip cursor={{ fill: 'var(--muted)' }} content={<ChartTooltip formatValue={formatValue} />} />
  const legendNode = showLegend ? <Legend wrapperStyle={{ fontSize: 12 }} /> : null
  const valueLabel = formatValue ? (value: unknown) => (typeof value === 'number' ? formatValue(value) : String(value ?? '')) : undefined

  const body = (() => {
    if (kind === 'pie') {
      const first = series[0]
      if (!first) return null
      return (
        <PieChart>
          {tooltip}
          {legendNode}
          <Pie data={data} dataKey={first.key} nameKey={categoryKey} innerRadius="55%" outerRadius="80%" paddingAngle={1}>
            {data.map((datum, index) => (
              <Cell key={String(datum[categoryKey] ?? index)} fill={chartColor(undefined, index)} />
            ))}
          </Pie>
        </PieChart>
      )
    }
    const rows = kind === 'bar' && layout === 'rows'
    const categoryAxis = rows ? (
      <YAxis type="category" dataKey={categoryKey} width={categoryWidth} tickLine={false} axisLine={false} tick={AXIS_TICK} />
    ) : (
      <XAxis dataKey={categoryKey} tickLine={false} axisLine={false} tick={AXIS_TICK} />
    )
    const valueAxis = rows ? (
      <XAxis type="number" hide />
    ) : (
      <YAxis width={56} tickLine={false} axisLine={false} tick={AXIS_TICK} tickFormatter={formatAxis} />
    )
    if (kind === 'line') {
      return (
        <LineChart data={data} margin={{ top: 8, right: 8, bottom: 4, left: 0 }}>
          <CartesianGrid vertical={false} stroke="var(--border)" />
          {categoryAxis}
          {valueAxis}
          {tooltip}
          {legendNode}
          {series.map((item, index) => (
            <Line
              key={item.key}
              type="monotone"
              dataKey={item.key}
              name={item.label}
              stroke={chartColor(item.tone, index)}
              strokeWidth={2}
              strokeDasharray={item.dashed ? '5 4' : undefined}
              strokeOpacity={item.faded ? 0.6 : 1}
              dot={{ r: 3 }}
              activeDot={{ r: 5 }}
              connectNulls
            />
          ))}
        </LineChart>
      )
    }
    return (
      <BarChart
        data={data}
        layout={rows ? 'vertical' : 'horizontal'}
        margin={{ top: 8, right: rows ? 32 : 8, bottom: 4, left: rows ? 4 : 0 }}
        barCategoryGap={rows ? 6 : '20%'}
        barGap={2}
      >
        <CartesianGrid vertical={rows} horizontal={!rows} stroke="var(--border)" />
        {categoryAxis}
        {valueAxis}
        {tooltip}
        {legendNode}
        {series.map((item, index) => (
          <Bar
            key={item.key}
            dataKey={item.key}
            name={item.label}
            fill={chartColor(item.tone, index)}
            fillOpacity={item.faded ? 0.35 : 1}
            radius={rows ? [0, 4, 4, 0] : [4, 4, 0, 0]}
            maxBarSize={rows ? 22 : 32}
          >
            {item.showValues && (
              <LabelList
                dataKey={item.key}
                position={rows ? 'right' : 'top'}
                fill="var(--foreground)"
                fontSize={12}
                formatter={valueLabel}
              />
            )}
          </Bar>
        ))}
      </BarChart>
    )
  })()

  return (
    <div data-slot="chart" role="img" aria-label={label} style={{ height }} className={cn('w-full min-w-0', className)}>
      {body && (
        <ResponsiveContainer width="100%" height="100%">
          {body}
        </ResponsiveContainer>
      )}
    </div>
  )
}
