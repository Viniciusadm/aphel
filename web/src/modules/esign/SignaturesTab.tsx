import { DialogForm } from '@/components/ui/dialog-form'
import { NativeSelect } from '@/components/ui/native-select'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, FileSignature, Loader2, Mail, Plus, Trash2, UserPlus } from 'lucide-react'
import { useState } from 'react'
import { api, isApiError } from '@/api'
import type { components } from '@/modules/esign/api-types'
import { useSession } from '@/app/session/session-context'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { Checkbox } from '@/components/ui/checkbox'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
} from '@/components/ui/dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Input } from '@/components/ui/input'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { fileDownloadUrl, formatDateTime, useAttachments, useRecordFormatting } from '@/sdk'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import type { RecordTabRenderProps } from '@/kernel/modules/define'
import {ESIGN_KEY, SEND_PERMISSION, esignApi, esignKeys, useEsignRequests, useEsignStatus, useInvalidateEsign, type EsignRequest, type EsignSignerInput, type EsignProvider} from '@/sdk'
import { Field } from '@/components/ui/field'
import { ToggleField } from '@/components/ui/toggle-field'
import { EmailSignedDialog } from './EmailSignedDialog'
import { REQUEST_TONES, SIGNER_TONES } from './status'

type Deal = components['schemas']['DealResponse']
type Contact = components['schemas']['ContactResponse']

const KNOWN_ERRORS = [
  'esign_not_configured',
  'esign_file_not_attached',
  'esign_file_not_pdf',
  'esign_file_too_large',
  'esign_provider_rejected',
  'esign_provider_unauthorized',
  'esign_provider_unavailable',
  'esign_request_closed',
  'esign_record_not_found',
  'esign_provider_required',
  'esign_order_unsupported',
  'permission_denied',
]

function notifyKnown(error: unknown, translate: (key: string) => string) {
  if (isApiError(error) && KNOWN_ERRORS.includes(error.code)) {
    notifyError(error, { title: translate(`errors.${error.code}`) })
  } else {
    notifyError(error)
  }
}

const DEAL = 'deals.deal'

