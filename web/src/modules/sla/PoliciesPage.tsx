import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus, Timer, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton } from '@/components/ui/skeleton'
import { notifyError, notifySuccess, PageShapeSkeleton } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { useStagedRecordTypes } from '@/sdk'
import { slaApi, slaKeys, useSlaPolicies, type SlaPolicy } from './api'
import { PolicyDialog } from './PolicyDialog'

function duration(minutes: number, t: ReturnType<typeof useModuleTranslation>): string {
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  if (hours === 0) return t('duration.minutes', { count: rest })
  if (rest === 0) return t('duration.hours', { count: hours })
  return t('duration.both', { hours, minutes: rest })
}

export function PoliciesPage() {
  const t = useModuleTranslation('sla')
  const policies = useSlaPolicies()
  const staged = useStagedRecordTypes()
  const queryClient = useQueryClient()
  const [editing, setEditing] = useState<{ policy: SlaPolicy | null } | null>(null)
  const [deleting, setDeleting] = useState<SlaPolicy | null>(null)
  const remove = useMutation({
    mutationFn: (policy: SlaPolicy) => slaApi.remove(policy.id),
    onSuccess: () => {
      notifySuccess(t('policies.deleted'))
      setDeleting(null)
      void queryClient.invalidateQueries({ queryKey: slaKeys.all })
    },
    onError: (error) => notifyError(error),
  })
  const typeLabel = (recordType: string) =>
    staged.data.find((type) => type.recordType === recordType)?.label ?? recordType
  const newButton = (
    <Button size="sm" onClick={() => setEditing({ policy: null })} disabled={staged.data.length === 0}>
      <Plus aria-hidden="true" />
      {t('policies.new')}
    </Button>
  )

  return (
    <div className="grid gap-4">
      <PageHeader title={t('policies.title')} description={t('policies.description')} actions={newButton} />
      {policies.isPending ? (
        <PageShapeSkeleton>
          <Skeleton aria-busy="true" className="h-32 w-full" />
        </PageShapeSkeleton>
      ) : policies.isError ? (
        <ErrorState onRetry={() => void policies.refetch()} />
      ) : policies.data.length === 0 ? (
        <EmptyState icon={Timer} title={t('policies.emptyTitle')} description={t('policies.emptyDescription')} action={newButton} />
      ) : (
        <ul className="grid gap-2">
          {policies.data.map((policy) => (
            <li key={policy.id} className="flex flex-wrap items-center gap-3 rounded-md border bg-card px-3 py-2">
              <button type="button" className="grid min-w-0 flex-1 gap-0.5 text-left" onClick={() => setEditing({ policy })}>
                <span className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-medium">{policy.name}</span>
                  <Badge variant="outline">{typeLabel(policy.record_type)}</Badge>
                  {!policy.is_active && <Badge variant="secondary">{t('policies.inactive')}</Badge>}
                </span>
                <span className="text-xs text-muted-foreground">
                  {policy.targets.map((target) => `${t(`metrics.${target.metric}`, { defaultValue: target.metric })}: ${duration(target.minutes, t)}`).join(' · ')}
                </span>
              </button>
              <Button size="icon" variant="ghost" aria-label={t('policies.delete')} onClick={() => setDeleting(policy)}>
                <Trash2 aria-hidden="true" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      {editing && <PolicyDialog policy={editing.policy} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={t('policies.deleteTitle', { name: deleting?.name ?? '' })}
        description={t('policies.deleteDescription')}
        confirmLabel={t('policies.delete')}
        cancelLabel={t('policies.cancel')}
        variant="destructive"
        pending={remove.isPending}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting)
        }}
      />
    </div>
  )
}
