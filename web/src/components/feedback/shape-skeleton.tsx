import { useEffect, useRef, type ReactNode, type RefObject } from 'react'
import { Skeleton } from '@/components/ui/skeleton'
import { readStorage, writeStorage } from '@/lib/storage'
import { cn } from '@/lib/utils'
import { PageLoader } from './PageLoader'

const PREFIX = 'aphel.form-shape.'
const MAX_ITEMS = 400
const RECORD_WINDOW_MS = 2000
const BOX_TAGS = new Set(['INPUT', 'TEXTAREA', 'SELECT', 'BUTTON'])
const BOX_ROLES = new Set(['combobox', 'switch', 'checkbox', 'radio', 'textbox', 'slider', 'tab'])

export interface ShapeItem {
  kind: 'box' | 'text' | 'round' | 'band' | 'frame'
  x: number
  y: number
  w: number
  h: number
  r?: number
}

export interface RecordedShape {
  height: number
  items: ShapeItem[]
}

function isShape(value: unknown): value is RecordedShape {
  const shape = value as RecordedShape | null
  return Boolean(shape && typeof shape.height === 'number' && Array.isArray(shape.items))
}

export function readRecordedShape(key: string): RecordedShape | null {
  try {
    const stored: unknown = JSON.parse(readStorage(PREFIX + key) ?? 'null')
    return isShape(stored) ? stored : null
  } catch {
    return null
  }
}

function isBox(element: Element, style: CSSStyleDeclaration): boolean {
  if (BOX_TAGS.has(element.tagName)) return true
  if (element.getAttribute('contenteditable') === 'true') return true
  const role = element.getAttribute('role')
  if (role && BOX_ROLES.has(role)) return true
  return parseFloat(style.borderTopWidth) > 0 && element.querySelector('input, textarea, [contenteditable="true"]') !== null
}

function isFrame(style: CSSStyleDeclaration): boolean {
  const bordered = parseFloat(style.borderTopWidth) > 0 && parseFloat(style.borderLeftWidth) > 0
  return bordered && parseFloat(style.borderTopLeftRadius) > 0 && style.borderStyle !== 'none'
}

function contentStart(root: Element): Element[] {
  const children = [...root.children]
  const header = children.findIndex((child) => child.matches('[data-slot="page-header"]'))
  if (header === -1) return [root]
  return children.slice(header + 1).filter((child) => !child.hasAttribute('data-shape-static'))
}

export function measureWithin(root: Element): RecordedShape {
  const frame = root.getBoundingClientRect()
  return { height: Math.round(frame.height), items: collect(root, frame, frame.top, [root]) }
}

function collect(root: Element, frame: DOMRect, origin: number, parts: Element[]): ShapeItem[] {
  const items: ShapeItem[] = []
  const push = (kind: ShapeItem['kind'], rect: DOMRect, radius?: number) => {
    if (rect.width <= 2 || rect.height <= 2 || items.length >= MAX_ITEMS) return
    items.push({
      kind,
      x: (rect.left - frame.left) / frame.width,
      y: Math.round(rect.top - origin),
      w: rect.width / frame.width,
      h: Math.round(rect.height),
      ...(radius ? { r: radius } : {}),
    })
  }
  const walk = (element: Element) => {
    for (const node of element.childNodes) {
      if (node.nodeType === Node.TEXT_NODE) {
        if (!node.textContent?.trim()) continue
        const range = document.createRange()
        range.selectNodeContents(node)
        for (const rect of range.getClientRects()) push('text', rect)
        continue
      }
      if (!(node instanceof Element)) continue
      const rect = node.getBoundingClientRect()
      if (rect.width <= 2 || rect.height <= 2) continue
      if (node.tagName === 'svg' || node.tagName === 'IMG') {
        push('round', rect)
        continue
      }
      const style = getComputedStyle(node)
      if (style.visibility === 'hidden' || style.opacity === '0') continue
      if (node.getAttribute('data-slot') === 'dialog-footer') push('band', rect)
      if (isBox(node, style)) {
        const role = node.getAttribute('role')
        push(role === 'switch' || role === 'radio' ? 'round' : 'box', rect)
        continue
      }
      if (isFrame(style)) push('frame', rect, parseFloat(style.borderTopLeftRadius))
      walk(node)
    }
  }
  for (const part of parts) {
    if (part === root) walk(root)
    else {
      const style = getComputedStyle(part)
      if (isFrame(style)) push('frame', part.getBoundingClientRect(), parseFloat(style.borderTopLeftRadius))
      walk(part)
    }
  }
  return items
}

function measure(target: Element): RecordedShape | null {
  const root = getComputedStyle(target).display === 'contents' ? target.firstElementChild : target
  if (!root) return null
  const parts = contentStart(root)
  if (parts.length === 0) return null
  const frame = root.getBoundingClientRect()
  const origin = parts[0] === root ? frame.top : parts[0].getBoundingClientRect().top
  const items = collect(root, frame, origin, parts)
  const bottom = parts.length === 1 && parts[0] === root ? frame.bottom : Math.max(...parts.map((part) => part.getBoundingClientRect().bottom))
  return { height: Math.round(bottom - origin), items }
}

export function useShapeRecorder(key: string | null, ref: RefObject<Element | null>) {
  useEffect(() => {
    const root = ref.current
    if (!key || !root) return
    let timer = 0
    const record = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        if (!root.isConnected) return
        const shape = measure(root)
        if (shape) writeStorage(PREFIX + key, JSON.stringify(shape))
      }, 300)
    }
    const observer = new MutationObserver(record)
    observer.observe(root, { childList: true, subtree: true })
    record()
    const stop = window.setTimeout(() => observer.disconnect(), RECORD_WINDOW_MS)
    return () => {
      observer.disconnect()
      window.clearTimeout(stop)
    }
  }, [key, ref])
}

export function ShapeScope({ shape, children }: { shape: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  useShapeRecorder(shape, ref)
  return (
    <div ref={ref} className="contents">
      {children}
    </div>
  )
}

export function RecordedShapeSkeleton({ shape, className }: { shape: RecordedShape; className?: string }) {
  return (
    <div aria-busy="true" className={cn('relative w-full', className)} style={{ height: shape.height }}>
      {shape.items.map((item, index) => {
        const position = { left: `${item.x * 100}%`, width: `${item.w * 100}%`, top: item.y, height: item.h }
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

export function ShapeSkeleton({ shape, fallback }: { shape: string; fallback?: ReactNode }) {
  const recorded = readRecordedShape(shape)
  if (!recorded) return <>{fallback ?? <PageLoader />}</>
  return <RecordedShapeSkeleton shape={recorded} />
}
