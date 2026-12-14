import { useId, type ComponentProps, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

export function Radio({ className, ...props }: Omit<ComponentProps<'input'>, 'type'>) {
  return (
    <input
      type="radio"
      data-slot="radio"
      className={cn(
        'size-4 shrink-0 cursor-pointer accent-primary-solid outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    />
  )
}

export interface RadioGroupOption<T extends string = string> {
  value: T
  label: ReactNode
  description?: ReactNode
  disabled?: boolean
}

export interface RadioGroupProps<T extends string = string> {
  options: RadioGroupOption<T>[]
  value: T | ''
  onValueChange: (value: T) => void
  legend?: ReactNode
  description?: ReactNode
  name?: string
  orientation?: 'vertical' | 'horizontal'
  disabled?: boolean
  required?: boolean
  invalid?: boolean
  className?: string
}

export function RadioGroup<T extends string = string>({
  options,
  value,
  onValueChange,
  legend,
  description,
  name,
  orientation = 'vertical',
  disabled = false,
  required,
  invalid,
  className,
}: RadioGroupProps<T>) {
  const id = useId()
  const groupName = name ?? id
  return (
    <fieldset
      data-slot="radio-group"
      role="radiogroup"
      aria-invalid={invalid || undefined}
      aria-required={required || undefined}
      className={cn('grid min-w-0 gap-2', className)}
      disabled={disabled}
    >
      {legend && <legend className="mb-1 text-sm font-medium">{legend}</legend>}
      {description && <p className="text-sm text-muted-foreground">{description}</p>}
      <div className={cn('flex gap-x-4 gap-y-2', orientation === 'vertical' ? 'flex-col' : 'flex-row flex-wrap')}>
        {options.map((option, index) => {
          const optionId = `${id}-${index}`
          const descriptionId = option.description ? `${optionId}-description` : undefined
          return (
            <div key={option.value} className="flex items-start gap-2 text-sm">
              <Radio
                id={optionId}
                name={groupName}
                value={option.value}
                checked={value === option.value}
                disabled={disabled || option.disabled}
                required={required}
                aria-describedby={descriptionId}
                onChange={() => onValueChange(option.value)}
                className="mt-0.5"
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
          )
        })}
      </div>
    </fieldset>
  )
}
