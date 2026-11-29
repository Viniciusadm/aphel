import { ArrowDown, ArrowUp, KeyRound } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { Badge, type BadgeProps } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { SearchInput } from '@/components/ui/search-input'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDate, getRecordResource, useRecordFormatting } from '@/sdk'
import { CERTIFICATES_KEY, useCertificates, useWithoutCertificate, type Certificate } from './api'
import { formatDocument } from './CertificateSection'

const COMPANY = 'organizations.organization'
const DAY = 86_400_000
const BANDS = ['expired', 'under30', 'upTo60', 'over60'] as const
type Band = (typeof BANDS)[number]
type View = Band | 'all' | 'missing'
type SortKey = 'name' | 'document' | 'responsible' | 'expires'

const BAND_VARIANT: Record<Band, BadgeProps['variant']> = {
  expired: 'destructive',
  under30: 'destructive',
  upTo60: 'warning',
  over60: 'success',
}

function daysLeft(certificate: Certificate): number {
  return Math.floor((Date.parse(certificate.not_after) - Date.now()) / DAY)
}

function bandOf(days: number): Band {
  if (days < 0) return 'expired'
  if (days < 30) return 'under30'
  return days <= 60 ? 'upTo60' : 'over60'
}

const SORT_VALUE: Record<SortKey, (certificate: Certificate) => string> = {
  name: (certificate) => certificate.record_name || certificate.holder_name,
  document: (certificate) => certificate.holder_document ?? '',
  responsible: (certificate) => certificate.responsible_name ?? '',
  expires: (certificate) => certificate.not_after,
}

function RecordName({ recordType, recordId, name }: { recordType: string; recordId: string; name: string }) {
  const href = getRecordResource(recordType)?.detailPath?.(recordId)
  return href ? <Link className="underline-offset-2 hover:underline" to={href}>{name}</Link> : <>{name}</>
}

function matches(term: string, ...values: (string | null | undefined)[]): boolean {
  const digits = term.replace(/\D/g, '')
  return values.some((value) => {
    const text = value?.toLowerCase() ?? ''
    return text.includes(term) || (digits.length > 2 && text.replace(/\D/g, '').includes(digits))
  })
}

export function CertificatesPage() {
  const t = useModuleTranslation(CERTIFICATES_KEY)
  const formatting = useRecordFormatting()
  const certificates = useCertificates()
  const missing = useWithoutCertificate(COMPANY)
  const [view, setView] = useState<View>('all')
  const [search, setSearch] = useState('')
  const [sort, setSort] = useState<{ key: SortKey; descending: boolean }>({ key: 'expires', descending: false })
  const term = search.trim().toLowerCase()

  const all = certificates.data ?? []
  const count = (value: View) => {
    if (value === 'missing') return missing.data?.length ?? 0
    return value === 'all' ? all.length : all.filter((certificate) => bandOf(daysLeft(certificate)) === value).length
  }
  const rows = all
    .filter((certificate) => view === 'all' || bandOf(daysLeft(certificate)) === view)
    .filter((certificate) => !term || matches(term, certificate.record_name, certificate.holder_name, certificate.holder_document, certificate.responsible_name))
    .sort((left, right) => SORT_VALUE[sort.key](left).localeCompare(SORT_VALUE[sort.key](right)) * (sort.descending ? -1 : 1))
  const without = (missing.data ?? []).filter((record) => !term || matches(term, record.name, record.document))

  const header = (key: SortKey, label: string) => (
    <TableHead scope="col" aria-sort={sort.key === key ? (sort.descending ? 'descending' : 'ascending') : undefined}>
      <button type="button" className="inline-flex items-center gap-1 font-medium" onClick={() => setSort({ key, descending: sort.key === key && !sort.descending })}>
        {label}
        {sort.key === key && (sort.descending ? <ArrowDown className="size-3.5" aria-hidden="true" /> : <ArrowUp className="size-3.5" aria-hidden="true" />)}
      </button>
    </TableHead>
  )

  return (
    <Page>
      <PageHeader title={t('page.title')} description={t('page.description')} />
      <div className="flex flex-wrap gap-2">
        {(['all', ...BANDS, 'missing'] as const).map((value) => (
          <Button key={value} size="sm" variant={view === value ? 'default' : 'outline'} aria-pressed={view === value} onClick={() => setView(value)}>
            {t(`page.views.${value}`)} ({count(value)})
          </Button>
        ))}
      </div>
      <SearchInput value={search} onValueChange={setSearch} aria-label={t('page.search')} placeholder={t('page.search')} clearLabel={t('page.clearSearch')} wrapperClassName="max-w-sm" />
      {view === 'missing' ? (
        missing.isPending ? (
          <Skeleton className="h-32 w-full" />
        ) : missing.isError ? (
          <ErrorState onRetry={() => void missing.refetch()} />
        ) : without.length === 0 ? (
          <EmptyState icon={KeyRound} title={t('page.noneMissing')} />
        ) : (
          <Table>
            <caption className="sr-only">{t('page.views.missing')}</caption>
            <TableHeader>
              <TableRow>
                <TableHead scope="col">{t('page.record')}</TableHead>
                <TableHead scope="col">{t('page.document')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {without.map((record) => (
                <TableRow key={record.record_id}>
                  <TableCell><RecordName recordType={COMPANY} recordId={record.record_id} name={record.name} /></TableCell>
                  <TableCell>{formatDocument(record.document)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )
      ) : certificates.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : certificates.isError ? (
        <ErrorState onRetry={() => void certificates.refetch()} />
      ) : rows.length === 0 ? (
        <EmptyState icon={KeyRound} title={t(all.length === 0 ? 'page.emptyTitle' : 'page.noneInView')} description={all.length === 0 ? t('page.emptyDescription') : undefined} />
      ) : (
        <Table>
          <caption className="sr-only">{t('page.title')}</caption>
          <TableHeader>
            <TableRow>
              {header('name', t('page.record'))}
              {header('document', t('page.document'))}
              {header('responsible', t('fields.responsible'))}
              {header('expires', t('page.expires'))}
              <TableHead scope="col">{t('page.daysLeft')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((certificate) => {
              const days = daysLeft(certificate)
              return (
                <TableRow key={certificate.id}>
                  <TableCell>
                    <RecordName recordType={certificate.record_type} recordId={certificate.record_id} name={certificate.record_name || certificate.holder_name} />
                  </TableCell>
                  <TableCell>{formatDocument(certificate.holder_document)}</TableCell>
                  <TableCell>{certificate.responsible_name}</TableCell>
                  <TableCell>{formatDate(certificate.not_after, formatting)}</TableCell>
                  <TableCell>
                    <Badge variant={BAND_VARIANT[bandOf(days)]}>{days < 0 ? t('status.expired') : t('page.days', { count: days })}</Badge>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      )}
    </Page>
  )
}
