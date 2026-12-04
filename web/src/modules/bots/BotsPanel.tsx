import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot, MessagesSquare, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { notifyError, notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import { BOTS_KEY, MANAGE_PERMISSION, botsApi, botsKeys, useBotFlows, type BotFlow, type BotSession } from './api'
import { FlowDialog } from './FlowDialog'

const STATUS_VARIANT: Record<string, 'secondary' | 'success' | 'warning' | 'outline'> = {
  active: 'warning',
  resolved: 'success',
  handoff: 'secondary',
  expired: 'outline',
  released: 'outline',
}

function Flows() {
  const t = useModuleTranslation(BOTS_KEY)
  const flows = useBotFlows()
  const queryClient = useQueryClient()
  const [editing, setEditing] = useState<{ flow: BotFlow | null } | null>(null)
  const [deleting, setDeleting] = useState<BotFlow | null>(null)
  const remove = useMutation({
    mutationFn: (flow: BotFlow) => botsApi.remove(flow.id),
    onSuccess: () => {
      notifySuccess(t('flows.deleted'))
      setDeleting(null)
      void queryClient.invalidateQueries({ queryKey: botsKeys.all })
    },
    onError: (error) => notifyError(error),
  })
  const newButton = (
    <Button size="sm" onClick={() => setEditing({ flow: null })}>
      <Plus aria-hidden="true" />
      {t('flows.new')}
    </Button>
  )
  return (
    <div className="grid gap-3">
      <div className="flex justify-end">{newButton}</div>
      {flows.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : flows.isError ? (
        <ErrorState onRetry={() => void flows.refetch()} />
      ) : flows.data.length === 0 ? (
        <EmptyState icon={Bot} title={t('flows.emptyTitle')} description={t('flows.emptyDescription')} action={newButton} />
      ) : (
        <ul className="grid gap-2">
          {flows.data.map((flow) => (
            <li key={flow.id} className="flex flex-wrap items-center gap-3 rounded-md border bg-card px-3 py-2">
              <button type="button" className="grid min-w-0 flex-1 gap-0.5 text-left" onClick={() => setEditing({ flow })}>
                <span className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-medium">{flow.name}</span>
                  {!flow.enabled && <Badge variant="secondary">{t('flows.off')}</Badge>}
                </span>
                <span className="text-xs text-muted-foreground">
                  {flow.channel_ids.length === 0 ? t('flows.allChannels') : t('flows.channels', { count: flow.channel_ids.length })} ·{' '}
                  {t('flows.menus', { count: flow.definition.menus.length })}
                </span>
              </button>
              <Button size="icon" variant="ghost" aria-label={t('flows.delete')} onClick={() => setDeleting(flow)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      {editing && <FlowDialog flow={editing.flow} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={t('flows.deleteTitle', { name: deleting?.name ?? '' })}
        description={t('flows.deleteDescription')}
        confirmLabel={t('flows.delete')}
        cancelLabel={t('flows.cancel')}
        variant="destructive"
        pending={remove.isPending}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting)
        }}
      />
    </div>
  )
}

function SessionItem({ session }: { session: BotSession }) {
  const t = useModuleTranslation(BOTS_KEY)
  const formatting = useRecordFormatting()
  return (
    <li className="grid gap-2 rounded-md border bg-card px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-medium">{session.flow_name}</span>
        <Badge variant={STATUS_VARIANT[session.status] ?? 'secondary'}>{t(`sessions.status.${session.status}`, { defaultValue: session.status })}</Badge>
        <span className="text-xs text-muted-foreground">{formatDateTime(session.started_at, formatting)}</span>
        <Link className="ml-auto text-xs font-medium text-primary hover:underline" to={`/messaging?conversation=${encodeURIComponent(session.conversation_id)}`}>
          {t('sessions.openConversation')}
        </Link>
      </div>
      {session.outcome_note && <p className="text-xs text-muted-foreground">{t('sessions.note', { note: session.outcome_note })}</p>}
      <details className="text-sm">
        <summary className="cursor-pointer select-none text-muted-foreground">{t('sessions.stepsCount', { count: session.steps.length })}</summary>
        <ol className="mt-2 grid gap-2">
          {session.steps.map((step) => {
            const output = (step.output ?? {}) as { replies?: string[]; ticket?: { number?: number } | null }
            return (
              <li key={step.position} className="grid gap-1 border-l-2 pl-3">
                <span className="text-xs font-medium">{t(`sessions.steps.${step.kind}`, { defaultValue: step.kind })}</span>
                {step.input && (
                  <span className="text-xs">
                    <span className="text-muted-foreground">{t('sessions.customer')}: </span>
                    {step.input}
                  </span>
                )}
                {(output.replies ?? []).map((reply, index) => (
                  <span key={index} className="whitespace-pre-line text-xs">
                    <span className="text-muted-foreground">{t('sessions.bot')}: </span>
                    {reply}
                  </span>
                ))}
                {output.ticket?.number && <span className="text-xs">{t('sessions.ticket', { number: output.ticket.number })}</span>}
              </li>
            )
          })}
        </ol>
      </details>
    </li>
  )
}

function Sessions() {
  const t = useModuleTranslation(BOTS_KEY)
  const sessions = useQuery({ queryKey: botsKeys.sessions(), queryFn: botsApi.sessions, refetchInterval: 30_000 })
  if (sessions.isPending) return <Skeleton className="h-32 w-full" />
  if (sessions.isError) return <ErrorState onRetry={() => void sessions.refetch()} />
  if (sessions.data.length === 0) {
    return <EmptyState icon={MessagesSquare} title={t('sessions.emptyTitle')} description={t('sessions.emptyDescription')} />
  }
  return (
    <ul className="grid gap-2">
      {sessions.data.map((session) => (
        <SessionItem key={session.id} session={session} />
      ))}
    </ul>
  )
}

export function BotsPanel() {
  const t = useModuleTranslation(BOTS_KEY)
  const { hasPermission } = useSession()
  const canManage = hasPermission(MANAGE_PERMISSION)
  return (
    <section className="grid gap-3" aria-label={t('flows.title')}>
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold">{t('flows.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('flows.description')}</p>
      </div>
      <Tabs defaultValue={canManage ? 'flows' : 'sessions'}>
        <TabsList>
          {canManage && <TabsTrigger value="flows">{t('tabs.flows')}</TabsTrigger>}
          <TabsTrigger value="sessions">{t('tabs.sessions')}</TabsTrigger>
        </TabsList>
        {canManage && (
          <TabsContent value="flows">
            <Flows />
          </TabsContent>
        )}
        <TabsContent value="sessions">
          <Sessions />
        </TabsContent>
      </Tabs>
    </section>
  )
}
