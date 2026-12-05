import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { cn } from '@/lib/utils'
import { Button, type ButtonProps } from './button'

export interface PageActionProps {
  icon: ReactNode
  label: string
  onClick?: () => void
  to?: string
  variant?: ButtonProps['variant']
  disabled?: boolean
  className?: string
}

export function PageAction({ icon, label, onClick, to, variant = 'default', disabled, className }: PageActionProps) {
  const classes = cn('max-md:size-11 max-md:px-0', className)
  const content = (
    <>
      {icon}
      <span className="max-md:sr-only">{label}</span>
    </>
  )
  if (to && !disabled) {
    return (
      <Button asChild size="sm" variant={variant} className={classes} title={label}>
        <Link to={to}>{content}</Link>
      </Button>
    )
  }
  return (
    <Button type="button" size="sm" variant={variant} className={classes} title={label} disabled={disabled} onClick={onClick}>
      {content}
    </Button>
  )
}
