import { Mail, MessageCircle } from 'lucide-react'
import { Link } from 'react-router'
import { Badge } from '@/components/ui/badge'
import { getRecordResource, useEntityLabel } from '@/sdk'
import { cn } from '@/lib/utils'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { MESSAGING_KEY, type ChannelKind, type ConversationStatus, type LinkedRecord } from './api'

export function ChannelIcon({ kind, className }: { kind: ChannelKind; className?: string }) {
  const Icon = kind === 'email' ? Mail : MessageCircle
  return <Icon className={cn('size-4 shrink-0', className)} aria-hidden="true" />
}

export function StatusBadge({ status }: { status: ConversationStatus }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const variant = status === 'open' ? 'default' : status === 'pending' ? 'warning' : 'secondary'
  return <Badge variant={variant}>{t(`status.${status}`)}</Badge>
}

export function LinkedRecordLabel({ record }: { record: LinkedRecord }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const typeLabel = useEntityLabel(record.record_type)
  if (!record.accessible) {
    return (
      <span className="text-muted-foreground" title={typeLabel}>
        {t('links.hidden')}
      </span>
    )
  }
  const href = getRecordResource(record.record_type)?.detailPath?.(record.id)
  const label = record.title || t('links.untitled')
  return href ? (
    <Link to={href} title={typeLabel} className="truncate text-primary underline-offset-4 hover:underline">
      {label}
    </Link>
  ) : (
    <span className="truncate">{label}</span>
  )
}

export function LinkedRecords({ links }: { links: LinkedRecord[] }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  if (links.length === 0) return <span className="text-muted-foreground">{t('links.none')}</span>
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
      {links.map((link) => (
        <LinkedRecordLabel key={`${link.record_type}:${link.id}`} record={link} />
      ))}
    </span>
  )
}
