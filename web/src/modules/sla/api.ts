import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/modules/sla/api-types'

type Schemas = components['schemas']
export type SlaPolicy = Schemas['PolicyResponse']
export type SlaTarget = Schemas['TargetBody']
export type SlaClock = Schemas['ClockResponse']
export type SavePolicy = Schemas['SavePolicyRequest']

export const METRICS = ['first_response', 'resolution'] as const
export type Metric = (typeof METRICS)[number]

export const slaKeys = {
  all: ['sla'] as const,
  policies: () => [...slaKeys.all, 'policies'] as const,
  clocks: (recordType: string, recordId: string) => [...slaKeys.all, 'clocks', recordType, recordId] as const,
}

export const slaApi = {
  policies: () => api.get<SlaPolicy[]>('/v1/sla/policies'),
  create: (body: SavePolicy) => api.post<SlaPolicy>('/v1/sla/policies', body),
  update: (id: string, body: SavePolicy, version: string) =>
    api.patch<SlaPolicy>(`/v1/sla/policies/${encodeURIComponent(id)}`, body, { headers: { 'If-Match': version } }),
  remove: (id: string) => api.delete<void>(`/v1/sla/policies/${encodeURIComponent(id)}`),
  clocks: (recordType: string, recordId: string) =>
    api.get<SlaClock[]>('/v1/sla/clocks', { query: { record_type: recordType, record_id: recordId } }),
}

export function useSlaPolicies() {
  return useQuery({ queryKey: slaKeys.policies(), queryFn: slaApi.policies })
}

export function useSlaClocks(recordType: string, recordId: string) {
  return useQuery({
    queryKey: slaKeys.clocks(recordType, recordId),
    queryFn: () => slaApi.clocks(recordType, recordId),
    refetchInterval: 60_000,
  })
}
