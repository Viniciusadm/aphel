import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { SetupStep } from '@/components/ui/setup-step'
import { entityLabel, useApprovalPolicies, useEntities } from '@/sdk'

const MOMENT = 'ai_agent_action'

export function AgentApprovalStep({ approvalRecordTypes }: { approvalRecordTypes: string[] }) {
  const { t, i18n } = useTranslation('approvals')
  const needed = approvalRecordTypes.length > 0
  const policies = useApprovalPolicies(needed)
  const entities = useEntities()
  if (!needed) return null
  if (policies.isPending) return <SetupStep state="loading" title={t('agentApprover.step.title')} />
  if (policies.isError) return null
  const missing = approvalRecordTypes.filter(
    (recordType) => !policies.data.some((policy) => policy.is_active && policy.moment === MOMENT && policy.record_type === recordType),
  )
  const label = (recordType: string) =>
    entityLabel((entities.data ?? []).find((entity) => entity.record_type === recordType), i18n.language, recordType)
  return (
    <SetupStep
      state={missing.length === 0 ? 'done' : 'todo'}
      title={t('agentApprover.step.title')}
      detail={missing.length === 0 ? t('agentApprover.step.ready') : t('agentApprover.step.missing', { types: missing.map(label).join(', ') })}
      action={
        missing.length > 0 && (
          <Button asChild size="sm" variant="outline">
            <Link to="?tab=agents">{t('agentApprover.step.configure')}</Link>
          </Button>
        )
      }
    />
  )
}
