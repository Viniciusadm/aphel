import { useNavigate } from 'react-router'
import type { CreateActionRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordFormDialog } from '@/sdk'
import { TICKET_PHONE_LAYOUT, TICKET_RECORD_TYPE, TICKETS_PATH } from './resource'

export function PhoneTicketDialog({ open, onClose }: CreateActionRenderProps) {
  const t = useModuleTranslation('tickets')
  const navigate = useNavigate()
  return (
    <RecordFormDialog
      recordType={TICKET_RECORD_TYPE}
      open={open}
      onOpenChange={(next) => !next && onClose()}
      layout={TICKET_PHONE_LAYOUT}
      presetValues={{ channel: 'phone' }}
      title={t('phone.title')}
      description={t('phone.description')}
      onCreated={(record) => void navigate(`${TICKETS_PATH}/${encodeURIComponent(String(record.id))}`)}
    />
  )
}
