import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'

export const CERTIFICATES_KEY = 'certificates'
export const VIEW_PERMISSION = 'certificates.view'
export const MANAGE_PERMISSION = 'certificates.manage'

export type CertificateStatus = 'ok' | 'expiring' | 'expired'

export interface Certificate {
  id: string
  record_type: string
  record_id: string
  record_name?: string | null
  kind: string
  holder_name: string
  holder_document?: string | null
  responsible_name?: string | null
  responsible_document?: string | null
  responsible_birth?: string | null
  issuer: string
  serial: string
  fingerprint: string
  not_before: string
  not_after: string
  status: CertificateStatus
  updated_at: string
}

export interface RecordWithoutCertificate {
  record_id: string
  name: string
  document?: string | null
}

const BASE = '/v1/certificates'

export const certificateKeys = {
  all: [CERTIFICATES_KEY] as const,
  record: (recordType: string, recordId: string) => [...certificateKeys.all, 'record', recordType, recordId] as const,
  list: () => [...certificateKeys.all, 'list'] as const,
}

export const certificatesApi = {
  ofRecord: (recordType: string, recordId: string) =>
    api.get<Certificate | null>(BASE, { query: { record_type: recordType, record_id: recordId } }),
  list: () => api.get<Certificate[]>(`${BASE}/all`),
  missing: (recordType: string) => api.get<RecordWithoutCertificate[]>(`${BASE}/missing`, { query: { record_type: recordType } }),
  upload: (body: { record_type: string; record_id: string; file_base64: string; password: string }) =>
    api.post<Certificate>(BASE, body),
  remove: (recordType: string, recordId: string) =>
    api.delete<void>(BASE, { query: { record_type: recordType, record_id: recordId } }),
}

export function useRecordCertificate(recordType: string, recordId: string) {
  return useQuery({
    queryKey: certificateKeys.record(recordType, recordId),
    queryFn: () => certificatesApi.ofRecord(recordType, recordId),
  })
}

export function useCertificates() {
  return useQuery({ queryKey: certificateKeys.list(), queryFn: certificatesApi.list })
}

export function useWithoutCertificate(recordType: string) {
  return useQuery({ queryKey: [...certificateKeys.all, 'missing', recordType], queryFn: () => certificatesApi.missing(recordType) })
}

export function useInvalidateCertificates() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: certificateKeys.all })
}

export async function fileToBase64(file: File): Promise<string> {
  const buffer = new Uint8Array(await file.arrayBuffer())
  let binary = ''
  for (const byte of buffer) binary += String.fromCharCode(byte)
  return btoa(binary)
}
