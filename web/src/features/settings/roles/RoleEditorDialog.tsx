import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { isApiError } from '@/api'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast-store'
import { settingsApi, useSettingsMutation, versionOf, type PermissionDefinition, type Role } from '../api'
import { FieldError, FormAlert } from '../components/FieldError'
import { applyApiError, fieldViolations } from '../lib/errors'
import { roleSchema, type RoleValues } from '../lib/schemas'
import { RoleNeedsNotice } from './RoleNeedsNotice'
import { PermissionMatrix } from './PermissionMatrix'
import { RoleAccessEditor } from './RoleAccessEditor'
import { grantsFromMatrix, matrixFromRole } from './matrix'

interface RoleEditorDialogProps {
  role: Role | null
  roles: Role[]
  catalog: PermissionDefinition[]
  onClose: () => void
}

function revealsKey(error: unknown): boolean {
  if (!isApiError(error)) return false
  return error.code === 'role_key_taken' || fieldViolations(error.details).some((violation) => violation.field === 'key')
}

export function RoleEditorDialog({ role, roles, catalog, onClose }: RoleEditorDialogProps) {
  const { t } = useTranslation('settings')
  const [matrix, setMatrix] = useState(() => matrixFromRole(role))
  const [advanced, setAdvanced] = useState(false)
  const [startFrom, setStartFrom] = useState('')
  const locked = role?.grants_everything ?? false
  const templates = roles.filter((candidate) => !candidate.grants_everything)
  const save = useSettingsMutation(async (values: RoleValues) => {
    const permissions = locked ? undefined : grantsFromMatrix(matrix)
    const key = values.key || undefined
    if (role) return settingsApi.updateRole(role.id, { name: values.name, key, permissions }, versionOf(role))
    return settingsApi.createRole({ name: values.name, key, permissions: permissions ?? [] })
  })
  const {
    register,
    handleSubmit,
    setError,
    formState: { errors, isSubmitting },
  } = useForm<RoleValues, unknown, RoleValues>({
    resolver: zodResolver(roleSchema),
    defaultValues: { name: role?.name ?? '', key: role?.key ?? '' },
  })

  const chooseTemplate = (roleId: string) => {
    setStartFrom(roleId)
    setMatrix(matrixFromRole(templates.find((candidate) => candidate.id === roleId)))
  }

  const onSubmit = handleSubmit(async (values) => {
    try {
      await save.mutateAsync(values)
      toast({ title: t(role ? 'roles.toast.updated' : 'roles.toast.created'), variant: 'success' })
      onClose()
    } catch (error) {
      if (revealsKey(error)) setAdvanced(true)
      applyApiError(error, setError, {
        fields: { name: 'name', key: 'key' },
        codes: { role_key_taken: 'key' },
      })
    }
  })

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="2xl">
        <DialogForm
          onSubmit={onSubmit}
          noValidate
          title={t(role ? 'roles.editor.editTitle' : 'roles.editor.createTitle')}
          description={t('roles.editor.description')}
          cancelLabel={t('actions.cancel')}
          submitLabel={isSubmitting ? t('actions.saving') : t('actions.save')}
          onCancel={onClose}
          pending={isSubmitting}
          submitDisabled={isSubmitting}
        >
          <FormAlert message={errors.root?.server?.message} />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('roles.editor.name')}>
              {(control) => (
                <>
                  <Input
                    placeholder={t('roles.editor.namePlaceholder')}
                    {...control}
                    aria-invalid={errors.name ? true : undefined}
                    aria-describedby={errors.name ? 'role-name-error' : undefined}
                    {...register('name')}
                  />
                  <FieldError id="role-name-error" message={errors.name?.message} />
                </>
              )}
            </Field>
            {!role && !locked && (
              <Field label={t('roles.simple.startFrom')} description={t('roles.simple.startFromHint')}>
                {(control) => (
                  <NativeSelect {...control} value={startFrom} onValueChange={chooseTemplate}>
                    <option value="">{t('roles.simple.startBlank')}</option>
                    {templates.map((template) => (
                      <option key={template.id} value={template.id}>
                        {template.name}
                      </option>
                    ))}
                  </NativeSelect>
                )}
              </Field>
            )}
          </div>
          {locked ? (
            <p className="rounded-md border bg-muted/40 px-3 py-2 text-sm text-muted-foreground">
              {t('roles.editor.adminNotice')}
            </p>
          ) : advanced ? (
            <>
              <Field label={t('roles.editor.key')}>
                {(control) => (
                  <>
                    <Input
                      placeholder={t('roles.editor.keyPlaceholder')}
                      {...control}
                      disabled={role?.is_system}
                      aria-invalid={errors.key ? true : undefined}
                      aria-describedby={errors.key ? 'role-key-error' : 'role-key-hint'}
                      {...register('key')}
                    />
                    {errors.key ? (
                      <FieldError id="role-key-error" message={errors.key.message} />
                    ) : (
                      <p id="role-key-hint" className="text-xs text-muted-foreground">
                        {t(role?.is_system ? 'roles.editor.systemKeyHint' : 'roles.editor.keyHint')}
                      </p>
                    )}
                  </>
                )}
              </Field>
              <PermissionMatrix catalog={catalog} value={matrix} onChange={setMatrix} />
            </>
          ) : (
            <RoleAccessEditor key={startFrom} catalog={catalog} value={matrix} onChange={setMatrix} />
          )}
          {!locked && <RoleNeedsNotice catalog={catalog} value={matrix} onChange={setMatrix} />}
          {!locked && (
            <Button
              type="button"
              variant="link"
              className="h-auto justify-self-start p-0"
              onClick={() => setAdvanced((current) => !current)}
            >
              {t(advanced ? 'roles.simple.backToSimple' : 'roles.simple.advanced')}
            </Button>
          )}
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
