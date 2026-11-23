import { useTranslation } from 'react-i18next'
import type { StageKind, StagedTrait } from '@/sdk'

export { STAGED_TRAIT, useStagedRecordTypes, type StagedRecordType, type StagedTrait } from '@/sdk'
export const STAGE_KINDS: StageKind[] = ['open', 'done', 'canceled']

export function useStageKindLabel(trait: StagedTrait | undefined) {
  const { t, i18n } = useTranslation('workflow')
  return (kind: StageKind) => {
    const labels = trait?.kind_labels?.[kind]
    const custom = labels?.[i18n.language] ?? labels?.[i18n.language.split('-')[0]] ?? labels?.en
    return custom ?? t(`kind.${kind}`)
  }
}
