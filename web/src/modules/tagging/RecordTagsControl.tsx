import { Tag as TagIcon } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useSession } from '@/app/session/session-context'
import { notifyError } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { Combobox, type ComboboxOption } from '@/components/ui/combobox'
import { cn } from '@/lib/utils'
import { useTaggingEntity, useRecordTagMutation, useRecordTags, useTags } from './api'
import { TagChip } from './TagChip'

export interface RecordTagsControlProps {
  recordType: string
  recordId: string
  readOnly?: boolean
  className?: string
}

export function RecordTagsControl({ recordType, recordId, readOnly = false, className }: RecordTagsControlProps) {
  const { t } = useTranslation('tagging')
  const { hasPermission } = useSession()
  const { taggable, permission } = useTaggingEntity(recordType)
  const canEdit = !readOnly && Boolean(permission && hasPermission(permission))
  const assigned = useRecordTags(recordType, recordId)
  const mutation = useRecordTagMutation(recordType, recordId)

  if (!taggable) return null
  const tags = assigned.data ?? []

  const toggle = (tagId: string, remove: boolean) => {
    mutation.mutate({ tagId, remove }, { onError: (error) => notifyError(error) })
  }

  return (
    <div className={cn('flex min-w-0 flex-wrap items-center gap-1.5', className)} aria-label={t('record.label')} role="group">
      {tags.map((tag) => (
        <TagChip
          key={tag.id}
          name={tag.name}
          color={tag.color}
          disabled={mutation.isPending}
          onRemove={canEdit ? () => toggle(tag.id, true) : undefined}
        />
      ))}
      {canEdit && (
        <TagPicker
          recordType={recordType}
          selectedIds={tags.map((tag) => tag.id)}
          disabled={mutation.isPending}
          onToggle={toggle}
          trigger={
            <Button variant="outline" size="sm">
              <TagIcon aria-hidden="true" />
              {t('record.manage')}
            </Button>
          }
        />
      )}
    </div>
  )
}

interface TagPickerProps {
  recordType: string
  selectedIds: string[]
  disabled: boolean
  onToggle: (tagId: string, remove: boolean) => void
  trigger: ReactNode
}

function TagPicker({ recordType, selectedIds, disabled, onToggle, trigger }: TagPickerProps) {
  const { t } = useTranslation('tagging')
  const [open, setOpen] = useState(false)
  const available = useTags(recordType)
  const [search, setSearch] = useState('')
  const term = search.trim().toLocaleLowerCase()
  const options: ComboboxOption[] = (available.data ?? [])
    .filter((tag) => !term || tag.name.toLocaleLowerCase().includes(term))
    .map((tag) => ({
      value: tag.id,
      label: tag.name,
      disabled,
      content: (
        <span className="flex min-w-0 items-center gap-2">
          <span aria-hidden="true" className="size-2.5 shrink-0 rounded-full" style={{ backgroundColor: tag.color }} />
          <span className="min-w-0 flex-1 truncate">{tag.name}</span>
        </span>
      ),
    }))

  return (
    <Combobox
      multiple
      options={options}
      selected={selectedIds}
      onSelect={(tagId) => onToggle(tagId, selectedIds.includes(tagId))}
      search={search}
      onSearchChange={setSearch}
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setSearch('')
      }}
      loading={available.isPending}
      emptyMessage={t('record.empty')}
      searchPlaceholder={t('record.search')}
      listLabel={t('record.available')}
      align="end"
      contentClassName="w-64"
      trigger={trigger}
    />
  )
}
