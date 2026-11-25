import { AlertTriangle, CheckCircle2, Clock, Globe, Link2, Mail, MessageCircle, PauseCircle, Phone, Scale, Sparkles, UserX } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { formatNumber, useRecordFormatting } from '@/sdk'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { cn } from '@/lib/utils'

type Level = 'normal' | 'warning' | 'critical' | 'breached'
type Translate = ReturnType<typeof useModuleTranslation>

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
    subject?: string | null
    channel?: string | null
    organization?: string | null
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
    age_minutes?: number
  }[]
}

export interface BriefAlert {
  kind: 'breached' | 'critical' | 'unassigned' | 'imbalance'
  team: string | null
  count: number
  open?: number
  other_team?: string | null
  other_count?: number
}

export interface BriefData {
  summary: string | null
  alerts: BriefAlert[]
  generated_at: string
}

const LEVEL_STRIP: Record<Level, string> = {
  breached: 'bg-destructive-solid',
  critical: 'bg-destructive',
  warning: 'bg-warning-solid',
  normal: 'bg-muted-foreground/30',
}

const LEVEL_TEXT: Record<Level, string> = {
  breached: 'text-destructive',
  critical: 'text-destructive',
  warning: 'text-warning',
  normal: 'text-muted-foreground',
}

const ALERT_ICONS: Record<BriefAlert['kind'], LucideIcon> = { breached: AlertTriangle, critical: Clock, unassigned: UserX, imbalance: Scale }

const ALERT_TONES: Record<BriefAlert['kind'], string> = {
  breached: 'bg-destructive/20 text-destructive',
  critical: 'bg-destructive/10 text-destructive',
  unassigned: 'bg-warning/15 text-warning',
  imbalance: 'bg-primary/15 text-primary',
}

const STAGE_COLORS = ['bg-primary', 'bg-primary/75', 'bg-primary/55', 'bg-primary/40', 'bg-primary/28', 'bg-primary/18']

const CHANNEL_ICONS: Record<string, LucideIcon> = { whatsapp: MessageCircle, email: Mail, phone: Phone, web: Globe }

function useCount() {
  const formatting = useRecordFormatting()
  return (value: number) => formatNumber(value, formatting)
}

function duration(minutes: number, t: Translate): string {
  const absolute = Math.abs(minutes)
  if (absolute >= 60 * 24) return t('widgets.days', { count: Math.floor(absolute / 1440) })
  if (absolute >= 60) return t('widgets.hours', { count: Math.floor(absolute / 60) })
  return t('widgets.minutes', { count: absolute })
}

function remaining(dueAt: string, t: Translate) {
  const minutes = Math.round((Date.parse(dueAt) - Date.now()) / 60000)
  return minutes < 0 ? t('widgets.overdueBy', { time: duration(minutes, t) }) : t('widgets.dueIn', { time: duration(minutes, t) })
}

function Tile({ label, value, tone }: { label: string; value: string; tone: 'primary' | 'solid' | 'danger' | 'warning' | 'quiet' }) {
  return (
    <div
      className={cn(
        'grid content-between gap-1 rounded-xl border px-4 py-3',
        tone === 'primary' && 'border-primary/40 bg-primary/15',
        tone === 'solid' && 'border-destructive-solid bg-destructive-solid text-destructive-foreground',
        tone === 'danger' && 'border-destructive/60 bg-destructive/20',
        tone === 'warning' && 'border-warning/60 bg-warning/20',
        tone === 'quiet' && 'border-border/60 bg-muted/40',
      )}
    >
      <dt className={cn('text-lg font-medium', tone === 'solid' ? 'text-destructive-foreground/90' : 'text-muted-foreground')}>{label}</dt>
      <dd className="text-5xl leading-none font-bold tabular-nums">{value}</dd>
    </div>
  )
}

