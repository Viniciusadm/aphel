import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'

export const ESIGN_KEY = 'esign'
export const SEND_PERMISSION = 'esign.send'
export const VIEW_PERMISSION = 'esign.view'

export type EsignRequestStatus = 'queued' | 'sending' | 'cancel_pending' | 'cancelling' | 'failed' | 'delivery_unknown' | 'sent' | 'completed' | 'refused' | 'cancelled' | 'expired'
export type EsignSignerStatus = 'pending' | 'signed' | 'refused'

export interface EsignSigner {
  id: string
  name: string
  email: string
  contact_id?: string | null
  status: EsignSignerStatus
  signed_at?: string | null
  refused_at?: string | null
}

export interface EsignRequest {
  id: string
  record_type: string
  record_id: string
  related_type?: string | null
  related_id?: string | null
  file_id: string
  file_name: string
  provider: string
  ordered: boolean
  status: EsignRequestStatus
  message?: string | null
  signed_file_id?: string | null
  created_by: string
  created_at: string
  updated_at: string
  completed_at?: string | null
  signers: EsignSigner[]
}

export interface EsignProvider {
  key: string
  label: string
  ordered: boolean
  self_signing: boolean
  max_file_bytes: number
}

export interface EsignStatus {
  configured: boolean
  providers: EsignProvider[]
  legal_notice: string
}

export interface EsignSignerInput {
  name: string
  email: string
  contact_id?: string
}

export interface CreateEsignRequest {
  record_type: string
  record_id: string
  file_id: string
  signers: EsignSignerInput[]
  message?: string
  provider?: string
  ordered?: boolean
  related_type?: string
  related_id?: string
}

const BASE = '/v1/esign'

export const esignKeys = {
  all: [ESIGN_KEY] as const,
  status: () => [...esignKeys.all, 'status'] as const,
  requests: (recordType: string, recordId: string) => [...esignKeys.all, 'requests', recordType, recordId] as const,
}

export const esignApi = {
  status: () => api.get<EsignStatus>(`${BASE}/status`),
  requests: (recordType: string, recordId: string) =>
    api.get<EsignRequest[]>(`${BASE}/requests`, { query: { record_type: recordType, record_id: recordId } }),
  create: (body: CreateEsignRequest) => api.post<EsignRequest>(`${BASE}/requests`, body),
  cancel: (requestId: string) => api.post<EsignRequest>(`${BASE}/requests/${encodeURIComponent(requestId)}/cancel`),
  email: (requestId: string, body: { recipients: string[]; message?: string }) =>
    api.post<EsignRequest>(`${BASE}/requests/${encodeURIComponent(requestId)}/email`, body),
  check: (recordType: string, recordId: string, provider: string) =>
    api.get<{ signers: string[] }>(`${BASE}/check`, { query: { record_type: recordType, record_id: recordId, provider } }),
}

export function useEsignStatus(enabled = true) {
  return useQuery({ queryKey: esignKeys.status(), queryFn: esignApi.status, enabled, staleTime: 60_000 })
}

export function useEsignRequests(recordType: string, recordId: string) {
  return useQuery({ queryKey: esignKeys.requests(recordType, recordId), queryFn: () => esignApi.requests(recordType, recordId), refetchInterval: (query) => query.state.data?.some((request) => ['queued', 'sending', 'cancel_pending', 'cancelling', 'delivery_unknown'].includes(request.status) && Date.now() - Date.parse(request.updated_at) < 10 * 60_000) ? 3000 : false })
}

export function useInvalidateEsign() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: esignKeys.all })
}
