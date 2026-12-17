import { useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast-store'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { MESSAGING_KEY, messagingApi, useTransferTargets, type ChannelReference } from './api'
import { errorText } from './errors'

const UNDO_TOAST_MS = 60_000
const MAX_REASON = 500

interface TransferDialogProps {
  conversationId: string
  currentChannelId: string
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function TransferDialog({ conversationId, currentChannelId, open, onOpenChange }: TransferDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        {open && <TransferForm conversationId={conversationId} currentChannelId={currentChannelId} onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  )
}

function TransferForm({ conversationId, currentChannelId, onDone }: { conversationId: string; currentChannelId: string; onDone: () => void }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const queryClient = useQueryClient()
  const targets = useTransferTargets()
  const id = useId()
  const [channelId, setChannelId] = useState('')
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const options = (targets.data ?? []).filter((target) => target.id !== currentChannelId)

  const undo = async () => {
    try {
      const result = await messagingApi.undoTransfer(conversationId)
      notifySuccess(t('transfer.undone', { name: result.channel.name }))
    } catch (caught) {
      const known = errorText(t, caught)
      if (known) notifyError(caught, { title: known })
      else notifyError(caught)
    } finally {
      await queryClient.invalidateQueries()
    }
  }

  const save = async () => {
    setSaving(true)
    setError(null)
    try {
      const result = await messagingApi.transfer(conversationId, { channel_id: channelId, reason: reason.trim() || null })
      onDone()
      toast({
        title: t('transfer.done', { name: result.channel.name }),
        description: result.visible ? undefined : t('transfer.leftYourInbox'),
        variant: 'success',
        duration: UNDO_TOAST_MS,
        action: { label: t('transfer.undo'), onClick: () => void undo() },
      })
      await queryClient.invalidateQueries()
    } catch (caught) {
      const known = errorText(t, caught)
      setError(known)
      if (!known) notifyError(caught)
    } finally {
      setSaving(false)
    }
  }

  const label = (target: ChannelReference) =>
    target.address && target.address !== target.name ? `${target.name} (${target.address})` : target.name

  return (
    <DialogForm
      title={t('transfer.title')}
      description={t('transfer.description')}
      error={error}
      pending={saving}
      submitDisabled={channelId === ''}
      submitLabel={t('transfer.action')}
      cancelLabel={t('actions.cancel')}
      onCancel={onDone}
      onSubmit={() => void save()}
    >
      {targets.isPending ? (
        <Skeleton className="h-16" />
      ) : targets.isError ? (
        <ErrorState onRetry={() => void targets.refetch()} />
      ) : (
        <Field id={`${id}-channel`} label={t('transfer.target')} description={options.length === 0 ? t('transfer.noTargets') : undefined}>
          <NativeSelect id={`${id}-channel`} autoFocus value={channelId} onValueChange={setChannelId} disabled={options.length === 0}>
            <option value="">{t('transfer.choose')}</option>
            {options.map((target) => (
              <option key={target.id} value={target.id}>
                {label(target)}
              </option>
            ))}
          </NativeSelect>
        </Field>
      )}
      <Field id={`${id}-reason`} label={t('transfer.reason')} description={t('transfer.reasonHelp')}>
        <Textarea id={`${id}-reason`} rows={2} maxLength={MAX_REASON} value={reason} onChange={(event) => setReason(event.target.value)} />
      </Field>
    </DialogForm>
  )
}
