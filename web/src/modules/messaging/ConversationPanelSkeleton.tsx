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
      <div className="grid gap-2 border-b bg-muted/30 p-3">
        <div className="flex min-w-0 items-start gap-2">
          <Skeleton className="size-10 shrink-0 rounded-full" />
          <div className="grid min-w-0 flex-1 gap-0.5">
            <SkeletonLine line="h-6" className="h-4 w-40" />
            <SkeletonLine line="h-4" className="h-3 w-56 max-w-full" />
          </div>
          <Skeleton className="h-5.5 w-14" />
        </div>
        <div className="flex items-center gap-4">
          <SkeletonLine line={canReply ? 'h-(--control-height-sm)' : 'h-5'} className="h-3.5 w-40" />
          {canReply && <Skeleton className="h-(--control-height-sm) w-20" />}
        </div>
        {canReply && (
          <div className="grid gap-2 sm:grid-cols-2">
            {[0, 1].map((index) => (
              <div key={index} className="grid content-start gap-2">
                <SkeletonLine line="h-3.5" className="h-3.5 w-20" />
                <Skeleton className="h-(--control-height-md) w-full rounded-(--input-radius)" />
              </div>
            ))}
          </div>
        )}
      </div>
      <div className="min-h-[240px] flex-1 overflow-hidden p-3">
        <ul className="grid gap-2">
          {BUBBLES.map((bubble, index) => (
            <li key={index} className={cn('flex', bubble.outgoing ? 'justify-end' : 'justify-start')}>
              <div className={cn('grid gap-1 rounded-lg border px-3 py-2', bubble.outgoing ? 'border-primary/20 bg-primary/5' : 'bg-card shadow-xs')}>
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
          <Skeleton className="h-20 w-full rounded-(--input-radius)" />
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
