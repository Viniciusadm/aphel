import {
  DndContext,
  KeyboardSensor,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type Announcements,
  type DragEndEvent,
  type KeyboardCoordinateGetter,
  type UniqueIdentifier,
} from '@dnd-kit/core'
import {
  SortableContext,
  rectSortingStrategy,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { GripVertical } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { defaultUiLabels } from './default-labels'
import { useUiLabels, type UiLabels } from './labels-context'
import { moveItem } from './move-item'

export interface SortableListProps<T> {
  items: T[]
  getId: (item: T) => string
  getLabel: (item: T) => string
  onReorder: (ids: string[], from: number, to: number) => void
  renderItem: (item: T, handle: ReactNode, index: number) => ReactNode
  disabled?: boolean
  label?: string
  className?: string
  layout?: 'list' | 'grid'
  itemClassName?: string | ((item: T) => string | undefined)
  draggingClassName?: string
  handleClassName?: string
}

export function SortableList<T>({
  items,
  getId,
  getLabel,
  onReorder,
  renderItem,
  disabled = false,
  label,
  className,
  layout = 'list',
  itemClassName,
  draggingClassName,
  handleClassName,
}: SortableListProps<T>) {
  const labels = useUiLabels()
  const text = withFallback(labels)
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: layout === 'grid' ? orderedKeyboardCoordinates : sortableKeyboardCoordinates }),
  )
  const ids = items.map(getId)
  const labelOf = (id: UniqueIdentifier) => {
    const item = items.find((candidate) => getId(candidate) === String(id))
    return item ? getLabel(item) : String(id)
  }
  const positionOf = (id: UniqueIdentifier) => ids.indexOf(String(id)) + 1

  const announcements: Announcements = {
    onDragStart: ({ active }) => text.picked(labelOf(active.id)),
    onDragOver: ({ active, over }) => (over ? text.over(labelOf(active.id), positionOf(over.id), ids.length) : undefined),
    onDragEnd: ({ active, over }) => (over ? text.dropped(labelOf(active.id), positionOf(over.id), ids.length) : undefined),
    onDragCancel: ({ active }) => text.cancelled(labelOf(active.id)),
  }

  const handleDragEnd = ({ active, over }: DragEndEvent) => {
    if (!over || active.id === over.id) return
    const from = ids.indexOf(String(active.id))
    const to = ids.indexOf(String(over.id))
    if (from < 0 || to < 0) return
    onReorder(moveItem(ids, from, to), from, to)
  }

  return (
    <DndContext
      sensors={sensors}
      collisionDetection={closestCenter}
      onDragEnd={handleDragEnd}
      accessibility={{ announcements, screenReaderInstructions: { draggable: text.instructions } }}
    >
      <SortableContext items={ids} strategy={layout === 'grid' ? rectSortingStrategy : verticalListSortingStrategy} disabled={disabled}>
        <ul className={cn('grid gap-2', className)} aria-label={label}>
          {items.map((item, index) => (
            <SortableItem
              key={ids[index]}
              id={ids[index] ?? ''}
              handleLabel={text.handle(getLabel(item))}
              disabled={disabled}
              className={typeof itemClassName === 'function' ? itemClassName(item) : itemClassName}
              draggingClassName={draggingClassName}
              handleClassName={handleClassName}
            >
              {(handle) => renderItem(item, handle, index)}
            </SortableItem>
          ))}
        </ul>
      </SortableContext>
    </DndContext>
  )
}

const PREVIOUS_KEYS = ['ArrowLeft', 'ArrowUp']
const NEXT_KEYS = ['ArrowRight', 'ArrowDown']

const orderedKeyboardCoordinates: KeyboardCoordinateGetter = (event, { context }) => {
  const step = PREVIOUS_KEYS.includes(event.code) ? -1 : NEXT_KEYS.includes(event.code) ? 1 : 0
  if (step === 0) return undefined
  event.preventDefault()
  const { active, over, collisionRect, droppableRects, droppableContainers } = context
  if (!active || !collisionRect) return undefined
  const order = droppableContainers
    .getEnabled()
    .map((container) => ({ id: container.id, rect: droppableRects.get(container.id) }))
    .filter((entry): entry is { id: UniqueIdentifier; rect: NonNullable<typeof entry.rect> } => Boolean(entry.rect))
    .sort((left, right) => left.rect.top - right.rect.top || left.rect.left - right.rect.left)
  const current = order.findIndex((entry) => entry.id === (over?.id ?? active.id))
  const target = order[current + step]
  if (current < 0 || !target) return undefined
  return {
    x: target.rect.left + (target.rect.width - collisionRect.width) / 2,
    y: target.rect.top + (target.rect.height - collisionRect.height) / 2,
  }
}

interface SortableItemProps {
  id: string
  handleLabel: string
  disabled: boolean
  className?: string
  draggingClassName?: string
  handleClassName?: string
  children: (handle: ReactNode) => ReactNode
}

function SortableItem({ id, handleLabel, disabled, className, draggingClassName, handleClassName, children }: SortableItemProps) {
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({
    id,
    disabled,
  })
  const handle = (
    <button
      type="button"
      ref={setActivatorNodeRef}
      className={cn(
        'flex size-8 shrink-0 cursor-grab touch-none items-center justify-center rounded-md text-muted-foreground transition-colors outline-none hover:bg-accent hover:text-accent-foreground focus-visible:ring-2 focus-visible:ring-ring active:cursor-grabbing disabled:cursor-not-allowed disabled:opacity-50',
        handleClassName,
      )}
      disabled={disabled}
      {...attributes}
      {...listeners}
      aria-label={handleLabel}
    >
      <GripVertical className="size-4" aria-hidden />
    </button>
  )
  return (
    <li
      ref={setNodeRef}
      style={{ transform: CSS.Translate.toString(transform), transition }}
      className={cn('relative', className, isDragging && cn('z-10 opacity-90 shadow-lg', draggingClassName))}
    >
      {children(handle)}
    </li>
  )
}

function withFallback(labels: UiLabels) {
  const fallback = defaultUiLabels()
  const pick = <K extends keyof UiLabels>(key: K) => (labels[key] ?? fallback[key]) as NonNullable<UiLabels[K]>
  return {
    handle: pick('reorderHandle'),
    instructions: pick('reorderInstructions'),
    picked: pick('reorderPicked'),
    over: pick('reorderOver'),
    dropped: pick('reorderDropped'),
    cancelled: pick('reorderCancelled'),
  }
}
