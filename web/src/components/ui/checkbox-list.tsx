import { useId, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { Checkbox } from './checkbox'

export interface CheckboxListOption {
  value: string
  label: ReactNode
  description?: ReactNode
  depth?: number
  disabled?: boolean
}

export interface CheckboxListProps {
  options: CheckboxListOption[]
  value: string[]
  onValueChange: (value: string[]) => void
  legend?: ReactNode
  description?: ReactNode
  empty?: ReactNode
  disabled?: boolean
  bordered?: boolean
  className?: string
  listClassName?: string
}

export function CheckboxList({
  options,
  value,
  onValueChange,
  legend,
  description,
  empty,
  disabled = false,
  bordered = true,
  className,
  listClassName,
}: CheckboxListProps) {
  const id = useId()
  const toggle = (option: string, checked: boolean) =>
    onValueChange(checked ? [...value.filter((item) => item !== option), option] : value.filter((item) => item !== option))

  return (
    <fieldset data-slot="checkbox-list" className={cn('grid min-w-0 gap-2', className)} disabled={disabled}>
      {legend && <legend className="mb-1 text-sm font-medium">{legend}</legend>}
      {description && <p className="text-sm text-muted-foreground">{description}</p>}
      {options.length === 0 ? (
        empty && <p className="text-sm text-muted-foreground">{empty}</p>
      ) : (
        <ul className={cn('grid gap-1', bordered && 'rounded-lg border p-2', listClassName)}>
          {options.map((option, index) => {
            const optionId = `${id}-${index}`
            const descriptionId = option.description ? `${optionId}-description` : undefined
            return (
              <li key={option.value} style={option.depth ? { paddingInlineStart: `${option.depth * 1.25}rem` } : undefined}>
                <div className="flex items-start gap-2 rounded-md px-2 py-1.5 text-sm">
                  <Checkbox
                    id={optionId}
                    className="mt-0.5"
                    checked={value.includes(option.value)}
                    disabled={disabled || option.disabled}
                    aria-describedby={descriptionId}
                    onCheckedChange={(checked) => toggle(option.value, checked === true)}
                  />
                  <div className="grid min-w-0 gap-0.5">
                    <label htmlFor={optionId} className="cursor-pointer">
                      {option.label}
                    </label>
                    {option.description && (
                      <p id={descriptionId} className="text-xs text-muted-foreground">
                        {option.description}
                      </p>
                    )}
                  </div>
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </fieldset>
  )
}
