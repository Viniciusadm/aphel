import { AlertTriangle, Clock, Link2, PauseCircle, Sparkles } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { formatNumber, useRecordFormatting } from '@/sdk'
import { StatTile } from '@/kernel/widgets/shared'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { cn } from '@/lib/utils'

type Level = 'normal' | 'warning' | 'critical' | 'breached'

export interface QueueData {
  open: number
  unassigned: number
  breached: number
  critical: number
  warning: number
  stages: { name: string | null; count: number }[]
}

export interface ByTeamData {
  teams: {
    team_id: string | null
    team: string | null
    open: number
    unassigned: number
    breached: number
    critical: number
    warning: number
    oldest_hours: number
  }[]
}

export interface AttentionData {
  items: {
    number: number
    service: string | null
    team: string | null
    owner: string | null
    stage: string | null
    priority: string | null
    level: Level | null
    due_at: string | null
    paused: boolean
    blocked_by: number
    age_hours: number
  }[]
}

export interface BriefData {
  summary: string | null
  alerts: string[]
  generated_at: string
}

const LEVEL_TONE: Record<Level, 'destructive' | 'warning' | 'neutral'> = {
  breached: 'destructive',
  critical: 'destructive',
  warning: 'warning',
  normal: 'neutral',
}

function useCount() {
  const formatting = useRecordFormatting()
  return (value: number) => formatNumber(value, formatting)
}

function remaining(dueAt: string, t: ReturnType<typeof useModuleTranslation>) {
  const minutes = Math.round((Date.parse(dueAt) - Date.now()) / 60000)
  const absolute = Math.abs(minutes)
  const text = absolute >= 60 * 24 ? t('widgets.days', { count: Math.floor(absolute / 1440) }) : absolute >= 60 ? t('widgets.hours', { count: Math.floor(absolute / 60) }) : t('widgets.minutes', { count: absolute })
  return minutes < 0 ? t('widgets.overdueBy', { time: text }) : t('widgets.dueIn', { time: text })
}

export function QueueWidget({ data }: { data: QueueData }) {
  const t = useModuleTranslation('tickets')
  const count = useCount()
  return (
    <div className="grid gap-3">
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        <StatTile label={t('widgets.queue.open')} value={count(data.open)} />
        <StatTile label={t('widgets.queue.unassigned')} value={count(data.unassigned)} />
        <StatTile label={t('widgets.queue.breached')} value={count(data.breached)} className={cn(data.breached > 0 && 'border-destructive/40 bg-destructive/10')} />
        <StatTile label={t('widgets.queue.critical')} value={count(data.critical)} className={cn(data.critical > 0 && 'border-destructive/30 bg-destructive/5')} />
        <StatTile label={t('widgets.queue.warning')} value={count(data.warning)} className={cn(data.warning > 0 && 'border-warning/40 bg-warning/10')} />
      </dl>
      {data.stages.length > 0 && (
        <ul className="flex flex-wrap gap-2" aria-label={t('widgets.queue.byStage')}>
          {data.stages.map((stage) => (
            <li key={stage.name ?? '-'} className="rounded-md border px-2 py-1 text-sm">
              <span className="text-muted-foreground">{stage.name ?? t('widgets.noStage')}</span>{' '}
              <span className="font-semibold tabular-nums">{count(stage.count)}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export function ByTeamWidget({ data }: { data: ByTeamData }) {
  const t = useModuleTranslation('tickets')
  const count = useCount()
  return (
    <table className="w-full text-sm">
      <thead className="text-left text-xs text-muted-foreground">
        <tr>
          <th className="py-1 pr-2 font-medium">{t('widgets.byTeam.team')}</th>
          <th className="py-1 pr-2 text-right font-medium">{t('widgets.queue.open')}</th>
          <th className="py-1 pr-2 text-right font-medium">{t('widgets.queue.unassigned')}</th>
          <th className="py-1 pr-2 text-right font-medium">{t('widgets.queue.breached')}</th>
          <th className="py-1 pr-2 text-right font-medium">{t('widgets.queue.critical')}</th>
          <th className="py-1 text-right font-medium">{t('widgets.byTeam.oldest')}</th>
        </tr>
      </thead>
      <tbody>
        {data.teams.map((team) => (
          <tr key={team.team_id ?? '-'} className="border-t">
            <td className="py-1.5 pr-2 font-medium">{team.team ?? t('widgets.noTeam')}</td>
            <td className="py-1.5 pr-2 text-right tabular-nums">{count(team.open)}</td>
            <td className="py-1.5 pr-2 text-right tabular-nums">{count(team.unassigned)}</td>
            <td className={cn('py-1.5 pr-2 text-right tabular-nums', team.breached > 0 && 'font-semibold text-destructive')}>{count(team.breached)}</td>
            <td className={cn('py-1.5 pr-2 text-right tabular-nums', team.critical > 0 && 'text-destructive')}>{count(team.critical)}</td>
            <td className="py-1.5 text-right tabular-nums">{t('widgets.hours', { count: team.oldest_hours })}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

export function AttentionWidget({ data }: { data: AttentionData }) {
  const t = useModuleTranslation('tickets')
  return (
    <ol className="grid gap-1.5">
      {data.items.map((item) => (
        <li key={item.number} className="flex min-w-0 items-center gap-3 rounded-md border px-3 py-2">
          <span className="w-14 shrink-0 font-semibold tabular-nums">#{item.number}</span>
          <span className="grid min-w-0 flex-1 gap-0.5">
            <span className="truncate text-sm font-medium">{item.service ?? t('widgets.noService')}</span>
            <span className="truncate text-xs text-muted-foreground">
              {[item.team ?? t('widgets.noTeam'), item.owner ?? t('widgets.noOwner'), item.stage].filter(Boolean).join(' · ')}
            </span>
          </span>
          {item.blocked_by > 0 && (
            <span className="flex shrink-0 items-center gap-1 text-xs text-muted-foreground" title={t('widgets.attention.blocked', { count: item.blocked_by })}>
              <Link2 className="size-3.5" aria-hidden="true" />
              {item.blocked_by}
            </span>
          )}
          {item.paused && <PauseCircle className="size-4 shrink-0 text-muted-foreground" aria-label={t('widgets.attention.paused')} />}
          {item.due_at && item.level ? (
            <Badge tone={LEVEL_TONE[item.level]} className="shrink-0">
              {item.level === 'breached' ? <AlertTriangle aria-hidden="true" /> : <Clock aria-hidden="true" />}
              {remaining(item.due_at, t)}
            </Badge>
          ) : (
            <span className="shrink-0 text-xs text-muted-foreground">{t('widgets.openFor', { time: t('widgets.hours', { count: item.age_hours }) })}</span>
          )}
        </li>
      ))}
    </ol>
  )
}

export function BriefWidget({ data }: { data: BriefData }) {
  const t = useModuleTranslation('tickets')
  return (
    <div className="grid gap-3">
      {data.summary && (
        <p className="flex gap-2 text-sm leading-relaxed">
          <Sparkles className="mt-0.5 size-4 shrink-0 text-primary" aria-hidden="true" />
          <span>{data.summary}</span>
        </p>
      )}
      {data.alerts.length > 0 ? (
        <ul className="grid gap-1.5">
          {data.alerts.map((alert) => (
            <li key={alert} className="flex gap-2 text-sm">
              <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden="true" />
              <span>{alert}</span>
            </li>
          ))}
        </ul>
      ) : (
        !data.summary && <p className="text-sm text-muted-foreground">{t('widgets.brief.allClear')}</p>
      )}
    </div>
  )
}
