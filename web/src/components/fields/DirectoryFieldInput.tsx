import { X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

import { SearchablePicker } from './SearchablePicker'
import type { FieldInputBaseProps } from './types'

export interface DirectoryEntry {
  id: string
  name: string
}

export interface DirectoryFieldInputProps extends FieldInputBaseProps<string> {
  clearable?: boolean
  entries: DirectoryEntry[]
  loading: boolean
  unknownLabel: string
  renderLabel: (name: string) => ReactNode
}

export function DirectoryFieldInput({
  clearable = true,
  entries,
  loading,
  unknownLabel,
  renderLabel,
  ...props
}: DirectoryFieldInputProps) {
  const { t } = useTranslation('records-form')
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const term = search.trim().toLocaleLowerCase()
  const visible = term ? entries.filter((entry) => entry.name.toLocaleLowerCase().includes(term)) : entries
  const current = props.value ? entries.find((entry) => entry.id === props.value) : undefined

  return (
    <div className="flex min-w-0 items-center gap-1">
      <SearchablePicker
        id={props.id}
        open={open}
        onOpenChange={setOpen}
        search={search}
        onSearchChange={setSearch}
        selected={props.value ? [props.value] : []}
        onSelect={(value) => props.onChange(value)}
        options={visible.map((entry) => ({ value: entry.id, label: entry.name, content: renderLabel(entry.name) }))}
        loading={loading}
        disabled={props.disabled}
        invalid={props.invalid}
        autoFocus={props.autoFocus}
        className={props.className}
        onBlur={props.onBlur}
        aria-describedby={props['aria-describedby']}
        aria-labelledby={props['aria-labelledby']}
        aria-label={props['aria-label']}
      >
        {props.value ? (
          renderLabel(current?.name ?? (loading ? props.value : unknownLabel))
        ) : (
          <span className="text-muted-foreground">{t('input.placeholder')}</span>
        )}
      </SearchablePicker>
      {clearable && props.value && !props.disabled && (
        <Button variant="ghost" size="icon" aria-label={t('input.clear')} onClick={() => props.onChange(null)}>
          <X />
        </Button>
      )}
    </div>
  )
}
