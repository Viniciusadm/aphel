import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'

const BUBBLES = [
  { outgoing: false, width: 'w-28' },
  { outgoing: true, width: 'w-48' },
  { outgoing: false, width: 'w-44' },
  { outgoing: true, width: 'w-56' },
]

export function ConversationPanelSkeleton({ canReply }: { canReply: boolean }) {
  return (
    <div className="flex min-h-0 w-full flex-col" aria-busy="true">
      <div className="flex min-w-0 items-center gap-2 border-b bg-muted/30 px-3 py-2">
        <Skeleton className="size-8 shrink-0 rounded-full" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <SkeletonLine line="h-5" className="h-3.5 w-40" />
          <SkeletonLine line="h-4" className="h-3 w-56 max-w-full" />
        </div>
        <Skeleton className="h-5.5 w-14" />
        <Skeleton className="size-(--control-height-md) rounded-md" />
      </div>
      <div className="min-h-[240px] flex-1 overflow-hidden px-3 py-4">
        <ul className="mx-auto grid max-w-3xl gap-3">
          {BUBBLES.map((bubble, index) => (
            <li key={index} className={cn('flex', bubble.outgoing ? 'justify-end' : 'justify-start')}>
              <div className={cn('grid gap-1 rounded-2xl border px-3 py-2', bubble.outgoing ? 'border-primary/20 bg-primary/5' : 'border-transparent bg-muted')}>
                <SkeletonLine line="h-4" className="h-3 w-16" />
                <SkeletonLine line="h-5" className={cn('h-3.5', bubble.width)} />
                <SkeletonLine line="h-4 justify-end" className="h-2.5 w-20" />
              </div>
            </li>
          ))}
        </ul>
      </div>
      {canReply ? (
        <div className="grid gap-2 border-t p-3">
          <Skeleton className="h-10 w-full rounded-(--input-radius)" />
          <div className="flex justify-end">
            <Skeleton className="h-(--control-height-sm) w-20" />
          </div>
        </div>
      ) : (
        <div className="border-t p-3">
          <SkeletonLine line="h-5" className="h-3.5 w-64" />
        </div>
      )}
    </div>
  )
}
