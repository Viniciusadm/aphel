import { useQuery } from '@tanstack/react-query'
import { CheckCheck, ExternalLink, FileQuestion, Inbox, RefreshCw, Trash2 } from 'lucide-react'
import { useId, useState } from 'react'
import { fieldViolations, isApiError } from '@/api'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { RecordFieldInput } from '@/components/fields/RecordFieldInput'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { usePermissionCheck } from '@/kernel/modules/registry'
import { formatDateTime, useRecordFormatting, useRecordTypeName } from '@/sdk'
import {
  DOCUMENT_LIBRARY_KEY,
  MANAGE_PERMISSION,
  inboxFileUrl,
  libraryApi,
  libraryKeys,
  useDocumentTypes,
  useInbox,
  useInboxCount,
  useInvalidateLibrary,
  type DocumentMetadata,
  type DocumentType,
  type InboxItem,
} from './api'
import { MetadataFields } from './shared'
import { PageAction } from '@/components/ui/page-action'

export function InboxNavBadge({ collapsed = false }: { collapsed?: boolean }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const can = usePermissionCheck()
  const count = useInboxCount(can(MANAGE_PERMISSION))
  const value = count.data?.open ?? 0
  if (value <= 0) return null
  return (
    <Badge count size="sm" aria-label={t('inbox.badge', { count: value })} className={cn(collapsed ? 'absolute top-0.5 right-0.5' : 'ml-auto')}>
      {value > 99 ? '99+' : String(value)}
    </Badge>
  )
}

function detectedMetadata(item: InboxItem): DocumentMetadata {
  const detected = (item.detected ?? {}) as Record<string, string | number | null>
  const text = (key: string) => (typeof detected[key] === 'string' ? (detected[key] as string) : null)
  return { issued_on: text('issued_on'), expires_on: text('expires_on'), period: text('period'), identifier: text('identifier') }
}

