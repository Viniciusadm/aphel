import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import type { RecordTabVisibilityProps } from '@/kernel/modules/define'
import type { components } from '@/modules/ai_fields/api-types'

type Schemas = components['schemas']
export type AiRule = Schemas['RuleResponse']
export type AiRuleInput = Schemas['RuleInput']
export type AiRuleChoice = Schemas['RecordTypeChoice']
export type AiDecision = Schemas['DecisionResponse']
export type AiExample = Schemas['ExampleResponse']

export const AI_FIELDS_KEY = 'ai_fields'
export const REVIEW_PERMISSION = 'ai_fields.review'
export const MANAGE_PERMISSION = 'ai_fields.manage'
export const REVIEW_PATH = '/ai-review'
export const EXAMPLE_STATUSES = ['pending', 'approved', 'rejected'] as const
export type ExampleStatus = (typeof EXAMPLE_STATUSES)[number]

export const aiFieldsKeys = {
  all: ['ai-fields'] as const,
  rules: () => [...aiFieldsKeys.all, 'rules'] as const,
  choices: () => [...aiFieldsKeys.all, 'choices'] as const,
  suggestions: () => [...aiFieldsKeys.all, 'suggestions'] as const,
  record: (recordType: string, recordId: string) => [...aiFieldsKeys.all, 'record', recordType, recordId] as const,
  examples: (status: ExampleStatus, page: number) => [...aiFieldsKeys.all, 'examples', status, page] as const,
}

const decision = (id: string) => `/v1/ai-fields/decisions/${encodeURIComponent(id)}`
const example = (id: string) => `/v1/ai-fields/examples/${encodeURIComponent(id)}`

export const aiFieldsApi = {
  rules: () => api.get<AiRule[]>('/v1/ai-fields/rules'),
  choices: () => api.get<AiRuleChoice[]>('/v1/ai-fields/rules/choices'),
  saveRule: (body: AiRuleInput) => api.put<AiRule[]>('/v1/ai-fields/rules', body),
  resetRule: (recordType: string, fieldKey: string) =>
    api.delete<void>('/v1/ai-fields/rules', { query: { record_type: recordType, field_key: fieldKey } }),
  suggestions: () => api.get<AiDecision[]>('/v1/ai-fields/suggestions', { query: { limit: '100' } }),
  record: (recordType: string, recordId: string) =>
    api.get<AiDecision[]>(`/v1/ai-fields/records/${encodeURIComponent(recordType)}/${encodeURIComponent(recordId)}/decisions`),
  accept: (id: string) => api.post<AiDecision>(`${decision(id)}/accept`),
  dismiss: (id: string) => api.post<AiDecision>(`${decision(id)}/dismiss`),
  fill: (recordType: string, recordId: string, fileIds: string[] = []) =>
    api.post<AiDecision[]>('/v1/ai-fields/fill', { record_type: recordType, record_id: recordId, file_ids: fileIds }),
  examples: (status: ExampleStatus, page: number) =>
    api.get<{ data: AiExample[]; meta: { total: number; page: number; per_page: number } }>('/v1/ai-fields/examples', {
      query: { status, page: String(page), per_page: '25' },
    }),
  editExample: (item: AiExample, note: string) => api.patch<AiExample>(example(item.id), { version: item.version, note }),
  approve: (item: AiExample) => api.post<AiExample>(`${example(item.id)}/approve`, { version: item.version }),
  reject: (item: AiExample) => api.post<AiExample>(`${example(item.id)}/reject`, { version: item.version }),
}

export function useRecordDecisions(recordType: string, recordId: string) {
  return useQuery({
    queryKey: aiFieldsKeys.record(recordType, recordId),
    queryFn: () => aiFieldsApi.record(recordType, recordId),
  })
}

export function useSuggestions() {
  return useQuery({ queryKey: aiFieldsKeys.suggestions(), queryFn: aiFieldsApi.suggestions })
}

export function useDecisionsVisible({ recordType, recordId }: RecordTabVisibilityProps): boolean {
  const decisions = useRecordDecisions(recordType, recordId)
  return (decisions.data?.length ?? 0) > 0
}
