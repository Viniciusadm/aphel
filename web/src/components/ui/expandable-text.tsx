import { useState, type ReactNode } from 'react'
import { splitHistory } from '@/lib/message-history'
import { cn } from '@/lib/utils'
import { Button } from './button'
import { ErrorState } from './error-state'
import { useUiLabels } from './labels-context'
import { Spinner } from './spinner'

const COLLAPSED_LINES = 5
const COLLAPSED_CHARS = 280

export interface ExpandableTextPart {
  text: string
  historyLine?: number | null
  heading?: ReactNode
  footer?: ReactNode
}

export interface ExpandableTextProps {
  label: ReactNode
  text: string
  parts?: ExpandableTextPart[]
  hasMore?: boolean
  loading?: boolean
  failed?: boolean
  notice?: ReactNode
  onExpand?: () => void
  className?: string
}

function Part({ part }: { part: ExpandableTextPart }) {
  const labels = useUiLabels()
  const [open, setOpen] = useState(false)
  const { reply, history } = splitHistory(part.text, part.historyLine)
  return (
    <div className="grid min-w-0 gap-1 py-2 first:pt-0 last:pb-0">
      {part.heading && <span className="text-xs text-muted-foreground">{part.heading}</span>}
      <p className="min-w-0 text-sm [overflow-wrap:anywhere] whitespace-pre-line">{reply}</p>
      {history !== null && (
        <>
          <Button type="button" size="sm" variant="link" className="h-auto justify-self-start p-0 text-xs" aria-expanded={open} onClick={() => setOpen((current) => !current)}>
            {open ? labels.hideHistory : labels.showHistory}
          </Button>
          {open && (
            <p className="min-w-0 border-l-2 pl-2 text-sm text-muted-foreground [overflow-wrap:anywhere] whitespace-pre-line">{history}</p>
          )}
        </>
      )}
      {part.footer}
    </div>
  )
}

export function ExpandableText({ label, text, parts, hasMore = false, loading = false, failed = false, notice, onExpand, className }: ExpandableTextProps) {
  const labels = useUiLabels()
  const [expanded, setExpanded] = useState(false)
  const long = hasMore || text.length > COLLAPSED_CHARS || text.split('\n').length > COLLAPSED_LINES
  const toggle = () => {
    if (!expanded) onExpand?.()
    setExpanded(!expanded)
  }
  return (
    <div className={cn('grid min-w-0 gap-1', className)}>
      <span className="text-xs font-medium text-muted-foreground">{label}</span>
      <div className={cn('min-w-0 rounded-md bg-muted/40 p-2', expanded && 'max-h-[70vh] overflow-auto')} tabIndex={expanded ? 0 : undefined}>
        {expanded && failed ? (
          <ErrorState onRetry={onExpand} />
        ) : expanded && parts ? (
          <div className="grid divide-y">
            {parts.map((part, index) => (
              <Part key={index} part={part} />
            ))}
          </div>
        ) : (
          <p className={cn('text-sm [overflow-wrap:anywhere] whitespace-pre-line', !expanded && 'line-clamp-5')}>{text}</p>
        )}
        {expanded && loading && <Spinner className="mt-2 size-4 text-muted-foreground" />}
      </div>
      {expanded && notice && <span className="text-xs text-muted-foreground">{notice}</span>}
      {long && (
        <Button type="button" size="sm" variant="link" className="h-auto justify-self-start p-0" aria-expanded={expanded} onClick={toggle}>
          {expanded ? labels.showLess : labels.showAll}
        </Button>
      )}
    </div>
  )
}
