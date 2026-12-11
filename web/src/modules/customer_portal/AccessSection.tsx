import { useMutation } from '@tanstack/react-query'
import { DoorOpen, Mail, Plus, Trash2, Users } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '@/api'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleField } from '@/components/ui/toggle-field'
import type { RecordTabRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import {
  CUSTOMER_PORTAL_KEY,
  portalApi,
  useInvalidatePortal,
  useLinkedCompanies,
  usePortalAccess,
  usePortalRoles,
  type PortalAccess,
  type PortalRole,
} from './api'

const KNOWN_ERRORS = [
  'customer_portal_not_linked',
  'customer_portal_access_exists',
  'customer_portal_invalid_role',
  'customer_portal_person_without_email',
  'customer_portal_invite_not_sent',
  'customer_portal_record_not_found',
  'customer_portal_invalid_request',
]

function useNotifyKnown() {
  const t = useModuleTranslation(CUSTOMER_PORTAL_KEY)
  return (error: unknown) => {
    if (isApiError(error) && KNOWN_ERRORS.includes(error.code)) {
      notifyError(error, { title: t(`errors.${error.code}`) })
    } else {
      notifyError(error)
    }
  }
}

function roleLabel(roles: PortalRole[], key: string, language: string): string {
  const role = roles.find((item) => item.key === key)
  return role?.label[language] ?? role?.label['pt-BR'] ?? key
}

export function CompanyAccessSection({ recordId, readOnly }: RecordTabRenderProps) {
  const t = useModuleTranslation(CUSTOMER_PORTAL_KEY)
  const [bulk, setBulk] = useState(false)
  return (
    <>
      <AccessList
        field="company_id"
        id={recordId}
        readOnly={readOnly}
        empty={t('section.companyEmpty')}
        hint={t('section.companyHint')}
        action={
          readOnly ? undefined : (
            <Button size="sm" variant="outline" onClick={() => setBulk(true)}>
              <Users aria-hidden="true" />
              {t('bulk.open')}
            </Button>
          )
        }
      />
      {bulk && <BulkDialog companyId={recordId} onClose={() => setBulk(false)} />}
    </>
  )
}

export function PersonAccessSection({ recordId, readOnly }: RecordTabRenderProps) {
  const [granting, setGranting] = useState(false)
  const t = useModuleTranslation(CUSTOMER_PORTAL_KEY)
  return (
    <>
      <AccessList
        field="person_id"
        id={recordId}
        readOnly={readOnly}
        empty={t('section.personEmpty')}
        action={
          readOnly ? undefined : (
            <Button size="sm" onClick={() => setGranting(true)}>
              <Plus aria-hidden="true" />
              {t('section.grant')}
            </Button>
          )
        }
      />
      {granting && <GrantDialog personId={recordId} onClose={() => setGranting(false)} />}
    </>
  )
}

function AccessList({
  field,
  id,
  readOnly,
  empty,
  hint,
  action,
}: {
  field: 'company_id' | 'person_id'
  id: string
  readOnly?: boolean
  empty: string
  hint?: string
  action?: React.ReactNode
}) {
  const t = useModuleTranslation(CUSTOMER_PORTAL_KEY)
  const access = usePortalAccess(field, id)
  const roles = usePortalRoles()
  return (
    <section className="grid gap-3" aria-label={t('section.title')}>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('section.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('section.description')}</p>
        </div>
        {action}
      </div>
      {access.isPending ? (
        <Skeleton className="h-16 w-full" />
      ) : access.isError ? (
        <ErrorState onRetry={() => void access.refetch()} />
      ) : access.data.length === 0 ? (
        <EmptyState icon={DoorOpen} title={empty} description={hint} />
      ) : (
        <ul className="grid gap-2">
          {access.data.map((item) => (
            <AccessRow key={item.id} access={item} field={field} roles={roles.data ?? []} readOnly={readOnly} />
          ))}
        </ul>
      )}
      {hint && access.data && access.data.length > 0 && <p className="text-xs text-muted-foreground">{hint}</p>}
    </section>
  )
}

function AccessRow({
  access,
  field,
  roles,
  readOnly,
}: {
  access: PortalAccess
  field: 'company_id' | 'person_id'
  roles: PortalRole[]
  readOnly?: boolean
}) {
  const t = useModuleTranslation(CUSTOMER_PORTAL_KEY)
  const { i18n } = useTranslation()
  const formatting = useRecordFormatting()
  const invalidate = useInvalidatePortal()
  const notifyKnown = useNotifyKnown()
  const [removing, setRemoving] = useState(false)
  const change = useMutation({
    mutationFn: (role: string) => portalApi.change(access.id, role),
    onSuccess: () => {
      notifySuccess(t('section.changed'))
      void invalidate()
    },
    onError: notifyKnown,
  })
  const invite = useMutation({
    mutationFn: () => portalApi.invite(access.id),
    onSuccess: () => {
      notifySuccess(t('section.invited'))
      void invalidate()
    },
    onError: notifyKnown,
  })
  const revoke = useMutation({
    mutationFn: () => portalApi.revoke(access.id),
    onSuccess: () => {
      notifySuccess(t('section.revoked'))
      setRemoving(false)
      void invalidate()
    },
    onError: notifyKnown,
  })
  const title = field === 'company_id' ? access.person.name || access.person.email : access.company.name
  return (
    <li className="grid gap-2 rounded-md border bg-card px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-medium">{title}</span>
        {field === 'company_id' && access.person.email && (
          <span className="text-xs text-muted-foreground">{access.person.email}</span>
        )}
        {access.invited_at ? (
          <Badge variant="secondary">{t('section.invitedAt', { date: formatDateTime(access.invited_at, formatting) })}</Badge>
        ) : (
          <Badge variant="warning">{t('section.notInvited')}</Badge>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <NativeSelect
          aria-label={t('section.role')}
          value={access.role}
          disabled={readOnly || change.isPending}
          onValueChange={(role) => change.mutate(role)}
          className="w-auto"
        >
          {(roles.some((role) => role.key === access.role) ? roles : [...roles, { key: access.role, label: {} }]).map((role) => (
            <option key={role.key} value={role.key}>
              {roleLabel(roles, role.key, i18n.language)}
            </option>
          ))}
        </NativeSelect>
        {!readOnly && (
          <>
            <Button size="sm" variant="outline" disabled={invite.isPending} onClick={() => invite.mutate()}>
              <Mail aria-hidden="true" />
              {access.invited_at ? t('section.resend') : t('section.invite')}
            </Button>
            <Button size="sm" variant="ghost" aria-label={t('section.revoke')} onClick={() => setRemoving(true)}>
              <Trash2 aria-hidden="true" />
            </Button>
          </>
        )}
      </div>
      <ConfirmDialog
        open={removing}
        onOpenChange={(open) => !open && setRemoving(false)}
        title={t('section.revokeTitle', { name: title })}
        description={t('section.revokeDescription')}
        confirmLabel={t('section.revoke')}
        cancelLabel={t('section.cancel')}
        variant="destructive"
        pending={revoke.isPending}
        onConfirm={() => revoke.mutate()}
      />
    </li>
  )
}

function GrantDialog({ personId, onClose }: { personId: string; onClose: () => void }) {
  const t = useModuleTranslation(CUSTOMER_PORTAL_KEY)
  const { i18n } = useTranslation()
  const companies = useLinkedCompanies(personId, true)
  const roles = usePortalRoles()
  const invalidate = useInvalidatePortal()
  const notifyKnown = useNotifyKnown()
  const available = (companies.data ?? []).filter((company) => !company.has_access)
  const [companyId, setCompanyId] = useState<string | null>(null)
  const [role, setRole] = useState('admin')
  const [invite, setInvite] = useState(true)
  const chosen = companyId ?? available[0]?.id ?? null
  const grant = useMutation({
    mutationFn: () => portalApi.grant({ person_id: personId, company_id: chosen ?? '', role, invite }),
    onSuccess: () => {
      notifySuccess(invite ? t('section.grantedInvited') : t('section.granted'))
      void invalidate()
      onClose()
    },
    onError: notifyKnown,
  })
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogForm
          title={t('grant.title')}
          description={t('grant.description')}
          cancelLabel={t('section.cancel')}
          submitLabel={grant.isPending ? t('grant.saving') : t('grant.submit')}
          onCancel={onClose}
          pending={grant.isPending}
          submitDisabled={!chosen || grant.isPending}
          onSubmit={(event) => {
            event.preventDefault()
            if (chosen) grant.mutate()
          }}
        >
          {companies.isPending ? (
            <Skeleton className="h-9 w-full" />
          ) : available.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('grant.noCompany')}</p>
          ) : (
            <Field id="portal-company" label={t('grant.company')}>
              <NativeSelect id="portal-company" value={chosen ?? ''} onValueChange={setCompanyId}>
                {available.map((company) => (
                  <option key={company.id} value={company.id}>
                    {company.name}
                  </option>
                ))}
              </NativeSelect>
            </Field>
          )}
          <Field id="portal-role" label={t('section.role')} description={t('grant.roleHelp')}>
            <NativeSelect id="portal-role" value={role} onValueChange={setRole}>
              {(roles.data ?? []).map((item) => (
                <option key={item.key} value={item.key}>
                  {roleLabel(roles.data ?? [], item.key, i18n.language)}
                </option>
              ))}
            </NativeSelect>
          </Field>
          <ToggleField label={t('grant.invite')} description={t('grant.inviteHelp')} checked={invite} onCheckedChange={setInvite} />
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}

function BulkDialog({ companyId, onClose }: { companyId: string; onClose: () => void }) {
  const t = useModuleTranslation(CUSTOMER_PORTAL_KEY)
  const { i18n } = useTranslation()
  const roles = usePortalRoles()
  const invalidate = useInvalidatePortal()
  const notifyKnown = useNotifyKnown()
  const [role, setRole] = useState('admin')
  const [invite, setInvite] = useState(true)
  const [everyCompany, setEveryCompany] = useState(false)
  const run = useMutation({
    mutationFn: () =>
      portalApi.bulk({ company_ids: everyCompany ? [] : [companyId], all_companies: everyCompany, role, invite }),
    onSuccess: (summary) => {
      if (summary.queued) {
        notifySuccess(t('bulk.queued'))
      } else {
        notifySuccess(
          t('bulk.done', {
            granted: summary.granted,
            invited: summary.invited,
            already: summary.already,
            withoutEmail: summary.without_email,
            failed: summary.failed,
          }),
        )
      }
      void invalidate()
      onClose()
    },
    onError: notifyKnown,
  })
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogForm
          title={t('bulk.title')}
          description={t('bulk.description')}
          cancelLabel={t('section.cancel')}
          submitLabel={run.isPending ? t('grant.saving') : t('bulk.submit')}
          onCancel={onClose}
          pending={run.isPending}
          submitDisabled={run.isPending}
          onSubmit={(event) => {
            event.preventDefault()
            run.mutate()
          }}
        >
          <Field id="portal-bulk-role" label={t('section.role')} description={t('grant.roleHelp')}>
            <NativeSelect id="portal-bulk-role" value={role} onValueChange={setRole}>
              {(roles.data ?? []).map((item) => (
                <option key={item.key} value={item.key}>
                  {roleLabel(roles.data ?? [], item.key, i18n.language)}
                </option>
              ))}
            </NativeSelect>
          </Field>
          <ToggleField label={t('grant.invite')} description={t('grant.inviteHelp')} checked={invite} onCheckedChange={setInvite} />
          <ToggleField
            label={t('bulk.everyCompany')}
            description={t('bulk.everyCompanyHelp')}
            checked={everyCompany}
            onCheckedChange={setEveryCompany}
          />
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
