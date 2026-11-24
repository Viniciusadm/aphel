import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { entityLabel, useEntities } from '@/sdk'
import {CORE_RECORD_TYPES, QUOTE_RECORD_TYPE} from '@/sdk'

const KNOWN_RECORD_TYPES: readonly string[] = [...CORE_RECORD_TYPES, QUOTE_RECORD_TYPE]

export function useRecordTypeLabel() {
  const { t, i18n } = useTranslation('approvals')
  const entities = useEntities()
  return useCallback(
    (recordType: string) => {
      if (KNOWN_RECORD_TYPES.includes(recordType)) {
        return t(`recordTypes.${recordType as (typeof CORE_RECORD_TYPES)[number] | typeof QUOTE_RECORD_TYPE}`)
      }
      const entity = entities.data?.find((candidate) => candidate.record_type === recordType)
      return entityLabel(entity, i18n.language, recordType)
    },
    [entities.data, i18n.language, t],
  )
}
