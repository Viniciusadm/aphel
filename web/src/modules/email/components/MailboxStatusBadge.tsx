import { useTranslation } from 'react-i18next'
import { Badge, type BadgeTone } from '@/components/ui/badge'
import type {MailboxStatus} from '@/sdk'
import { Spinner } from '@/components/ui/spinner'

const VARIANTS: Record<MailboxStatus, BadgeTone> = {
  active: 'success',
  syncing: 'primary',
  error: 'destructive',
  disconnected: 'warning',
}

export function MailboxStatusBadge({ status }: { status: MailboxStatus }) {
  const { t } = useTranslation('email')
  return (
    <Badge tone={VARIANTS[status]}>
      {status === 'syncing' && <Spinner className="size-3" />}
      {t(`mailboxStatus.${status}`)}
    </Badge>
  )
}
