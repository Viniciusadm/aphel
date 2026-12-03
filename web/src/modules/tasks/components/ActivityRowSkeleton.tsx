import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'

export function ActivityRowSkeleton() {
  return (
    <li aria-hidden className="flex items-start gap-3 rounded-md border bg-card px-3 py-2.5">
      <Skeleton className="mt-1.5 size-4 shrink-0 rounded-sm" />
      <Skeleton className="size-7 shrink-0 rounded-full" />
      <div className="grid min-w-0 flex-1 gap-1">
        <SkeletonLine line="h-5" className="h-4 w-56 max-w-full" />
        <SkeletonLine line="h-4" className="h-3 w-96 max-w-full" />
      </div>
      <div className="flex shrink-0 items-center gap-1">
        <div className="hidden items-center gap-1 md:flex">
          <div className="flex h-(--control-height-sm) items-center px-3">
            <Skeleton className="h-3 w-12" />
          </div>
          <div className="flex h-(--control-height-sm) items-center px-3">
            <Skeleton className="h-3 w-16" />
          </div>
        </div>
        <div className="flex size-(--control-height-md) items-center justify-center">
          <Skeleton className="size-4" />
        </div>
      </div>
    </li>
  )
}
