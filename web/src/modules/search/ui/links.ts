import { useCallback } from 'react'
import { getRecordResource, useCustomObjects } from '@/sdk'
import { useRecordTypeName } from '@/sdk/entities'
import type { SearchHit } from '@/modules/search/ui/api'

export function searchHitPath(hit: Pick<SearchHit, 'id' | 'record_type'>): string | undefined {
  return getRecordResource(hit.record_type)?.detailPath?.(hit.id)
}

export function searchResultsUrl(query: string): string {
  return `/search?q=${encodeURIComponent(query.trim())}`
}

export function useInternalRecordTypes(): ReadonlySet<string> {
  const objects = useCustomObjects()
  return new Set((objects.data ?? []).filter((object) => object.is_internal).map((object) => object.record_type))
}

export function useSearchRecordTypeLabel() {
  const typeName = useRecordTypeName()
  return useCallback((recordType: string, plural = false) => typeName(recordType, { plural }), [typeName])
}
