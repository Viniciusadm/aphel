import { useEffect, useRef } from 'react'
import { cn } from '@/lib/utils'
import { useUiLabels } from './labels-context'

export interface ShortcutChip {
  key: string
  label: string
  count?: number | null
  active: boolean
  onSelect: () => void
}

export interface ShortcutChipsProps {
  items: ShortcutChip[]
  label?: string
  className?: string
}

export function ShortcutChips({ items, label, className }: ShortcutChipsProps) {
  const labels = useUiLabels()
  const active = useRef<HTMLButtonElement>(null)
  const activeKey = items.find((item) => item.active)?.key
  useEffect(() => {
    active.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [activeKey])
  return (
    <div
      role="group"
      aria-label={label ?? labels.shortcuts}
      className={cn('flex min-w-0 snap-x gap-2 overflow-x-auto [contain:inline-size] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden', className)}
    >
      {items.map((item) => (
        <button
          key={item.key}
          ref={item.active ? active : undefined}
          type="button"
          aria-pressed={item.active}
          onClick={item.onSelect}
          className={cn(
            'inline-flex h-10 shrink-0 snap-start items-center gap-1.5 rounded-full border px-3.5 text-sm whitespace-nowrap transition-colors',
            item.active ? 'border-transparent bg-primary-solid text-primary-foreground' : 'bg-background text-foreground hover:bg-muted',
          )}
        >
          {item.label}
          {item.count !== null && item.count !== undefined && <span className="tabular-nums opacity-75">{item.count}</span>}
        </button>
      ))}
    </div>
  )
}
