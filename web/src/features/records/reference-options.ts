import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import { useEntities } from '@/sdk/entities'

export interface ReferenceSource {
  recordType: string
  field: string
}

export interface ReferenceOption {
  id: string
  title?: string | null
  code?: string | null
}

const STALE_MS = 60_000

function optionsPath(source: ReferenceSource): string {
  return `/v1/entities/${encodeURIComponent(source.recordType)}/fields/${encodeURIComponent(source.field)}/options`
}

export const referenceOptionsKeys = {
  all: ['reference-options'] as const,
  search: (source: ReferenceSource, term: string) => [...referenceOptionsKeys.all, source.recordType, source.field, 'search', term] as const,
  names: (source: ReferenceSource, id: string) => [...referenceOptionsKeys.all, source.recordType, source.field, 'name', id] as const,
}

export const referenceOptionsApi = {
  search: (source: ReferenceSource, search: string, limit: number, signal?: AbortSignal) =>
    api.get<ReferenceOption[]>(optionsPath(source), { query: { search: search || undefined, limit }, signal }),
  names: (source: ReferenceSource, ids: string[]) => api.get<ReferenceOption[]>(optionsPath(source), { query: { ids: ids.join(',') } }),
}

export function useCanReadRecordType(recordType: string | null | undefined): boolean | undefined {
  const entities = useEntities()
  if (!recordType || !entities.data) return undefined
  return entities.data.find((entity) => entity.record_type === recordType)?.access.read ?? false
}

export function useReferenceName(source: ReferenceSource | undefined, id: string | null | undefined, enabled: boolean) {
  return useQuery({
    queryKey: referenceOptionsKeys.names(source ?? { recordType: '', field: '' }, id ?? ''),
    queryFn: async () => (await referenceOptionsApi.names(source!, [id!]))[0] ?? null,
    enabled: enabled && Boolean(source && id),
    staleTime: STALE_MS,
    retry: false,
  })
}
