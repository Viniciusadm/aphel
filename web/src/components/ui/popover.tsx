import { Popover as PopoverPrimitive } from 'radix-ui'
import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'
import type { DismissProps, FloatingProps, FocusProps, OpenStateProps, TriggerProps } from './primitive-types'

export interface PopoverProps extends OpenStateProps {
  modal?: boolean
}

export function Popover(props: PopoverProps) {
  return <PopoverPrimitive.Root {...props} />
}

export function PopoverTrigger(props: TriggerProps) {
  return <PopoverPrimitive.Trigger {...props} />
}

export interface PopoverAnchorProps extends ComponentProps<'div'> {
  asChild?: boolean
}

export function PopoverAnchor(props: PopoverAnchorProps) {
  return <PopoverPrimitive.Anchor {...props} />
}

export function PopoverClose(props: TriggerProps) {
  return <PopoverPrimitive.Close {...props} />
}

export interface PopoverContentProps extends ComponentProps<'div'>, FloatingProps, DismissProps, FocusProps {
  forceMount?: true
}

export function PopoverContent({
  className,
  align = 'start',
  sideOffset = 4,
  ...props
}: PopoverContentProps) {
  return (
    <PopoverPrimitive.Portal>
      <PopoverPrimitive.Content
        data-slot="popover-content"
        align={align}
        sideOffset={sideOffset}
        className={cn(
          'z-50 w-72 max-w-[calc(100vw-2rem)] rounded-(--popover-radius) border bg-popover p-3 text-popover-foreground shadow-(--popover-shadow) outline-none',
          className,
        )}
        {...props}
      />
    </PopoverPrimitive.Portal>
  )
}
