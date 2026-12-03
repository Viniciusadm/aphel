import { SkeletonLine } from '@/components/ui/skeleton'

export function NoteCardSkeleton({ reply }: { reply: boolean }) {
  return (
    <li aria-hidden className="grid gap-2 rounded-md border bg-card px-4 py-3">
      <div className="flex items-center gap-2">
        <SkeletonLine line="h-(--control-height-sm)" className="h-3 w-24" />
        <SkeletonLine line="h-(--control-height-sm)" className="h-3 w-28" />
      </div>
      <SkeletonLine line="h-5" className="h-4 w-3/4" />
      {reply && (
        <div className="border-l-2 pl-3">
          <SkeletonLine line="h-(--control-height-sm)" className="h-3 w-20" />
        </div>
      )}
    </li>
  )
}
