import { useTranslation } from 'react-i18next'
import { entityLabel, useEntities, type EntityDescriptor, type StageKind } from '@/sdk'

export const STAGED_TRAIT = 'workflow.staged'
export const STAGE_KINDS: StageKind[] = ['open', 'done', 'canceled']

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

function traitOf(entity: EntityDescriptor): StagedTrait | null {
  const value = entity.traits[STAGED_TRAIT]
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as StagedTrait) : null
}

export function useStagedRecordTypes(): { data: StagedRecordType[]; isPending: boolean } {
  const { i18n } = useTranslation()
  const entities = useEntities()
  const data = (entities.data ?? []).flatMap((entity) => {
    const trait = traitOf(entity)
    return trait && entity.access.read
      ? [{ recordType: entity.record_type, label: entityLabel(entity, i18n.language, entity.record_type), trait }]
      : []
  })
  return { data, isPending: entities.isPending }
}

export function useStageKindLabel(trait: StagedTrait | undefined) {
  const { t, i18n } = useTranslation('workflow')
  return (kind: StageKind) => {
    const labels = trait?.kind_labels?.[kind]
    const custom = labels?.[i18n.language] ?? labels?.[i18n.language.split('-')[0]] ?? labels?.en
    return custom ?? t(`kind.${kind}`)
  }
}
