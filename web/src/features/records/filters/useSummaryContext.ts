import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useOrganizationTeams, useOrganizationUsers } from '../api'
import { useRecordFormatting } from '../formatting'
import type { FieldSchema } from '../types'
import type { SummaryContext } from './summary'

export function useSummaryContext(schema: FieldSchema | undefined): SummaryContext | null {
  const { t } = useTranslation('records-table')
  const formatting = useRecordFormatting()
  const users = useOrganizationUsers()
  const teams = useOrganizationTeams()
  return useMemo(
    () => (schema ? { schema, t, formatting, users: users.data ?? [], teams: teams.data ?? [] } : null),
    [schema, t, formatting, users.data, teams.data],
  )
}