function ResolveDialog({ item, types, onClose }: { item: InboxItem; types: DocumentType[]; onClose: () => void }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const typeName = useRecordTypeName()
  const formId = useId()
  const invalidate = useInvalidateLibrary()
  const [typeId, setTypeId] = useState(item.document_type_id ?? types[0]?.id ?? '')
  const kind = types.find((candidate) => candidate.id === typeId)
  const recordTypes = kind?.record_types ?? []
  const [recordType, setRecordType] = useState(item.owner?.record_type ?? recordTypes[0] ?? '')
  const [recordId, setRecordId] = useState<string | null>(item.owner?.record_id ?? null)
  const [metadata, setMetadata] = useState<DocumentMetadata>(() => detectedMetadata(item))
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [saving, setSaving] = useState(false)
  const ownerType = recordTypes.includes(recordType) ? recordType : (recordTypes[0] ?? '')

  const save = async () => {
    const missing: Record<string, string> = {}
    if (!typeId) missing.document_type_id = t('resolve.typeRequired')
    if (!recordId) missing.record_id = t('resolve.ownerRequired')
    setErrors(missing)
    if (Object.keys(missing).length > 0 || !recordId) return
    setSaving(true)
    try {
      const document = await libraryApi.resolve(item.id, { document_type_id: typeId, record_type: ownerType, record_id: recordId, metadata })
      await invalidate()
      notifySuccess(t('resolve.done', { name: document.name }))
      onClose()
    } catch (failure) {
      const violations = isApiError(failure) ? fieldViolations(failure.details) : []
      if (violations.length > 0) {
        const known: Record<string, string> = { metadata: t('upload.missingInfo'), document_type_id: t('upload.typeNotAllowed') }
        setErrors(Object.fromEntries(violations.map((violation) => [violation.field, known[violation.field] ?? violation.message])))
      } else notifyError(failure)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('resolve.title', { name: item.file_name })}</DialogTitle>
          <DialogDescription>{t('resolve.description')}</DialogDescription>
        </DialogHeader>
        <form
          id={formId}
          className="grid gap-4"
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            void save()
          }}
        >
          <Field label={t('resolve.type')} error={errors.document_type_id}>
            {(control) => (
              <NativeSelect {...control} value={typeId} onValueChange={(value) => { setTypeId(value); setRecordId(null) }}>
                {types.map((candidate) => (
                  <option key={candidate.id} value={candidate.id}>
                    {candidate.name}
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          {recordTypes.length > 1 && (
            <Field label={t('resolve.ownerKind')}>
              {(control) => (
                <NativeSelect {...control} value={ownerType} onValueChange={(value) => { setRecordType(value); setRecordId(null) }}>
                  {recordTypes.map((candidate) => (
                    <option key={candidate} value={candidate}>
                      {typeName(candidate)}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
          )}
          <Field label={ownerType ? typeName(ownerType) : t('resolve.owner')} error={errors.record_id}>
            {(control) => <RecordFieldInput id={control.id} targetRecordType={ownerType} value={recordId} onChange={setRecordId} invalid={Boolean(errors.record_id)} />}
          </Field>
          <MetadataFields value={metadata} onChange={setMetadata} errors={errors} />
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={saving}>
            {t('resolve.save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function ExtractedText({ itemId }: { itemId: string }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const [open, setOpen] = useState(false)
  const text = useQuery({ queryKey: [...libraryKeys.all, 'inbox-text', itemId], queryFn: () => libraryApi.inboxText(itemId), enabled: open })
  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary className="cursor-pointer text-sm text-muted-foreground">{t('editor.test.text')}</summary>
      {text.isError ? (
        <ErrorState onRetry={() => void text.refetch()} />
      ) : !text.data ? (
        open && <Skeleton className="mt-1 h-16 w-full" />
      ) : (
        <pre className="mt-1 max-h-60 overflow-auto rounded border bg-background p-2 text-xs whitespace-pre-wrap">{text.data.text ?? t('editor.test.noText')}</pre>
      )}
    </details>
  )
}

function InboxRow({ item, types, onResolve, onDiscard }: { item: InboxItem; types: DocumentType[]; onResolve: () => void; onDiscard: () => void }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const formatting = useRecordFormatting()
  const kind = types.find((candidate) => candidate.id === item.document_type_id)
  const facts = [
    kind && t('inbox.looksLike', { type: kind.name }),
    item.owner?.title && t('inbox.owner', { owner: item.owner.title }),
    item.found_identifier && !item.owner && t('inbox.identifier', { identifier: item.found_identifier }),
    item.source_detail && t('inbox.folder', { path: item.source_detail }),
    t(`inbox.source.${item.source}`, { defaultValue: item.source }),
    formatDateTime(item.created_at, formatting),
  ].filter(Boolean)
  return (
    <li className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2 rounded-md border px-3 py-2">
      <div className="flex min-w-0 flex-col gap-2 sm:flex-row sm:items-center">
        <div className="flex min-w-0 flex-1 items-start gap-2 sm:items-center">
          <FileQuestion className="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
          <div className="grid min-w-0 flex-1 gap-0.5">
            <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
              <a className="min-w-0 font-medium break-words text-primary underline-offset-2 hover:underline" href={inboxFileUrl(item.id)} target="_blank" rel="noreferrer">
                {item.file_name}
                <ExternalLink className="ml-1 inline size-3.5" aria-hidden="true" />
              </a>
              <Badge tone="warning">{t(`reasons.${item.reason}`, { defaultValue: item.reason })}</Badge>
            </span>
            <span className="text-xs [overflow-wrap:anywhere] text-muted-foreground">{facts.join(' · ')}</span>
          </div>
        </div>
        <div className="flex shrink-0 gap-2">
          <Button size="sm" onClick={onResolve}>
            <CheckCheck aria-hidden="true" />
            {t('inbox.resolve')}
          </Button>
          <Button size="icon" variant="ghost" aria-label={t('inbox.discard', { name: item.file_name })} onClick={onDiscard}>
            <Trash2 />
          </Button>
        </div>
      </div>
      <p className="text-sm text-muted-foreground">{t(`reasonHelp.${item.reason}`, { defaultValue: '' })}</p>
      <ExtractedText itemId={item.id} />
    </li>
  )
}

export function InboxPage() {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const inbox = useInbox()
  const types = useDocumentTypes()
  const invalidate = useInvalidateLibrary()
  const [resolving, setResolving] = useState<InboxItem | null>(null)
  const [discarding, setDiscarding] = useState<InboxItem | null>(null)
  const [reprocessing, setReprocessing] = useState(false)
  const reprocess = async () => {
    setReprocessing(true)
    try {
      const result = await libraryApi.reprocess()
      await invalidate()
      notifySuccess(t('inbox.reprocessed', { stored: result.stored, pending: result.pending }))
    } catch (failure) {
      notifyError(failure)
    } finally {
      setReprocessing(false)
    }
  }
  const activeTypes = (types.data ?? []).filter((kind) => kind.is_active)

  return (
    <Page>
      <PageHeader
        title={t('inbox.title')}
        description={t('inbox.description')}
        actions={(inbox.data?.length ?? 0) > 0 && (
          <PageAction variant="outline" icon={<RefreshCw aria-hidden="true" />} label={t('inbox.reprocess')} disabled={reprocessing} onClick={() => void reprocess()} />
        )}
      />
      {inbox.isPending || types.isPending ? (
        <div className="grid gap-2" aria-busy="true">
          <Skeleton className="h-20 w-full" />
          <Skeleton className="h-20 w-full" />
        </div>
      ) : inbox.isError ? (
        <ErrorState onRetry={() => void inbox.refetch()} />
      ) : inbox.data.length === 0 ? (
        <EmptyState icon={Inbox} title={t('inbox.emptyTitle')} description={t('inbox.emptyDescription')} />
      ) : (
        <ul className="grid gap-2" aria-label={t('inbox.title')}>
          {inbox.data.map((item) => (
            <InboxRow key={item.id} item={item} types={activeTypes} onResolve={() => setResolving(item)} onDiscard={() => setDiscarding(item)} />
          ))}
        </ul>
      )}
      {resolving && <ResolveDialog item={resolving} types={activeTypes} onClose={() => setResolving(null)} />}
      <ConfirmDialog
        open={discarding !== null}
        onOpenChange={(open) => !open && setDiscarding(null)}
        title={t('discard.title')}
        description={t('discard.description', { name: discarding?.file_name ?? '' })}
        confirmLabel={t('discard.confirm')}
        variant="destructive"
        onConfirm={async () => {
          if (!discarding) return
          await libraryApi.discard(discarding.id)
          await invalidate()
          notifySuccess(t('discard.done'))
        }}
      />
    </Page>
  )
}
