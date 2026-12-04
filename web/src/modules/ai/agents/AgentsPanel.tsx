import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Bot, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import { notifyError, notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { AI_AGENTS_KEY, agentsApi, agentsKeys, useAgents, type Agent } from './api'
import { AgentDialog } from './AgentDialog'

export function AgentsPanel() {
  const t = useModuleTranslation(AI_AGENTS_KEY)
  const agents = useAgents()
  const queryClient = useQueryClient()
  const [editing, setEditing] = useState<{ agent: Agent | null } | null>(null)
  const [deleting, setDeleting] = useState<Agent | null>(null)
  const remove = useMutation({
    mutationFn: (agent: Agent) => agentsApi.remove(agent.id),
    onSuccess: () => {
      notifySuccess(t('agents.deleted'))
      setDeleting(null)
      void queryClient.invalidateQueries({ queryKey: agentsKeys.all })
    },
    onError: (error) => notifyError(error),
  })
  const newButton = (
    <Button size="sm" onClick={() => setEditing({ agent: null })}>
      <Plus aria-hidden="true" />
      {t('agents.new')}
    </Button>
  )

  return (
    <section className="grid gap-3" aria-label={t('agents.title')}>
      <div className="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('agents.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('agents.description')}</p>
        </div>
        {newButton}
      </div>
      {agents.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : agents.isError ? (
        <ErrorState onRetry={() => void agents.refetch()} />
      ) : agents.data.length === 0 ? (
        <EmptyState icon={Bot} title={t('agents.emptyTitle')} description={t('agents.emptyDescription')} action={newButton} />
      ) : (
        <ul className="grid gap-2">
          {agents.data.map((agent) => (
            <li key={agent.id} className="flex flex-wrap items-center gap-3 rounded-md border bg-card px-3 py-2">
              <button type="button" className="grid min-w-0 flex-1 gap-0.5 text-left" onClick={() => setEditing({ agent })}>
                <span className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-medium">{agent.name}</span>
                  <Badge variant="outline">{agent.record_label}</Badge>
                  {!agent.enabled && <Badge variant="secondary">{t('agents.disabled')}</Badge>}
                </span>
                <span className="text-xs text-muted-foreground">
                  {t(`agents.tiers.${agent.tier}`, { defaultValue: agent.tier })} ·{' '}
                  {agent.tools.length > 0 ? t('agents.tools', { count: agent.tools.length }) : t('agents.noTools')}
                </span>
              </button>
              <Button size="icon" variant="ghost" aria-label={t('agents.delete')} onClick={() => setDeleting(agent)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      {editing && <AgentDialog agent={editing.agent} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={t('agents.deleteTitle', { name: deleting?.name ?? '' })}
        description={t('agents.deleteDescription')}
        confirmLabel={t('agents.delete')}
        cancelLabel={t('agents.cancel')}
        variant="destructive"
        pending={remove.isPending}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting)
        }}
      />
    </section>
  )
}
