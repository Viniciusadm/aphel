import { ArrowRightLeft } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { MESSAGING_KEY, useReceivingMailbox } from './api'
import { ChannelIcon } from './shared'
import { TransferDialog } from './TransferDialog'

export function ReceivedAt({ recordType, recordId }: { recordType: string; recordId: string }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const [moving, setMoving] = useState(false)
  const mailbox = useReceivingMailbox(recordType, recordId).data
  if (!mailbox) return null
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
      <span className="flex min-w-0 items-center gap-1">
        <ChannelIcon kind={mailbox.kind} className="size-3.5 shrink-0" />
        <span className="min-w-0 [overflow-wrap:anywhere]">
          {t('panel.receivedAt', { address: mailbox.address || mailbox.name })}
          {mailbox.address && mailbox.name !== mailbox.address && ` (${mailbox.name})`}
          {mailbox.moved_to && ` · ${t('transfer.movedTo', { name: mailbox.moved_to.name })}`}
        </span>
      </span>
      {mailbox.can_transfer && (
        <>
          <Button type="button" variant="link" size="sm" className="h-auto p-0 text-xs" onClick={() => setMoving(true)}>
            <ArrowRightLeft className="size-3.5" aria-hidden="true" />
            {t('transfer.open')}
          </Button>
          <TransferDialog
            conversationId={mailbox.conversation_id}
            currentChannelId={mailbox.channel_id}
            open={moving}
            onOpenChange={setMoving}
          />
        </>
      )}
    </span>
  )
}
