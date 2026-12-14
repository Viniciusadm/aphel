import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { toast } from '@/components/ui/toast-store'
import { useOrganizationTeams } from '@/features/records/api'
import { settingsApi, usePermissionCatalog, useSettingsMutation, versionOf, type Member, type Role } from '../api'
import { FormAlert } from '../components/FieldError'
import { RoleSelect } from '../components/RoleSelect'
import { errorMessageKey, type SettingsMessageKey } from '../lib/errors'
import { accessReach, hasSubteams, isAdminRole, teamOptions } from '../lib/access'

interface AccessDialogProps {
  member: Member
  roles: Role[]
  onClose: () => void
}

interface AccessChange {
  main: string
  extra: string[]
  teams: string[]
}

function sameSet(left: string[], right: string[]) {
  return left.length === right.length && left.every((value) => right.includes(value))
}

export function AccessDialog({ member, roles, onClose }: AccessDialogProps) {
  const { t, i18n } = useTranslation('settings')
  const teams = useOrganizationTeams()
  const catalog = usePermissionCatalog()
  const initialAdditional = member.additional_roles.map((role) => role.id)
  const initialTeams = member.teams.map((team) => team.id)
  const [roleId, setRoleId] = useState(member.role.id)
  const [additional, setAdditional] = useState<string[]>(initialAdditional)
  const [showAdditional, setShowAdditional] = useState(initialAdditional.length > 0)
  const [teamIds, setTeamIds] = useState<string[]>(initialTeams)
  const [error, setError] = useState<SettingsMessageKey>()

  const change = useSettingsMutation(async ({ main, extra, teams: wantedTeams }: AccessChange) => {
    let current: Member = member
    if (main !== member.role.id) {
      current = await settingsApi.changeMemberRole(member.id, main, versionOf(current))
    }
    const wantedExtra = extra.filter((id) => id !== main)
    if (!sameSet(wantedExtra, current.additional_roles.map((role) => role.id))) {
      current = await settingsApi.changeMemberAdditionalRoles(member.id, wantedExtra, versionOf(current))
    }
    if (!sameSet(wantedTeams, current.teams.map((team) => team.id))) {
      current = await settingsApi.changeMemberTeams(member.id, wantedTeams, versionOf(current))
    }
    return current
  })

  const additionalOptions = roles.filter((role) => role.id !== roleId && !isAdminRole(role))
  const effectiveAdditional = additional.filter((id) => additionalOptions.some((role) => role.id === id))
  const options = teamOptions(teams.data ?? [])
  const unchanged =
    roleId === member.role.id && sameSet(effectiveAdditional, initialAdditional) && sameSet(teamIds, initialTeams)

  const toggle = (setter: (update: (current: string[]) => string[]) => void, id: string, checked: boolean) => {
    setter((current) => (checked ? [...current.filter((value) => value !== id), id] : current.filter((value) => value !== id)))
  }

  const mainRole = roles.find((role) => role.id === roleId)
  const heldRoles = roles.filter((role) => role.id === roleId || effectiveAdditional.includes(role.id))
  const teamNames = new Intl.ListFormat(i18n.language, { type: 'conjunction' }).format(
    options.filter((option) => teamIds.includes(option.team.id)).map((option) => option.team.name),
  )
  const summary = (() => {
    if (!mainRole || !catalog.data) return null
    const values = { name: member.display_name, role: mainRole.name, teams: teamNames, count: teamIds.length }
    const reach = accessReach(heldRoles, catalog.data)
    const main = (() => {
      switch (reach.main) {
        case 'admin':
          return t('users.accessDialog.summaryAdmin', values)
        case 'organization':
          return t('users.accessDialog.summaryOrganization', values)
        case 'team':
          if (teamIds.length === 0) return t('users.accessDialog.summaryTeamWithoutTeams', values)
          return hasSubteams(teams.data ?? [], teamIds)
            ? t('users.accessDialog.summaryTeamWithSubteams', values)
            : t('users.accessDialog.summaryTeam', values)
        case 'own':
          return reach.wider
            ? t('users.accessDialog.summaryOwnMostly', values)
            : t('users.accessDialog.summaryOwn', values)
      default:
        return t('users.accessDialog.summaryNone', values)
      }
    })()
    if (!reach.wider) return main
    const beyond = t(`users.accessDialog.beyond.${reach.wider.scope}`, { count: reach.wider.count })
    return `${main} ${beyond}`
  })()

  const submit = async () => {
    setError(undefined)
    try {
      await change.mutateAsync({ main: roleId, extra: effectiveAdditional, teams: teamIds })
      toast({ title: t('users.toast.accessChanged'), variant: 'success' })
      onClose()
    } catch (caught) {
      setError(errorMessageKey(caught))
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogForm
          title={t('users.accessDialog.title', { name: member.display_name })}
          description={t('users.accessDialog.description')}
          cancelLabel={t('actions.cancel')}
          submitLabel={change.isPending ? t('actions.saving') : t('actions.save')}
          onCancel={onClose}
          noValidate
          onSubmit={() => void submit()}
          pending={change.isPending}
          submitDisabled={change.isPending || unchanged}
        >
          <FormAlert message={error} />
          {summary && (
            <p role="status" className="rounded-lg bg-muted px-3 py-2 text-sm">
              {summary}
            </p>
          )}
          <Field label={t('users.accessDialog.role')}>
            {(fieldControl) => (
              <RoleSelect
                id={fieldControl.id}
                roles={roles}
                value={roleId}
                onChange={setRoleId}
                placeholder={t('users.inviteDialog.rolePlaceholder')}
              />
            )}
          </Field>
          {showAdditional ? (
            <fieldset className="grid gap-2">
              <legend className="text-sm font-medium">{t('users.accessDialog.additional')}</legend>
              <p className="text-sm text-muted-foreground">{t('users.accessDialog.additionalHint')}</p>
              {additionalOptions.length === 0 ? (
                <p className="text-sm text-muted-foreground">{t('users.accessDialog.noAdditional')}</p>
              ) : (
                <ul className="grid max-h-40 gap-1 overflow-y-auto rounded-lg border p-2">
                  {additionalOptions.map((role) => (
                    <li key={role.id}>
                      <label className="flex items-center gap-2 rounded-md px-2 py-1.5 text-sm">
                        <Checkbox
                          checked={effectiveAdditional.includes(role.id)}
                          onCheckedChange={(checked) => toggle(setAdditional, role.id, checked === true)}
                        />
                        {role.name}
                      </label>
                    </li>
                  ))}
                </ul>
              )}
            </fieldset>
          ) : (
            <Button type="button" variant="link" className="h-auto justify-self-start p-0" onClick={() => setShowAdditional(true)}>
              {t('users.accessDialog.addRole')}
            </Button>
          )}
          <fieldset className="grid gap-2">
            <legend className="text-sm font-medium">{t('users.accessDialog.teams')}</legend>
            {options.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('users.accessDialog.noTeams')}</p>
            ) : (
              <ul className="grid max-h-56 gap-1 overflow-y-auto rounded-lg border p-2">
                {options.map(({ team, depth }) => (
                  <li key={team.id} style={{ paddingInlineStart: `${depth * 1.25}rem` }}>
                    <label className="flex items-center gap-2 rounded-md px-2 py-1.5 text-sm">
                      <Checkbox
                        checked={teamIds.includes(team.id)}
                        onCheckedChange={(checked) => toggle(setTeamIds, team.id, checked === true)}
                      />
                      {team.name}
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
