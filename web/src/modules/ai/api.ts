import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { api, isApiError } from '@/api'
import { type FilterNode } from '@/sdk'
export const AI_KEY = 'ai'
export const AI_PATH = '/integrations/ai'
export const USE_PERMISSION = 'ai.use'
export const VIEW_USAGE_PERMISSION = 'ai.view_usage'
export const CALLS_PER_PAGE = 20
export const AI_FEATURES = ['summary', 'next_actions', 'compose', 'query'] as const
export const FEATURE_TASKS: Record<AiFeature, string> = {
  summary: 'ai.summary',
  next_actions: 'ai.next_actions',
  compose: 'ai.compose',
  query: 'ai.query',
}
export const AI_TIERS = ['fast', 'strong', 'long_context', 'embedding', 'transcription'] as const
export const AI_CAPABILITIES = ['chat', 'tools', 'structured', 'files', 'embeddings', 'transcription'] as const
export const AI_PROTOCOLS = ['openai_compatible', 'anthropic'] as const

export type AiFeature = (typeof AI_FEATURES)[number]
export type AiTier = (typeof AI_TIERS)[number]
export type AiCapability = (typeof AI_CAPABILITIES)[number]
export type AiProtocol = (typeof AI_PROTOCOLS)[number] | `plugin:${string}`
export type ComposeContext = 'note' | 'email' | 'message'

export interface AiTaskStatus {
  key: string
  labels: Record<string, string>
  enabled: boolean
  routed: boolean
}

export interface AiStatus {
  configured: boolean
  providers: { name: string; base_url: string }[]
  daily_limit: number
  used_today: number
  remaining_today: number
  user_hourly_limit: number
  send_personal_data: boolean
  tasks: AiTaskStatus[]
}

export function featureReady(status: AiStatus | undefined, feature: AiFeature): boolean {
  const task = status?.tasks.find((item) => item.key === FEATURE_TASKS[feature])
  return Boolean(task?.enabled && task.routed)
}

export interface AiModel {
  id?: string | null
  model: string
  label?: string | null
  capabilities: AiCapability[]
  input_price?: string | null
  output_price?: string | null
  audio_minute_price?: string | null
}

export interface AiProfile {
  id: string
  name: string
  protocol: AiProtocol
  base_url: string
  is_active: boolean
  api_key_configured: boolean
  models: AiModel[]
  created_at: string
  updated_at: string
}

export interface AiProviderPreset {
  key: string
  name: string
  label: Record<string, string>
  protocol: AiProtocol
  base_url: string
  key_url?: string | null
  requires_key: boolean
  models: AiModel[]
  plugin?: string | null
}

export interface SaveAiProfile {
  name?: string
  protocol?: AiProtocol
  base_url?: string
  api_key?: string
  is_active?: boolean
  models?: AiModel[]
}

export interface AiRoute {
  target: string
  model_ids: string[]
  enabled: boolean
}

export interface AiTaskInfo {
  key: string
  tier: AiTier
  labels: Record<string, string>
  enabled: boolean
  model_ids: string[]
}

export interface AiRouting {
  tiers: AiRoute[]
  tasks: AiTaskInfo[]
}

export interface AiSource {
  record_type: string
  record_id: string
  label: string | null
}

interface AiAnswerMeta {
  provider: string
  model: string
}

export interface AiSummary extends AiAnswerMeta {
  text: string
  sources: AiSource[]
}

export interface AiActionSuggestion {
  title: string
  due_in_days: number
  reason: string
}

export interface AiNextActions extends AiAnswerMeta {
  suggestions: AiActionSuggestion[]
  sources: AiSource[]
}

export interface AiComposition extends AiAnswerMeta {
  text: string
  sources: AiSource[]
}

export interface AiQueryResult extends AiAnswerMeta {
  filter: FilterNode
  total: number
  explanation: string
}

export interface AiComposeRequest {
  context: ComposeContext
  instruction: string
  draft?: string
  record_type?: string
  record_id?: string
}

export interface AiCall {
  id: string
  user_id: string | null
  task: string
  provider: string
  model: string
  status: 'success' | 'error'
  input_tokens: number | null
  output_tokens: number | null
  duration_ms: number
  error_code: string | null
  record_type: string | null
  record_id: string | null
  attempt: number
  cost_usd: string | null
  created_at: string
}

export interface AiUsageTotals {
  calls: number
  errors: number
  input_tokens: number
  output_tokens: number
  cost_usd: string
}

export interface AiCallList {
  data: AiCall[]
  meta: {
    total: number
    page: number
    per_page: number
    used_today: number
    daily_limit: number
    last_30_days: AiUsageTotals
  }
}

export interface AiCallFilters {
  task: string | null
  status: 'success' | 'error' | null
  page: number
}

