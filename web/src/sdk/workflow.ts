import { useQuery } from '@tanstack/react-query'
import { api, type components } from '@/api'
import { useTranslation } from 'react-i18next'
import { useIsModuleActive } from '@/kernel/modules/registry'
import { entityLabel, useEntities, type EntityDescriptor } from './entities'

type Schemas = components['schemas']

export type Pipeline = Schemas['PipelineResponse']
export type PipelinesPage = Schemas['Page_PipelineResponse']
export type PipelineStage = Schemas['PipelineStageResponse']
export type StagesPage = Schemas['Page_PipelineStageResponse']
export type StageKind = Schemas['StageKind']
export type LostReason = Schemas['LostReasonResponse']
export type LostReasonsPage = Schemas['Page_LostReasonResponse']

export const pipelinesKeys = {
  all: ['workflow'] as const,
  list: (recordType: string) => [...pipelinesKeys.all, 'list', recordType] as const,
  lostReasons: (includeInactive: boolean) => [...pipelinesKeys.all, 'lost-reasons', includeInactive] as const,
}

export function usePipelines(recordType: string) {
  const active = useIsModuleActive('workflow')
  return useQuery({
    queryKey: [...pipelinesKeys.list(recordType), active],
    queryFn: async (): Promise<Pipeline[]> =>
      active
        ? (await api.get<PipelinesPage>('/v1/workflow', { query: { record_type: recordType, per_page: 100 } })).data
        : [],
    enabled: recordType !== '',
    staleTime: 60_000,
  })
}

export function useLostReasons(includeInactive = false) {
  return useQuery({
    queryKey: pipelinesKeys.lostReasons(includeInactive),
    queryFn: async () =>
      (
        await api.get<LostReasonsPage>('/v1/lost-reasons', {
          query: { include_inactive: includeInactive, per_page: 100 },
        })
      ).data,
    staleTime: 60_000,
  })
}

export function defaultPipeline(workflow: Pipeline[] | undefined): Pipeline | undefined {
  const active = workflow?.filter((pipeline) => pipeline.is_active)
  return active?.find((pipeline) => pipeline.is_default) ?? active?.[0] ?? workflow?.[0]
}

export function activePipelines(workflow: Pipeline[] | undefined): Pipeline[] {
  return workflow?.filter((pipeline) => pipeline.is_active) ?? []
}

export function requiredStageFields(from: PipelineStage | undefined, to: PipelineStage): string[] {
  const keys: string[] = []
  for (const key of [...(from?.exit_required_fields ?? []), ...(to.entry_required_fields ?? [])]) {
    if (!keys.includes(key)) keys.push(key)
  }
  return keys
}

export const STAGED_TRAIT = 'workflow.staged'

export interface StagedTrait {
  required_kinds?: StageKind[]
  kind_labels?: Record<string, Record<string, string>>
  probability?: boolean
  lost_reasons?: boolean
}

export interface StagedRecordType {
  recordType: string
  label: string
  trait: StagedTrait
}

export function stagedTraitOf(entity: EntityDescriptor): StagedTrait | null {
  const value = entity.traits[STAGED_TRAIT]
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as StagedTrait) : null
}

export function useStagedRecordTypes(): { data: StagedRecordType[]; isPending: boolean } {
  const { i18n } = useTranslation()
  const entities = useEntities()
  const data = (entities.data ?? []).flatMap((entity) => {
    const trait = stagedTraitOf(entity)
    return trait && entity.access.read
      ? [{ recordType: entity.record_type, label: entityLabel(entity, i18n.language, entity.record_type), trait }]
      : []
  })
  return { data, isPending: entities.isPending }
}

export function useIsStaged(recordType: string): boolean {
  const entities = useEntities()
  const entity = entities.data?.find((item) => item.record_type === recordType)
  return Boolean(entity && stagedTraitOf(entity))
}
