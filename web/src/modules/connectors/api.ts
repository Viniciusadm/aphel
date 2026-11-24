import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/modules/connectors/api-types'

type Schemas = components['schemas']
export type Connector = Schemas['ConnectorResponse']
export type ConnectorWithToken = Schemas['ConnectorWithToken']
export type ConnectorFolder = Schemas['FolderResponse']
export type FolderRequest = Schemas['FolderRequest']
export type ReceivedFile = Schemas['ReceivedFileResponse']
export type Intake = Schemas['IntakeResponse']
export type Source = Schemas['SourceResponse']

export const CONNECTORS_KEY = 'connectors'
export const SETTINGS_MANAGE = 'settings.manage'

export const connectorsKeys = {
  all: ['connectors'] as const,
  list: () => [...connectorsKeys.all, 'list'] as const,
  intakes: () => [...connectorsKeys.all, 'intakes'] as const,
  sources: () => [...connectorsKeys.all, 'sources'] as const,
  files: (id: string) => [...connectorsKeys.all, 'files', id] as const,
}

const path = (id: string) => `/v1/connectors/${encodeURIComponent(id)}`

export const connectorsApi = {
  list: () => api.get<Connector[]>('/v1/connectors'),
  create: (name: string) => api.post<ConnectorWithToken>('/v1/connectors', { name }),
  rename: (id: string, name: string) => api.patch<Connector>(path(id), { name }),
  remove: (id: string) => api.delete<void>(path(id)),
  rotateToken: (id: string) => api.post<ConnectorWithToken>(`${path(id)}/token`, {}),
  saveFolders: (id: string, folders: FolderRequest[]) => api.put<ConnectorFolder[]>(`${path(id)}/folders`, { folders }),
  files: (id: string) => api.get<ReceivedFile[]>(`${path(id)}/files`),
  intakes: () => api.get<Intake[]>('/v1/connectors/intakes'),
  sources: () => api.get<Source[]>('/v1/connectors/sources'),
}

export function useConnectors() {
  return useQuery({ queryKey: connectorsKeys.list(), queryFn: connectorsApi.list, refetchInterval: 30_000 })
}

export function useIntakes() {
  return useQuery({ queryKey: connectorsKeys.intakes(), queryFn: connectorsApi.intakes, staleTime: 60_000 })
}

export function useSources() {
  return useQuery({ queryKey: connectorsKeys.sources(), queryFn: connectorsApi.sources, staleTime: 60_000 })
}

export function useConnectorFiles(id: string | null) {
  return useQuery({
    queryKey: connectorsKeys.files(id ?? ''),
    queryFn: () => connectorsApi.files(id!),
    enabled: Boolean(id),
    refetchInterval: 15_000,
  })
}

export function useInvalidateConnectors() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: connectorsKeys.all })
}
