import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import {
  APPROVALS_MANAGE_PERMISSION,
  APPROVALS_SETTINGS_PATH,
  APPROVER_KINDS,
  approvalsApi,
  approvalsKeys,
  entityLabel,
  useApprovalPolicies,
  useEntities,
  useOrganizationUsers,
  useRoles,
  type ApprovalPolicy,
  type ApproverKind,
} from '@/sdk'

export interface AgentApproverFieldProps {
  recordType: string
  moment: string
  required: boolean
  saveRef: { current: (() => Promise<void>) | null }
}

interface Approver {
  kind: ApproverKind
  userId: string
  roleId: string
}

function managedPolicyKey(moment: string, recordType: string): string {
  return `${moment}_${recordType}`.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '')
}

function approverOf(policy: ApprovalPolicy | undefined): Approver {
  const step = policy?.steps[0]
  return {
    kind: step?.approver_kind ?? 'owner_team_manager',
    userId: step?.approver_user_id ?? '',
    roleId: step?.approver_role_id ?? '',
  }
}

function sameApprover(left: Approver, right: Approver): boolean {
  return left.kind === right.kind && left.userId === right.userId && left.roleId === right.roleId
}

export function AgentApproverField({ recordType, moment, required, saveRef }: AgentApproverFieldProps) {
  const { t, i18n } = useTranslation('approvals')
  const { hasPermission } = useSession()
  const canManage = hasPermission(APPROVALS_MANAGE_PERMISSION)
  const queryClient = useQueryClient()
  const policies = useApprovalPolicies(required && canManage)
  const entities = useEntities()
  const users = useOrganizationUsers()
  const roles = useRoles()
  const key = managedPolicyKey(moment, recordType)
  const covering = useMemo(
    () => (policies.data ?? []).filter((policy) => policy.moment === moment && policy.record_type === recordType && policy.is_active),
    [policies.data, moment, recordType],
  )
  const managed = (policies.data ?? []).find((policy) => policy.key === key)
  const others = covering.filter((policy) => policy.key !== key)
  const editable = canManage && others.length === 0 && (!managed || managed.steps.length === 1)
  const initial = useMemo(() => approverOf(managed), [managed])
  const [edited, setEdited] = useState<Approver | null>(null)
  const approver = edited ?? initial
  const setApprover = (change: (current: Approver) => Approver) => setEdited(change(approver))
  const typeLabel = entityLabel(
    (entities.data ?? []).find((entity) => entity.record_type === recordType),
    i18n.language,
    recordType,
  )

  useEffect(() => {
    saveRef.current =
      required && editable && policies.isSuccess
        ? async () => {
            if ((approver.kind === 'user' && !approver.userId) || (approver.kind === 'role' && !approver.roleId)) {
              throw new Error(t('agentApprover.choose'))
            }
            if (managed && managed.is_active && sameApprover(approver, initial)) return
            const request = {
              name: t('agentApprover.policyName', { type: typeLabel }),
              description: null,
              record_type: recordType,
              moment,
              target_id: null,
              condition_kind: 'always' as const,
              condition_filter: null,
              condition_formula: null,
              locked_fields: managed?.locked_fields ?? [],
              due_hours: managed?.due_hours ?? null,
              is_active: true,
              steps: [
                {
                  name: null,
                  approver_kind: approver.kind,
                  approver_user_id: approver.kind === 'user' ? approver.userId : null,
                  approver_role_id: approver.kind === 'role' ? approver.roleId : null,
                  rule: 'any' as const,
                },
              ],
            }
            if (managed) await approvalsApi.updatePolicy(managed.id, request, managed.updated_at)
            else await approvalsApi.createPolicy({ ...request, key })
            await queryClient.invalidateQueries({ queryKey: approvalsKeys.policies() })
          }
        : null
    return () => {
      saveRef.current = null
    }
  }, [approver, editable, initial, key, managed, moment, policies.isSuccess, queryClient, recordType, required, saveRef, t, typeLabel])

  if (!required || (canManage && policies.isPending)) return null

  if (!editable) {
    const names = others.map((policy) => policy.name).join(', ')
    return (
      <div className="grid gap-1 rounded-md border bg-muted/40 p-3 text-sm">
        <p className="font-medium">{t('agentApprover.title')}</p>
        <p className="text-muted-foreground">
          {!canManage
            ? t('agentApprover.noPermission')
            : others.length > 0
              ? t('agentApprover.advanced', { names })
              : t('agentApprover.multiStep')}
        </p>
        {canManage && (
          <Link to={APPROVALS_SETTINGS_PATH} className="text-primary underline-offset-4 hover:underline">
            {t('agentApprover.openPolicies')}
          </Link>
        )}
      </div>
    )
  }

  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <Field label={t('agentApprover.title')} description={t('agentApprover.help', { type: typeLabel })}>
        {(control) => (
          <NativeSelect
            {...control}
            value={approver.kind}
            onValueChange={(value) => setApprover((current) => ({ ...current, kind: value as ApproverKind }))}
          >
            {APPROVER_KINDS.map((kind) => (
              <option key={kind} value={kind}>
                {t(`approverKinds.${kind}`)}
              </option>
            ))}
          </NativeSelect>
        )}
      </Field>
      {approver.kind === 'user' && (
        <Field label={t('form.approverUser')} required>
          {(control) => (
            <NativeSelect {...control} value={approver.userId} onValueChange={(value) => setApprover((current) => ({ ...current, userId: value }))}>
              <option value="">{t('form.choose')}</option>
              {(users.data ?? []).map((user) => (
                <option key={user.id} value={user.id}>
                  {user.display_name}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
      )}
      {approver.kind === 'role' && (
        <Field label={t('form.approverRole')} required>
          {(control) => (
            <NativeSelect {...control} value={approver.roleId} onValueChange={(value) => setApprover((current) => ({ ...current, roleId: value }))}>
              <option value="">{t('form.choose')}</option>
              {(roles.data ?? []).map((role) => (
                <option key={role.id} value={role.id}>
                  {role.name}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
      )}
    </div>
  )
}
