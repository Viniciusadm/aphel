import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

export function Skeleton({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="skeleton" className={cn('animate-pulse rounded-md bg-muted', className)} {...props} />
}

export interface SkeletonLineProps {
  line: string
  className: string
}

export function SkeletonLine({ line, className }: SkeletonLineProps) {
  return (
    <div className={cn('flex min-w-0 items-center', line)}>
      <Skeleton className={className} />
    </div>
  )
}

export interface EmptyStateSkeletonProps {
  action?: boolean
  descriptionLines?: number
  className?: string
}

export function EmptyStateSkeleton({ action = false, descriptionLines = 1, className }: EmptyStateSkeletonProps) {
  return (
    <div
      aria-busy="true"
      className={cn('flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed px-4 py-5', className)}
    >
      <Skeleton className="size-9 rounded-full" />
      <div className="grid justify-items-center gap-1">
        <SkeletonLine line="h-6" className="h-4 w-40" />
        {descriptionLines > 0 && (
          <div className="grid justify-items-center">
            {Array.from({ length: descriptionLines }, (_, index) => (
              <SkeletonLine
                key={index}
                line="h-5"
                className={cn('h-3.5', index === descriptionLines - 1 && descriptionLines > 1 ? 'w-32' : 'w-64')}
              />
            ))}
          </div>
        )}
      </div>
      {action && <Skeleton className="h-(--control-height-sm) w-28" />}
    </div>
  )
}
