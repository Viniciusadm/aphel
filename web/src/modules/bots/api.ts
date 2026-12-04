import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/modules/bots/api-types'

type Schemas = components['schemas']
export type BotFlow = Schemas['BotFlowResponse']
export type BotFlowInput = Schemas['BotFlowInput']
export type BotDefinition = Schemas['BotFlowDefinition']
export type BotMenu = Schemas['BotMenu']
export type BotMenuOption = Schemas['BotMenuOption']
export type BotProfile = Schemas['BotProfile']
export type BotAction = Schemas['BotOptionAction']
export type BotSession = Schemas['BotSessionResponse']

export const BOTS_KEY = 'bots'
export const READ_PERMISSION = 'bots.read'
export const MANAGE_PERMISSION = 'bots.manage'

export interface ChannelChoice {
  id: string
  name: string
  kind: string
}

const EMAIL_CHANNEL = 'email'

export interface AgentChoice {
  id: string
  name: string
  enabled: boolean
}

export const botsKeys = {
  all: ['bots'] as const,
  flows: () => [...botsKeys.all, 'flows'] as const,
  sessions: () => [...botsKeys.all, 'sessions'] as const,
  channels: () => [...botsKeys.all, 'channels'] as const,
  agents: () => [...botsKeys.all, 'agents'] as const,
}

const flow = (id: string) => `/v1/bots/flows/${encodeURIComponent(id)}`

export const botsApi = {
  flows: () => api.get<BotFlow[]>('/v1/bots/flows'),
  create: (body: BotFlowInput) => api.post<BotFlow>('/v1/bots/flows', body),
  update: (id: string, body: BotFlowInput) => api.put<BotFlow>(flow(id), body),
  remove: (id: string) => api.delete<void>(flow(id)),
  sessions: () => api.get<BotSession[]>('/v1/bots/sessions'),
  channels: () =>
    api
      .get<{ data: ChannelChoice[] }>('/v1/messaging/channels')
      .then((page) => page.data.filter((channel) => channel.kind !== EMAIL_CHANNEL)),
  agents: () => api.get<AgentChoice[]>('/v1/ai-agents/agents'),
}

export function useBotFlows() {
  return useQuery({ queryKey: botsKeys.flows(), queryFn: botsApi.flows })
}
