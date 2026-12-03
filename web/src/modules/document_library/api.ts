import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/modules/document_library/api-types'

type Schemas = components['schemas']
export type DocumentType = Schemas['DocumentTypeResponse']
export type DocumentTypeRequest = Schemas['DocumentTypeRequest']
export type DocumentRule = Schemas['DocumentRule']
export type DocumentExtraction = Schemas['DocumentExtraction']
export type LibraryDocument = Schemas['LibraryDocumentResponse']
export type RecordDocuments = Schemas['LibraryRecordDocumentsResponse']
export type InboxItem = Schemas['DocumentInboxItemResponse']
export type OwnerRule = Schemas['DocumentOwnerRule']
export type UploadResult = Schemas['DocumentUploadResponse']
export type TestResult = Schemas['DocumentTestResponse']
export type DocumentMetadata = Schemas['DocumentMetadataRequest']
export type MatrixRow = Schemas['DocumentMatrixRow']

export const DOCUMENT_LIBRARY_KEY = 'document_library'
export const READ_PERMISSION = 'document_library.read'
export const UPLOAD_PERMISSION = 'document_library.upload'
export const MANAGE_PERMISSION = 'document_library.manage'
export const INBOX_PATH = '/documents/inbox'
export const MATRIX_PATH = '/documents/clearances'
export const DOWNLOADS_PATH = '/documents/downloads'

const BASE = '/v1/document-library'

export const libraryKeys = {
  all: ['document-library'] as const,
  types: () => [...libraryKeys.all, 'types'] as const,
  ownerRules: () => [...libraryKeys.all, 'owner-rules'] as const,
  record: (recordType: string, recordId: string) => [...libraryKeys.all, 'record', recordType, recordId] as const,
  inbox: () => [...libraryKeys.all, 'inbox'] as const,
  inboxCount: () => [...libraryKeys.all, 'inbox-count'] as const,
}

const segment = (value: string) => encodeURIComponent(value)

export function documentFileUrl(documentId: string): string {
  return `/api${BASE}/documents/${segment(documentId)}/file`
}

export function inboxFileUrl(itemId: string): string {
  return `/api${BASE}/inbox/${segment(itemId)}/file`
}

export interface UploadInput {
  file: File
  recordType?: string
  recordId?: string
  documentTypeId?: string
  metadata?: DocumentMetadata
}

function uploadForm(input: UploadInput): FormData {
  const form = new FormData()
  if (input.recordType && input.recordId) {
    form.append('record_type', input.recordType)
    form.append('record_id', input.recordId)
  }
  if (input.documentTypeId) form.append('document_type_id', input.documentTypeId)
  const metadata = Object.fromEntries(Object.entries(input.metadata ?? {}).filter(([, value]) => value !== null && value !== '' && value !== undefined))
  if (Object.keys(metadata).length > 0) form.append('metadata', JSON.stringify(metadata))
  form.append('file', input.file)
  return form
}

export const libraryApi = {
  types: () => api.get<DocumentType[]>(`${BASE}/types`),
  createType: (body: DocumentTypeRequest) => api.post<DocumentType>(`${BASE}/types`, body),
  updateType: (id: string, body: DocumentTypeRequest) => api.put<DocumentType>(`${BASE}/types/${segment(id)}`, body),
  deleteType: (id: string) => api.delete<void>(`${BASE}/types/${segment(id)}`),
  testType: (file: File, candidate?: DocumentTypeRequest) => {
    const form = new FormData()
    form.append('file', file)
    if (candidate) form.append('type', JSON.stringify(candidate))
    return api.post<TestResult>(`${BASE}/types/test`, form)
  },
  ownerRules: () => api.get<OwnerRule[]>(`${BASE}/owner-rules`),
  saveOwnerRules: (rules: OwnerRule[]) => api.put<OwnerRule[]>(`${BASE}/owner-rules`, { rules }),
  record: (recordType: string, recordId: string) =>
    api.get<RecordDocuments>(`${BASE}/records/${segment(recordType)}/${segment(recordId)}`),
  upload: (input: UploadInput) => api.post<UploadResult>(`${BASE}/documents`, uploadForm(input)),
  inbox: () => api.get<InboxItem[]>(`${BASE}/inbox`),
  inboxCount: () => api.get<{ open: number }>(`${BASE}/inbox/count`),
  inboxText: (id: string) => api.get<Schemas['DocumentInboxText']>(`${BASE}/inbox/${segment(id)}/text`),
  reprocess: () => api.post<Schemas['DocumentReprocessed']>(`${BASE}/inbox/reprocess`),
  resolve: (id: string, body: { document_type_id: string; record_type: string; record_id: string; metadata?: DocumentMetadata }) =>
    api.post<LibraryDocument>(`${BASE}/inbox/${segment(id)}/resolve`, body),
  discard: (id: string) => api.post<void>(`${BASE}/inbox/${segment(id)}/discard`),
}

export function useDocumentTypes(enabled = true) {
  return useQuery({ queryKey: libraryKeys.types(), queryFn: libraryApi.types, staleTime: 60_000, enabled })
}

export interface MatrixPage {
  data: MatrixRow[]
  meta: { total: number; page: number; per_page: number }
}

export function useMatrix(recordType: string, search: string, situation: string, page: number) {
  const params = new URLSearchParams({ record_type: recordType, search, page: String(page) })
  if (situation) params.set('situation', situation)
  return useQuery({
    queryKey: [...libraryKeys.all, 'matrix', recordType, search, situation, page],
    queryFn: () => api.get<MatrixPage>(`${BASE}/matrix?${params.toString()}`),
    enabled: recordType !== '',
  })
}

export function useMatrixCount(recordType: string, search: string, situation: string) {
  const params = new URLSearchParams({ record_type: recordType, search, page: '1', per_page: '1' })
  if (situation) params.set('situation', situation)
  return useQuery({
    queryKey: [...libraryKeys.all, 'matrix-count', recordType, search, situation],
    queryFn: () => api.get<MatrixPage>(`${BASE}/matrix?${params.toString()}`),
    enabled: recordType !== '',
    select: (page) => page.meta.total,
  })
}

export interface DownloadQuery {
  recordId: string | null
  who: string
  customersOnly: boolean
  from: string
  to: string
  page: number
}

export function useDownloads(query: DownloadQuery) {
  const params = new URLSearchParams({ page: String(query.page) })
  if (query.recordId) params.set('record_id', query.recordId)
  if (query.who) params.set('user_id', query.who)
  if (query.customersOnly) params.set('customers_only', 'true')
  if (query.from) params.set('from', query.from)
  if (query.to) params.set('to', query.to)
  return useQuery({
    queryKey: [...libraryKeys.all, 'downloads', params.toString()],
    queryFn: () => api.get<{ data: Schemas['DocumentDownload'][]; meta: { total: number; page: number; per_page: number } }>(`${BASE}/downloads?${params.toString()}`),
  })
}

export function useOwnerRules() {
  return useQuery({ queryKey: libraryKeys.ownerRules(), queryFn: libraryApi.ownerRules })
}

export function useRecordDocuments(recordType: string, recordId: string) {
  return useQuery({ queryKey: libraryKeys.record(recordType, recordId), queryFn: () => libraryApi.record(recordType, recordId) })
}

export function useInbox() {
  return useQuery({ queryKey: libraryKeys.inbox(), queryFn: libraryApi.inbox })
}

export function useInboxCount(enabled: boolean) {
  return useQuery({ queryKey: libraryKeys.inboxCount(), queryFn: libraryApi.inboxCount, enabled, refetchInterval: 60_000 })
}

export function useInvalidateLibrary() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: libraryKeys.all })
}
