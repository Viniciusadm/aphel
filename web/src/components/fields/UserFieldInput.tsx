import { useTranslation } from 'react-i18next'
import { Avatar } from '@/components/ui/avatar'
import { useOrganizationUsers } from '@/features/records/api'

import { DirectoryFieldInput } from './DirectoryFieldInput'
import type { FieldInputBaseProps } from './types'

export interface UserFieldInputProps extends FieldInputBaseProps<string> {
  clearable?: boolean
}

function UserLabel({ name }: { name: string }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-2">
      <Avatar name={name} />
      <span className="truncate">{name}</span>
    </span>
  )
}

export function UserFieldInput(props: UserFieldInputProps) {
  const { t } = useTranslation('records-form')
  const users = useOrganizationUsers()
  return (
    <DirectoryFieldInput
      {...props}
      entries={(users.data ?? []).map((user) => ({ id: user.id, name: user.display_name }))}
      loading={users.isPending}
      unknownLabel={t('input.unknownUser')}
      renderLabel={(name) => <UserLabel name={name} />}
    />
  )
}
