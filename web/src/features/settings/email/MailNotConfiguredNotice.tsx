import { MailWarning } from 'lucide-react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { readStorage, writeStorage } from '@/lib/storage'
import { Link } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { useOrganizationConfiguration } from '../general/api'
import { SETTINGS_MANAGE } from '../lib/permissions'

export const OUTGOING_EMAIL_PATH = '/settings/outgoing-email'
const MAIL_CONFIGURED_KEY = 'aphel.settings.mail-configured'

export function MailNotConfiguredNotice({ showLink = true }: { showLink?: boolean }) {
  const { t } = useTranslation('settings')
  const { hasPermission } = useSession()
  const canManage = hasPermission(SETTINGS_MANAGE)
  const configuration = useOrganizationConfiguration(canManage)
  const known = configuration.data?.mail_configured
  useEffect(() => {
    if (known !== undefined) writeStorage(MAIL_CONFIGURED_KEY, String(known))
  }, [known])
  const configured = known ?? (configuration.isPending ? readStorage(MAIL_CONFIGURED_KEY) !== 'false' : true)
  if (!canManage || configured) return null
  return (
    <div role="status" data-shape-static className="flex items-start gap-3 rounded-md border border-warning/40 bg-warning/10 p-3 text-sm">
      <MailWarning className="mt-0.5 size-4 shrink-0" aria-hidden />
      <div className="grid gap-1">
        <p className="font-medium">{t('configuration.mail.notConfiguredTitle')}</p>
        <p className="text-muted-foreground">{t('configuration.mail.notConfiguredDescription')}</p>
        {showLink && (
          <Link to={OUTGOING_EMAIL_PATH} className="font-medium underline underline-offset-4">
            {t('configuration.mail.configure')}
          </Link>
        )}
      </div>
    </div>
  )
}
