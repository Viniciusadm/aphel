import { useCallback, useEffect, useState, type KeyboardEvent, type PointerEvent, type RefObject } from 'react'

interface Offset {
  x: number
  y: number
}

const CENTER: Offset = { x: 0, y: 0 }
const STEP = 24
const MARGIN = 8

export function useMovable(content: RefObject<HTMLElement | null>, enabled: boolean) {
  const [offset, setOffset] = useState<Offset>(CENTER)

  const move = useCallback(
    (x: number, y: number) => {
      setOffset((current) => {
        const box = content.current?.getBoundingClientRect()
        if (!box) return current
        const left = box.left - current.x
        const top = box.top - current.y
        const clamp = (value: number, low: number, high: number) => Math.min(Math.max(value, low), Math.max(low, high))
        return {
          x: clamp(x, MARGIN - left, window.innerWidth - MARGIN - box.width - left),
          y: clamp(y, MARGIN - top, window.innerHeight - MARGIN - box.height - top),
        }
      })
    },
    [content],
  )

  useEffect(() => {
    if (!enabled) return
    const keep = () => setOffset((current) => (current === CENTER ? current : CENTER))
    window.addEventListener('resize', keep)
    return () => window.removeEventListener('resize', keep)
  }, [enabled])

  const onPointerDown = (event: PointerEvent<HTMLElement>) => {
    if (event.button !== 0) return
    event.preventDefault()
    const origin = { x: event.clientX - offset.x, y: event.clientY - offset.y }
    const onMove = (next: globalThis.PointerEvent) => move(next.clientX - origin.x, next.clientY - origin.y)
    const stop = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', stop)
      window.removeEventListener('pointercancel', stop)
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', stop)
    window.addEventListener('pointercancel', stop)
  }

  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    const steps: Record<string, Offset> = {
      ArrowLeft: { x: -STEP, y: 0 },
      ArrowRight: { x: STEP, y: 0 },
      ArrowUp: { x: 0, y: -STEP },
      ArrowDown: { x: 0, y: STEP },
    }
    if (event.key === 'Home') {
      event.preventDefault()
      setOffset(CENTER)
      return
    }
    const step = steps[event.key]
    if (!step) return
    event.preventDefault()
    move(offset.x + step.x, offset.y + step.y)
  }

  return {
    style: enabled ? { translate: `calc(-50% + ${offset.x}px) calc(-50% + ${offset.y}px)` } : undefined,
    handle: { onPointerDown, onKeyDown, onDoubleClick: () => setOffset(CENTER) },
  }
}
