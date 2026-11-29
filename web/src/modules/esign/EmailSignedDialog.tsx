import { useState } from 'react'
import { fieldViolations, isApiError } from '@/api'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { ESIGN_KEY, esignApi, useInvalidateEsign, type EsignRequest } from '@/sdk'

export function EmailSignedDialog({ request, onClose }: { request: EsignRequest; onClose: () => void }) {
  const t = useModuleTranslation(ESIGN_KEY)
  const invalidate = useInvalidateEsign()
  const [recipients, setRecipients] = useState(() => request.signers.map((signer) => signer.email).filter(Boolean).join(', '))
  const [message, setMessage] = useState('')
  const [error, setError] = useState<string>()
  const [pending, setPending] = useState(false)
  const addresses = recipients.split(/[,;\s]+/).filter(Boolean)

  const send = async () => {
    setPending(true)
    setError(undefined)
    try {
      await esignApi.email(request.id, { recipients: addresses, message: message.trim() || undefined })
      notifySuccess(t('email.sent'))
      await invalidate()
      onClose()
    } catch (failure) {
      const violation = isApiError(failure) ? fieldViolations(failure.details).find((item) => item.field === 'recipients') : undefined
      if (violation) setError(violation.message)
      else notifyError(failure)
      setPending(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent>
        <DialogForm
          title={t('email.title')}
          description={t('email.description', { name: request.file_name })}
          cancelLabel={t('dialog.close')}
          submitLabel={pending ? t('dialog.sending') : t('email.confirm')}
          onCancel={onClose}
          noValidate
          onSubmit={() => void send()}
          pending={pending}
          submitDisabled={addresses.length === 0}
        >
          <Field label={t('email.recipients')} description={t('email.recipientsHelp')} error={error}>
            {(control) => <Input {...control} autoFocus inputMode="email" value={recipients} disabled={pending} onChange={(event) => setRecipients(event.target.value)} />}
          </Field>
          <Field label={t('dialog.message')}>
            {(control) => <Textarea {...control} rows={3} maxLength={1000} value={message} disabled={pending} onChange={(event) => setMessage(event.target.value)} />}
          </Field>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
