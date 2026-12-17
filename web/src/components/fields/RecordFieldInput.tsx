import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, isApiError } from '@/api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { recordsKeys } from '@/features/records/api'

import { getRecordResource, recordPath, recordTitle, type RecordResource } from '@/features/records/resources'
import { RecordName } from '@/features/records/display/RecordName'
import { recordCode, recordNameText, useTitleCodeField } from '@/features/records/display/record-name'
import type { Page, RecordItem } from '@/features/records/types'
import { Combobox } from '@/components/ui/combobox'
import { referenceOptionsApi, referenceOptionsKeys, useCanReadRecordType, useReferenceName, type ReferenceSource } from '@/features/records/reference-options'
import { useLookupFilter } from './lookup-filters'
import type { FieldInputBaseProps } from './types'

export const RECORD_SEARCH_PAGE_SIZE = 20
export const RECORD_SEARCH_DEBOUNCE_MS = 250

export interface RecordFieldInputProps extends FieldInputBaseProps<string> {
  targetRecordType: string | null | undefined
  clearable?: boolean
  source?: ReferenceSource
}

function useDebounced<T>(value: T, delay: number): T {
  const [debounced, setDebounced] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delay)
    return () => clearTimeout(timer)
  }, [value, delay])
  return debounced
}

export function RecordFieldInput({ targetRecordType, clearable = true, source, ...props }: RecordFieldInputProps) {
  const { t } = useTranslation('records-form')
  const resource = targetRecordType ? getRecordResource(targetRecordType) : undefined
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [picked, setPicked] = useState<Record<string, string>>({})
  const term = useDebounced(search.trim(), RECORD_SEARCH_DEBOUNCE_MS)
  const recordType = resource?.recordType ?? ''
  const codeKey = useTitleCodeField(resource?.recordType)
  const label = (target: RecordResource, record: RecordItem) => recordNameText(recordTitle(target, record), recordCode(record, codeKey))

  const readable = useCanReadRecordType(recordType)
  const byField = Boolean(source) && readable === false

  const filter = useLookupFilter(recordType)
  const results = useQuery({
    queryKey: [...recordsKeys.lookup(recordType), term, filter],
    queryFn: ({ signal }) =>
      api.get<Page<RecordItem>>(resource!.basePath, {
        query: { ...filter, search: term || undefined, per_page: RECORD_SEARCH_PAGE_SIZE },
        signal,
      }),
    enabled: open && Boolean(resource) && !byField,
    staleTime: 30_000,
  })
  const options = useQuery({
    queryKey: referenceOptionsKeys.search(source ?? { recordType: '', field: '' }, term),
    queryFn: ({ signal }) => referenceOptionsApi.search(source!, term, RECORD_SEARCH_PAGE_SIZE, signal),
    enabled: open && byField,
    staleTime: 30_000,
  })

  const selectedId = props.value
  const current = useQuery({
    queryKey: [...recordsKeys.detail(recordType, selectedId ?? '')],
    queryFn: () => api.get<RecordItem>(recordPath(resource!, selectedId!)),
    enabled: Boolean(resource && selectedId && !picked[selectedId]) && !byField,
    staleTime: 60_000,
  })
  const currentName = useReferenceName(source, selectedId, byField && Boolean(selectedId && !picked[selectedId]))

  if (!resource) {
    return (
      <Input
        id={props.id}
        disabled
        value={selectedId ?? ''}
        placeholder={t('input.recordUnavailable')}
        aria-describedby={props['aria-describedby']}
        readOnly
      />
    )
  }

  const items: { id: string; label: string }[] = byField
    ? (options.data ?? []).map((option) => ({ id: option.id, label: recordNameText(option.title ?? option.id, option.code ?? undefined) }))
    : (results.data?.data ?? []).map((record) => ({ id: record.id, label: label(resource, record) }))
  const loading = byField ? options.isPending && options.fetchStatus !== 'idle' : results.isPending && results.fetchStatus !== 'idle'
  const error = byField ? options.error : results.error
  const selectedCode = byField ? (currentName.data?.code ?? undefined) : current.data ? recordCode(current.data, codeKey) : undefined
  const selectedLabel = selectedId
    ? (picked[selectedId] ??
      (byField
        ? (currentName.data?.title ?? (currentName.isPending ? '' : selectedId))
        : current.data
          ? recordTitle(resource, current.data)
          : selectedId))
    : null

  return (
    <div className="flex min-w-0 items-center gap-1">
      <Combobox
        id={props.id}
        open={open}
        onOpenChange={setOpen}
        search={search}
        onSearchChange={setSearch}
        selected={selectedId ? [selectedId] : []}
        onSelect={(value) => {
          const item = items.find((candidate) => candidate.id === value)
          if (item) setPicked((previous) => ({ ...previous, [value]: item.label }))
          props.onChange(value)
        }}
        options={items.map((item) => ({ value: item.id, label: item.label }))}
        loading={loading}
        errorMessage={
          error
            ? isApiError(error) && error.code === 'permission_denied'
              ? t('input.noAccess')
              : t('input.loadError')
            : undefined
        }
        disabled={props.disabled}
        invalid={props.invalid}
        autoFocus={props.autoFocus}
        className={props.className}
        onBlur={props.onBlur}
        aria-describedby={props['aria-describedby']}
        aria-labelledby={props['aria-labelledby']}
        aria-label={props['aria-label']}
      >
        {selectedLabel ? (
          <RecordName title={selectedLabel} code={selectedId && picked[selectedId] ? undefined : selectedCode} />
        ) : (
          <span className="text-muted-foreground">{t('input.placeholder')}</span>
        )}
      </Combobox>
      {clearable && selectedId && !props.disabled && (
        <Button variant="ghost" size="icon" aria-label={t('input.clear')} onClick={() => props.onChange(null)}>
          <X />
        </Button>
      )}
    </div>
  )
}
