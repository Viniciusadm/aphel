import { useModuleTranslation } from '@/kernel/modules/i18n'
import { MESSAGING_KEY, useReceivingMailbox } from './api'
import { ChannelIcon } from './shared'

export function ReceivedAt({ recordType, recordId }: { recordType: string; recordId: string }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const mailbox = useReceivingMailbox(recordType, recordId).data
  if (!mailbox) return null
  return (
    <span className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
      <ChannelIcon kind={mailbox.kind} className="size-3.5 shrink-0" />
      <span className="min-w-0 [overflow-wrap:anywhere]">
        {t('panel.receivedAt', { address: mailbox.address || mailbox.name })}
        {mailbox.address && mailbox.name !== mailbox.address && ` (${mailbox.name})`}
      </span>
    </span>
  )
}
