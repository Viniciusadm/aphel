import { Download } from 'lucide-react'
import { Link, useSearchParams } from 'react-router'
import { RecordFieldInput } from '@/components/fields/RecordFieldInput'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Pagination } from '@/components/ui/pagination'
import { PaginationSummary } from '@/components/ui/pagination-summary'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ListSkeleton } from '@/sdk/settings'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, getRecordResource, useOrganizationUsers, useRecordFormatting } from '@/sdk'
import { DOCUMENT_LIBRARY_KEY, documentFileUrl, useDownloads } from './api'

const CUSTOMERS = 'customers'

export function DownloadsPage() {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const formatting = useRecordFormatting()
  const users = useOrganizationUsers()
  const [params, setParams] = useSearchParams()
  const recordId = params.get('company')
  const who = params.get('who') ?? ''
  const from = params.get('from') ?? ''
  const to = params.get('to') ?? ''
  const page = Math.max(1, Number(params.get('page')) || 1)
  const setParam = (name: string) => (value: string | null) =>
    setParams(
      (current) => {
        const next = new URLSearchParams(current)
        if (value) next.set(name, value)
        else next.delete(name)
        if (name !== 'page') next.delete('page')
        return next
      },
      { replace: true },
    )
  const setRecordId = setParam('company')
  const setWho = setParam('who')
  const setFrom = setParam('from')
  const setTo = setParam('to')
  const setPage = (value: number) => setParam('page')(value > 1 ? String(value) : null)
  const downloads = useDownloads({ recordId, who: who === CUSTOMERS ? '' : who, customersOnly: who === CUSTOMERS, from, to, page })
  const meta = downloads.data?.meta
  const filtered = Boolean(recordId || who || from || to)
  const userName = (id: string) => users.data?.find((user) => user.id === id)?.display_name ?? t('downloads.unknownUser')
  const change = <T,>(set: (value: T) => void) => (value: T) => set(value)

  return (
    <Page>
      <PageHeader title={t('downloads.title')} description={t('downloads.description')} />
      <div className="grid gap-3 rounded-lg border p-4 sm:grid-cols-2 lg:grid-cols-4">
        <Field label={t('downloads.company')}>
          {(control) => <RecordFieldInput id={control.id} targetRecordType="organizations.organization" value={recordId} onChange={change(setRecordId)} />}
        </Field>
        <Field label={t('downloads.who')}>
          {(control) => (
            <NativeSelect {...control} value={who} onValueChange={change(setWho)}>
              <option value="">{t('downloads.everyone')}</option>
              <option value={CUSTOMERS}>{t('downloads.customers')}</option>
              {(users.data ?? []).map((user) => (
                <option key={user.id} value={user.id}>{user.display_name}</option>
              ))}
            </NativeSelect>
          )}
        </Field>
        <Field label={t('downloads.from')}>
          {(control) => <Input {...control} type="date" value={from} onChange={(event) => change(setFrom)(event.target.value)} />}
        </Field>
        <Field label={t('downloads.to')}>
          {(control) => <Input {...control} type="date" value={to} onChange={(event) => change(setTo)(event.target.value)} />}
        </Field>
      </div>
      {downloads.isError ? (
        <ErrorState onRetry={() => void downloads.refetch()} />
      ) : !downloads.data || !meta ? (
        <ListSkeleton />
      ) : downloads.data.data.length === 0 ? (
        <EmptyState icon={Download} title={filtered ? t('downloads.empty') : t('downloads.none')} />
      ) : (
        <>
        <PaginationSummary page={page} perPage={meta.per_page} total={meta.total} />
        <Table>
          <caption className="sr-only">{t('downloads.title')}</caption>
          <TableHeader>
            <TableRow>
              <TableHead scope="col">{t('downloads.when')}</TableHead>
              <TableHead scope="col">{t('downloads.file')}</TableHead>
              <TableHead scope="col">{t('downloads.company')}</TableHead>
              <TableHead scope="col">{t('downloads.who')}</TableHead>
              <TableHead scope="col">{t('downloads.ip')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {downloads.data.data.map((item) => {
              const href = getRecordResource(item.record_type)?.detailPath?.(item.record_id)
              const title = item.record_title ?? ''
              return (
                <TableRow key={item.id}>
                  <TableCell className="whitespace-nowrap text-muted-foreground">{formatDateTime(item.downloaded_at, formatting)}</TableCell>
                  <TableCell>
                    <a className="font-medium underline-offset-2 hover:underline" href={documentFileUrl(item.document_id)} target="_blank" rel="noreferrer">{item.file_name}</a>
                  </TableCell>
                  <TableCell>{href ? <Link className="underline-offset-2 hover:underline" to={href}>{title}</Link> : title}</TableCell>
                  <TableCell>{item.customer_name ? t('downloads.customer', { name: item.customer_name }) : item.user_id ? userName(item.user_id) : t('downloads.unknownUser')}</TableCell>
                  <TableCell className="font-mono text-xs text-muted-foreground">{item.ip}</TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
        <Pagination page={page} perPage={meta.per_page} total={meta.total} onPageChange={setPage} />
        </>
      )}
    </Page>
  )
}
