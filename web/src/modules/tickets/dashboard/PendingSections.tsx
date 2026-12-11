import { LifeBuoy } from 'lucide-react'
import { Link } from 'react-router'
import { BucketSection } from '@/kernel/widgets/BucketSection'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { cn } from '@/lib/utils'
import { TICKETS_PATH } from '../resource'
import { remaining } from '../time'

interface PendingTicket {
  id: string
  number: number
  subject: string
  priority: string | null
  stage: string | null
  level: string | null
  due_at: string | null
  paused: boolean
}

export interface TicketPendingData {
  mine: boolean
  open: { count: number; items: PendingTicket[] }
}

const LEVEL_TEXT: Record<string, string> = { breached: 'text-destructive', critical: 'text-destructive', warning: 'text-warning' }

export function TicketPendingSections({ data }: { data: TicketPendingData }) {
  const t = useModuleTranslation('tickets')
  const urgent = data.open.items.some((item) => item.level === 'breached' || item.level === 'critical')
  return (
    <BucketSection
      id="pending-tickets"
      icon={LifeBuoy}
      tone={urgent ? 'danger' : 'default'}
      title={t(data.mine ? 'widgets.pending.title' : 'widgets.pending.titleAll')}
      bucket={data.open}
      emptyLabel={t('widgets.pending.noItems')}
      moreLabel={(count) => t('widgets.pending.more', { count })}
      renderItem={(item) => (
        <div className="grid min-w-0 gap-0.5">
          <Link to={`${TICKETS_PATH}/${encodeURIComponent(item.id)}`} className="line-clamp-2 font-medium break-words hover:underline">
            <span className="text-muted-foreground tabular-nums">#{item.number}</span> {item.subject}
          </Link>
          <p className="text-xs text-muted-foreground break-words">
            {item.stage ?? t('widgets.noStage')}
            {item.due_at && item.level && (
              <>
                {' · '}
                <span className={cn(LEVEL_TEXT[item.level])}>{remaining(item.due_at, t)}</span>
              </>
            )}
          </p>
        </div>
      )}
    />
  )
}
