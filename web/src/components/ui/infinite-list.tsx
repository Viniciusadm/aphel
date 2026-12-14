import { useEffect, useRef, useState, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { Button } from './button'
import { defaultUiLabels } from './default-labels'
import { EmptyState } from './empty-state'
import { useUiLabels } from './labels-context'
import { Spinner } from './spinner'
import { useIncrementalItems } from './use-incremental-items'

export interface LoadMoreProps {
  hasMore: boolean
  onLoadMore: () => void
  loading?: boolean
  auto?: boolean
  className?: string
}

export function LoadMore({ hasMore, onLoadMore, loading = false, auto = true, className }: LoadMoreProps) {
  const labels = useUiLabels()
  const fallback = defaultUiLabels()
  const sentinel = useRef<HTMLDivElement>(null)
  const load = useRef(onLoadMore)
  useEffect(() => {
    load.current = onLoadMore
  })
  const [round, setRound] = useState(0)

  useEffect(() => {
    const node = sentinel.current
    if (!auto || !node || !hasMore || loading || typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver((entries) => {
      if (!entries.some((entry) => entry.isIntersecting)) return
      observer.disconnect()
      load.current()
      setRound((value) => value + 1)
    }, { rootMargin: '600px 0px' })
    observer.observe(node)
    return () => observer.disconnect()
  }, [auto, hasMore, loading, round])

  if (!hasMore) return null
  return (
    <div ref={sentinel} className={cn('flex justify-center py-2', className)}>
      <Button type="button" variant="outline" size="sm" onClick={onLoadMore} disabled={loading}>
        {loading && <Spinner />}
        {loading ? labels.loading ?? fallback.loading : labels.loadMore ?? fallback.loadMore}
      </Button>
    </div>
  )
}

export interface InfiniteCollectionProps<T> {
  items: readonly T[]
  emptyTitle: string
  step?: number
  resetKey?: unknown
  className?: string
  children: (items: T[]) => ReactNode
}

export function InfiniteCollection<T>({ items, emptyTitle, step, resetKey, className, children }: InfiniteCollectionProps<T>) {
  const labels = useUiLabels()
  const summary = labels.infiniteSummary ?? defaultUiLabels().infiniteSummary!
  const { visible, hasMore, showMore, total } = useIncrementalItems(items, { step, resetKey })
  const locale = typeof document === 'undefined' ? undefined : document.documentElement.lang || undefined
  if (!total) return <EmptyState title={emptyTitle} />
  return (
    <div className={cn('grid min-w-0 gap-3', className)}>
      <p className="text-xs text-muted-foreground tabular-nums" role="status">{summary(visible.length.toLocaleString(locale), total.toLocaleString(locale))}</p>
      {children(visible)}
      <LoadMore hasMore={hasMore} onLoadMore={showMore} />
    </div>
  )
}
