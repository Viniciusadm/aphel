import { Children, cloneElement, isValidElement, type HTMLAttributes, type ReactNode, type Ref, type RefCallback } from 'react'
import { cn } from '@/lib/utils'

type AnyProps = Record<string, unknown>

export interface SlotProps extends HTMLAttributes<HTMLElement> {
  children?: ReactNode
  ref?: Ref<HTMLElement>
}

function assignRef<T>(ref: Ref<T> | undefined, value: T | null) {
  if (typeof ref === 'function') ref(value)
  else if (ref && typeof ref === 'object') (ref as { current: T | null }).current = value
}

function composeRefs<T>(...refs: (Ref<T> | undefined)[]): RefCallback<T> {
  return (value) => {
    for (const ref of refs) assignRef(ref, value)
  }
}

function mergeProps(slotProps: AnyProps, childProps: AnyProps): AnyProps {
  const merged: AnyProps = { ...slotProps, ...childProps }
  for (const key of Object.keys(childProps)) {
    const slotValue = slotProps[key]
    const childValue = childProps[key]
    if (/^on[A-Z]/.test(key) && typeof slotValue === 'function' && typeof childValue === 'function') {
      merged[key] = (...args: unknown[]) => {
        ;(childValue as (...args: unknown[]) => unknown)(...args)
        ;(slotValue as (...args: unknown[]) => unknown)(...args)
      }
    } else if (key === 'style' && slotValue && childValue) {
      merged[key] = { ...(slotValue as object), ...(childValue as object) }
    } else if (key === 'className') {
      merged[key] = cn(slotValue as string | undefined, childValue as string | undefined)
    }
  }
  return merged
}

export function Slot({ children, ref, ...slotProps }: SlotProps) {
  const child = Children.only(children)
  if (!isValidElement(child)) return null
  const childProps = child.props as AnyProps
  return cloneElement(child, {
    ...mergeProps(slotProps as AnyProps, childProps),
    ref: composeRefs(ref, childProps.ref as Ref<HTMLElement> | undefined),
  } as AnyProps)
}
