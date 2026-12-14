import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

export function ItemList({ className, ...props }: ComponentProps<'ul'>) {
  return <ul data-slot="item-list" className={cn('grid gap-2 text-sm', className)} {...props} />
}

export function ItemRow({ className, ...props }: ComponentProps<'li'>) {
  return (
    <li
      data-slot="item-row"
      className={cn('flex flex-wrap items-center gap-2 rounded-md border bg-card p-3', className)}
      {...props}
    />
  )
}

export function ItemButton({ className, type = 'button', ...props }: ComponentProps<'button'>) {
  return (
    <button
      type={type}
      data-slot="item-button"
      className={cn(
        'grid min-w-0 flex-1 gap-0.5 rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-card',
        className,
      )}
      {...props}
    />
  )
}
