import { Bell, Mail, MessageCircle, Smartphone, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { notifyError } from '@/components/feedback'
import { Card } from '@/components/ui/card'
import { ErrorState } from '@/components/ui/error-state'
import { Page, PageSection } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { SectionTitle } from '@/components/ui/section-title'
import { Skeleton } from '@/components/ui/skeleton'
import { UnstyledButton } from '@/components/ui/unstyled-button'
import { cn } from '@/lib/utils'
import { PushDeviceSetting } from '@/modules/notifications/push/PushDeviceSetting'
import {
  type NotificationChannel,
  type NotificationPreference,
  useNotificationPhone,
  useNotificationPreferences,
  useUpdateNotificationPreference,
} from '@/modules/notifications/ui/api'
import { MessagePhoneSetting } from '@/modules/notifications/ui/MessagePhoneSetting'
import { NOTIFICATION_CHANNELS, groupNotificationKinds } from '@/modules/notifications/ui/lib/kinds'

const CHANNEL_ICONS: Record<NotificationChannel, LucideIcon> = {
  in_app: Bell,
  email: Mail,
  push: Smartphone,
  message: MessageCircle,
}

function ChannelToggle({
  channel,
  label,
  kindLabel,
  enabled,
  onToggle,
}: {
  channel: NotificationChannel
  label: string
  kindLabel: string
  enabled: boolean
  onToggle: (enabled: boolean) => void
}) {
  const Icon = CHANNEL_ICONS[channel]
  return (
    <UnstyledButton
      type="button"
      aria-pressed={enabled}
      aria-label={`${kindLabel}: ${label}`}
      onClick={() => onToggle(!enabled)}
      className={cn(
        'inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-xs font-medium transition-colors',
        enabled
          ? 'border-primary/30 bg-primary/10 text-primary hover:bg-primary/15'
          : 'border-border bg-transparent text-muted-foreground hover:bg-muted hover:text-foreground',
      )}
    >
      <Icon className={cn('size-3.5', !enabled && 'opacity-60')} aria-hidden="true" />
      <span className={cn(!enabled && 'line-through decoration-muted-foreground/50')}>{label}</span>
    </UnstyledButton>
  )
}

export function NotificationSettingsPage() {
  const { t } = useTranslation('notifications')
  const preferences = useNotificationPreferences()
  const phone = useNotificationPhone()
  const channels = NOTIFICATION_CHANNELS.filter((channel) => channel !== 'message' || phone.data?.available)
  const update = useUpdateNotificationPreference()
  const kindLabel = (kind: string) => t(`kinds.${kind}.label` as never, { defaultValue: kind })
  const kindDescription = (kind: string) => t(`kinds.${kind}.description` as never, { defaultValue: '' })

  const toggle = (preference: NotificationPreference) => {
    update.mutate(preference, { onError: (error) => notifyError(error, { title: t('settings.saveError') }) })
  }

  return (
    <Page width="form">
      <PageHeader title={t('settings.title')} description={t('settings.description')} />
      <PageSection>
        <SectionTitle>{t('settings.device')}</SectionTitle>
        <PushDeviceSetting />
        {phone.data?.available && <MessagePhoneSetting phone={phone.data} />}
      </PageSection>
      {preferences.isPending ? (
        <div className="grid gap-3" aria-busy="true">
          <Skeleton className="h-40 rounded-xl" />
          <Skeleton className="h-28 rounded-xl" />
        </div>
      ) : preferences.isError ? (
        <ErrorState onRetry={() => void preferences.refetch()} />
      ) : (
        <>
          <p className="-mb-2 text-sm text-muted-foreground">{t('settings.hint')}</p>
          {groupNotificationKinds(preferences.data.preferences.map((item) => item.kind)).map((group) => (
            <PageSection key={group.key}>
              <SectionTitle>{t(`settings.groups.${group.key}` as never)}</SectionTitle>
              <Card className="gap-0 divide-y py-0">
                {group.kinds.map((kind) => {
                  const description = kindDescription(kind)
                  return (
                    <div key={kind} className="flex flex-col gap-3 px-4 py-4 sm:flex-row sm:items-center sm:gap-6 sm:px-5">
                      <div className="grid min-w-0 flex-1 gap-0.5">
                        <p className="text-sm font-medium">{kindLabel(kind)}</p>
                        {description && <p className="text-xs text-muted-foreground">{description}</p>}
                      </div>
                      <div className="flex flex-wrap gap-1.5 sm:justify-end">
                        {channels.map((channel) => {
                          const current = preferences.data.preferences.find(
                            (item) => item.kind === kind && item.channel === channel,
                          )
                          if (!current) return null
                          return (
                            <ChannelToggle
                              key={channel}
                              channel={channel}
                              label={t(`channels.${channel}`)}
                              kindLabel={kindLabel(kind)}
                              enabled={current.enabled}
                              onToggle={(enabled) => toggle({ kind, channel, enabled })}
                            />
                          )
                        })}
                      </div>
                    </div>
                  )
                })}
              </Card>
            </PageSection>
          ))}
        </>
      )}
      <p className="text-xs text-muted-foreground">{t('settings.footnote')}</p>
    </Page>
  )
}
