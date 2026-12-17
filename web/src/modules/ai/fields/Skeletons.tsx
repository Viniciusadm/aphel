import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'

export function DecisionLineSkeleton({ actions }: { actions: boolean }) {
  return (
    <div className="grid gap-1">
      <div className="flex items-center gap-2">
        <SkeletonLine line="h-5" className="h-3.5 w-28" />
        <Skeleton className="h-5.5 w-20" />
        <SkeletonLine line="h-4" className="h-3 w-24" />
      </div>
      <SkeletonLine line="h-5" className="h-4 w-48 max-w-full" />
      <SkeletonLine line="h-4" className="h-3 w-72 max-w-full" />
      {actions && (
        <div className="flex gap-2">
          <Skeleton className="h-(--control-height-sm) w-20" />
          <Skeleton className="h-(--control-height-sm) w-20" />
        </div>
      )}
    </div>
  )
}
