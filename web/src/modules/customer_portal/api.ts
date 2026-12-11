import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'

export const CUSTOMER_PORTAL_KEY = 'customer_portal'
export const MANAGE_PERMISSION = 'customer_portal.manage'

export interface PortalParty {
  id: string
  name: string
  email?: string | null
}

export interface PortalAccess {
  id: string
  person: PortalParty
  company: PortalParty
  role: string
  invited_at?: string | null
  created_at: string
  updated_at: string
}

export interface PortalRole {
  key: string
  label: Record<string, string>
}

export interface LinkedCompany {
  id: string
  name: string
  has_access: boolean
}

export interface BulkAccessSummary {
  queued: boolean
  companies: number
  granted: number
  invited: number
  already: number
  without_email: number
  failed: number
}

const BASE = '/v1/customer-portal'

export const portalKeys = {
  all: [CUSTOMER_PORTAL_KEY] as const,
  roles: () => [...portalKeys.all, 'roles'] as const,
  access: (field: 'company_id' | 'person_id', id: string) => [...portalKeys.all, 'access', field, id] as const,
  companies: (personId: string) => [...portalKeys.all, 'companies', personId] as const,
}

export const portalApi = {
  roles: () => api.get<PortalRole[]>(`${BASE}/roles`),
  access: (field: 'company_id' | 'person_id', id: string) =>
    api.get<PortalAccess[]>(`${BASE}/access`, { query: { [field]: id } }),
  companies: (personId: string) => api.get<LinkedCompany[]>(`${BASE}/companies`, { query: { person_id: personId } }),
  grant: (body: { person_id: string; company_id: string; role: string; invite: boolean }) =>
    api.post<PortalAccess>(`${BASE}/access`, body),
  change: (id: string, role: string) => api.patch<PortalAccess>(`${BASE}/access/${encodeURIComponent(id)}`, { role }),
  revoke: (id: string) => api.delete<void>(`${BASE}/access/${encodeURIComponent(id)}`),
  invite: (id: string) => api.post<PortalAccess>(`${BASE}/access/${encodeURIComponent(id)}/invite`),
  bulk: (body: { company_ids: string[]; all_companies: boolean; role: string; invite: boolean }) =>
    api.post<BulkAccessSummary>(`${BASE}/access/bulk`, body),
}

export function usePortalRoles() {
  return useQuery({ queryKey: portalKeys.roles(), queryFn: portalApi.roles, staleTime: 60_000 })
}

export function usePortalAccess(field: 'company_id' | 'person_id', id: string) {
  return useQuery({ queryKey: portalKeys.access(field, id), queryFn: () => portalApi.access(field, id) })
}

export function useLinkedCompanies(personId: string, enabled: boolean) {
  return useQuery({ queryKey: portalKeys.companies(personId), queryFn: () => portalApi.companies(personId), enabled })
}

export function useInvalidatePortal() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: portalKeys.all })
}
