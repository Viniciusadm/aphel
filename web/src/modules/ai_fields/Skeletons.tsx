import { ItemList, ItemRow } from '@/components/ui/item-list'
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

export function SuggestionsSkeleton() {
  return (
    <ItemList aria-busy="true">
      {[0, 1, 2].map((index) => (
        <ItemRow key={index} className="grid gap-2">
          <div className="flex items-center justify-between gap-2">
            <span className="flex min-w-0 items-center gap-2">
              <Skeleton className="h-5.5 w-20" />
              <SkeletonLine line="h-5" className="h-4 w-40" />
            </span>
            <Skeleton className="h-(--control-height-sm) w-20" />
          </div>
          <DecisionLineSkeleton actions />
        </ItemRow>
      ))}
    </ItemList>
  )
}

export function ExamplesSkeleton({ pending }: { pending: boolean }) {
  return (
    <>
    <SkeletonLine line="h-4" className="h-3 w-20" />
    <ItemList aria-busy="true">
      {[0, 1].map((index) => (
        <ItemRow key={index} className="grid gap-3">
          <div className="flex items-center gap-2">
            <Skeleton className="h-5.5 w-24" />
            <SkeletonLine line="h-5" className="h-4 w-32" />
            <SkeletonLine line="h-4" className="h-3 w-12" />
          </div>
          <div className="grid gap-1">
            <SkeletonLine line="h-4" className="h-3 w-12" />
            <Skeleton className="h-9 w-full bg-muted/60" />
          </div>
          <div className="grid gap-2 sm:grid-cols-2">
            {[0, 1].map((cell) => (
              <div key={cell} className="grid">
                <SkeletonLine line="h-4" className="h-3 w-20" />
                <SkeletonLine line="h-5" className="h-4 w-32" />
              </div>
            ))}
          </div>
          {pending && (
            <>
              <div className="grid content-start gap-2">
                <SkeletonLine line="h-3.5" className="h-3.5 w-36" />
                <Skeleton className="h-20 w-full rounded-(--input-radius)" />
                <SkeletonLine line="h-5" className="h-3 w-96 max-w-full" />
              </div>
              <div className="flex gap-2">
                <Skeleton className="h-(--control-height-sm) w-17" />
                <Skeleton className="h-(--control-height-sm) w-17" />
              </div>
            </>
          )}
        </ItemRow>
      ))}
    </ItemList>
    </>
  )
}
