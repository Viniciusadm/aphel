import { useEffect, useRef, type ReactNode } from 'react'
import { SLOT_EVENT, type PortalSlots } from './slot-events'

export interface PortalSlotProps<T> {
  slots?: PortalSlots
  name: string
  props?: Record<string, unknown>
  fallback?: ReactNode
  onChange?: (detail: T) => void
  className?: string
}

export function PortalSlot<T = unknown>({ slots, name, props, fallback = null, onChange, className }: PortalSlotProps<T>) {
  const islands = slots?.[name] ?? []
  const holder = useRef<HTMLDivElement>(null)
  const handler = useRef(onChange)
  const serialized = JSON.stringify(props ?? {})
  const providers = islands.join(' ')

  useEffect(() => {
    handler.current = onChange
  })

  useEffect(() => {
    const node = holder.current
    if (!node) return
    const listen = (event: Event) => handler.current?.((event as CustomEvent<T>).detail)
    node.addEventListener(SLOT_EVENT, listen)
    document.dispatchEvent(new Event('aphel:islands'))
    return () => node.removeEventListener(SLOT_EVENT, listen)
  }, [serialized, providers])

  if (!islands.length) return <>{fallback}</>
  return (
    <div ref={holder} className={className}>
      {islands.map((island) => <div key={`${island}:${serialized}`} data-island={island} data-props={serialized} />)}
    </div>
  )
}
