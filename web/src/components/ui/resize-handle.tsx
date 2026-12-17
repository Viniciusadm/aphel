import type { KeyboardEvent, PointerEvent } from 'react'
import { cn } from '@/lib/utils'
import { useUiLabels } from './labels-context'

export interface ResizeHandleProps {
  value: number
  min: number
  max: number
  onChange: (value: number) => void
  onCommit?: (value: number) => void
  className?: string
}

const STEP = 16

export function ResizeHandle({ value, min, max, onChange, onCommit, className }: ResizeHandleProps) {
  const labels = useUiLabels()
  const clamp = (next: number) => Math.round(Math.min(max, Math.max(min, next)))

  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return
    event.preventDefault()
    const start = event.clientX
    let last = value
    const onMove = (next: globalThis.PointerEvent) => {
      last = clamp(value + next.clientX - start)
      onChange(last)
    }
    const stop = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', stop)
      window.removeEventListener('pointercancel', stop)
      onCommit?.(last)
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', stop)
    window.addEventListener('pointercancel', stop)
  }

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const step = event.key === 'ArrowLeft' ? -STEP : event.key === 'ArrowRight' ? STEP : 0
    if (step === 0) return
    event.preventDefault()
    const next = clamp(value + step)
    onChange(next)
    onCommit?.(next)
  }

  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={labels.resizeList}
      aria-valuenow={value}
      aria-valuemin={min}
      aria-valuemax={max}
      tabIndex={0}
      onPointerDown={onPointerDown}
      onKeyDown={onKeyDown}
      className={cn(
        'group flex w-3 shrink-0 cursor-col-resize touch-none items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
        className,
      )}
    >
      <span className="h-10 w-1 rounded-full bg-border transition-colors group-hover:bg-primary/60" />
    </div>
  )
}
