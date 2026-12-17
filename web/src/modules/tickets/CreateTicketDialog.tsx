import type { CreateActionRenderProps } from '@/kernel/modules/define'
import { NewTicketDialog } from './NewTicketDialog'

export function CreateTicketDialog({ open, onClose }: CreateActionRenderProps) {
  return <NewTicketDialog open={open} onOpenChange={(next) => !next && onClose()} />
}
