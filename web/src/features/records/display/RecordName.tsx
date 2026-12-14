import { cn } from '@/lib/utils'
import { recordNameText } from './record-name'

export function RecordName({ title, code, className }: { title: string; code?: string | null; className?: string }) {
  if (!code) return <span className={cn('truncate', className)}>{title}</span>
  return (
    <span className={cn('inline-flex min-w-0 max-w-full items-baseline gap-1.5', className)} title={recordNameText(title, code)}>
      <span className="shrink-0 font-semibold tabular-nums">{code}</span>
      <span aria-hidden="true" className="shrink-0 text-muted-foreground">
        ·
      </span>
      <span className="truncate">{title}</span>
    </span>
  )
}
