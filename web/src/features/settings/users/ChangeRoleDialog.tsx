import { DialogForm } from '@/components/ui/dialog-form'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Dialog,
  DialogContent,
} from '@/components/ui/dialog'
import { Checkbox } from '@/components/ui/checkbox'
import { toast } from '@/components/ui/toast-store'
import { settingsApi, useSettingsMutation, versionOf, type Member, type Role } from '../api'
import { FormAlert } from '../components/FieldError'
import { RoleSelect } from '../components/RoleSelect'
import { errorMessageKey, type SettingsMessageKey } from '../lib/errors'
import { Field } from '@/components/ui/field'

interface ChangeRoleDialogProps {
  member: Member
  roles: Role[]
  onClose: () => void
}

function sameSet(left: string[], right: string[]) {
  return left.length === right.length && left.every((value) => right.includes(value))
}

export function ChangeRoleDialog({ member, roles, onClose }: ChangeRoleDialogProps) {
  const { t } = useTranslation('settings')
  const initialAdditional = member.additional_roles.map((role) => role.id)
  const [roleId, setRoleId] = useState(member.role.id)
  const [additional, setAdditional] = useState<string[]>(initialAdditional)
  const [error, setError] = useState<SettingsMessageKey>()
  const change = useSettingsMutation(async ({ main, extra }: { main: string; extra: string[] }) => {
    let current: Member = member
    if (main !== member.role.id) {
      current = await settingsApi.changeMemberRole(member.id, main, versionOf(current))
    }
    const wanted = extra.filter((id) => id !== main)
    const held = current.additional_roles.map((role) => role.id)
    if (!sameSet(wanted, held)) {
      current = await settingsApi.changeMemberAdditionalRoles(member.id, wanted, versionOf(current))
    }
    return current
  })

  const additionalOptions = roles.filter((role) => role.id !== roleId && !(role.is_system && role.key === 'admin'))
  const effectiveAdditional = additional.filter((id) => additionalOptions.some((role) => role.id === id))
  const unchanged = roleId === member.role.id && sameSet(effectiveAdditional, initialAdditional)

  const toggle = (id: string, checked: boolean) => {
    setAdditional((current) => (checked ? [...current.filter((value) => value !== id), id] : current.filter((value) => value !== id)))
  }

  const submit = async () => {
    setError(undefined)
    try {
      await change.mutateAsync({ main: roleId, extra: effectiveAdditional })
      toast({ title: t('users.toast.roleChanged'), variant: 'success' })
      onClose()
    } catch (caught) {
      setError(errorMessageKey(caught))
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogForm
          title={t('users.roleDialog.title')}
          description={<>{t('users.roleDialog.description', { name: member.display_name })}</>}
          cancelLabel={t('actions.cancel')}
          submitLabel={change.isPending ? t('actions.saving') : t('actions.save')}
          onCancel={onClose}
          noValidate
          onSubmit={() => void submit()}
          pending={change.isPending}
          submitDisabled={change.isPending || unchanged}
        >
        <FormAlert message={error} />
        <Field label={t('users.roleDialog.role')}>
          {(fieldControl) => <RoleSelect
            id={fieldControl.id}
            roles={roles}
            value={roleId}
            onChange={setRoleId}
            placeholder={t('users.inviteDialog.rolePlaceholder')}
          />}
        </Field>
        <fieldset className="grid gap-2">
          <legend className="text-sm font-medium">{t('users.roleDialog.additional')}</legend>
          <p className="text-sm text-muted-foreground">{t('users.roleDialog.additionalHint')}</p>
          {additionalOptions.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('users.roleDialog.noAdditional')}</p>
          ) : (
            <ul className="grid max-h-60 gap-1 overflow-y-auto rounded-lg border p-2">
              {additionalOptions.map((role) => (
                <li key={role.id}>
                  <label className="flex items-center gap-2 rounded-md px-2 py-1.5 text-sm">
                    <Checkbox
                      checked={effectiveAdditional.includes(role.id)}
                      onCheckedChange={(checked) => toggle(role.id, checked === true)}
                    />
                    {role.name}
                  </label>
                </li>
              ))}
            </ul>
          )}
        </fieldset>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
