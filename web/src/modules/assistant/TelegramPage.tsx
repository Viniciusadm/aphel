import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Unplug } from 'lucide-react'
import { useState } from 'react'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { PasswordInput } from '@/components/ui/password-input'
import { Skeleton } from '@/components/ui/skeleton'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import { ASSISTANT_KEY, assistantApi, assistantKeys, useAssistantSettings } from './api'

export function TelegramPage() {
  const t = useModuleTranslation(ASSISTANT_KEY)
  const formatting = useRecordFormatting()
  const queryClient = useQueryClient()
  const settings = useAssistantSettings()
  const [token, setToken] = useState('')
  const [replacing, setReplacing] = useState(false)
  const [disconnecting, setDisconnecting] = useState(false)
  const refresh = () => void queryClient.invalidateQueries({ queryKey: assistantKeys.all })
  const connect = useMutation({
    mutationFn: (value: string) => assistantApi.connectTelegram(value),
    onSuccess: (data) => {
      queryClient.setQueryData(assistantKeys.settings(), data)
      setToken('')
      setReplacing(false)
      refresh()
      notifySuccess(t('telegram.connected'))
    },
    onError: (error) => notifyError(error),
  })
  const disconnect = useMutation({
    mutationFn: assistantApi.disconnectTelegram,
    onSuccess: () => {
      setDisconnecting(false)
      refresh()
      notifySuccess(t('telegram.disconnected'))
    },
    onError: (error) => notifyError(error),
  })
  const bot = settings.data?.telegram
  return (
    <Page>
      <PageHeader title={t('telegram.title')} description={t('telegram.description')} />
      {settings.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : settings.isError ? (
        <ErrorState onRetry={() => void settings.refetch()} />
      ) : (
        <div className="grid max-w-2xl gap-4">
          {bot && (
            <section className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-card p-4">
              <div className="grid gap-0.5">
                <span className="font-medium">{bot.name ? `${bot.name} (@${bot.username})` : `@${bot.username}`}</span>
                <span className="text-sm text-muted-foreground">
                  {t('telegram.since', { date: formatDateTime(bot.connected_at, formatting) })}
                </span>
              </div>
              <div className="flex flex-wrap gap-2">
                {!replacing && (
                  <Button size="sm" variant="outline" onClick={() => setReplacing(true)}>
                    {t('telegram.replace')}
                  </Button>
                )}
                <Button size="sm" variant="outline" onClick={() => setDisconnecting(true)}>
                  <Unplug aria-hidden="true" />
                  {t('telegram.disconnect')}
                </Button>
              </div>
            </section>
          )}
          {(!bot || replacing) && (
            <form
              className="grid gap-3 rounded-lg border bg-card p-4"
              onSubmit={(event) => {
                event.preventDefault()
                if (token.trim()) connect.mutate(token.trim())
              }}
            >
              <ol className="grid list-decimal gap-1 pl-5 text-sm text-muted-foreground">
                <li>{t('telegram.step1')}</li>
                <li>{t('telegram.step2')}</li>
                <li>{t('telegram.step3')}</li>
              </ol>
              <Field id="assistant-telegram-token" label={t('telegram.token')} description={t('telegram.tokenHelp')} required>
                <PasswordInput
                  id="assistant-telegram-token"
                  autoComplete="off"
                  value={token}
                  onChange={(event) => setToken(event.target.value)}
                />
              </Field>
              <div className="flex flex-wrap gap-2">
                <Button type="submit" size="sm" disabled={!token.trim() || connect.isPending}>
                  {t('telegram.connect')}
                </Button>
                {replacing && (
                  <Button type="button" size="sm" variant="ghost" onClick={() => setReplacing(false)}>
                    {t('telegram.cancel')}
                  </Button>
                )}
              </div>
            </form>
          )}
          <p className="text-sm text-muted-foreground">{t('telegram.help')}</p>
        </div>
      )}
      <ConfirmDialog
        open={disconnecting}
        onOpenChange={setDisconnecting}
        title={t('telegram.disconnectTitle')}
        description={t('telegram.disconnectDescription')}
        confirmLabel={t('telegram.disconnect')}
        pending={disconnect.isPending}
        onConfirm={() => disconnect.mutate()}
      />
    </Page>
  )
}
