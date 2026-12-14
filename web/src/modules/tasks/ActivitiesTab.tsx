import { ChevronDown, ChevronRight, History, Plus, SquareCheck } from 'lucide-react'
import { useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSession } from '@/app/session/session-context'
import { useIsModuleActive } from '@/kernel/modules/registry'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { SkeletonLine } from '@/components/ui/skeleton'
import { ActivityRowSkeleton } from './components/ActivityRowSkeleton'
import { toast } from '@/components/ui/toast-store'
import { cn } from '@/lib/utils'
import {useRecordActivities, useToggleActivity, type Activity, type RecordTarget} from '@/sdk'
import { ActivityFormDialog, type ActivityFormMode } from './components/ActivityFormDialog'
import { ActivityRow } from './components/ActivityRow'
import { activityErrorKey } from './lib/errors'
import { PageAction } from '@/components/ui/page-action'

export interface ActivitiesTabProps {
  recordType: string
  recordId: string
  readOnly?: boolean
  summary?: boolean
  className?: string
}

export function ActivitiesTab({ recordType, recordId, readOnly = false, summary = false, className }: ActivitiesTabProps) {
  const { t } = useTranslation('tasks')
  const { hasPermission } = useSession()
  const titleId = useId()
  const target = useMemo<RecordTarget>(() => ({ recordType, recordId }), [recordType, recordId])
  const active = useIsModuleActive('tasks')
  const canRead = active && hasPermission('tasks.read')
  const tasks = useRecordActivities(target, { enabled: canRead })
  const toggle = useToggleActivity(target)
  const [dialog, setDialog] = useState<ActivityFormMode | null>(null)
  const [showDone, setShowDone] = useState(false)
  const canCreate = canRead && !readOnly && hasPermission('tasks.create')
  const canUpdate = canRead && !readOnly && hasPermission('tasks.update')

  const items = useMemo(() => tasks.data?.data ?? [], [tasks.data])
  const open = items.filter((activity) => activity.status === 'open')
  const closed = items.filter((activity) => activity.status !== 'open')

  const onToggle = (activity: Activity, done: boolean) => {
    toggle.mutate(
      { id: activity.id, done },
      {
        onSuccess: () =>
          toast({
            title: t(done ? 'tab.completedToast' : 'tab.reopenedToast', { title: activity.title }),
            variant: 'success',
          }),
        onError: (error) => toast({ title: t(activityErrorKey(error)), variant: 'destructive' }),
      },
    )
  }
  const pendingId = toggle.isPending ? toggle.variables?.id : undefined

  if (!canRead) return null

  return (
    <section aria-labelledby={titleId} className={cn('flex flex-col gap-4', className)}>
      <header className="flex flex-wrap items-center justify-between gap-2 max-md:flex-nowrap">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2">
          <SquareCheck className="size-4 text-muted-foreground" aria-hidden="true" />
          <h2 id={titleId} className="text-base font-semibold">
            {t('tab.title')}
          </h2>
          {tasks.isSuccess ? (
            <span className="text-sm text-muted-foreground">{t('tab.openCount', { count: open.length })}</span>
          ) : tasks.isPending ? (
            <SkeletonLine line="h-5" className="h-3 w-20" />
          ) : null}
        </div>
        {canCreate && (
          <div className="flex shrink-0 gap-2">
            <PageAction variant="outline" icon={<History aria-hidden="true" />} label={t('tab.log')} onClick={() => setDialog('log')} />
            <PageAction icon={<Plus aria-hidden="true" />} label={t('tab.newTask')} onClick={() => setDialog('task')} />
          </div>
        )}
      </header>

      {tasks.isPending ? (
        <ul className="grid gap-2" aria-busy="true">
          <ActivityRowSkeleton />
          <ActivityRowSkeleton />
        </ul>
      ) : tasks.isError ? (
        <ErrorState onRetry={() => void tasks.refetch()} />
      ) : items.length === 0 ? (
        <EmptyState icon={SquareCheck} title={t('tab.emptyTitle')} description={t('tab.emptyDescription')} />
      ) : (
        <div className="grid gap-4">
          {open.length > 0 ? (
            <ul className="grid gap-2" aria-label={t('tab.openList')}>
              {(summary ? [...open].sort((a, b) => (a.due_at ?? '9999').localeCompare(b.due_at ?? '9999')).slice(0, 3) : open).map((activity) => (
                <ActivityRow
                  key={activity.id}
                  activity={activity}
                  onToggle={canUpdate ? onToggle : undefined}
                  pending={pendingId === activity.id}
                  hideCompanyId={recordId}
                />
              ))}
            </ul>
          ) : (
            <p className="text-sm text-muted-foreground">{t('tab.noOpen')}</p>
          )}
          {!summary && closed.length > 0 && (
            <div className="grid gap-2">
              <Button
                variant="ghost"
                size="sm"
                className="w-fit"
                aria-expanded={showDone}
                onClick={() => setShowDone((current) => !current)}
              >
                {showDone ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}
                {t('tab.doneToggle', { count: closed.length })}
              </Button>
              {showDone && (
                <ul className="grid gap-2" aria-label={t('tab.doneList')}>
                  {closed.map((activity) => (
                    <ActivityRow
                      key={activity.id}
                      activity={activity}
                      onToggle={canUpdate ? onToggle : undefined}
                      pending={pendingId === activity.id}
                      hideCompanyId={recordId}
                    />
                  ))}
                </ul>
              )}
            </div>
          )}
        </div>
      )}

      <ActivityFormDialog
        open={dialog !== null}
        mode={dialog ?? 'task'}
        target={target}
        onOpenChange={(value) => !value && setDialog(null)}
      />
    </section>
  )
}
