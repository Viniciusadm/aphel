import { LayoutDashboard, MonitorPlay, Pencil, Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { ConfirmDialog, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { EmptyStateSkeleton, Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { readStorage, writeStorage } from '@/lib/storage'
import { MANAGE_BOARDS_PERMISSION, boardsApi, useBoards, useInvalidateBoards, type Board } from './api'
import { BoardEditorDialog } from './BoardEditorDialog'

export const BOARDS_PATH = '/boards'

const ROWS_KEY = 'aphel.boards.rows'

export function BoardsPage() {
  const { t } = useTranslation('dashboard')
  const { hasPermission } = useSession()
  const canManage = hasPermission(MANAGE_BOARDS_PERMISSION)
  const boards = useBoards()
  const loadedRows = boards.data?.length
  useEffect(() => {
    if (loadedRows !== undefined) writeStorage(ROWS_KEY, String(loadedRows))
  }, [loadedRows])
  const storedRows = Number(readStorage(ROWS_KEY) ?? 2)
  const skeletonRows = Math.min(Number.isFinite(storedRows) ? storedRows : 2, 20)
  const invalidate = useInvalidateBoards()
  const [editing, setEditing] = useState<Board | null | undefined>(undefined)
  const [deleting, setDeleting] = useState<Board | null>(null)

  return (
    <Page>
      <PageHeader
        title={t('boards.title')}
        description={t('boards.description')}
        actions={
          canManage && (
            <Button size="sm" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              {t('boards.new')}
            </Button>
          )
        }
      />
      {boards.isPending ? (
        skeletonRows === 0 ? (
          <EmptyStateSkeleton />
        ) : (
          <ul className="grid gap-2" aria-busy="true">
            {Array.from({ length: skeletonRows }, (_, index) => (
              <li key={index} className="flex items-center gap-3 rounded-md border px-3 py-2">
                <Skeleton className="size-5 shrink-0 rounded-sm" />
                <div className="grid min-w-0 flex-1 gap-0.5">
                  <SkeletonLine line="h-6" className="h-4 w-40" />
                  <SkeletonLine line="h-4" className="h-3 w-56" />
                </div>
                <Skeleton className="h-(--control-height-sm) w-20" />
                {canManage && (
                  <>
                    <Skeleton className="size-(--control-height-md)" />
                    <Skeleton className="size-(--control-height-md)" />
                  </>
                )}
              </li>
            ))}
          </ul>
        )
      ) : boards.isError ? (
        <ErrorState onRetry={() => void boards.refetch()} />
      ) : boards.data.length === 0 ? (
        <EmptyState icon={LayoutDashboard} title={t('boards.emptyTitle')} description={t('boards.emptyDescription')} />
      ) : (
        <ul className="grid gap-2" aria-label={t('boards.title')}>
          {boards.data.map((board) => (
            <li key={board.id} className="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2">
              <LayoutDashboard className="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
              <div className="grid min-w-0 flex-1 gap-0.5">
                <span className="truncate font-medium">{board.name}</span>
                <span className="truncate text-xs text-muted-foreground">
                  {t('boards.summary', {
                    pages: board.pages.length,
                    widgets: board.pages.reduce((total, page) => total + (page.widgets?.length ?? 0), 0),
                    devices: board.devices.length,
                  })}
                </span>
              </div>
              <Button size="sm" variant="outline" asChild>
                <Link to={`${BOARDS_PATH}/${encodeURIComponent(board.id)}`}>
                  <MonitorPlay aria-hidden="true" />
                  {t('boards.show')}
                </Link>
              </Button>
              {canManage && (
                <>
                  <Button size="icon" variant="ghost" aria-label={t('boards.edit', { name: board.name })} onClick={() => setEditing(board)}>
                    <Pencil />
                  </Button>
                  <Button size="icon" variant="ghost" aria-label={t('boards.delete', { name: board.name })} onClick={() => setDeleting(board)}>
                    <Trash2 />
                  </Button>
                </>
              )}
            </li>
          ))}
        </ul>
      )}
      <BoardEditorDialog
        board={editing ?? null}
        open={editing !== undefined}
        onOpenChange={(open) => !open && setEditing(undefined)}
        onSaved={(board) => {
          setEditing(undefined)
          void invalidate()
          notifySuccess(t('boards.saved', { name: board.name }))
        }}
      />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={t('boards.deleteTitle')}
        description={t('boards.deleteDescription', { name: deleting?.name ?? '' })}
        confirmLabel={t('boards.deleteConfirm')}
        variant="destructive"
        onConfirm={async () => {
          if (!deleting) return
          await boardsApi.remove(deleting.id)
          await invalidate()
          notifySuccess(t('boards.deleted'))
        }}
      />
    </Page>
  )
}
