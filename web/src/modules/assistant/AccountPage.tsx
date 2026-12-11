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
import { ASSISTANT_KEY, assistantApi, assistantKeys, useMyAssistant, type LinkCode } from './api'

function CodePanel({ code, onRenew, renewing }: { code: LinkCode; onRenew: () => void; renewing: boolean }) {
  const t = useModuleTranslation(ASSISTANT_KEY)
  const formatting = useRecordFormatting()
  const copy = () => {
    void navigator.clipboard
      .writeText(code.command)
      .then(() => notifySuccess(t('account.copied')))
      .catch((error: unknown) => notifyError(error))
  }
  return (
    <div className="grid gap-3 rounded-md border bg-muted/40 p-3">
      <div className="grid gap-1">
        <p className="text-sm">{t('account.openLinkHelp')}</p>
        <div>
          <Button asChild size="sm">
            <a href={code.start_link} target="_blank" rel="noreferrer">
              <ExternalLink aria-hidden="true" />
              {t('account.openLink')}
            </a>
          </Button>
        </div>
      </div>
      <div className="grid gap-1">
        <p className="text-sm">{t('account.orSend')}</p>
        <div className="flex flex-wrap items-center gap-2">
          <code className="rounded border bg-background px-2 py-1 font-mono text-base tracking-wider">{code.command}</code>
          <Button size="sm" variant="outline" onClick={copy}>
            <Copy aria-hidden="true" />
            {t('account.copy')}
          </Button>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
        <span>{t('account.expires', { time: formatDateTime(code.expires_at, formatting) })}</span>
        <Button size="sm" variant="ghost" onClick={onRenew} disabled={renewing}>
          {t('account.renew')}
        </Button>
      </div>
    </div>
  )
}

export function AccountPage() {
  const t = useModuleTranslation(ASSISTANT_KEY)
  const formatting = useRecordFormatting()
  const queryClient = useQueryClient()
  const [code, setCode] = useState<LinkCode | null>(null)
  const [unlinking, setUnlinking] = useState(false)
  const me = useMyAssistant(code !== null)
  const link = me.data?.link
  const linkedId = code ? link?.id : undefined
  useEffect(() => {
    if (!linkedId) return
    notifySuccess(t('account.linkedNow'))
  }, [linkedId, t])
  const createCode = useMutation({
    mutationFn: assistantApi.createCode,
    onSuccess: setCode,
    onError: (error) => notifyError(error),
  })
  const unlink = useMutation({
    mutationFn: (linkId: string) => assistantApi.unlink(linkId),
    onSuccess: () => {
      setUnlinking(false)
      setCode(null)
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
      ) : !me.data.bot_username ? (
        <EmptyState icon={Bot} title={t('account.emptyTitle')} description={t('account.emptyDescription')} />
      ) : (
        <section className="grid gap-3 rounded-lg border bg-card p-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="grid gap-0.5">
              <span className="font-medium">{t('account.bot', { username: me.data.bot_username })}</span>
              <span className="text-sm text-muted-foreground">
                {link
                  ? t('account.linked', {
                      name: link.chat_name ?? t('account.thisAccount'),
                      date: formatDateTime(link.created_at, formatting),
                    })
                  : t('account.notLinked')}
              </span>
            </div>
            {link ? (
              <Button size="sm" variant="outline" onClick={() => setUnlinking(true)}>
                <Link2Off aria-hidden="true" />
                {t('account.unlink')}
              </Button>
            ) : (
              !code && (
                <Button size="sm" onClick={() => createCode.mutate()} disabled={createCode.isPending}>
                  {t('account.link')}
                </Button>
              )
            )}
          </div>
          {!link && code && <CodePanel code={code} onRenew={() => createCode.mutate()} renewing={createCode.isPending} />}
        </section>
      )}
      <ConfirmDialog
        open={unlinking}
        onOpenChange={setUnlinking}
        title={t('account.unlinkTitle')}
        description={t('account.unlinkDescription')}
        confirmLabel={t('account.unlink')}
        pending={unlink.isPending}
        onConfirm={() => {
          if (link) unlink.mutate(link.id)
        }}
      />
    </Page>
  )
}
