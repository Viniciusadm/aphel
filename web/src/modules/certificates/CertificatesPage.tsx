import { KeyRound } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import { CERTIFICATES_KEY, useCertificates } from './api'
import { STATUS_VARIANT, formatDocument } from './CertificateSection'

export function CertificatesPage() {
  const t = useModuleTranslation(CERTIFICATES_KEY)
  const formatting = useRecordFormatting()
  const certificates = useCertificates()
  return (
    <Page>
      <PageHeader title={t('page.title')} description={t('page.description')} />
      {certificates.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : certificates.isError ? (
        <ErrorState onRetry={() => void certificates.refetch()} />
      ) : certificates.data.length === 0 ? (
        <EmptyState icon={KeyRound} title={t('page.emptyTitle')} description={t('page.emptyDescription')} />
      ) : (
        <Table>
          <caption className="sr-only">{t('page.title')}</caption>
          <TableHeader>
            <TableRow>
              <TableHead scope="col">{t('page.record')}</TableHead>
              <TableHead scope="col">{t('fields.holder')}</TableHead>
              <TableHead scope="col">{t('fields.issuer')}</TableHead>
              <TableHead scope="col">{t('page.expires')}</TableHead>
              <TableHead scope="col">{t('page.status')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {certificates.data.map((certificate) => (
              <TableRow key={certificate.id}>
                <TableCell>{certificate.record_name || certificate.holder_name}</TableCell>
                <TableCell>
                  {certificate.holder_name}
                  <span className="block text-xs text-muted-foreground">{formatDocument(certificate.holder_document)}</span>
                </TableCell>
                <TableCell>{certificate.issuer}</TableCell>
                <TableCell>{formatDateTime(certificate.not_after, formatting)}</TableCell>
                <TableCell>
                  <Badge variant={STATUS_VARIANT[certificate.status]}>{t(`status.${certificate.status}`)}</Badge>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Page>
  )
}
