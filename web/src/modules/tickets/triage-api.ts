import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { RecordItem, RecordsPage } from '@/sdk'

export const INBOUND_RECORD_TYPE = 'tickets.inbound'
export const TICKETS_TRIAGE = 'tickets.triage'
export const TRIAGE_PATH = '/ai-review?tab=separated'
export const NOT_TICKET = 'not_ticket'
export const AWAITING_CONTACT = 'awaiting_contact'
export type TriageTab = typeof NOT_TICKET | typeof AWAITING_CONTACT
export type RejectCategory = 'spam' | 'promotion' | 'unrelated'

export interface SenderRule {
  id: string
  pattern: string
  verdict: 'allow' | 'block'
  created_at: string
}

const INBOUND_PATH = `/v1/entities/${INBOUND_RECORD_TYPE}/records`
const PAGE_SIZE = 50

export const triageKeys = {
  all: ['tickets', 'triage'] as const,
  list: (tab: TriageTab) => [...triageKeys.all, 'list', tab] as const,
  count: (tab: TriageTab) => [...triageKeys.all, 'count', tab] as const,
  senders: () => [...triageKeys.all, 'senders'] as const,
}

function listQuery(tab: TriageTab, perPage: number) {
  return { 'filter[status][eq]': tab, sort: '-created_at', per_page: perPage }
}

export function useTriageItems(tab: TriageTab) {
  return useQuery({
    queryKey: triageKeys.list(tab),
    queryFn: () => api.get<RecordsPage<RecordItem>>(INBOUND_PATH, { query: listQuery(tab, PAGE_SIZE) }),
  })
}

export function useTriageCount(tab: TriageTab, enabled = true) {
  return useQuery({
    queryKey: triageKeys.count(tab),
    queryFn: async () => (await api.get<RecordsPage<RecordItem>>(INBOUND_PATH, { query: listQuery(tab, 1) })).meta.total,
    enabled,
    refetchInterval: 60_000,
  })
}

function useTriageMutation<TInput, TOutput>(request: (input: TInput) => Promise<TOutput>) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: request,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: triageKeys.all })
    },
  })
}

export function useConvert() {
  return useTriageMutation(({ id, contactId }: { id: string; contactId?: string | null }) =>
    api.post<RecordItem>(`/v1/tickets/triage/${encodeURIComponent(id)}/convert`, { contact_id: contactId ?? null }),
  )
}

export function useReject() {
  return useTriageMutation(({ id, category }: { id: string; category: RejectCategory }) =>
    api.post<RecordItem>(`/v1/tickets/triage/${encodeURIComponent(id)}/reject`, { category }),
  )
}

export function useDismiss() {
  return useTriageMutation((id: string) => api.post<RecordItem>(`/v1/tickets/triage/${encodeURIComponent(id)}/dismiss`))
}

export function useSenders(enabled: boolean) {
  return useQuery({
    queryKey: triageKeys.senders(),
    queryFn: () => api.get<SenderRule[]>('/v1/tickets/triage/senders'),
    enabled,
  })
}

export function useSaveSender() {
  return useTriageMutation(({ pattern, verdict }: { pattern: string; verdict: SenderRule['verdict'] }) =>
    api.post<SenderRule[]>('/v1/tickets/triage/senders', { pattern, verdict }),
  )
}

export function useDeleteSender() {
  return useTriageMutation((id: string) => api.delete<void>(`/v1/tickets/triage/senders/${encodeURIComponent(id)}`))
}
