import { Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useOrganizationTeams } from '@/features/records/api'

import { DirectoryFieldInput } from './DirectoryFieldInput'
import type { FieldInputBaseProps } from './types'

export interface TeamFieldInputProps extends FieldInputBaseProps<string> {
  clearable?: boolean
}

export function TeamLabel({ name }: { name: string }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-2">
      <Users className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span className="truncate">{name}</span>
    </span>
  )
}

export function TeamFieldInput(props: TeamFieldInputProps) {
  const { t } = useTranslation('records-form')
  const teams = useOrganizationTeams()
  return (
    <DirectoryFieldInput
      {...props}
      entries={teams.data ?? []}
      loading={teams.isPending}
      unknownLabel={t('input.unknownTeam')}
      renderLabel={(name) => <TeamLabel name={name} />}
    />
  )
}
