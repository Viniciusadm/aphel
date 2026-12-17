import { MessagesSquare } from 'lucide-react'
import { Link } from 'react-router'
import { Button } from '@/components/ui/button'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { MESSAGING_KEY, inboxPath, useReceivingMailbox } from './api'

export function OriginConversationLink({ recordType, recordId }: { recordType: string; recordId: string }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const origin = useReceivingMailbox(recordType, recordId).data
  if (!origin) return null
  return (
    <Button asChild size="sm" variant="outline" className="-my-1">
      <Link to={inboxPath(origin.conversation_id)} title={t('panel.receivedAt', { address: origin.address || origin.name })}>
        <MessagesSquare aria-hidden="true" />
        {t('links.openConversation')}
      </Link>
    </Button>
  )
}
