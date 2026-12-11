import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/modules/ai/api-types'

type Schemas = components['schemas']
export type Agent = Schemas['AgentResponse']
export type AgentInput = Schemas['AgentInput']
export type AgentTool = Schemas['ToolInfo']
export type CopilotState = Schemas['CopilotState']
export type CopilotRun = Schemas['RunResponse']
export type CopilotCheck = Schemas['CopilotCheck']
export type CopilotStep = Schemas['StepResponse']

export const AI_AGENTS_KEY = 'ai_agents'
export const USE_PERMISSION = 'ai_agents.use'
export const MANAGE_PERMISSION = 'ai_agents.manage'
export const TIERS = ['fast', 'strong', 'long_context'] as const

export const agentsKeys = {
  all: ['ai-agents'] as const,
  agents: () => [...agentsKeys.all, 'agents'] as const,
  tools: () => [...agentsKeys.all, 'tools'] as const,
  copilot: (recordType: string, recordId: string) => [...agentsKeys.all, 'copilot', recordType, recordId] as const,
}

export const agentsApi = {
  agents: () => api.get<Agent[]>('/v1/ai-agents/agents'),
  tools: () => api.get<AgentTool[]>('/v1/ai-agents/tools'),
  create: (body: AgentInput) => api.post<Agent>('/v1/ai-agents/agents', body),
  update: (id: string, body: AgentInput) => api.put<Agent>(`/v1/ai-agents/agents/${encodeURIComponent(id)}`, body),
  remove: (id: string) => api.delete<void>(`/v1/ai-agents/agents/${encodeURIComponent(id)}`),
  copilot: (recordType: string, recordId: string) =>
    api.get<CopilotState>('/v1/ai-agents/copilot', { query: { record_type: recordType, record_id: recordId } }),
  run: (recordType: string, recordId: string, agentId: string | null) =>
    api.post<CopilotRun>('/v1/ai-agents/runs', { record_type: recordType, record_id: recordId, agent_id: agentId }),
}

export function useCopilot(recordType: string, recordId: string) {
  return useQuery({ queryKey: agentsKeys.copilot(recordType, recordId), queryFn: () => agentsApi.copilot(recordType, recordId) })
}

export function useAgents(enabled = true) {
  return useQuery({ queryKey: agentsKeys.agents(), queryFn: agentsApi.agents, enabled })
}

export function useAgentTools() {
  return useQuery({ queryKey: agentsKeys.tools(), queryFn: agentsApi.tools, staleTime: 5 * 60_000 })
}
