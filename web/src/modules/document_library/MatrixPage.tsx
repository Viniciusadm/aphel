import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton } from '@/components/ui/skeleton'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { useRecordTypeName } from '@/sdk'
import { DOCUMENT_LIBRARY_KEY, documentFileUrl, useDocumentTypes, useMatrix } from './api'

const TONES = { missing: 'neutral', expired: 'destructive', due_5: 'destructive', due_15: 'warning', expiring: 'warning', valid: 'success' } as const

export function MatrixPage() {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const typeName = useRecordTypeName()
  const types = useDocumentTypes()
  const expected = (types.data ?? []).filter((kind) => kind.is_active && kind.is_expected)
  const recordTypes = [...new Set(expected.flatMap((kind) => kind.record_types))]
  const [chosen, setChosen] = useState('')
  const [search, setSearch] = useState('')
  const [situation, setSituation] = useState('')
  const [page, setPage] = useState(1)
  const recordType = chosen || recordTypes[0] || ''
  const matrix = useMatrix(recordType, search, situation, page)
  const columns = expected.filter((kind) => kind.record_types.includes(recordType))
  const meta = matrix.data?.meta
  const pages = meta ? Math.max(1, Math.ceil(meta.total / meta.per_page)) : 1

  return (
    <Page>
      <PageHeader title={t('matrix.title')} description={t('matrix.description')} />
      {types.isPending ? (
        <Skeleton className="h-40" />
      ) : expected.length === 0 ? (
        <EmptyState title={t('matrix.empty')} />
      ) : (
        <>
          <div className="flex flex-wrap gap-3">
            {recordTypes.length > 1 && (
              <Field label={t('matrix.kind')}>
                <NativeSelect value={recordType} onChange={(event) => { setChosen(event.target.value); setPage(1) }}>
                  {recordTypes.map((key) => (
                    <option key={key} value={key}>{typeName(key)}</option>
                  ))}
                </NativeSelect>
              </Field>
            )}
            <Field label={t('matrix.search')}>
              <Input type="search" value={search} onChange={(event) => { setSearch(event.target.value); setPage(1) }} />
            </Field>
            <Field label={t('matrix.filter')}>
              <NativeSelect value={situation} onChange={(event) => { setSituation(event.target.value); setPage(1) }}>
                <option value="">{t('matrix.all')}</option>
                {(['missing', 'expired', 'expiring'] as const).map((value) => (
                  <option key={value} value={value}>{t(`matrix.situation.${value}`)}</option>
                ))}
              </NativeSelect>
            </Field>
          </div>
          {matrix.isError ? (
            <ErrorState onRetry={() => void matrix.refetch()} />
          ) : !matrix.data ? (
            <Skeleton className="h-40" />
          ) : matrix.data.data.length === 0 ? (
            <EmptyState title={t('matrix.noRows')} />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b text-left">
                    <th className="p-2">{t('matrix.record')}</th>
                    {columns.map((kind) => (
                      <th key={kind.id} className="p-2">{kind.name}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {matrix.data.data.map((row) => (
                    <tr key={row.record_id} className="border-b">
                      <th scope="row" className="p-2 text-left font-medium">{row.title}</th>
                      {columns.map((kind) => {
                        const cell = row.cells.find((item) => item.document_type_id === kind.id)
                        if (!cell) return <td key={kind.id} />
                        const badge = (
                          <Badge tone={TONES[cell.situation as keyof typeof TONES] ?? 'neutral'}>
                            {t(`matrix.situation.${cell.situation}`, { defaultValue: cell.situation })}
                          </Badge>
                        )
                        return (
                          <td key={kind.id} className="p-2">
                            {cell.document_id ? <a href={documentFileUrl(cell.document_id)} target="_blank" rel="noreferrer">{badge}</a> : badge}
                          </td>
                        )
                      })}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {pages > 1 && (
            <div className="flex items-center gap-3">
              <Button variant="outline" disabled={page <= 1} onClick={() => setPage(page - 1)}>{t('matrix.previous')}</Button>
              <span className="text-sm text-muted-foreground">{t('matrix.page', { page, pages })}</span>
              <Button variant="outline" disabled={page >= pages} onClick={() => setPage(page + 1)}>{t('matrix.next')}</Button>
            </div>
          )}
        </>
      )}
    </Page>
  )
}
