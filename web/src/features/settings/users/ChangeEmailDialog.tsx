import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast-store'
import { ToggleField } from '@/components/ui/toggle-field'
import { settingsApi, useSettingsMutation, versionOf, type Member, type MemberEmailChange } from '../api'
import { FieldError, FormAlert } from '../components/FieldError'
import { applyApiError } from '../lib/errors'
import { changeMemberEmailSchema, type ChangeMemberEmailValues } from '../lib/schemas'

interface ChangeEmailDialogProps {
  member: Member
  onClose: () => void
  onChanged: (change: MemberEmailChange) => void
}

export function ChangeEmailDialog({ member, onClose, onChanged }: ChangeEmailDialogProps) {
  const { t } = useTranslation('settings')
  const invited = member.status === 'invited'
  const [notifyPrevious, setNotifyPrevious] = useState(true)
  const [markVerified, setMarkVerified] = useState(false)
  const change = useSettingsMutation((email: string) =>
    settingsApi.changeMemberEmail(
      member.id,
      { email, notify_previous: invited || notifyPrevious, mark_verified: !invited && markVerified },
      versionOf(member),
    ),
  )
  const {
    register,
    handleSubmit,
    setError,
    control,
    formState: { errors, isSubmitting },
  } = useForm<ChangeMemberEmailValues, unknown, ChangeMemberEmailValues>({
    resolver: zodResolver(changeMemberEmailSchema),
    defaultValues: { email: member.email },
  })
  const email = useWatch({ control, name: 'email' })
  const unchanged = email.trim().toLowerCase() === member.email

  const onSubmit = handleSubmit(async (values) => {
    try {
      const changed = await change.mutateAsync(values.email)
      if (!changed.link) {
        const key = invited
          ? 'users.toast.emailChangedInvited'
          : markVerified
            ? 'users.toast.emailChangedVerified'
            : 'users.toast.emailChanged'
        toast({ title: t(key, { email: changed.email }), variant: 'success' })
      }
      onClose()
      onChanged(changed)
    } catch (error) {
      applyApiError(error, setError, {
        fields: { email: 'email' },
        codes: { email_taken: 'email' },
      })
    }
  })

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogForm
          onSubmit={onSubmit}
          noValidate
          title={t('users.emailDialog.title')}
          description={t('users.emailDialog.description', { name: member.display_name })}
          cancelLabel={t('actions.cancel')}
          submitLabel={isSubmitting ? t('actions.saving') : t('users.emailDialog.submit')}
          onCancel={onClose}
          pending={isSubmitting}
          submitDisabled={isSubmitting || unchanged}
        >
          <FormAlert message={errors.root?.server?.message} />
          <Field
            label={t('users.emailDialog.email')}
            description={invited ? t('users.emailDialog.invitedHint') : t('users.emailDialog.activeHint')}
          >
            {(fieldControl) => (
              <>
                <Input
                  {...fieldControl}
                  type="email"
                  autoComplete="off"
                  autoFocus
                  aria-invalid={errors.email ? true : undefined}
                  aria-describedby={[fieldControl['aria-describedby'], errors.email ? 'member-email-error' : null].filter(Boolean).join(' ') || undefined}
                  {...register('email')}
                />
                <FieldError id="member-email-error" message={errors.email?.message} />
              </>
            )}
          </Field>
          {!invited && (
            <>
              <ToggleField
                label={t('users.emailDialog.notifyPrevious')}
                description={t('users.emailDialog.notifyPreviousHint', { email: member.email })}
                checked={notifyPrevious}
                onCheckedChange={setNotifyPrevious}
              />
              <ToggleField
                label={t('users.emailDialog.markVerified')}
                description={t('users.emailDialog.markVerifiedHint')}
                checked={markVerified}
                onCheckedChange={setMarkVerified}
              />
            </>
          )}
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
