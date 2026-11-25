import { FileText, History, Upload } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import type { RecordTabRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { usePermissionCheck } from '@/kernel/modules/registry'
import {
  DOCUMENT_LIBRARY_KEY,
  UPLOAD_PERMISSION,
  documentFileUrl,
  useRecordDocuments,
  type DocumentType,
  type LibraryDocument,
} from './api'
import { groupTypes, useDocumentFacts } from './format'
import { StatusBadge } from './shared'
import { UploadDialog } from './UploadDialog'

function sortCurrent(documents: LibraryDocument[]): LibraryDocument[] {
  return [...documents].sort(
    (left, right) =>
      (right.period ?? '').localeCompare(left.period ?? '') ||
      (right.identifier ?? '').localeCompare(left.identifier ?? '', undefined, { numeric: true }) ||
      right.created_at.localeCompare(left.created_at),
  )
}

function DocumentLine({ document }: { document: LibraryDocument }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const facts = useDocumentFacts()
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-2">
      <a
        className="truncate text-sm font-medium text-primary underline-offset-2 hover:underline"
        href={documentFileUrl(document.id)}
        target="_blank"
        rel="noreferrer"
        title={t('tab.open', { name: document.name })}
      >
        {document.name}
      </a>
      <StatusBadge status={document.status} />
      <span className="text-xs text-muted-foreground">{facts(document)}</span>
    </li>
  )
}

function TypeRow({ kind, documents }: { kind: DocumentType; documents: LibraryDocument[] }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const [showHistory, setShowHistory] = useState(false)
  const current = sortCurrent(documents.filter((document) => document.status !== 'replaced'))
  const history = documents.filter((document) => document.status === 'replaced')
  return (
    <li className="grid gap-1.5 rounded-md border px-3 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-medium">{kind.name}</span>
        {history.length > 0 && (
          <Button type="button" variant="ghost" size="sm" aria-expanded={showHistory} onClick={() => setShowHistory((value) => !value)}>
            <History aria-hidden="true" />
            {t('tab.history', { count: history.length })}
          </Button>
        )}
      </div>
      {current.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('tab.missing')}</p>
      ) : (
        <ul className="grid gap-1">
          {current.map((document) => (
            <DocumentLine key={document.id} document={document} />
          ))}
        </ul>
      )}
      {showHistory && (
        <ul className="grid gap-1 border-t pt-1.5 opacity-80">
          {history.map((document) => (
            <DocumentLine key={document.id} document={document} />
          ))}
        </ul>
      )}
    </li>
  )
}

export function DocumentsTab({ recordType, recordId, readOnly }: RecordTabRenderProps) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const can = usePermissionCheck()
  const library = useRecordDocuments(recordType, recordId)
  const [uploading, setUploading] = useState(false)

  if (library.isPending) {
    return (
      <div className="grid gap-2" aria-busy="true">
        <Skeleton className="h-16 w-full" />
        <Skeleton className="h-16 w-full" />
      </div>
    )
  }
  if (library.isError) return <ErrorState onRetry={() => void library.refetch()} />

  const { types, documents } = library.data
  const known = new Set(types.map((kind) => kind.id))
  const others = documents.filter((document) => !known.has(document.document_type_id))
  const canUpload = !readOnly && can(UPLOAD_PERMISSION)

  return (
    <section className="grid gap-4" aria-label={t('tab.label')}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">{t('tab.summary', { kept: documents.filter((document) => document.status === 'valid').length, expired: documents.filter((document) => document.status === 'expired').length })}</p>
        {canUpload && (
          <Button size="sm" onClick={() => setUploading(true)}>
            <Upload aria-hidden="true" />
            {t('tab.upload')}
          </Button>
        )}
      </div>
      {types.length === 0 && documents.length === 0 ? (
        <EmptyState icon={FileText} title={t('tab.emptyTitle')} description={t('tab.emptyDescription')} />
      ) : (
        groupTypes(types).map(([group, kinds]) => (
          <div key={group} className="grid gap-2">
            <h3 className="text-sm font-semibold">{group}</h3>
            <ul className="grid gap-2">
              {kinds.map((kind) => (
                <TypeRow key={kind.id} kind={kind} documents={documents.filter((document) => document.document_type_id === kind.id)} />
              ))}
            </ul>
          </div>
        ))
      )}
      {others.length > 0 && (
        <div className="grid gap-2">
          <h3 className="text-sm font-semibold">{t('tab.others')}</h3>
          <ul className="grid gap-1 rounded-md border px-3 py-2">
            {others.map((document) => (
              <DocumentLine key={document.id} document={document} />
            ))}
          </ul>
        </div>
      )}
      {uploading && <UploadDialog recordType={recordType} recordId={recordId} types={types} onClose={() => setUploading(false)} />}
    </section>
  )
}
