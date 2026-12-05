import type { ReactNode } from 'react'
import { useIsMobile } from '@/lib/use-media-query'
import { cn } from '@/lib/utils'
import { useUiLabels } from './labels-context'
import { SearchInput } from './search-input'
import { SegmentedControl } from './segmented-control'
import { ShortcutChips, type ShortcutChip } from './shortcut-chips'
import { WorkspaceOptions } from './workspace-options'

export interface FilterBarSearch {
  value: string
  onValueChange: (value: string) => void
  placeholder?: string
  label?: string
  clearLabel?: string
}

export interface FilterBarFilter {
  key: string
  label: string
  control: ReactNode
  active?: boolean
  showLabel?: boolean
}

export interface FilterBarProps {
  search?: FilterBarSearch
  shortcuts?: ShortcutChip[]
  shortcutsLabel?: string
  filters?: FilterBarFilter[]
  filtersLabel?: string
  actions?: ReactNode
  className?: string
}

export function FilterBar({ search, shortcuts = [], shortcutsLabel, filters = [], filtersLabel, actions, className }: FilterBarProps) {
  const mobile = useIsMobile()
  const labels = useUiLabels()
  const searchInput = search && (
    <SearchInput
      value={search.value}
      onValueChange={search.onValueChange}
      placeholder={search.placeholder}
      aria-label={search.label ?? search.placeholder}
      clearLabel={search.clearLabel}
      wrapperClassName={mobile ? 'min-w-0 flex-1' : 'w-full sm:w-64'}
    />
  )
  if (!mobile) {
    const active = shortcuts.find((item) => item.active)?.key ?? ''
    return (
      <div className={cn('flex flex-wrap items-center gap-2', className)}>
        {searchInput}
        {shortcuts.length > 1 && (
          <SegmentedControl
            aria-label={shortcutsLabel ?? labels.shortcuts}
            value={active}
            onValueChange={(key) => shortcuts.find((item) => item.key === key)?.onSelect()}
            options={shortcuts.map((item) => ({
              value: item.key,
              label: item.count !== null && item.count !== undefined ? `${item.label} (${item.count})` : item.label,
            }))}
          />
        )}
        {filters.map((filter) => (
          <div key={filter.key} className="flex min-w-0 items-center gap-2">
            {filter.showLabel && <span className="text-sm text-muted-foreground">{filter.label}</span>}
            {filter.control}
          </div>
        ))}
        {actions && <div className="ml-auto flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
    )
  }
  const count = filters.filter((filter) => filter.active).length
  const sheet = filters.length > 0 && (
    <WorkspaceOptions label={filtersLabel ?? labels.filters ?? ''} count={count}>
      {filters.map((filter) => (
        <div key={filter.key} className="grid gap-1.5 [&_[data-slot=search-input]]:w-full [&_select]:w-full">
          <span className="text-sm font-medium">{filter.label}</span>
          {filter.control}
        </div>
      ))}
    </WorkspaceOptions>
  )
  const chips = shortcuts.length > 1 && <ShortcutChips items={shortcuts} label={shortcutsLabel} className={searchInput ? undefined : 'flex-1'} />
  if (!searchInput) {
    return (
      <div className={cn('flex min-w-0 items-center gap-2', className)}>
        {chips}
        {sheet}
        {actions}
      </div>
    )
  }
  return (
    <div className={cn('grid min-w-0 gap-2', className)}>
      <div className="flex min-w-0 items-center gap-2">
        {searchInput}
        {sheet}
        {actions}
      </div>
      {chips}
    </div>
  )
}
