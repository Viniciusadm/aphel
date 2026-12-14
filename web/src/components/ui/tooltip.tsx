import { Tooltip as TooltipPrimitive } from 'radix-ui'
import type { ComponentProps, ReactNode } from 'react'
import { cn } from '@/lib/utils'
import type { DismissProps, FloatingProps, OpenStateProps, TriggerProps } from './primitive-types'

export interface TooltipProviderProps {
  delayDuration?: number
  skipDelayDuration?: number
  disableHoverableContent?: boolean
  children: ReactNode
}

export function TooltipProvider({ delayDuration = 200, ...props }: TooltipProviderProps) {
  return <TooltipPrimitive.Provider delayDuration={delayDuration} {...props} />
}

export interface TooltipProps extends OpenStateProps {
  delayDuration?: number
  disableHoverableContent?: boolean
}

export function Tooltip(props: TooltipProps) {
  return <TooltipPrimitive.Root {...props} />
}

export function TooltipTrigger(props: TriggerProps) {
  return <TooltipPrimitive.Trigger {...props} />
}

export interface TooltipContentProps extends ComponentProps<'div'>, FloatingProps, Pick<DismissProps, 'onEscapeKeyDown' | 'onPointerDownOutside'> {
  forceMount?: true
}


export function TooltipContent({
  className,
  sideOffset = 4,
  children,
  ...props
}: TooltipContentProps) {
  return (
    <TooltipPrimitive.Portal>
      <TooltipPrimitive.Content
        data-slot="tooltip-content"
        sideOffset={sideOffset}
        className={cn(
          'z-50 w-fit rounded-md bg-foreground px-3 py-1.5 text-xs text-background shadow-md',
          className,
        )}
        {...props}
      >
        {children}
        <TooltipPrimitive.Arrow className="fill-foreground" />
      </TooltipPrimitive.Content>
    </TooltipPrimitive.Portal>
  )
}
