import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  MouseSensor,
  TouchSensor,
  closestCorners,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
  type Announcements,
  type DragEndEvent,
  type KeyboardCoordinateGetter,
  type UniqueIdentifier,
} from '@dnd-kit/core'
import { useState, type ComponentProps, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { Badge } from './badge'
import { defaultUiLabels } from './default-labels'
import { useUiLabels, type UiLabels } from './labels-context'

export const MOUSE_DRAG_DISTANCE = 6
export const TOUCH_DRAG_DELAY_MS = 250
export const TOUCH_DRAG_TOLERANCE = 5

export function useBoardSensors() {
  return useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: MOUSE_DRAG_DISTANCE } }),
    useSensor(TouchSensor, { activationConstraint: { delay: TOUCH_DRAG_DELAY_MS, tolerance: TOUCH_DRAG_TOLERANCE } }),
    useSensor(KeyboardSensor, { coordinateGetter: columnKeyboardCoordinates }),
  )
}

const columnKeyboardCoordinates: KeyboardCoordinateGetter = (event, { context }) => {
  const step = event.code === 'ArrowLeft' || event.code === 'ArrowUp' ? -1 : event.code === 'ArrowRight' || event.code === 'ArrowDown' ? 1 : 0
  if (step === 0) return undefined
  event.preventDefault()
  const { active, over, collisionRect, droppableRects, droppableContainers } = context
  if (!active || !collisionRect) return undefined
  const columns = droppableContainers
    .getEnabled()
    .map((container) => ({ id: container.id, rect: droppableRects.get(container.id) }))
    .filter((entry): entry is { id: UniqueIdentifier; rect: NonNullable<typeof entry.rect> } => Boolean(entry.rect))
    .sort((left, right) => left.rect.left - right.rect.left || left.rect.top - right.rect.top)
  const current = over ? columns.findIndex((entry) => entry.id === over.id) : -1
  const start =
    current >= 0
      ? current
      : columns.findIndex((entry) => collisionRect.left + collisionRect.width / 2 < entry.rect.left + entry.rect.width)
  const target = columns[(start < 0 ? columns.length - 1 : start) + step]
  if (!target) return undefined
  return {
    x: target.rect.left + (target.rect.width - collisionRect.width) / 2,
    y: target.rect.top + Math.min(16, Math.max(0, target.rect.height - collisionRect.height)),
  }
}

interface DragData {
  label?: string
  data?: unknown
}

export interface BoardProps {
  onMove: (itemId: string, columnId: string, data: unknown) => void
  renderOverlay?: (itemId: string, data: unknown) => ReactNode
  label?: string
  busy?: boolean
  className?: string
  children: ReactNode
}

export function Board({ onMove, renderOverlay, label, busy, className, children }: BoardProps) {
  const text = withFallback(useUiLabels())
  const sensors = useBoardSensors()
  const [active, setActive] = useState<{ id: string; data: unknown } | null>(null)
  const labelOf = (entry: { id: UniqueIdentifier; data: { current?: DragData } }) => entry.data.current?.label ?? String(entry.id)
  const announcements: Announcements = {
    onDragStart: ({ active: dragged }) => text.picked(labelOf(dragged)),
    onDragOver: ({ active: dragged, over }) => (over ? text.over(labelOf(dragged), labelOf(over)) : undefined),
    onDragEnd: ({ active: dragged, over }) => (over ? text.dropped(labelOf(dragged), labelOf(over)) : undefined),
    onDragCancel: ({ active: dragged }) => text.cancelled(labelOf(dragged)),
  }

  const handleDragEnd = ({ active: dragged, over }: DragEndEvent) => {
    setActive(null)
    if (over) onMove(String(dragged.id), String(over.id), (dragged.data.current as DragData | undefined)?.data)
  }

  return (
    <DndContext
      sensors={sensors}
      collisionDetection={closestCorners}
      onDragStart={({ active: dragged }) => setActive({ id: String(dragged.id), data: (dragged.data.current as DragData | undefined)?.data })}
      onDragEnd={handleDragEnd}
      onDragCancel={() => setActive(null)}
      accessibility={{ announcements, screenReaderInstructions: { draggable: text.instructions } }}
    >
      <div
        role="region"
        aria-label={label}
        aria-busy={busy || undefined}
        className={cn('scroll-smooth-thin flex min-h-0 min-w-0 flex-1 gap-3 overflow-x-auto overscroll-x-contain pb-3', className)}
      >
        {children}
      </div>
      <DragOverlay dropAnimation={null}>{active && renderOverlay ? renderOverlay(active.id, active.data) : null}</DragOverlay>
    </DndContext>
  )
}

