import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/modules/assistant/api-types'

type Schemas = components['schemas']
export type MyAssistant = Schemas['MyAssistantResponse']
export type MyChannel = Schemas['MyChannelResponse']
export type LinkCode = Schemas['CodeResponse']
export type AssistantSettings = Schemas['SettingsResponse']

export const ASSISTANT_KEY = 'assistant'
export const USE_PERMISSION = 'assistant.use'
export const MANAGE_PERMISSION = 'assistant.manage'

export const assistantKeys = {
  all: ['assistant'] as const,
  me: () => [...assistantKeys.all, 'me'] as const,
  settings: () => [...assistantKeys.all, 'settings'] as const,
}

export const assistantApi = {
  me: () => api.get<MyAssistant>('/v1/assistant/me'),
  createCode: (channelId: string) => api.post<LinkCode>('/v1/assistant/me/codes', { channel_id: channelId }),
  unlink: (linkId: string) => api.delete<void>(`/v1/assistant/me/links/${encodeURIComponent(linkId)}`),
  settings: () => api.get<AssistantSettings>('/v1/assistant/settings'),
  saveSettings: (channelIds: string[]) => api.put<AssistantSettings>('/v1/assistant/settings', { channel_ids: channelIds }),
}

export function useMyAssistant(waitingChannelId: string | null) {
  return useQuery({
    queryKey: assistantKeys.me(),
    queryFn: assistantApi.me,
    refetchInterval: (query) =>
      waitingChannelId && !query.state.data?.channels.find((channel) => channel.id === waitingChannelId)?.link ? 4000 : false,
  })
}

export function useAssistantSettings() {
  return useQuery({ queryKey: assistantKeys.settings(), queryFn: assistantApi.settings })
}
