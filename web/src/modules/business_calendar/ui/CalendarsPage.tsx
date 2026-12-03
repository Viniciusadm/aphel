import { CalendarClock, MoreHorizontal, Pencil, Plus, Star, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { ConfirmDialog, PageLoader, PageShapeSkeleton } from '@/components/feedback'
import { notifyError, notifySuccess } from '@/components/feedback/notify'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { RequirePermission, SETTINGS_MANAGE } from '@/sdk'
import { businessCalendarsApi, useBusinessCalendars, useInvalidateBusinessCalendars, type BusinessCalendar } from './api'
import { useWeekSummary } from './summary'
import { BUSINESS_CALENDARS_PATH } from './routes'

export function CalendarsPage() {
  return (
    <RequirePermission permission={SETTINGS_MANAGE}>
      <CalendarsList />
    </RequirePermission>
  )
}

function CalendarsList() {
  const { t } = useTranslation('business_calendar')
  const navigate = useNavigate()
  const calendars = useBusinessCalendars()
  const invalidate = useInvalidateBusinessCalendars()
  const summary = useWeekSummary()
  const [removing, setRemoving] = useState<BusinessCalendar | null>(null)
  const [busy, setBusy] = useState(false)
  const editPath = (id: string) => `${BUSINESS_CALENDARS_PATH}/${id}`

  const run = async (task: () => Promise<unknown>, message: string) => {
    setBusy(true)
    try {
      await task()
      await invalidate()
      notifySuccess(message)
    } catch (error) {
      notifyError(error)
    } finally {
      setBusy(false)
    }
  }

  const create = (
    <Button onClick={() => void navigate(editPath('new'))}>
      <Plus aria-hidden="true" />
      {t('list.new')}
    </Button>
  )

  return (
    <Page>
      <PageHeader title={t('list.title')} description={t('list.description')} actions={create} />
      {calendars.isPending ? (
        <PageShapeSkeleton>
          <PageLoader />
        </PageShapeSkeleton>
      ) : calendars.isError ? (
        <ErrorState onRetry={() => void calendars.refetch()} />
      ) : calendars.data.length === 0 ? (
        <EmptyState
          icon={CalendarClock}
          title={t('empty.title')}
          description={t('empty.description')}
          action={create}
        />
      ) : (
        <Table>
          <caption className="sr-only">{t('list.title')}</caption>
          <TableHeader>
            <TableRow>
              <TableHead scope="col">{t('list.columns.name')}</TableHead>
              <TableHead scope="col" className="hidden md:table-cell">{t('list.columns.hours')}</TableHead>
              <TableHead scope="col" className="hidden sm:table-cell">{t('list.columns.closures')}</TableHead>
              <TableHead scope="col" className="hidden sm:table-cell">{t('list.columns.teams')}</TableHead>
              <TableHead scope="col" className="text-right">
                <span className="sr-only">{t('list.columns.actions')}</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {calendars.data.map((calendar) => (
              <TableRow key={calendar.id}>
                <TableCell className="max-w-48 sm:max-w-72">
                  <div className="flex items-center gap-2">
                    <Link to={editPath(calendar.id)} className="truncate font-medium underline-offset-4 hover:underline">
                      {calendar.name}
                    </Link>
                    {calendar.is_default && <Badge variant="secondary">{t('list.default')}</Badge>}
                  </div>
                </TableCell>
                <TableCell className="hidden text-muted-foreground md:table-cell">
                  {summary(calendar.weekly_hours)}
                </TableCell>
                <TableCell className="hidden sm:table-cell">{calendar.closures.length}</TableCell>
                <TableCell className="hidden sm:table-cell">
                  {calendar.is_default && calendar.team_ids.length === 0 ? t('list.allTeams') : calendar.team_ids.length}
                </TableCell>
                <TableCell className="text-right">
                  <div className="flex items-center justify-end gap-1">
                    <Button asChild size="sm" variant="outline">
                      <Link to={editPath(calendar.id)} aria-label={t('list.edit', { name: calendar.name })}>
                        <Pencil aria-hidden="true" />
                        <span className="hidden sm:inline">{t('list.editShort')}</span>
                      </Link>
                    </Button>
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button size="icon" variant="ghost" aria-label={t('list.actions', { name: calendar.name })}>
                          <MoreHorizontal aria-hidden="true" />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuItem
                          disabled={busy || calendar.is_default}
                          onSelect={() =>
                            void run(
                              () => businessCalendarsApi.update(calendar.id, { is_default: true }, calendar.updated_at),
                              t('toasts.defaultChanged', { name: calendar.name }),
                            )
                          }
                        >
                          <Star aria-hidden="true" />
                          {t('list.makeDefault')}
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem
                          variant="destructive"
                          disabled={calendar.is_default}
                          onSelect={() => setRemoving(calendar)}
                        >
                          <Trash2 aria-hidden="true" />
                          {t('list.remove')}
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null)
        }}
        title={t('removeDialog.title')}
        description={t('removeDialog.description', { name: removing?.name ?? '' })}
        confirmLabel={t('removeDialog.confirm')}
        variant="destructive"
        pending={busy}
        onConfirm={async () => {
          const calendar = removing
          if (!calendar) return
          await run(() => businessCalendarsApi.remove(calendar.id), t('toasts.removed'))
          setRemoving(null)
        }}
      />
    </Page>
  )
}
