import { SlidersHorizontal } from 'lucide-react'
import type { ReactNode } from 'react'
import { Button } from './button'
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from './dialog'
import { useUiLabels } from './labels-context'

export interface WorkspaceOptionsProps {
  label: string
  count?: number
  compact?: boolean
  iconOnly?: boolean
  children: ReactNode
}

export function WorkspaceOptions({ label, count = 0, compact = false, iconOnly = false, children }: WorkspaceOptionsProps) {
  const labels = useUiLabels()
  return <Dialog>
    <DialogTrigger asChild>
      {iconOnly ? (
        <Button variant="outline" size="icon" className="relative shrink-0" aria-label={count > 0 ? `${label} (${count})` : label} title={label}>
          <SlidersHorizontal aria-hidden />
          {count > 0 && <span aria-hidden className="absolute -top-1 -right-1 rounded-full bg-primary-solid px-1.5 text-xs text-primary-foreground tabular-nums">{count}</span>}
        </Button>
      ) : <Button variant="outline" size="sm" className={compact ? 'shrink-0 max-md:relative max-md:size-11 max-md:px-0' : 'shrink-0'} title={compact ? label : undefined}>
        <SlidersHorizontal aria-hidden />
        <span className={compact ? 'max-md:sr-only' : undefined}>{label}</span>
        {count > 0 && <span className={compact ? 'rounded-full bg-primary/10 px-1.5 text-xs tabular-nums max-md:absolute max-md:-top-1 max-md:-right-1 max-md:bg-primary-solid max-md:text-primary-foreground' : 'rounded-full bg-primary/10 px-1.5 text-xs tabular-nums'}>{count}</span>}
      </Button>}
    </DialogTrigger>
    <DialogContent side="bottom" aria-describedby={undefined} className="md:inset-y-0 md:left-auto md:right-0 md:h-full md:max-h-none md:w-96 md:rounded-none md:border-l">
      <DialogHeader className="sticky top-0 z-10 border-b bg-background p-4 pr-14">
        <DialogTitle>{label}</DialogTitle>
      </DialogHeader>
      <div className="grid min-w-0 gap-5 p-4">{children}</div>
      <DialogFooter className="mx-0 mt-auto px-4 pb-[max(1rem,env(safe-area-inset-bottom))]">
        <DialogClose asChild><Button>{labels.close}</Button></DialogClose>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}
