import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/modules/dependencies/api-types'

export type DependencyOverview = components['schemas']['DependencyOverview']
export type DependencyItem = components['schemas']['DependencyItem']

export const dependenciesKeys = {
  all: ['dependencies'] as const,
  record: (recordType: string, recordId: string) => [...dependenciesKeys.all, recordType, recordId] as const,
}

export function useDependencies(recordType: string, recordId: string) {
  return useQuery({
    queryKey: dependenciesKeys.record(recordType, recordId),
    queryFn: () =>
      api.get<DependencyOverview>('/v1/dependencies', { query: { record_type: recordType, record_id: recordId } }),
  })
}

export function useDependencyMutations(recordType: string, recordId: string) {
  const queryClient = useQueryClient()
  const refresh = () => queryClient.invalidateQueries({ queryKey: dependenciesKeys.all })
  const add = useMutation({
    mutationFn: (target: { record_type: string; record_id: string }) =>
      api.post<DependencyOverview>('/v1/dependencies', {
        record_type: recordType,
        record_id: recordId,
        depends_on_type: target.record_type,
        depends_on_id: target.record_id,
      }),
    onSuccess: refresh,
  })
  const remove = useMutation({
    mutationFn: (id: string) => api.delete<void>(`/v1/dependencies/${encodeURIComponent(id)}`),
    onSuccess: refresh,
  })
  return { add, remove }
}
