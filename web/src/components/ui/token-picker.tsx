import { Braces } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Button } from './button'
import { Combobox, type ComboboxOption } from './combobox'

export interface TokenPickerItem {
  key: string
  label: string
  group?: string
  detail?: string
}

export interface TokenPickerProps {
  items: TokenPickerItem[]
  onPick: (key: string) => void
  label: ReactNode
  searchPlaceholder?: string
  emptyMessage?: ReactNode
  errorMessage?: string
  loading?: boolean
  disabled?: boolean
  groupLabel?: (group: string) => string
  align?: 'start' | 'center' | 'end'
}

export function TokenPicker({
  items,
  onPick,
  label,
  searchPlaceholder,
  emptyMessage,
  errorMessage,
  loading,
  disabled,
  groupLabel,
  align = 'start',
}: TokenPickerProps) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const term = fold(search.trim())
  const options: ComboboxOption[] = items
    .filter((item) => !term || fold(item.label).includes(term) || fold(item.key).includes(term))
    .map((item) => ({
      value: item.key,
      label: item.label,
      group: item.group,
      content: (
        <span className="flex min-w-0 items-center justify-between gap-2">
          <span className="min-w-0 truncate">{item.label}</span>
          <code className="max-w-[50%] shrink-0 truncate text-xs text-muted-foreground">{item.detail ?? item.key}</code>
        </span>
      ),
    }))

  return (
    <Combobox
      options={options}
      selected={[]}
      onSelect={onPick}
      search={search}
      onSearchChange={setSearch}
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setSearch('')
      }}
      loading={loading}
      errorMessage={errorMessage}
      emptyMessage={emptyMessage}
      searchPlaceholder={searchPlaceholder}
      groupLabel={groupLabel}
      checkmarks={false}
      align={align}
      contentClassName="w-[min(22rem,calc(100vw-2rem))]"
      trigger={
        <Button type="button" variant="outline" size="sm" disabled={disabled}>
          <Braces aria-hidden="true" />
          {label}
        </Button>
      }
    />
  )
}

function fold(text: string) {
  return text.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLocaleLowerCase()
}