export interface BoardColumnProps {
  id: string
  title: string
  heading?: ReactNode
  count?: number
  countLabel?: string
  accent?: string
  accentColor?: string | null
  summary?: ReactNode
  footer?: ReactNode
  compact?: boolean
  className?: string
  children: ReactNode
}

export function BoardColumn({
  id,
  title,
  heading,
  count,
  countLabel,
  accent,
  accentColor,
  summary,
  footer,
  compact = false,
  className,
  children,
}: BoardColumnProps) {
  const { setNodeRef, isOver } = useDroppable({ id, data: { label: title } satisfies DragData })
  const headingId = `board-column-${id}`
  return (
    <section
      aria-labelledby={headingId}
      className={cn(
        'flex shrink-0 snap-start flex-col rounded-lg border bg-muted/40 transition-colors',
        compact ? 'w-full' : 'w-full md:w-72',
        isOver && 'border-primary bg-primary/5',
        className,
      )}
    >
      <header className="grid gap-1 border-b px-3 py-2">
        <div className="flex items-center gap-2">
          <span
            className={cn('size-2 shrink-0 rounded-full', accent ?? 'bg-muted-foreground')}
            style={accentColor ? { backgroundColor: accentColor } : undefined}
            aria-hidden="true"
          />
          <h2 id={headingId} title={title} className="min-w-0 flex-1 truncate text-sm font-semibold">
            {heading ?? title}
          </h2>
          {count !== undefined && (
            <Badge variant="secondary" aria-label={countLabel}>
              {count}
            </Badge>
          )}
        </div>
        {summary}
      </header>
      <ul ref={setNodeRef} className={cn('scroll-smooth-thin flex flex-1 flex-col overflow-y-auto', compact ? 'gap-0' : 'min-h-24 gap-2 p-2')}>
        {children}
      </ul>
      {footer && <div className="border-t p-2">{footer}</div>}
    </section>
  )
}

export interface BoardCardProps extends Omit<ComponentProps<'li'>, 'id' | 'children'> {
  id: string
  label: string
  data?: unknown
  disabled?: boolean
  children: ReactNode
}

export function BoardCard({ id, label, data, disabled = false, className, children, ...props }: BoardCardProps) {
  const { attributes, listeners, setNodeRef, isDragging } = useDraggable({ id, disabled, data: { label, data } satisfies DragData })
  const { role: _role, tabIndex: _tabIndex, 'aria-describedby': _describedBy, ...dragAttributes } = attributes
  return (
    <li
      ref={setNodeRef}
      className={cn('list-none touch-manipulation', isDragging && 'opacity-40', className)}
      {...props}
      {...dragAttributes}
      {...listeners}
    >
      {children}
    </li>
  )
}

function withFallback(labels: UiLabels) {
  const fallback = defaultUiLabels()
  const pick = <K extends keyof UiLabels>(key: K) => (labels[key] ?? fallback[key]) as NonNullable<UiLabels[K]>
  return {
    instructions: pick('boardInstructions'),
    picked: pick('boardPicked'),
    over: pick('boardOver'),
    dropped: pick('boardDropped'),
    cancelled: pick('boardCancelled'),
  }
}