const BASE = '/v1/ai'

export const aiKeys = {
  all: [AI_KEY] as const,
  status: () => [...aiKeys.all, 'status'] as const,
  calls: (filters: AiCallFilters) => [...aiKeys.all, 'calls', filters] as const,
  profiles: () => [...aiKeys.all, 'profiles'] as const,
  presets: () => [...aiKeys.all, 'presets'] as const,
  routing: () => [...aiKeys.all, 'routing'] as const,
}

export const aiApi = {
  status: () => api.get<AiStatus>(`${BASE}/status`),
  summary: (recordType: string, recordId: string) =>
    api.post<AiSummary>(`${BASE}/summary`, { record_type: recordType, record_id: recordId }),
  nextActions: (recordType: string, recordId: string) =>
    api.post<AiNextActions>(`${BASE}/next-actions`, { record_type: recordType, record_id: recordId }),
  compose: (request: AiComposeRequest) => api.post<AiComposition>(`${BASE}/compose`, request),
  query: (recordType: string, question: string) =>
    api.post<AiQueryResult>(`${BASE}/query`, { record_type: recordType, question }),
  calls: (filters: AiCallFilters) =>
    api.get<AiCallList>(`${BASE}/calls`, {
      query: {
        task: filters.task ?? undefined,
        status: filters.status ?? undefined,
        page: filters.page,
        per_page: CALLS_PER_PAGE,
      },
    }),
  profiles: () => api.get<AiProfile[]>(`${BASE}/profiles`),
  presets: () => api.get<AiProviderPreset[]>(`${BASE}/provider-presets`),
  createProfile: (body: SaveAiProfile) => api.post<AiProfile>(`${BASE}/profiles`, body),
  updateProfile: (id: string, body: SaveAiProfile, version: string) =>
    api.patch<AiProfile>(`${BASE}/profiles/${encodeURIComponent(id)}`, body, { headers: { 'If-Match': version } }),
  deleteProfile: (id: string) => api.delete<void>(`${BASE}/profiles/${encodeURIComponent(id)}`),
  testProfile: (id: string, modelId?: string) =>
    api.post<{ ok: boolean; code: string; message: string }>(`${BASE}/profiles/${encodeURIComponent(id)}/test`, {
      model_id: modelId ?? null,
    }),
  routing: () => api.get<AiRouting>(`${BASE}/routing`),
  saveRouting: (routes: AiRoute[]) => api.put<AiRouting>(`${BASE}/routing`, { routes }),
}

export function useAiProviderPresets(enabled = true) {
  return useQuery({ queryKey: aiKeys.presets(), queryFn: aiApi.presets, enabled, staleTime: 60_000 })
}

export function useAiProfiles(enabled = true) {
  return useQuery({ queryKey: aiKeys.profiles(), queryFn: aiApi.profiles, enabled })
}

export function useAiRouting(enabled = true) {
  return useQuery({ queryKey: aiKeys.routing(), queryFn: aiApi.routing, enabled })
}

export function useAiStatus(enabled = true) {
  return useQuery({ queryKey: aiKeys.status(), queryFn: aiApi.status, staleTime: 30_000, enabled })
}

export function useAiCalls(filters: AiCallFilters, enabled = true) {
  return useQuery({
    queryKey: aiKeys.calls(filters),
    queryFn: () => aiApi.calls(filters),
    placeholderData: keepPreviousData,
    enabled,
  })
}

const KNOWN_ERRORS = new Set([
  'ai_not_configured',
  'ai_task_disabled',
  'ai_unknown_task',
  'ai_capability_unsupported',
  'ai_limit_reached',
  'ai_user_limit_reached',
  'ai_provider_error',
  'ai_provider_auth_failed',
  'ai_provider_rate_limited',
  'ai_provider_timeout',
  'ai_refused',
  'ai_empty_response',
  'ai_invalid_response',
  'ai_record_not_found',
  'ai_query_invalid',
  'ai_query_no_fields',
  'ai_query_unanswerable',
  'permission_denied',
])

export function aiErrorKey(error: unknown): string {
  if (isApiError(error) && KNOWN_ERRORS.has(error.code)) return `errors.${error.code}`
  return 'errors.generic'
}

export function aiErrorDetail(error: unknown): string | null {
  if (isApiError(error) && (error.code === 'ai_query_unanswerable' || error.code === 'ai_query_invalid')) {
    return error.message
  }
  return null
}

export function runErrorText(error: string | null | undefined, t: (key: string, options: { defaultValue: string }) => string): string {
  const code = /^([a-z][a-z_]+)(?::|$)/.exec(error ?? '')?.[1]
  return code ? t(`errors.${code}`, { defaultValue: t('errors.generic', { defaultValue: '' }) }) : (error ?? '')
}
