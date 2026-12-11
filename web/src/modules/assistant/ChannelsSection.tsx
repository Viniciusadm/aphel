import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleField } from '@/components/ui/toggle-field'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { ASSISTANT_KEY, assistantApi, assistantKeys, useAssistantSettings } from './api'

export function ChannelsSection() {
  const t = useModuleTranslation(ASSISTANT_KEY)
  const queryClient = useQueryClient()
  const settings = useAssistantSettings()
  const [draft, setDraft] = useState<string[] | null>(null)
  const save = useMutation({
    mutationFn: (ids: string[]) => assistantApi.saveSettings(ids),
    onSuccess: (data) => {
      queryClient.setQueryData(assistantKeys.settings(), data)
      setDraft(null)
      void queryClient.invalidateQueries({ queryKey: assistantKeys.me() })
      notifySuccess(t('channels.saved'))
    },
    onError: (error) => notifyError(error),
  })
  const saved = settings.data?.channels.filter((channel) => channel.enabled).map((channel) => channel.id) ?? []
  const selected = draft ?? saved
  const changed = selected.length !== saved.length || selected.some((id) => !saved.includes(id))
  return (
    <section className="grid gap-3" aria-label={t('channels.title')}>
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold">{t('channels.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('channels.description')}</p>
      </div>
      {settings.isPending ? (
        <Skeleton className="h-20 w-full" />
      ) : settings.isError ? (
        <ErrorState onRetry={() => void settings.refetch()} />
      ) : settings.data.channels.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('channels.empty')}</p>
      ) : (
        <form
          className="grid gap-3 rounded-lg border bg-card p-4"
          onSubmit={(event) => {
            event.preventDefault()
            save.mutate(selected)
          }}
        >
          {settings.data.channels.map((channel) => (
            <ToggleField
              key={channel.id}
              type="switch"
              label={channel.name}
              description={channel.is_active ? undefined : t('channels.inactive')}
              checked={selected.includes(channel.id)}
              onCheckedChange={(checked) =>
                setDraft(() => {
                  const ids = selected.filter((id) => id !== channel.id)
                  return checked ? [...ids, channel.id] : ids
                })
              }
            />
          ))}
          <p className="text-sm text-muted-foreground">{t('channels.help')}</p>
          <div>
            <Button type="submit" size="sm" disabled={!changed || save.isPending}>
              {t('channels.save')}
            </Button>
          </div>
        </form>
      )}
    </section>
  )
}