export function RecordSignaturesTab({ recordType, recordId, readOnly }: RecordTabRenderProps) {
  const t = useModuleTranslation(ESIGN_KEY)
  const { hasPermission } = useSession()
  const requests = useEsignRequests(recordType, recordId)
  const status = useEsignStatus()
  const [sending, setSending] = useState(false)
  const canSend = !readOnly && hasPermission(SEND_PERMISSION)
  const configured = status.data?.configured ?? true

  const sendButton = canSend ? (
    <Button size="sm" onClick={() => setSending(true)} disabled={!configured}>
      <Plus aria-hidden="true" />
      {t('deal.send')}
    </Button>
  ) : undefined

  return (
    <section className="flex flex-col gap-3" aria-label={t('deal.title')}>
      <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('deal.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('deal.description')}</p>
        </div>
        {sendButton}
      </div>
      <p className="rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">{t('legalNotice')}</p>
      {status.data && !status.data.configured && (
        <p className="rounded-md border border-warning/50 bg-warning/10 px-3 py-2 text-sm">{t('deal.notConfigured')}</p>
      )}
      {requests.isPending ? (
        <ul className="grid gap-2" aria-busy="true">
          <RequestRowSkeleton />
          <RequestRowSkeleton />
        </ul>
      ) : requests.isError ? (
        <ErrorState onRetry={() => void requests.refetch()} />
      ) : requests.data.length === 0 ? (
        <EmptyState
          icon={FileSignature}
          title={t('deal.emptyTitle')}
          description={t('deal.emptyDescription')}
          action={sendButton}
        />
      ) : (
        <ul className="grid gap-2">
          {requests.data.map((request) => (
            <RequestRow key={request.id} request={request} canCancel={canSend} />
          ))}
        </ul>
      )}
      {canSend && (
        <SendDialog
          recordType={recordType}
          recordId={recordId}
          providers={status.data?.providers ?? []}
          open={sending}
          onOpenChange={setSending}
        />
      )}
    </section>
  )
}

function RequestRowSkeleton() {
  return (
    <li aria-hidden className="grid gap-2 rounded-md border bg-card px-3 py-2">
      <div className="flex items-center gap-2">
        <Skeleton className="size-5 shrink-0 rounded-sm" />
        <SkeletonLine line="h-5 flex-1" className="h-4 w-48 max-w-full" />
        <Skeleton className="h-5.5 w-20" />
      </div>
      <SkeletonLine line="h-4" className="h-3 w-56 max-w-full" />
      <div className="flex items-center gap-2">
        <SkeletonLine line="h-5" className="h-4 w-32" />
        <SkeletonLine line="h-5" className="h-3 w-40" />
        <Skeleton className="ml-auto h-5.5 w-20" />
      </div>
      <div className="flex justify-end">
        <Skeleton className="h-(--control-height-sm) w-24" />
      </div>
    </li>
  )
}

function RequestRow({ request, canCancel }: { request: EsignRequest; canCancel: boolean }) {
  const t = useModuleTranslation(ESIGN_KEY)
  const formatting = useRecordFormatting()
  const invalidate = useInvalidateEsign()
  const [confirming, setConfirming] = useState(false)
  const [emailing, setEmailing] = useState(false)

  const cancel = async () => {
    try {
      await esignApi.cancel(request.id)
      notifySuccess(t('deal.cancelled'))
      await invalidate()
    } catch (error) {
      notifyKnown(error, t)
      throw error
    }
  }

  return (
    <li className="grid gap-2 rounded-md border bg-card px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <FileSignature className="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
        <p className="min-w-0 flex-1 truncate text-sm font-medium">{request.file_name}</p>
        <Badge tone={REQUEST_TONES[request.status]}>{t(`status.${request.status}`)}</Badge>
      </div>
      {request.status === 'delivery_unknown' && <p className="text-xs text-muted-foreground">{t('deal.deliveryUnknown')}</p>}
      <p className="text-xs text-muted-foreground">
        {t('deal.sentAt', { date: formatDateTime(request.created_at, formatting) })}
        {request.completed_at && ` · ${t('deal.completedAt', { date: formatDateTime(request.completed_at, formatting) })}`}
      </p>
      <ul className="grid gap-1" aria-label={t('deal.signers')}>
        {request.signers.map((signer) => (
          <li key={signer.id} className="flex flex-wrap items-center gap-2 text-sm">
            <span className="min-w-0 truncate">{signer.name}</span>
            <span className="min-w-0 truncate text-xs text-muted-foreground">{signer.email}</span>
            <Badge tone={SIGNER_TONES[signer.status]} className="ml-auto">
              {t(`signerStatus.${signer.status}`)}
            </Badge>
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap justify-end gap-2">
        <Button asChild size="sm" variant="ghost">
          <a href={fileDownloadUrl(request.file_id)} download={request.file_name}>
            <Download aria-hidden="true" />
            {t('deal.original')}
          </a>
        </Button>
        {request.signed_file_id && (
          <Button asChild size="sm" variant="outline">
            <a href={fileDownloadUrl(request.signed_file_id)}>
              <Download aria-hidden="true" />
              {t('deal.signedFile')}
            </a>
          </Button>
        )}
        {canCancel && request.signed_file_id && (
          <Button size="sm" variant="outline" onClick={() => setEmailing(true)}>
            <Mail aria-hidden="true" />
            {t('email.action')}
          </Button>
        )}
        {canCancel && ['sent', 'queued'].includes(request.status) && (
          <Button size="sm" variant="outline" onClick={() => setConfirming(true)}>
            {t('deal.cancel')}
          </Button>
        )}
      </div>
      {emailing && <EmailSignedDialog request={request} onClose={() => setEmailing(false)} />}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('confirmCancel.title')}
        description={t('confirmCancel.description', { name: request.file_name })}
        confirmLabel={t('confirmCancel.confirm')}
        variant="destructive"
        notifyOnError={false}
        onConfirm={cancel}
      />
    </li>
  )
}

interface SignerDraft extends EsignSignerInput {
  key: number
}

interface SendDialogProps {
  recordType: string
  recordId: string
  providers: EsignProvider[]
  open: boolean
  onOpenChange: (open: boolean) => void
}

function SendDialog({ recordType, recordId, providers, open, onOpenChange }: SendDialogProps) {
  const t = useModuleTranslation(ESIGN_KEY)
  const queryClient = useQueryClient()
  const invalidate = useInvalidateEsign()
  const attachments = useAttachments({ recordType, recordId })
  const deal = useQuery({
    queryKey: [...esignKeys.all, 'deal', recordId],
    queryFn: () => api.get<Deal>(`/v1/deals/${encodeURIComponent(recordId)}`),
    enabled: open && recordType === DEAL,
  })
  const contactId = deal.data?.contact_id ?? null
  const contact = useQuery({
    queryKey: [...esignKeys.all, 'contact', contactId],
    queryFn: () => api.get<Contact>(`/v1/people/${encodeURIComponent(contactId!)}`),
    enabled: open && Boolean(contactId),
  })
  const [fileIds, setFileIds] = useState<string[] | null>(null)
  const [signers, setSigners] = useState<SignerDraft[]>([])
  const [message, setMessage] = useState('')
  const [pending, setPending] = useState(false)
  const [nextKey, setNextKey] = useState(1)
  const [providerKey, setProviderKey] = useState<string | null>(null)
  const [ordered, setOrdered] = useState(false)
  const provider = providers.find((item) => item.key === providerKey) ?? (providers.length === 1 ? providers[0] : undefined)
  const selfSigning = Boolean(provider?.self_signing)
  const canOrder = !selfSigning && Boolean(provider?.ordered) && signers.length > 1

  const pdfs = (attachments.data?.data ?? []).filter(
    (attachment) =>
      attachment.file.mime_type === 'application/pdf' || attachment.file.original_name.toLowerCase().endsWith('.pdf'),
  )
  const chosen = fileIds ?? (pdfs[0] ? [pdfs[0].file.id] : [])
  const check = useQuery({
    queryKey: [...esignKeys.all, 'check', recordType, recordId, provider?.key ?? ''],
    queryFn: () => esignApi.check(recordType, recordId, provider!.key),
    enabled: open && selfSigning,
    retry: false,
    staleTime: 0,
  })
  const toggleFile = (id: string, checked: boolean) => setFileIds(checked ? [...chosen, id] : chosen.filter((value) => value !== id))
  const contactSuggestion =
    contact.data?.email && !signers.some((signer) => signer.contact_id === contact.data?.id) ? contact.data : null

  const close = (next: boolean) => {
    if (pending) return
    onOpenChange(next)
    if (!next) {
      setFileIds(null)
      setSigners([])
      setMessage('')
    }
  }

  const addSigner = (signer: EsignSignerInput) => {
    setSigners((current) => [...current, { ...signer, key: nextKey }])
    setNextKey((key) => key + 1)
  }

  const updateSigner = (key: number, patch: Partial<EsignSignerInput>) =>
    setSigners((current) => current.map((signer) => (signer.key === key ? { ...signer, ...patch } : signer)))

  const removeSigner = (key: number) => setSigners((current) => current.filter((signer) => signer.key !== key))

  const valid =
    chosen.length > 0 &&
    Boolean(provider) &&
    (selfSigning ||
      (signers.length > 0 &&
        signers.every((signer) => signer.name.trim() && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(signer.email.trim()))))

  const send = async () => {
    if (!valid) return
    setPending(true)
    let remaining = chosen
    try {
      for (const fileId of chosen) {
        await esignApi.create({
          record_type: recordType,
          record_id: recordId,
          provider: provider?.key,
          ordered: canOrder && ordered,
          file_id: fileId,
          signers: selfSigning ? [] : signers.map(({ name, email, contact_id }) => ({
            name: name.trim(),
            email: email.trim(),
            contact_id,
          })),
          message: message.trim() || undefined,
        })
        remaining = remaining.filter((value) => value !== fileId)
      }
      notifySuccess(t('deal.sent', { count: chosen.length }))
      await Promise.all([invalidate(), queryClient.invalidateQueries({ queryKey: ['files'] })])
      setPending(false)
      close(false)
    } catch (error) {
      setFileIds(remaining)
      await invalidate()
      setPending(false)
      notifyKnown(error, t)
    }
  }

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent size="lg">
        <DialogForm
          title={t('dialog.title')}
          description={t('dialog.description')}
          cancelLabel={t('dialog.close')}
          submitLabel={<>{pending && <Loader2 className="animate-spin" aria-hidden="true" />}
            {pending ? t('dialog.sending') : t('dialog.confirm')}</>}
          onCancel={() => close(false)}
          noValidate
          onSubmit={() => void send()}
          pending={pending}
          submitDisabled={!valid || pending}
        >
        <div className="grid gap-4">
          {providers.length > 1 && (
            <Field id="esign-provider" label={t('dialog.provider')}>
              <NativeSelect
                id="esign-provider"
                value={providerKey ?? ''}
                onValueChange={setProviderKey}
                disabled={pending}
              >
                <option value="" disabled>
                  {t('dialog.providerPlaceholder')}
                </option>
                {providers.map((item) => (
                  <option key={item.key} value={item.key}>
                    {item.label}
                  </option>
                ))}
              </NativeSelect>
            </Field>
          )}
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">{t('dialog.file')}</legend>
            {attachments.isPending ? (
              <Skeleton className="h-9 w-full" />
            ) : attachments.isError ? (
              <ErrorState onRetry={() => void attachments.refetch()} />
            ) : pdfs.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('dialog.noPdf')}</p>
            ) : (
              <div className="grid max-h-48 gap-2 overflow-y-auto">
                {pdfs.map((attachment) => (
                  <label key={attachment.id} className="flex min-w-0 items-center gap-2 text-sm">
                    <Checkbox
                      checked={chosen.includes(attachment.file.id)}
                      disabled={pending}
                      onCheckedChange={(checked) => toggleFile(attachment.file.id, checked === true)}
                    />
                    <span className="truncate">{attachment.file.original_name}</span>
                  </label>
                ))}
              </div>
            )}
          </fieldset>
          {selfSigning && check.isError && (
            <p className="rounded-md border border-warning/50 bg-warning/10 px-3 py-2 text-sm" role="alert">
              {t('dialog.notReady', { reason: check.error.message })}
            </p>
          )}
          {selfSigning ? (
            <p className="text-sm text-muted-foreground">{t('dialog.selfSigning', { provider: provider?.label ?? '' })}</p>
          ) : (
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">{t('dialog.signers')}</legend>
            {signers.length === 0 && <p className="text-sm text-muted-foreground">{t('dialog.noSigners')}</p>}
            {signers.map((signer, index) => (
              <div key={signer.key} className="grid gap-2 rounded-md border p-2 sm:grid-cols-[1fr_1fr_auto]">
                <Input
                  aria-label={t('dialog.signerName', { index: index + 1 })}
                  placeholder={t('dialog.namePlaceholder')}
                  value={signer.name}
                  maxLength={255}
                  disabled={pending}
                  onChange={(event) => updateSigner(signer.key, { name: event.target.value })}
                />
                <Input
                  type="email"
                  aria-label={t('dialog.signerEmail', { index: index + 1 })}
                  placeholder={t('dialog.emailPlaceholder')}
                  value={signer.email}
                  maxLength={254}
                  disabled={pending}
                  onChange={(event) => updateSigner(signer.key, { email: event.target.value })}
                />
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  aria-label={t('dialog.removeSigner', { index: index + 1 })}
                  disabled={pending}
                  onClick={() => removeSigner(signer.key)}
                >
                  <Trash2 aria-hidden="true" />
                </Button>
              </div>
            ))}
            <div className="flex flex-wrap gap-2">
              {contactSuggestion && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={pending}
                  onClick={() =>
                    addSigner({
                      name: contactSuggestion.name,
                      email: contactSuggestion.email ?? '',
                      contact_id: contactSuggestion.id,
                    })
                  }
                >
                  <UserPlus aria-hidden="true" />
                  {t('dialog.addContact', { name: contactSuggestion.name })}
                </Button>
              )}
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={pending}
                onClick={() => addSigner({ name: '', email: '' })}
              >
                <Plus aria-hidden="true" />
                {t('dialog.addSigner')}
              </Button>
            </div>
          </fieldset>
          )}
          {canOrder && (
            <ToggleField
              label={t('dialog.ordered')}
              description={t('dialog.orderedHelp')}
              checked={ordered}
              onCheckedChange={setOrdered}
              disabled={pending}
            />
          )}
          <Field label={t('dialog.message')}>
            {(fieldControl) => <Textarea
              {...fieldControl}
              value={message}
              maxLength={1000}
              rows={3}
              disabled={pending}
              placeholder={t('dialog.messagePlaceholder')}
              onChange={(event) => setMessage(event.target.value)}
            />}
          </Field>
          <p className="text-xs text-muted-foreground">{t('dialog.privacy')}</p>
        </div>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
