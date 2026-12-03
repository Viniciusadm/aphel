import { Skeleton, SkeletonLine as Line } from '@/components/ui/skeleton'

function count(settings: Record<string, unknown>, key: string, fallback: number, max: number): number {
  const value = settings[key]
  return typeof value === 'number' && Number.isFinite(value) ? Math.min(Math.max(Math.trunc(value), 1), max) : fallback
}

function BucketSkeleton({ items }: { items: number }) {
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex items-center gap-2">
        <Skeleton className="size-4 rounded-sm" />
        <Skeleton className="h-4 w-32" />
        <Skeleton className="ml-auto h-5 w-6 rounded-full" />
      </div>
      {items === 0 ? (
        <Line line="h-4" className="h-3 w-16" />
      ) : (
        <div className="grid gap-1.5">
          {Array.from({ length: items }, (_, index) => (
            <div key={index} className="grid gap-0.5 rounded-md border px-3 py-2">
              <Line line="h-5" className="h-4 w-2/5" />
              <Line line="h-4" className="h-3 w-3/5" />
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

export function PendingCenterSkeleton({ settings }: { settings: Record<string, unknown> }) {
  const limit = count(settings, 'limit', 5, 20)
  return (
    <div className="grid gap-5" aria-busy="true">
      <BucketSkeleton items={limit} />
      <BucketSkeleton items={0} />
      <BucketSkeleton items={1} />
    </div>
  )
}

export function RecentActivitySkeleton({ settings }: { settings: Record<string, unknown> }) {
  const limit = count(settings, 'limit', 15, 50)
  return (
    <ol className="grid max-h-[30rem] gap-3 overflow-hidden pr-2" aria-busy="true">
      {Array.from({ length: limit }, (_, index) => (
        <li key={index} className="flex min-w-0 gap-3">
          <Skeleton className="size-8 shrink-0 rounded-full" />
          <div className="grid min-w-0 flex-1 content-start gap-0.5">
            <Line line="h-5" className="h-4 w-3/5" />
            <Line line="h-4" className="h-3 w-24" />
          </div>
        </li>
      ))}
    </ol>
  )
}

function StatTileSkeleton() {
  return (
    <div className="flex min-w-0 flex-col gap-1 rounded-lg border bg-background p-3">
      <Line line="h-4" className="h-3 w-24" />
      <Line line="h-7" className="h-6 w-12" />
    </div>
  )
}

export function ReportTotalsSkeleton() {
  return (
    <div className="grid gap-4 sm:grid-cols-2" aria-busy="true">
      <div className="grid grid-cols-2 gap-3">
        <StatTileSkeleton />
      </div>
      <div className="grid grid-cols-2 gap-3">
        <StatTileSkeleton />
        <StatTileSkeleton />
      </div>
    </div>
  )
}
