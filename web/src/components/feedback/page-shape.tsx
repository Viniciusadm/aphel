import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useLocation } from 'react-router'
import { Skeleton } from '@/components/ui/skeleton'
import { readStorage, writeStorage } from '@/lib/storage'
import { cn } from '@/lib/utils'
import { measureWithin, type RecordedShape, type ShapeItem } from './shape-skeleton'

const PREFIX = 'aphel.page-shape.'
const RECORD_WINDOW_MS = 15_000
const requested = new Set<string>()

function readPageShape(path: string): RecordedShape | null {
  try {
    const stored = JSON.parse(readStorage(PREFIX + path) ?? 'null') as RecordedShape | null
    return stored && Array.isArray(stored.items) ? stored : null
  } catch {
    return null
  }
}

function pageRootIn(main: Element): Element | null {
  return main.querySelector('[data-slot="page"]') ?? main.querySelector('[data-slot="page-header"]')?.parentElement ?? null
}

function pageRootOf(element: Element): Element | null {
  const page = element.closest('[data-slot="page"]')
  if (page) return page
  for (let node = element.parentElement; node; node = node.parentElement) {
    if (node.querySelector(':scope > [data-slot="page-header"]')) return node
  }
  return null
}

function usePageKey(): string {
  const { pathname, search } = useLocation()
  return pathname + search
}

export function PageShapeRecorder() {
  const pathname = usePageKey()
  useEffect(() => {
    const main = document.querySelector('main')
    if (!main) return
    let timer = 0
    const record = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        if (!requested.has(pathname) && readStorage(PREFIX + pathname) === null) return
        if (main.querySelector('[aria-busy="true"]')) return
        const page = pageRootIn(main)
        if (!page) return
        writeStorage(PREFIX + pathname, JSON.stringify(measureWithin(page)))
      }, 400)
    }
    const observer = new MutationObserver(record)
    observer.observe(main, { childList: true, subtree: true })
    record()
    const stop = window.setTimeout(() => observer.disconnect(), RECORD_WINDOW_MS)
    return () => {
      observer.disconnect()
      window.clearTimeout(stop)
      window.clearTimeout(timer)
    }
  }, [pathname])
  return null
}

interface Placed {
  height: number
  items: ShapeItem[]
  width: number
  left: number
}

function place(shape: RecordedShape, element: HTMLElement): Placed | null {
  const page = pageRootOf(element)
  if (!page) return null
  const frame = page.getBoundingClientRect()
  const own = element.getBoundingClientRect()
  const top = own.top - frame.top
  const left = own.left - frame.left
  const items = shape.items.filter((item) => {
    if (item.y < top - 1) return false
    const x = item.x * frame.width - left
    return x + item.w * frame.width > 0 && x < own.width + 2
  })
  if (items.length === 0 || shape.height - top <= 0) return null
  return { height: shape.height - top, items: items.map((item) => ({ ...item, y: item.y - top })), width: frame.width, left }
}

export function PageShapeSkeleton({ children, className }: { children: ReactNode; className?: string }) {
  const pathname = usePageKey()
  const ref = useRef<HTMLDivElement>(null)
  const [placed, setPlaced] = useState<Placed | null>(null)
  useLayoutEffect(() => {
    requested.add(pathname)
    const shape = readPageShape(pathname)
    if (shape && ref.current) setPlaced(place(shape, ref.current))
  }, [pathname])
  if (!placed) {
    return (
      <div ref={ref} className={className}>
        {children}
      </div>
    )
  }
  return (
    <div ref={ref} aria-busy="true" className={cn('relative w-full', className)} style={{ height: placed.height }}>
      {placed.items.map((item, index) => {
        const position = { left: item.x * placed.width - placed.left, width: item.w * placed.width, top: item.y, height: item.h }
        if (item.kind === 'band') return <div key={index} className="absolute border-t bg-background" style={position} />
        if (item.kind === 'frame') return <div key={index} className="absolute border bg-card" style={{ ...position, borderRadius: item.r }} />
        return (
          <Skeleton
            key={index}
            className={cn('absolute', item.kind === 'text' ? 'rounded-sm' : item.kind === 'round' ? 'rounded-full' : 'rounded-md')}
            style={item.kind === 'text' ? { ...position, top: item.y + item.h * 0.2, height: item.h * 0.6 } : position}
          />
        )
      })}
    </div>
  )
}
