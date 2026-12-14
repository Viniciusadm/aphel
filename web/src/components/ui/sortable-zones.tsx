import {
  DndContext,
  KeyboardSensor,
  PointerSensor,
  closestCorners,
  useDroppable,
  useSensor,
  useSensors,
  type Announcements,
  type DragEndEvent,
  type UniqueIdentifier,
} from '@dnd-kit/core'
import { SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import type { CSSProperties, ReactNode } from 'react'
import { defaultUiLabels } from './default-labels'
import { useUiLabels } from './labels-context'

export interface SortableZonesAnnouncements {
  picked: (item: string) => string
  over: (item: string, target: string) => string
  dropped: (item: string, target: string) => string
  cancelled: (item: string) => string
}

export interface SortableZonesProps {
  onMove: (itemId: string, overId: string) => void
  itemLabel: (itemId: string) => string
  targetLabel: (overId: string) => string
  announcements?: SortableZonesAnnouncements
  instructions?: string
  children: ReactNode
}

export function SortableZones({ onMove, itemLabel, targetLabel, announcements, instructions, children }: SortableZonesProps) {
  const labels = useUiLabels()
  const fallback = defaultUiLabels()
  const text: SortableZonesAnnouncements = announcements ?? {
    picked: labels.boardPicked ?? fallback.boardPicked!,
    over: labels.boardOver ?? fallback.boardOver!,
    dropped: labels.boardDropped ?? fallback.boardDropped!,
    cancelled: labels.boardCancelled ?? fallback.boardCancelled!,
  }
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )
  const item = (id: UniqueIdentifier) => itemLabel(String(id))
  const target = (id: UniqueIdentifier) => targetLabel(String(id))
  const accessibility: Announcements = {
    onDragStart: ({ active }) => text.picked(item(active.id)),
    onDragOver: ({ active, over }) => (over ? text.over(item(active.id), target(over.id)) : undefined),
    onDragEnd: ({ active, over }) => (over ? text.dropped(item(active.id), target(over.id)) : undefined),
    onDragCancel: ({ active }) => text.cancelled(item(active.id)),
  }

  const handleDragEnd = ({ active, over }: DragEndEvent) => {
    if (!over || active.id === over.id) return
    onMove(String(active.id), String(over.id))
  }

  return (
    <DndContext
      sensors={sensors}
      collisionDetection={closestCorners}
      onDragEnd={handleDragEnd}
      accessibility={{
        announcements: accessibility,
        screenReaderInstructions: { draggable: instructions ?? labels.reorderInstructions ?? fallback.reorderInstructions! },
      }}
    >
      {children}
    </DndContext>
  )
}

export function useSortableZone(id: string) {
  const { setNodeRef, isOver } = useDroppable({ id })
  return { ref: setNodeRef, isOver }
}

export function SortableZone({ id, items, children }: { id: string; items: string[]; children: ReactNode }) {
  return (
    <SortableContext id={id} items={items} strategy={verticalListSortingStrategy}>
      {children}
    </SortableContext>
  )
}

export function useSortableItem(id: string) {
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({ id })
  const style: CSSProperties = { transform: CSS.Translate.toString(transform), transition }
  return {
    ref: setNodeRef,
    style,
    isDragging,
    handleRef: setActivatorNodeRef,
    handleProps: { ...attributes, ...listeners },
  }
}
