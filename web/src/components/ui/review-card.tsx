import type { ReactNode } from 'react'
import { Badge } from './badge'
import { ItemList, ItemRow } from './item-list'
import { Skeleton, SkeletonLine } from './skeleton'

export interface ReviewCardProps {
  badge?: ReactNode
  title: ReactNode
  meta?: ReactNode
  origin?: ReactNode
  action?: ReactNode
  children?: ReactNode
}

export function ReviewCard({ badge, title, meta, origin, action, children }: ReviewCardProps) {
  return (
    <ItemRow data-slot="review-card" className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="grid min-w-0 gap-1">
          <span className="flex min-w-0 flex-wrap items-center gap-2">
            {badge && <Badge tone="neutral">{badge}</Badge>}
            <span className="min-w-0 font-medium [overflow-wrap:anywhere]">{title}</span>
          </span>
          {meta && <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{meta}</span>}
          {origin}
        </div>
        {action}
      </div>
      {children}
    </ItemRow>
  )
}

export function ReviewReason({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <p className="text-sm text-muted-foreground">
      <span className="font-medium text-foreground">{label}</span> {children}
    </p>
  )
}

export function ReviewChoice({ label, help, children }: { label: ReactNode; help?: ReactNode; children: ReactNode }) {
  return (
    <div className="grid gap-1 rounded-md border bg-background p-2">
      <span className="text-xs font-medium text-muted-foreground">{label}</span>
      {children}
      {help && <span className="text-xs text-muted-foreground">{help}</span>}
    </div>
  )
}

export function ReviewActions({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap items-center gap-2">{children}</div>
}

export function ReviewListSkeleton({ items = 3 }: { items?: number }) {
  return (
    <ItemList aria-busy="true">
      {Array.from({ length: items }, (_, index) => (
        <ItemRow key={index} className="grid gap-3">
          <div className="flex items-start justify-between gap-2">
            <div className="grid min-w-0 gap-1">
              <span className="flex min-w-0 items-center gap-2">
                <Skeleton className="h-5.5 w-20" />
                <SkeletonLine line="h-5" className="h-4 w-40" />
              </span>
              <SkeletonLine line="h-4" className="h-3 w-28" />
            </div>
            <Skeleton className="h-(--control-height-sm) w-24" />
          </div>
          <div className="grid gap-1">
            <SkeletonLine line="h-4" className="h-3 w-24" />
            <Skeleton className="h-24 w-full bg-muted/60" />
          </div>
          <div className="flex gap-2">
            <Skeleton className="h-(--control-height-sm) w-28" />
            <Skeleton className="h-(--control-height-sm) w-24" />
          </div>
        </ItemRow>
      ))}
    </ItemList>
  )
}
