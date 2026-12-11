import { CheckCircle2, CircleDashed, CircleMinus, Loader2 } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type SetupStepState = 'done' | 'todo' | 'off' | 'loading'

export interface SetupStepProps {
  state: SetupStepState
  title: ReactNode
  detail?: ReactNode
  action?: ReactNode
  className?: string
}

const ICONS = {
  done: CheckCircle2,
  todo: CircleDashed,
  off: CircleMinus,
  loading: Loader2,
} as const

const TONES: Record<SetupStepState, string> = {
  done: 'text-success',
  todo: 'text-warning',
  off: 'text-muted-foreground',
  loading: 'animate-spin text-muted-foreground',
}

export function SetupStep({ state, title, detail, action, className }: SetupStepProps) {
  const Icon = ICONS[state]
  return (
    <li className={cn('flex items-start gap-3 py-3', className)} data-state={state}>
      <Icon aria-hidden="true" className={cn('mt-0.5 size-5 shrink-0', TONES[state])} />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <p className="text-sm font-medium">{title}</p>
        {detail && <p className="text-sm text-muted-foreground">{detail}</p>}
      </div>
      {action && <div className="shrink-0">{action}</div>}
    </li>
  )
}
