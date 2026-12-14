import { X } from 'lucide-react'
import { Dialog as DialogPrimitive } from 'radix-ui'
import type { ComponentProps, ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { useUiLabels } from './labels-context'
import type { DismissProps, FocusProps, OpenStateProps, TriggerProps } from './primitive-types'

export interface DialogProps extends OpenStateProps {
  modal?: boolean
}

export function Dialog(props: DialogProps) {
  return <DialogPrimitive.Root {...props} />
}

export function DialogTrigger(props: TriggerProps) {
  return <DialogPrimitive.Trigger {...props} />
}

export interface DialogPortalProps {
  children?: ReactNode
  container?: Element | DocumentFragment | null
  forceMount?: true
}

export function DialogPortal(props: DialogPortalProps) {
  return <DialogPrimitive.Portal {...props} />
}

export function DialogClose(props: TriggerProps) {
  return <DialogPrimitive.Close {...props} />
}

export interface DialogOverlayProps extends ComponentProps<'div'> {
  forceMount?: true
}

export function DialogOverlay({ className, ...props }: DialogOverlayProps) {
  return (
    <DialogPrimitive.Overlay
      data-slot="dialog-overlay"
      className={cn('fixed inset-0 z-50 bg-(--overlay)', className)}
      {...props}
    />
  )
}

type DialogSide = 'center' | 'left' | 'right' | 'bottom'

export type DialogSize = 'sm' | 'md' | 'lg' | 'xl' | '2xl' | '3xl'

const sizeClasses: Record<DialogSize, string> = {
  sm: 'sm:max-w-md',
  md: 'sm:max-w-lg',
  lg: 'sm:max-w-xl',
  xl: 'sm:max-w-2xl',
  '2xl': 'sm:max-w-3xl',
  '3xl': 'sm:max-w-5xl',
}

const sideClasses: Record<DialogSide, string> = {
  center:
    'top-1/2 left-1/2 max-h-[calc(100dvh-2rem)] w-full max-w-[calc(100%-2rem)] -translate-x-1/2 -translate-y-1/2 rounded-(--dialog-radius) border [--dialog-gap:--spacing(4)] [--dialog-padding:--spacing(6)] sm:max-w-lg',
  left: 'inset-y-0 left-0 h-full w-72 max-w-[85vw] border-r [--dialog-gap:0px] [--dialog-padding:0px]',
  right: 'inset-y-0 right-0 h-full w-72 max-w-[85vw] border-l [--dialog-gap:0px] [--dialog-padding:0px]',
  bottom:
    'inset-x-0 bottom-0 max-h-[92dvh] w-full rounded-t-2xl border-t [--dialog-gap:0px] [--dialog-padding:0px]',
}

const bodySideClasses: Record<DialogSide, string> = {
  center: '*:shrink-0',
  left: '',
  right: '',
  bottom: '',
}

export interface DialogContentProps extends ComponentProps<'div'>, DismissProps, FocusProps {
  forceMount?: true
  side?: DialogSide
  size?: DialogSize
  showCloseButton?: boolean
}

export function DialogContent({
  className,
  children,
  side = 'center',
  size = 'md',
  showCloseButton = true,
  ...props
}: DialogContentProps) {
  const labels = useUiLabels()
  return (
    <DialogPortal>
      <DialogOverlay />
      <DialogPrimitive.Content
        data-slot="dialog-content"
        className={cn(
          'fixed z-50 flex flex-col overflow-hidden bg-background text-foreground shadow-lg outline-none',
          sideClasses[side],
          side === 'center' && sizeClasses[size],
          className,
        )}
        {...props}
      >
        <div
          data-slot="dialog-body"
          className={cn(
            'flex min-h-0 flex-auto flex-col gap-(--dialog-gap) overflow-y-auto p-(--dialog-padding) has-[[data-slot=dialog-footer]]:pb-0',
            bodySideClasses[side],
          )}
        >
          {children}
        </div>
        {showCloseButton && (
          <DialogPrimitive.Close
            className="absolute top-2 right-2 z-20 inline-flex size-11 items-center justify-center rounded-sm bg-inherit text-foreground/70 transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            aria-label={labels.close}
          >
            <X className="size-4" />
          </DialogPrimitive.Close>
        )}
      </DialogPrimitive.Content>
    </DialogPortal>
  )
}

export function DialogHeader({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="dialog-header" className={cn('flex flex-col gap-2 pr-6 text-left', className)} {...props} />
}

export function DialogFooter({ className, ...props }: ComponentProps<'div'>) {
  return (
    <div
      data-slot="dialog-footer"
      className={cn(
        'sticky bottom-0 z-10 -mx-(--dialog-padding) flex flex-row flex-wrap justify-end gap-2 border-t bg-background px-(--dialog-padding) pt-4 pb-(--dialog-padding) sm:flex-row sm:justify-end',
        className,
      )}
      {...props}
    />
  )
}

export function DialogTitle({ className, ...props }: ComponentProps<'h2'> & { asChild?: boolean }) {
  return (
    <DialogPrimitive.Title
      data-slot="dialog-title"
      className={cn('text-lg leading-tight font-semibold', className)}
      {...props}
    />
  )
}

export function DialogDescription({ className, ...props }: ComponentProps<'p'> & { asChild?: boolean }) {
  return (
    <DialogPrimitive.Description
      data-slot="dialog-description"
      className={cn('text-sm text-muted-foreground', className)}
      {...props}
    />
  )
}
