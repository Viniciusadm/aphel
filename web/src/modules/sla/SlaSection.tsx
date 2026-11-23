import { Timer } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import type { RecordTabRenderProps, RecordTabVisibilityProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import { useSlaClocks, type SlaClock } from './api'

export const SlaIcon = Timer

const LEVEL_VARIANT: Record<string, 'secondary' | 'warning' | 'destructive' | 'success'> = {
  normal: 'secondary',
  warning: 'warning',
  critical: 'destructive',
  breached: 'destructive',
}

function variant(clock: SlaClock) {
  if (clock.state === 'met') return 'success'
  if (clock.state === 'canceled') return 'secondary'
  return LEVEL_VARIANT[clock.level] ?? 'secondary'
}

export function useSlaVisible({ recordType, recordId }: RecordTabVisibilityProps): boolean {
  const clocks = useSlaClocks(recordType, recordId)
  return (clocks.data?.length ?? 0) > 0
}

export function SlaSection({ recordType, recordId }: RecordTabRenderProps) {
  const t = useModuleTranslation('sla')
  const formatting = useRecordFormatting()
  const clocks = useSlaClocks(recordType, recordId)
  if (clocks.isPending) return <Skeleton className="h-20 w-full" />
  if (clocks.isError) return <ErrorState onRetry={() => void clocks.refetch()} />
  return (
    <section className="grid gap-3" aria-label={t('section.title')}>
      <h3 className="text-sm font-semibold">{t('section.title')}</h3>
      <ul className="grid gap-2">
        {clocks.data.map((clock) => (
          <li key={clock.metric} className="grid gap-1 rounded-md border bg-card px-3 py-2">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm font-medium">{t(`metrics.${clock.metric}`, { defaultValue: clock.metric })}</span>
              <Badge variant={variant(clock)}>
                {clock.state === 'running' ? t(`levels.${clock.level}`, { defaultValue: clock.level }) : t(`states.${clock.state}`, { defaultValue: clock.state })}
              </Badge>
            </div>
            <p className="text-xs text-muted-foreground">
              {clock.completed_at
                ? t('section.completed', { at: formatDateTime(clock.completed_at, formatting) })
                : clock.state === 'paused'
                  ? t('section.paused')
                  : t('section.due', { at: formatDateTime(clock.due_at, formatting) })}
            </p>
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">{t('section.workingTime')}</p>
    </section>
  )
}
