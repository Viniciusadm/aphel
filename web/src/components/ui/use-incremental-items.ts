import { useCallback, useState } from 'react'

export interface UseIncrementalItemsOptions {
  step?: number
  resetKey?: unknown
}

export function useIncrementalItems<T>(items: readonly T[], { step = 50, resetKey }: UseIncrementalItemsOptions = {}) {
  const [state, setState] = useState({ key: resetKey, count: step })
  const count = Object.is(state.key, resetKey) ? state.count : step
  const showMore = useCallback(() => setState({ key: resetKey, count: count + step }), [resetKey, count, step])
  return { visible: items.slice(0, count), hasMore: count < items.length, showMore, total: items.length }
}
