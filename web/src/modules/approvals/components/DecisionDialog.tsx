import { DialogForm } from '@/components/ui/dialog-form'
import { FieldError as SharedFieldError } from '@/components/ui/field-error'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Dialog,
  DialogContent,
} from '@/components/ui/dialog'
import { ToggleField } from '@/components/ui/toggle-field'
import { AGENT_ACTION_MOMENT } from './AgentActionsCount'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast-store'
import {useApprovalDecision, type ApprovalDecisionAction} from '@/sdk'
import {approvalErrorKey} from '@/sdk'
import type {ApprovalRequest} from '@/sdk'
import { Field } from '@/components/ui/field'
import { Slot } from '@/kernel/modules/Slot'

export interface DecisionDialogProps {
  request: ApprovalRequest
  action: ApprovalDecisionAction | null
  onOpenChange: (open: boolean) => void
  onDone?: (request: ApprovalRequest) => void
}

export function DecisionDialog({ request, action, onOpenChange, onDone }: DecisionDialogProps) {
  return (
    <Dialog movable open={action !== null} onOpenChange={onOpenChange}>
      <DialogContent>
        {action && (
          <DecisionForm key={action} request={request} action={action} onOpenChange={onOpenChange} onDone={onDone} />
        )}
      </DialogContent>
    </Dialog>
  )
}

interface DecisionFormProps extends Omit<DecisionDialogProps, 'action'> {
  action: ApprovalDecisionAction
}

function DecisionForm({ request, action, onOpenChange, onDone }: DecisionFormProps) {
  const { t } = useTranslation('approvals')
  const errorId = useId()
  const [comment, setComment] = useState('')
  const [missing, setMissing] = useState(false)
  const decision = useApprovalDecision()
  const [final, setFinal] = useState(false)
  const required = action === 'reject'
  const agent = required && request.moment === AGENT_ACTION_MOMENT

  const submit = async () => {
    const trimmed = comment.trim()
    if (required && !trimmed) {
      setMissing(true)
      return
    }
    try {
      const updated = await decision.mutateAsync({
        requestId: request.id,
        action,
        comment: trimmed || null,
        final: agent && final,
      })
      toast({ title: t(agent ? (final ? 'decision.agent.stopped' : 'decision.agent.retrying') : `decision.done.${action}`), variant: 'success' })
      onOpenChange(false)
      onDone?.(updated)
    } catch (error) {
      toast({ title: t(approvalErrorKey(error)), variant: 'destructive' })
    }
  }

  return (
    <DialogForm
      submitVariant={action === 'approve' ? 'default' : 'destructive'}
      className="grid gap-4"
      onSubmit={(event) => {
        event.preventDefault()
        void submit()
      }}
      title={<>{t(`decision.${action}.title`)}</>}
      description={<>{agent ? t('decision.agent.description') : t(`decision.${action}.description`, { name: request.policy_name })}</>}
      cancelLabel={t('actions.close')}
      submitLabel={<>{agent && !final ? t('decision.agent.confirm') : t(`decision.${action}.confirm`)}</>}
      onCancel={() => onOpenChange(false)}
      pending={decision.isPending}
      submitDisabled={decision.isPending}
    >
      <Field label={required ? t('decision.commentRequired') : t('decision.comment')}>
        {(control) => <>
          <Textarea placeholder={t(agent ? 'decision.agent.placeholder' : 'placeholders.comment')}
          {...control}
          value={comment}
          rows={4}
          maxLength={2000}
          aria-invalid={missing || undefined}
          aria-describedby={missing ? errorId : undefined}
          onChange={(event) => {
            setComment(event.target.value)
            setMissing(false)
          }}
        />
        {missing && (
          <SharedFieldError id={errorId}>
            {t('decision.commentMissing')}
          </SharedFieldError>
        )}
        </>}
      </Field>
      {agent && comment.trim().length >= 5 && (
        <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-muted-foreground">
          <span className="min-w-0 flex-1">{t('decision.agent.teachHelp')}</span>
          <Slot
            name="ai.teach"
            props={{ recordType: request.record_type, recordId: request.record_id, about: request.policy_name, text: comment.trim(), label: t('decision.agent.teach') }}
          />
        </div>
      )}
      {agent && <ToggleField label={t('decision.agent.stop')} description={t('decision.agent.stopHelp')} checked={final} onCheckedChange={setFinal} />}
    </DialogForm>
  )
}
