import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/api/schema'
import { recordsKeys, type RecordItem } from '@/sdk'
import { TICKET_RECORD_TYPE, ticketResource } from './resource'

type TicketCompanies = components['schemas']['TicketCompanies']

const companiesKey = (id: string) => ['tickets', id, 'companies'] as const

export function useTicketCompanies(record: RecordItem, enabled: boolean) {
  return useQuery({
    queryKey: [...companiesKey(record.id), record.organization_id ?? null, record.requester_id ?? null],
    queryFn: () => api.get<TicketCompanies>(`/v1/tickets/${encodeURIComponent(record.id)}/companies`),
    enabled,
  })
}

export function useTicketCompanyMutations(id: string) {
  const queryClient = useQueryClient()
  const choose = useMutation({
    mutationFn: (companyId: string) =>
      api.patch<RecordItem>(`${ticketResource.basePath}/${encodeURIComponent(id)}`, { organization_id: companyId }),
    onSuccess: (updated) => {
      queryClient.setQueryData(recordsKeys.detail(TICKET_RECORD_TYPE, id), updated)
      void queryClient.invalidateQueries({ queryKey: recordsKeys.list(TICKET_RECORD_TYPE) })
    },
  })
  const link = useMutation({
    mutationFn: () => api.post<TicketCompanies>(`/v1/tickets/${encodeURIComponent(id)}/link-requester`),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: companiesKey(id) }),
  })
  return { choose, link }
}
