import { Badge } from '@/components/ui/badge'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { cn } from '@/lib/utils'
import { AWAITING_CONTACT, useTriageCount } from './triage-api'

export function TriageNavBadge({ collapsed = false }: { collapsed?: boolean }) {
  const t = useModuleTranslation('tickets')
  const awaiting = useTriageCount(AWAITING_CONTACT)
  const value = awaiting.data ?? 0
  if (value <= 0) return null
  return (
    <Badge
      count
      size="sm"
      aria-label={t('triage.pending', { count: value })}
      className={cn(collapsed ? 'absolute top-0.5 right-0.5' : 'ml-auto')}
    >
      {value > 99 ? '99+' : String(value)}
    </Badge>
  )
}
