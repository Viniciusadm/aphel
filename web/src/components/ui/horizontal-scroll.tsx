import { useEffect, useLayoutEffect, useRef, useState, type ComponentProps } from 'react'
import { cn } from '@/lib/utils'

export interface HorizontalScrollProps extends ComponentProps<'div'> {
  barClassName?: string
}

export function HorizontalScroll({ className, barClassName, children, ...props }: HorizontalScrollProps) {
  const area = useRef<HTMLDivElement>(null)
  const bar = useRef<HTMLDivElement>(null)
  const syncing = useRef<HTMLElement | null>(null)
  const [size, setSize] = useState({ scroll: 0, client: 0 })

  useLayoutEffect(() => {
    const node = area.current
    if (!node) return
    const measure = () => setSize((current) => (
      current.scroll === node.scrollWidth && current.client === node.clientWidth
        ? current
        : { scroll: node.scrollWidth, client: node.clientWidth }
    ))
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(node)
    for (const child of Array.from(node.children)) observer.observe(child)
    return () => observer.disconnect()
  })

  const overflows = size.scroll > size.client + 1

  useEffect(() => {
    if (overflows && bar.current && area.current) bar.current.scrollLeft = area.current.scrollLeft
  }, [overflows])

  const follow = (from: HTMLDivElement | null, to: HTMLDivElement | null) => {
    if (!from || !to) return
    if (syncing.current === from) {
      syncing.current = null
      return
    }
    if (to.scrollLeft === from.scrollLeft) return
    syncing.current = to
    to.scrollLeft = from.scrollLeft
  }

  return (
    <div data-slot="horizontal-scroll" className={cn('min-w-0', className)} {...props}>
      <div
        ref={area}
        data-slot="horizontal-scroll-area"
        className="relative min-w-0 overflow-x-auto overflow-y-hidden rounded-lg border [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        onScroll={() => follow(area.current, bar.current)}
      >
        {children}
      </div>
      {overflows && (
        <div
          ref={bar}
          data-slot="horizontal-scroll-bar"
          aria-hidden
          className={cn('sticky bottom-0 z-20 overflow-x-auto overflow-y-hidden bg-background/90', barClassName)}
          onScroll={() => follow(bar.current, area.current)}
        >
          <div className="h-px" style={{ width: size.scroll }} />
        </div>
      )}
    </div>
  )
}
