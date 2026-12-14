import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

export function UnstyledButton({ className, type = 'button', ...props }: ComponentProps<'button'>) {
  return (
    <button
      type={type}
      data-slot="unstyled-button"
      className={cn(
        'outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    />
  )
}
