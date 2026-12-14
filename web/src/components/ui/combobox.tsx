import { Check, ChevronsUpDown } from 'lucide-react'
import { useId, useState, type KeyboardEvent, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { defaultUiLabels } from './default-labels'
import { FieldError as SharedFieldError } from './field-error'
import { Input } from './input'
import { useUiLabels } from './labels-context'
import { Popover, PopoverContent, PopoverTrigger } from './popover'

export interface ComboboxOption {
  value: string
  label: string
  content?: ReactNode
  disabled?: boolean
  group?: string
}

export interface ComboboxProps {
  id?: string
  options: ComboboxOption[]
  selected: string[]
  onSelect: (value: string) => void
  search: string
  onSearchChange: (search: string) => void
  open: boolean
  onOpenChange: (open: boolean) => void
  children?: ReactNode
  trigger?: ReactNode
  searchPlaceholder?: string
  emptyMessage?: ReactNode
  align?: 'start' | 'center' | 'end'
  contentClassName?: string
  listLabel?: string
  groupLabel?: (group: string) => string
  checkmarks?: boolean
  multiple?: boolean
  loading?: boolean
  errorMessage?: string
  disabled?: boolean
  invalid?: boolean
  autoFocus?: boolean
  className?: string
  onBlur?: () => void
  'aria-describedby'?: string
  'aria-labelledby'?: string
  'aria-label'?: string
}

export function Combobox({
  id,
  options,
  selected,
  onSelect,
  search,
  onSearchChange,
  open,
  onOpenChange,
  children,
  trigger,
  searchPlaceholder,
  emptyMessage,
  align = 'start',
  contentClassName,
  listLabel,
  groupLabel = (group) => group,
  checkmarks = true,
  multiple = false,
  loading = false,
  errorMessage,
  disabled,
  invalid,
  autoFocus,
  className,
  onBlur,
  ...aria
}: ComboboxProps) {
  const labels = useUiLabels()
  const fallback = defaultUiLabels()
  const listId = useId()
  const [active, setActive] = useState(0)
  const activeIndex = Math.min(active, options.length - 1)
  const activeOption = activeIndex >= 0 && !options[activeIndex]?.disabled ? options[activeIndex] : undefined
  const optionId = (index: number) => `${listId}-option-${index}`
  const step = (from: number, direction: 1 | -1) => {
    for (let index = from + direction; index >= 0 && index < options.length; index += direction) {
      if (!options[index]?.disabled) return index
    }
    return from
  }

  const choose = (option: ComboboxOption) => {
    if (option.disabled) return
    onSelect(option.value)
    if (!multiple) {
      onOpenChange(false)
      onSearchChange('')
    }
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      setActive(step(activeIndex, 1))
    } else if (event.key === 'ArrowUp') {
      event.preventDefault()
      setActive(step(activeIndex, -1))
    } else if (event.key === 'Enter') {
      event.preventDefault()
      event.stopPropagation()
      if (activeOption) choose(activeOption)
    } else if (event.key === 'Escape') {
      event.stopPropagation()
    }
  }

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        if (next) {
          const current = options.findIndex((option) => selected.includes(option.value))
          setActive(current >= 0 ? current : step(-1, 1))
        }
        onOpenChange(next)
        if (!next) onBlur?.()
      }}
    >
      <PopoverTrigger asChild>
        {trigger ?? (
          <button
            id={id}
            type="button"
            disabled={disabled}
            autoFocus={autoFocus}
            aria-haspopup="listbox"
            aria-expanded={open}
            aria-invalid={invalid ? true : undefined}
            aria-describedby={aria['aria-describedby']}
            aria-labelledby={aria['aria-labelledby']}
            aria-label={aria['aria-label']}
            className={cn(
              'flex min-h-9 w-full min-w-0 items-center justify-between gap-2 rounded-md border border-input bg-background px-3 py-1.5 text-left text-sm shadow-xs outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive',
              className,
            )}
          >
            <span className="flex min-w-0 flex-1 flex-wrap items-center gap-1">{children}</span>
            <ChevronsUpDown className="size-4 shrink-0 opacity-50" aria-hidden="true" />
          </button>
        )}
      </PopoverTrigger>
      <PopoverContent align={align} className={cn('w-(--radix-popover-trigger-width) min-w-56 p-0', contentClassName)}>
        <div className="border-b p-2">
          <Input
            role="combobox"
            aria-label={labels.searchOptions ?? fallback.searchOptions}
            aria-autocomplete="list"
            aria-expanded={open}
            aria-controls={listId}
            aria-activedescendant={activeOption ? optionId(activeIndex) : undefined}
            placeholder={searchPlaceholder ?? labels.searchPlaceholder ?? fallback.searchPlaceholder}
            value={search}
            onChange={(event) => {
              onSearchChange(event.target.value)
              setActive(0)
            }}
            onKeyDown={handleKeyDown}
          />
        </div>
        <div
          id={listId}
          role="listbox"
          aria-multiselectable={multiple || undefined}
          aria-label={listLabel}
          className="max-h-60 overflow-y-auto p-1"
        >
          {loading ? (
            <p className="px-2 py-3 text-sm text-muted-foreground">{labels.loading ?? fallback.loading}</p>
          ) : errorMessage ? (
            <SharedFieldError className="px-2 py-3">{errorMessage}</SharedFieldError>
          ) : options.length === 0 ? (
            <p className="px-2 py-3 text-sm text-muted-foreground">{emptyMessage ?? labels.noResults ?? fallback.noResults}</p>
          ) : (
            groupOptions(options).map((section) => {
              const items = section.items.map(({ option, index }) => {
                const isSelected = selected.includes(option.value)
                return (
                  <div
                    key={option.value}
                    id={optionId(index)}
                    role="option"
                    aria-selected={isSelected}
                    aria-disabled={option.disabled || undefined}
                    data-active={(index === activeIndex && !option.disabled) || undefined}
                    className="flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none select-none hover:bg-accent hover:text-accent-foreground aria-disabled:cursor-not-allowed aria-disabled:opacity-50 aria-disabled:hover:bg-transparent data-[active]:bg-accent data-[active]:text-accent-foreground"
                    onMouseMove={() => {
                      if (!option.disabled) setActive(index)
                    }}
                    onClick={() => choose(option)}
                  >
                    {checkmarks && (
                      <Check className={cn('size-4 shrink-0', isSelected ? 'opacity-100' : 'opacity-0')} aria-hidden="true" />
                    )}
                    <span className="min-w-0 flex-1 truncate">{option.content ?? option.label}</span>
                  </div>
                )
              })
              if (section.group === undefined) return items
              const label = groupLabel(section.group)
              return (
                <div key={`group-${section.group}`} role="group" aria-label={label} className="py-1">
                  <p role="presentation" className="px-2 py-1 text-xs font-medium text-muted-foreground">
                    {label}
                  </p>
                  {items}
                </div>
              )
            })
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}

function groupOptions(options: ComboboxOption[]) {
  const sections: { group: string | undefined; items: { option: ComboboxOption; index: number }[] }[] = []
  options.forEach((option, index) => {
    const last = sections[sections.length - 1]
    if (last && last.group === option.group) last.items.push({ option, index })
    else sections.push({ group: option.group, items: [{ option, index }] })
  })
  return sections
}
