import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'

export interface MonthSummary {
  month: string
  receivable: number
  received: number
  receivable_overdue: number
  payable: number
  paid: number
  payable_overdue: number
}

export interface Provider {
  key: string
  label: string
}

export const financeKeys = {
  all: ['finance'] as const,
  summary: (from: string, to: string) => ['finance', 'summary', from, to] as const,
  providers: () => ['finance', 'providers'] as const,
}

export const financeApi = {
  summary: (from: string, to: string) => api.get<MonthSummary[]>('/v1/finance/summary', { query: { from, to } }),
  providers: () => api.get<Provider[]>('/v1/finance/providers'),
  pay: (entryId: string, body: { amount: number; paid_on?: string; method: string; account_id?: string; notes?: string }) =>
    api.post(`/v1/finance/entries/${encodeURIComponent(entryId)}/payments`, body),
  reverse: (paymentId: string) => api.delete(`/v1/finance/payments/${encodeURIComponent(paymentId)}`),
  cancel: (entryId: string) => api.post(`/v1/finance/entries/${encodeURIComponent(entryId)}/cancel`, {}),
  charge: (entryId: string, provider?: string) => api.post(`/v1/finance/entries/${encodeURIComponent(entryId)}/charge`, { provider }),
}

export function useSummary(from: string, to: string) {
  return useQuery({ queryKey: financeKeys.summary(from, to), queryFn: () => financeApi.summary(from, to) })
}

export function useProviders() {
  return useQuery({ queryKey: financeKeys.providers(), queryFn: financeApi.providers })
}

export function useInvalidateFinance() {
  const client = useQueryClient()
  return () => Promise.all([client.invalidateQueries({ queryKey: financeKeys.all }), client.invalidateQueries({ queryKey: ['records'] })])
}