export function QueueWidget({ data }: { data: QueueData }) {
  const t = useModuleTranslation('tickets')
  const count = useCount()
  const total = data.stages.reduce((sum, stage) => sum + stage.count, 0)
  return (
    <div className="grid gap-4">
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        <Tile label={t('widgets.queue.open')} value={count(data.open)} tone="primary" />
        <Tile label={t('widgets.queue.unassigned')} value={count(data.unassigned)} tone={data.unassigned > 0 ? 'warning' : 'quiet'} />
        <Tile label={t('widgets.queue.breached')} value={count(data.breached)} tone={data.breached > 0 ? 'solid' : 'quiet'} />
        <Tile label={t('widgets.queue.critical')} value={count(data.critical)} tone={data.critical > 0 ? 'danger' : 'quiet'} />
        <Tile label={t('widgets.queue.warning')} value={count(data.warning)} tone={data.warning > 0 ? 'warning' : 'quiet'} />
      </dl>
      {total > 0 && (
        <div className="grid gap-3">
          <div className="flex h-3 overflow-hidden rounded-full bg-muted" role="img" aria-label={t('widgets.queue.stagesTitle')}>
            {data.stages.map((stage, position) => (
              <span key={stage.name ?? position} className={STAGE_COLORS[position % STAGE_COLORS.length]} style={{ width: `${(stage.count / total) * 100}%` }} />
            ))}
          </div>
          <ul className="flex flex-wrap gap-x-6 gap-y-2" aria-label={t('widgets.queue.byStage')}>
            {data.stages.map((stage, position) => (
              <li key={stage.name ?? position} className="flex items-center gap-2 text-lg">
                <span className={cn('size-3 rounded-full', STAGE_COLORS[position % STAGE_COLORS.length])} aria-hidden="true" />
                <span className="text-muted-foreground">{stage.name ?? t('widgets.noStage')}</span>
                <span className="font-bold tabular-nums">{count(stage.count)}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}

function worstLevel(team: ByTeamData['teams'][number]): Level {
  if (team.breached > 0) return 'breached'
  if (team.critical > 0) return 'critical'
  if (team.warning > 0) return 'warning'
  return 'normal'
}

function TeamStat({ label, value, className }: { label: string; value: string; className?: string }) {
  return (
    <div className="flex items-baseline justify-between gap-2 border-b border-border/40 pb-1">
      <dt className="truncate text-muted-foreground">{label}</dt>
      <dd className={cn('text-2xl font-bold tabular-nums', className)}>{value}</dd>
    </div>
  )
}

export function ByTeamWidget({ data }: { data: ByTeamData }) {
  const t = useModuleTranslation('tickets')
  const count = useCount()
  return (
    <ul className="grid grid-cols-[repeat(auto-fit,minmax(16rem,1fr))] gap-4">
      {data.teams.map((team) => {
        const level = worstLevel(team)
        return (
          <li key={team.team_id ?? '-'} className="relative grid content-start gap-3 overflow-hidden rounded-xl border border-border/60 bg-muted/30 p-4 pl-6">
            <span className={cn('absolute inset-y-0 left-0 w-1.5', LEVEL_STRIP[level])} aria-hidden="true" />
            <h3 className="truncate text-2xl font-semibold">{team.team ?? t('widgets.noTeam')}</h3>
            <div className="flex items-baseline gap-2">
              <span className="text-6xl leading-none font-bold tabular-nums">{count(team.open)}</span>
              <span className="text-xl text-muted-foreground">{t('widgets.byTeam.openLabel', { count: team.open })}</span>
            </div>
            <dl className="grid gap-1.5 text-lg">
              <TeamStat label={t('widgets.queue.breached')} value={count(team.breached)} className={team.breached > 0 ? 'text-destructive' : 'text-muted-foreground'} />
              <TeamStat label={t('widgets.queue.critical')} value={count(team.critical)} className={team.critical > 0 ? 'text-destructive' : 'text-muted-foreground'} />
              <TeamStat label={t('widgets.queue.warning')} value={count(team.warning)} className={team.warning > 0 ? 'text-warning' : 'text-muted-foreground'} />
              <TeamStat label={t('widgets.queue.unassigned')} value={count(team.unassigned)} className={team.unassigned > 0 ? 'text-warning' : 'text-muted-foreground'} />
            </dl>
            <p className="text-base text-muted-foreground">{t('widgets.byTeam.oldestFor', { time: t('widgets.hours', { count: team.oldest_hours }) })}</p>
          </li>
        )
      })}
    </ul>
  )
}

export function AttentionWidget({ data }: { data: AttentionData }) {
  const t = useModuleTranslation('tickets')
  return (
    <ol className="flex min-h-0 flex-1 flex-col flex-wrap content-start gap-2 overflow-hidden">
      {data.items.map((item) => {
        const level: Level = item.level ?? 'normal'
        const ChannelIcon = item.channel ? CHANNEL_ICONS[item.channel] : undefined
        const urgent = item.priority === 'urgent' || item.priority === 'high'
        const age = item.age_minutes ?? item.age_hours * 60
        return (
          <li key={item.number} className="relative flex w-full min-w-0 items-center gap-5 overflow-hidden rounded-xl bg-muted/40 py-2.5 pr-5 pl-7">
            <span className={cn('absolute inset-y-0 left-0 w-2', LEVEL_STRIP[level])} aria-hidden="true" />
            <span className="w-16 shrink-0 text-xl font-bold text-muted-foreground tabular-nums">#{item.number}</span>
            <span className="grid min-w-0 flex-1 gap-1">
              <span className="flex min-w-0 items-center gap-3">
                <span className="truncate text-xl font-semibold">{item.subject ?? item.service ?? t('widgets.noService')}</span>
                {urgent && item.priority && (
                  <span className={cn('shrink-0 rounded-md px-2 py-0.5 text-base font-semibold', item.priority === 'urgent' ? 'bg-destructive-solid text-destructive-foreground' : 'bg-warning/25 text-warning')}>
                    {t(`widgets.priority.${item.priority}`)}
                  </span>
                )}
              </span>
              <span className="flex min-w-0 items-center gap-x-3 overflow-hidden text-base whitespace-nowrap text-muted-foreground">
                {ChannelIcon && <ChannelIcon className="size-5 shrink-0" aria-label={t(`widgets.channel.${item.channel}`)} />}
                {item.organization && <span className="truncate font-medium text-foreground/85">{item.organization}</span>}
                <span className="truncate">{[item.service, item.team ?? t('widgets.noTeam'), item.stage, item.owner].filter(Boolean).join(' · ')}</span>
                {!item.owner && (
                  <span className="flex shrink-0 items-center gap-1 font-medium text-warning">
                    <UserX className="size-5" aria-hidden="true" />
                    {t('widgets.attention.unowned')}
                  </span>
                )}
                {item.blocked_by > 0 && (
                  <span className="flex shrink-0 items-center gap-1" title={t('widgets.attention.blocked', { count: item.blocked_by })}>
                    <Link2 className="size-5" aria-hidden="true" />
                    {item.blocked_by}
                  </span>
                )}
              </span>
            </span>
            <span className="grid shrink-0 justify-items-end gap-1 text-right">
              {item.due_at && item.level ? (
                <span className={cn('flex items-center gap-2 text-xl font-bold', LEVEL_TEXT[level])}>
                  {item.paused ? (
                    <PauseCircle className="size-5" aria-label={t('widgets.attention.paused')} />
                  ) : level === 'breached' ? (
                    <AlertTriangle className="size-5" aria-hidden="true" />
                  ) : (
                    <Clock className="size-5" aria-hidden="true" />
                  )}
                  {remaining(item.due_at, t)}
                </span>
              ) : null}
              <span className="text-sm text-muted-foreground">{t('widgets.attention.openSince', { time: duration(age, t) })}</span>
            </span>
          </li>
        )
      })}
    </ol>
  )
}

export function BriefWidget({ data }: { data: BriefData }) {
  const t = useModuleTranslation('tickets')
  return (
    <div className="grid content-start gap-4">
      {data.summary && (
        <p className="flex gap-3 text-xl leading-relaxed">
          <Sparkles className="mt-1 size-6 shrink-0 text-primary" aria-hidden="true" />
          <span>{data.summary}</span>
        </p>
      )}
      {data.alerts.length > 0 ? (
        <ul className="grid gap-3">
          {data.alerts.map((alert, position) => {
            const Icon = ALERT_ICONS[alert.kind]
            return (
              <li key={`${alert.kind}-${alert.team ?? '-'}-${position}`} className={cn('flex items-start gap-3 rounded-xl px-4 py-3 text-xl', ALERT_TONES[alert.kind])}>
                <Icon className="mt-0.5 size-6 shrink-0" aria-hidden="true" />
                <span className="text-foreground">
                  {t(`widgets.brief.alerts.${alert.kind}`, {
                    count: alert.count,
                    team: alert.team ?? t('widgets.noTeam'),
                    open: alert.open ?? 0,
                    otherTeam: alert.other_team ?? t('widgets.noTeam'),
                    otherCount: alert.other_count ?? 0,
                  })}
                </span>
              </li>
            )
          })}
        </ul>
      ) : (
        !data.summary && (
          <div className="flex items-center gap-4 rounded-xl bg-success/15 px-5 py-6">
            <CheckCircle2 className="size-10 shrink-0 text-success" aria-hidden="true" />
            <div className="grid gap-1">
              <span className="text-2xl font-semibold">{t('widgets.brief.allClearTitle')}</span>
              <span className="text-lg text-muted-foreground">{t('widgets.brief.allClear')}</span>
            </div>
          </div>
        )
      )}
    </div>
  )
}
