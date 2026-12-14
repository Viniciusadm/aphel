import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

const HEX = /^#[0-9a-f]{6}$/i

export interface ColorPickerProps extends Omit<ComponentProps<'input'>, 'type' | 'value' | 'defaultValue' | 'onChange'> {
  value: string | null | undefined
  onValueChange: (value: string) => void
  fallback?: string
}

export function ColorPicker({ value, onValueChange, fallback = '#000000', className, ...props }: ColorPickerProps) {
  const current = value && HEX.test(value.trim()) ? value.trim().toLowerCase() : fallback
  return (
    <input
      type="color"
      data-slot="color-picker"
      value={current}
      onChange={(event) => onValueChange(event.target.value)}
      className={cn(
        'h-9 w-12 shrink-0 cursor-pointer rounded-md border border-input bg-background p-1 outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    />
  )
}
