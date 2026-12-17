import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/modules/ai/api-types'

type Schemas = components['schemas']
export type KnowledgeRule = Schemas['KnowledgeRuleResponse']
export type KnowledgeRuleInput = Schemas['KnowledgeRuleInput']
export type KnowledgeScope = Schemas['KnowledgeScopeResponse']
export type KnowledgeChange = Schemas['RuleChangeResponse']
export type KnowledgeItem = Schemas['KnowledgeItemResponse']
export type KnowledgeUse = Schemas['KnowledgeUseResponse']
export type KnowledgeProposal = Schemas['ProposeResponse']
export type KnowledgeAttention = Schemas['KnowledgeAttention']
export type KnowledgePair = Schemas['RulePair']
export type KnowledgeTrial = Schemas['KnowledgeTrial']
export type ProcedureInput = Schemas['ProcedureInput']

export const AI_KNOWLEDGE_KEY = 'ai_knowledge'
export const TEACH_PERMISSION = 'ai_knowledge.teach'
export const KNOWLEDGE_PATH = '/ai-knowledge'
export const SCOPE_ALL = 'all'
export const KINDS = ['rule', 'procedure', 'service', 'example'] as const
export type KnowledgeKind = (typeof KINDS)[number]

export interface TeachSource {
  recordType?: string | null
  recordId?: string | null
  about?: string | null
}

export const knowledgeKeys = {
  all: ['ai-knowledge'] as const,
  rules: () => [...knowledgeKeys.all, 'rules'] as const,
  items: () => [...knowledgeKeys.all, 'items'] as const,
  scopes: () => [...knowledgeKeys.all, 'scopes'] as const,
  changes: () => [...knowledgeKeys.all, 'changes'] as const,
  attention: () => [...knowledgeKeys.all, 'attention'] as const,
  uses: (recordType: string, recordId: string) => [...knowledgeKeys.all, 'uses', recordType, recordId] as const,
}

const base = '/v1/ai-knowledge'

export const knowledgeApi = {
  rules: () => api.get<KnowledgeRule[]>(`${base}/rules`),
  items: () => api.get<KnowledgeItem[]>(`${base}/items`),
  scopes: () => api.get<KnowledgeScope[]>(`${base}/scopes`),
  changes: () => api.get<KnowledgeChange[]>(`${base}/changes`),
  attention: () => api.get<KnowledgeAttention>(`${base}/attention`),
  uses: (recordType: string, recordId: string) =>
    api.get<KnowledgeUse[]>(`${base}/records/${encodeURIComponent(recordType)}/${encodeURIComponent(recordId)}/uses`),
  save: (id: string | null, body: KnowledgeRuleInput) =>
    id ? api.put<KnowledgeRule>(`${base}/rules/${encodeURIComponent(id)}`, body) : api.post<KnowledgeRule>(`${base}/rules`, body),
  remove: (id: string) => api.delete<void>(`${base}/rules/${encodeURIComponent(id)}`),
  undo: (id: string) => api.post<void>(`${base}/changes/${encodeURIComponent(id)}/undo`),
  propose: (text: string, source: TeachSource) =>
    api.post<KnowledgeProposal>(`${base}/propose`, {
      text,
      record_type: source.recordType ?? null,
      record_id: source.recordId ?? null,
      about: source.about ?? null,
    }),
  procedure: (body: ProcedureInput) => api.post<{ id: string; path: string }>(`${base}/procedures`, body),
  disagreements: () => api.post<KnowledgePair[]>(`${base}/disagreements`),
  trial: (text: string, recordType: string) => api.post<KnowledgeTrial>(`${base}/trial`, { text, record_type: recordType }),
}

export const useRules = () => useQuery({ queryKey: knowledgeKeys.rules(), queryFn: knowledgeApi.rules })
export const useItems = () => useQuery({ queryKey: knowledgeKeys.items(), queryFn: knowledgeApi.items })
export const useScopes = (enabled = true) => useQuery({ queryKey: knowledgeKeys.scopes(), queryFn: knowledgeApi.scopes, enabled })
export const useChanges = () => useQuery({ queryKey: knowledgeKeys.changes(), queryFn: knowledgeApi.changes })
export const useAttention = () => useQuery({ queryKey: knowledgeKeys.attention(), queryFn: knowledgeApi.attention })
export const useRecordUses = (recordType: string, recordId: string, enabled: boolean) =>
  useQuery({ queryKey: knowledgeKeys.uses(recordType, recordId), queryFn: () => knowledgeApi.uses(recordType, recordId), enabled })

export function useKnowledgeMutation<Input, Output>(mutationFn: (input: Input) => Promise<Output>) {
  const queryClient = useQueryClient()
  return useMutation({ mutationFn, onSuccess: () => queryClient.invalidateQueries({ queryKey: knowledgeKeys.all }) })
}
