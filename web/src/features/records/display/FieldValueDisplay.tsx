import { useQuery } from '@tanstack/react-query'
import { Lock } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '@/api'
import { Avatar } from '@/components/ui/avatar'
import { Skeleton } from '@/components/ui/skeleton'
import { useRecordTypeName } from '@/sdk/entities'
import { cn } from '@/lib/utils'
import { recordsKeys, useOrganizationTeams, useOrganizationUsers } from '../api'
import { TeamLabel } from '@/components/fields/TeamFieldInput'
import { useFieldTypeRenderers, type FieldDisplayProps } from '@/kernel/modules/field-types'
import { asValueField, isFormulaField } from '../fields'
import { useRecordAccess } from '../detail/api'
import { useRecordFormatting } from '../formatting'
import { getRecordResource, recordPath, recordTitle } from '../resources'
import type { FieldDefinition, FieldOption, RecordItem } from '../types'
import { formatFieldText, isEmptyValue } from './values'
import { RecordName } from './RecordName'
import { recordCode, useTitleCodeField } from './record-name'
import { useCanReadRecordType, useReferenceName, type ReferenceSource } from '../reference-options'

export interface FieldValueDisplayProps {
  field: FieldDefinition
  value: unknown
  className?: string
}

export function OptionChip({ option }: { option: FieldOption }) {
  return (
    <span className="inline-flex max-w-full items-center gap-1.5 rounded-md border px-1.5 py-0.5 text-xs font-medium">
      <span
        aria-hidden="true"
        className="size-2 shrink-0 rounded-full bg-muted-foreground"
        style={option.color ? { backgroundColor: option.color } : undefined}
      />
      <span className="truncate">{option.label}</span>
    </span>
  )
}

export function UserValue({ userId }: { userId: string }) {
  const { t } = useTranslation('records')
  const users = useOrganizationUsers()
  if (users.isPending) {
    return (
      <span className="inline-flex min-w-0 items-center gap-2 align-top" aria-busy="true">
        <span className="size-6 shrink-0 animate-pulse rounded-full bg-muted" />
        <span className="h-3 w-16 animate-pulse rounded-md bg-muted" />
      </span>
    )
  }
  const name = users.data?.find((user) => user.id === userId)?.display_name ?? t('values.unknownUser')
  return (
    <span className="inline-flex min-w-0 items-center gap-2">
      <Avatar name={name} />
      <span className="truncate">{name}</span>
    </span>
  )
}

export function TeamValue({ teamId }: { teamId: string }) {
  const { t } = useTranslation('records')
  const teams = useOrganizationTeams()
  if (teams.isPending) {
    return (
      <span className="inline-flex min-w-0 items-center gap-2 align-top" aria-busy="true">
        <span className="size-4 shrink-0 animate-pulse rounded-sm bg-muted" />
        <span className="h-3 w-16 animate-pulse rounded-md bg-muted" />
      </span>
    )
  }
  const name = teams.data?.find((team) => team.id === teamId)?.name ?? t('values.unknownTeam')
  return <TeamLabel name={name} />
}

function UnavailableRecord({ recordType, recordId }: { recordType: string; recordId: string }) {
  const { t } = useTranslation('records')
  const typeName = useRecordTypeName()
  const access = useRecordAccess(recordType, recordId, true)
  if (access.isPending) return <Skeleton className="h-4 w-24" aria-hidden="true" />
  const type = typeName(recordType)
  if (access.data && !access.data.exists) {
    return <span className="truncate text-muted-foreground">{t('values.missingRecord', { type })}</span>
  }
  return (
    <span className="inline-flex min-w-0 items-center gap-1 text-muted-foreground">
      <Lock className="size-3.5 shrink-0" aria-hidden="true" />
      <span className="truncate">{t('values.noAccess', { type })}</span>
    </span>
  )
}

export function RecordValue({ recordType, recordId, source }: { recordType: string; recordId: string; source?: ReferenceSource }) {
  const resource = getRecordResource(recordType)
  const codeKey = useTitleCodeField(recordType)
  const readable = useCanReadRecordType(recordType)
  const byName = Boolean(source) && readable === false
  const query = useQuery({
    queryKey: [...recordsKeys.detail(recordType, recordId)],
    queryFn: () => api.get<RecordItem>(recordPath(resource!, recordId)),
    enabled: Boolean(resource) && !byName && (readable !== undefined || !source),
    staleTime: 60_000,
    retry: false,
  })
  const named = useReferenceName(source, recordId, byName)
  if (byName) {
    if (named.isPending) return <Skeleton className="h-4 w-24" aria-hidden="true" />
    if (named.data?.title) return <RecordName title={named.data.title} code={named.data.code ?? undefined} />
    return <UnavailableRecord recordType={recordType} recordId={recordId} />
  }
  if (resource && (query.isPending || (source && readable === undefined))) return <Skeleton className="h-4 w-24" aria-hidden="true" />
  if (query.isError) return <UnavailableRecord recordType={recordType} recordId={recordId} />
  const label = resource && query.data ? recordTitle(resource, query.data) : recordId
  const code = recordCode(query.data, codeKey)
  const href = resource?.detailPath?.(recordId)
  if (!href) return <RecordName title={label} code={code} />
  return (
    <Link to={href} className="min-w-0 truncate text-primary underline-offset-4 hover:underline">
      <RecordName title={label} code={code} />
    </Link>
  )
}

export function FieldValueDisplay({ field, value, className }: FieldValueDisplayProps) {
  const { t } = useTranslation('records')
  const target = isFormulaField(field) ? asValueField(field) : field
  const { Display = TextValue } = useFieldTypeRenderers(target.field_type, target.key)
  const empty = target.field_type !== 'checkbox' && isEmptyValue(value)
  return (
    <span className={cn('min-w-0', className)}>
      {empty ? <span className="text-muted-foreground">{t('values.empty')}</span> : <Display field={target} value={value} />}
    </span>
  )
}

export function TextValue({ field, value }: FieldDisplayProps) {
  const formatting = useRecordFormatting()
  return <span className="truncate">{formatFieldText(field, value, formatting)}</span>
}
