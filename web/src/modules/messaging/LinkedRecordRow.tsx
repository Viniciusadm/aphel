import { ChevronRight, Link2 } from 'lucide-react'
import { Link } from 'react-router'
import { cn } from '@/lib/utils'
import { getRecordResource, useRecordTypeName } from '@/sdk'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { MESSAGING_KEY, type LinkedRecord } from './api'

const ROW = 'flex min-w-0 items-center gap-3 rounded-md border bg-card px-3 py-2'

export function LinkedRecordRow({ record }: { record: LinkedRecord }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const typeName = useRecordTypeName()
  const resource = getRecordResource(record.record_type)
  const Icon = resource?.icon ?? Link2
  const href = record.accessible ? resource?.detailPath?.(record.id) : undefined
  const content = (
    <>
      <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
        <Icon className="size-4" aria-hidden="true" />
      </span>
      <span className="grid min-w-0 flex-1">
        <span className="text-xs text-muted-foreground">{typeName(record.record_type)}</span>
        <span className={cn('line-clamp-2 text-sm [overflow-wrap:anywhere]', record.accessible ? 'font-medium' : 'text-muted-foreground')}>
          {record.accessible ? record.title || t('links.untitled') : t('links.noAccess')}
        </span>
      </span>
    </>
  )
  if (!href) return <div className={ROW}>{content}</div>
  return (
    <Link to={href} className={cn(ROW, 'transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none')}>
      {content}
      <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
    </Link>
  )
}
