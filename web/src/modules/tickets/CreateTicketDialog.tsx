import type { CreateActionRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordFormDialog } from '@/sdk'
import { TICKET_CREATE_LAYOUT, TICKET_RECORD_TYPE } from './resource'

export function CreateTicketDialog({ open, onClose }: CreateActionRenderProps) {
  const t = useModuleTranslation('tickets')
  return (
    <RecordFormDialog
      recordType={TICKET_RECORD_TYPE}
      open={open}
      onOpenChange={(next) => !next && onClose()}
      layout={TICKET_CREATE_LAYOUT}
      title={t('dialog.title')}
      description={t('dialog.description')}
    />
  )
}
