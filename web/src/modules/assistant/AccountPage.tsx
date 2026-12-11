import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Bot, Copy, ExternalLink, Link2Off } from 'lucide-react'
import { useEffect, useState } from 'react'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton } from '@/components/ui/skeleton'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import { ASSISTANT_KEY, assistantApi, assistantKeys, useMyAssistant, type LinkCode, type MyChannel } from './api'

interface PendingCode {
  channelId: string
  code: LinkCode
}

function CodePanel({ pending, onRenew, renewing }: { pending: PendingCode; onRenew: () => void; renewing: boolean }) {
  const t = useModuleTranslation(ASSISTANT_KEY)
  const formatting = useRecordFormatting()
  const copy = () => {
    void navigator.clipboard
      .writeText(pending.code.command)
      .then(() => notifySuccess(t('account.copied')))
      .catch((error: unknown) => notifyError(error))
  }
  return (
    <div className="grid gap-3 rounded-md border bg-muted/40 p-3">
      {pending.code.start_link && (
        <div className="grid gap-1">
          <p className="text-sm">{t('account.openLinkHelp')}</p>
          <div>
            <Button asChild size="sm">
              <a href={pending.code.start_link} target="_blank" rel="noreferrer">
                <ExternalLink aria-hidden="true" />
                {t('account.openLink')}
              </a>
            </Button>
          </div>
        </div>
      )}
      <div className="grid gap-1">
        <p className="text-sm">{pending.code.start_link ? t('account.orSend') : t('account.send')}</p>
        <div className="flex flex-wrap items-center gap-2">
          <code className="rounded border bg-background px-2 py-1 font-mono text-base tracking-wider">{pending.code.command}</code>
          <Button size="sm" variant="outline" onClick={copy}>
            <Copy aria-hidden="true" />
            {t('account.copy')}
          </Button>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
        <span>{t('account.expires', { time: formatDateTime(pending.code.expires_at, formatting) })}</span>
        <Button size="sm" variant="ghost" onClick={onRenew} disabled={renewing}>
          {t('account.renew')}
        </Button>
      </div>
    </div>
  )
}

function ChannelItem({
  channel,
  pending,
  onCode,
  creating,
  onUnlink,
}: {
  channel: MyChannel
  pending: PendingCode | null
  onCode: () => void
  creating: boolean
  onUnlink: () => void
}) {
  const t = useModuleTranslation(ASSISTANT_KEY)
  const formatting = useRecordFormatting()
  return (
    <li className="grid gap-3 rounded-lg border bg-card p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="grid gap-0.5">
          <span className="font-medium">{channel.name}</span>
          <span className="text-sm text-muted-foreground">
            {channel.link
              ? t('account.linked', {
                  name: channel.link.peer_name ?? t('account.thisAccount'),
                  date: formatDateTime(channel.link.created_at, formatting),
                })
              : t('account.notLinked')}
          </span>
        </div>
        {channel.link ? (
          <Button size="sm" variant="outline" onClick={onUnlink}>
            <Link2Off aria-hidden="true" />
            {t('account.unlink')}
          </Button>
        ) : (
          !pending && (
            <Button size="sm" onClick={onCode} disabled={creating}>
              {t('account.link')}
            </Button>
          )
        )}
      </div>
      {!channel.link && pending && <CodePanel pending={pending} onRenew={onCode} renewing={creating} />}
    </li>
  )
}

export function AccountPage() {
  const t = useModuleTranslation(ASSISTANT_KEY)
  const queryClient = useQueryClient()
  const [pending, setPending] = useState<PendingCode | null>(null)
  const [unlinking, setUnlinking] = useState<MyChannel | null>(null)
  const me = useMyAssistant(pending?.channelId ?? null)
  const linkedId = pending ? me.data?.channels.find((channel) => channel.id === pending.channelId)?.link?.id : undefined
  useEffect(() => {
    if (!linkedId) return
    notifySuccess(t('account.linkedNow'))
  }, [linkedId, t])
  const createCode = useMutation({
    mutationFn: (channelId: string) => assistantApi.createCode(channelId).then((code) => ({ channelId, code })),
    onSuccess: setPending,
    onError: (error) => notifyError(error),
  })
  const unlink = useMutation({
    mutationFn: (linkId: string) => assistantApi.unlink(linkId),
    onSuccess: () => {
      setUnlinking(null)
      notifySuccess(t('account.unlinked'))
      void queryClient.invalidateQueries({ queryKey: assistantKeys.me() })
    },
    onError: (error) => notifyError(error),
  })
  return (
    <Page>
      <PageHeader title={t('account.title')} description={t('account.description')} />
      {me.isPending ? (
        <Skeleton className="h-24 w-full" />
      ) : me.isError ? (
        <ErrorState onRetry={() => void me.refetch()} />
      ) : me.data.channels.length === 0 ? (
        <EmptyState icon={Bot} title={t('account.emptyTitle')} description={t('account.emptyDescription')} />
      ) : (
        <ul className="grid gap-3">
          {me.data.channels.map((channel) => (
            <ChannelItem
              key={channel.id}
              channel={channel}
              pending={pending?.channelId === channel.id ? pending : null}
              onCode={() => createCode.mutate(channel.id)}
              creating={createCode.isPending}
              onUnlink={() => setUnlinking(channel)}
            />
          ))}
        </ul>
      )}
      <ConfirmDialog
        open={unlinking !== null}
        onOpenChange={(open) => !open && setUnlinking(null)}
        title={t('account.unlinkTitle')}
        description={t('account.unlinkDescription', { channel: unlinking?.name ?? '' })}
        confirmLabel={t('account.unlink')}
        pending={unlink.isPending}
        onConfirm={() => {
          if (unlinking?.link) unlink.mutate(unlinking.link.id)
        }}
      />
    </Page>
  )
}
