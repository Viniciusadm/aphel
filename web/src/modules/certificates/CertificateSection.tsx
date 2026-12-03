import { useMutation } from '@tanstack/react-query'
import { KeyRound, Trash2, Upload } from 'lucide-react'
import { useState } from 'react'
import { isApiError } from '@/api'
import { useSession } from '@/app/session/session-context'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { Badge, type BadgeProps } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { PasswordInput } from '@/components/ui/password-input'
import { EmptyStateSkeleton } from '@/components/ui/skeleton'
import type { RecordTabRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import {
  CERTIFICATES_KEY,
  MANAGE_PERMISSION,
  certificatesApi,
  fileToBase64,
  useInvalidateCertificates,
  useRecordCertificate,
  type Certificate,
  type CertificateStatus,
} from './api'

export const STATUS_VARIANT: Record<CertificateStatus, BadgeProps['variant']> = {
  ok: 'success',
  expiring: 'warning',
  expired: 'destructive',
}

const KNOWN_ERRORS = [
  'certificate_invalid_file',
  'certificate_wrong_password',
  'certificate_holder_mismatch',
  'certificate_record_without_document',
  'certificate_expired',
]

export function formatDocument(value?: string | null): string {
  if (!value) return ''
  if (value.length === 14) return value.replace(/^(\d{2})(\d{3})(\d{3})(\d{4})(\d{2})$/, '$1.$2.$3/$4-$5')
  if (value.length === 11) return value.replace(/^(\d{3})(\d{3})(\d{3})(\d{2})$/, '$1.$2.$3-$4')
  return value
}

export function CertificateSection({ recordType, recordId, readOnly }: RecordTabRenderProps) {
  const t = useModuleTranslation(CERTIFICATES_KEY)
  const { hasPermission } = useSession()
  const certificate = useRecordCertificate(recordType, recordId)
  const invalidate = useInvalidateCertificates()
  const [uploading, setUploading] = useState(false)
  const [removing, setRemoving] = useState(false)
  const canManage = !readOnly && hasPermission(MANAGE_PERMISSION)
  const remove = useMutation({
    mutationFn: () => certificatesApi.remove(recordType, recordId),
    onSuccess: () => {
      notifySuccess(t('section.removed'))
      setRemoving(false)
      void invalidate()
    },
    onError: (error) => notifyError(error),
  })
  const uploadButton = canManage ? (
    <Button size="sm" variant={certificate.data ? 'outline' : 'default'} onClick={() => setUploading(true)}>
      <Upload aria-hidden="true" />
      {certificate.data ? t('section.replace') : t('section.upload')}
    </Button>
  ) : undefined
  return (
    <section className="grid gap-3" aria-label={t('section.title')}>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('section.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('section.description')}</p>
        </div>
        {certificate.data && uploadButton}
      </div>
      {certificate.isPending ? (
        <EmptyStateSkeleton action={Boolean(uploadButton)} />
      ) : certificate.isError ? (
        <ErrorState onRetry={() => void certificate.refetch()} />
      ) : !certificate.data ? (
        <EmptyState icon={KeyRound} title={t('section.emptyTitle')} description={t('section.emptyDescription')} action={uploadButton} />
      ) : (
        <CertificateCard certificate={certificate.data} onRemove={canManage ? () => setRemoving(true) : undefined} />
      )}
      {uploading && <UploadDialog recordType={recordType} recordId={recordId} onClose={() => setUploading(false)} />}
      <ConfirmDialog
        open={removing}
        onOpenChange={(open) => !open && setRemoving(false)}
        title={t('section.removeTitle')}
        description={t('section.removeDescription')}
        confirmLabel={t('section.remove')}
        cancelLabel={t('section.cancel')}
        variant="destructive"
        pending={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </section>
  )
}

function CertificateCard({ certificate, onRemove }: { certificate: Certificate; onRemove?: () => void }) {
  const t = useModuleTranslation(CERTIFICATES_KEY)
  const formatting = useRecordFormatting()
  const rows: [string, string | null | undefined][] = [
    [t('fields.holder'), `${certificate.holder_name} · ${formatDocument(certificate.holder_document)}`],
    [t('fields.responsible'), certificate.responsible_name ? `${certificate.responsible_name} · ${formatDocument(certificate.responsible_document)}` : null],
    [t('fields.issuer'), certificate.issuer],
    [t('fields.validity'), `${formatDateTime(certificate.not_before, formatting)} → ${formatDateTime(certificate.not_after, formatting)}`],
    [t('fields.serial'), certificate.serial],
  ]
  return (
    <div className="grid gap-2 rounded-md border bg-card px-3 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="secondary">{t(`kinds.${certificate.kind}`, { defaultValue: certificate.kind })}</Badge>
        <Badge variant={STATUS_VARIANT[certificate.status]}>{t(`status.${certificate.status}`)}</Badge>
        {onRemove && (
          <Button size="sm" variant="ghost" className="ml-auto" aria-label={t('section.remove')} onClick={onRemove}>
            <Trash2 aria-hidden="true" />
          </Button>
        )}
      </div>
      <dl className="grid gap-1 text-sm sm:grid-cols-[10rem_1fr]">
        {rows
          .filter(([, value]) => value)
          .map(([label, value]) => (
            <div key={label} className="contents">
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="break-words">{value}</dd>
            </div>
          ))}
      </dl>
    </div>
  )
}

function UploadDialog({ recordType, recordId, onClose }: { recordType: string; recordId: string; onClose: () => void }) {
  const t = useModuleTranslation(CERTIFICATES_KEY)
  const invalidate = useInvalidateCertificates()
  const [file, setFile] = useState<File | null>(null)
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const upload = useMutation({
    mutationFn: async () =>
      certificatesApi.upload({
        record_type: recordType,
        record_id: recordId,
        file_base64: await fileToBase64(file as File),
        password,
      }),
    onSuccess: () => {
      notifySuccess(t('section.uploaded'))
      void invalidate()
      onClose()
    },
    onError: (failure) => {
      if (isApiError(failure) && KNOWN_ERRORS.includes(failure.code)) setError(failure.message || t(`errors.${failure.code}`))
      else notifyError(failure)
    },
  })
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogForm
          title={t('upload.title')}
          description={t('upload.description')}
          cancelLabel={t('section.cancel')}
          submitLabel={upload.isPending ? t('upload.saving') : t('upload.submit')}
          onCancel={onClose}
          pending={upload.isPending}
          submitDisabled={!file || !password || upload.isPending}
          error={error}
          onSubmit={(event) => {
            event.preventDefault()
            setError(null)
            if (file && password) upload.mutate()
          }}
        >
          <Field id="certificate-file" label={t('upload.file')} description={t('upload.fileHelp')}>
            <Input
              id="certificate-file"
              type="file"
              accept=".pfx,.p12,application/x-pkcs12"
              onChange={(event) => setFile(event.target.files?.[0] ?? null)}
            />
          </Field>
          <Field id="certificate-password" label={t('upload.password')} description={t('upload.passwordHelp')}>
            <PasswordInput
              id="certificate-password"
              autoComplete="off"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
            />
          </Field>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
