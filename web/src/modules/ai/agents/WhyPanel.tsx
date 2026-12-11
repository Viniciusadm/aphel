import { Link } from 'react-router'
import { SetupStep } from '@/components/ui/setup-step'
import { Slot } from '@/kernel/modules/Slot'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { AI_PATH } from '../api'
import { useRecordDecisions, type AiDecision } from '../fields/api'
import { AI_AGENTS_KEY, type CopilotCheck } from './api'

const SERVICES_PATH = '/settings/services'

const LINKS: Record<string, string> = {
  service: '',
  mode: SERVICES_PATH,
  agent: `${AI_PATH}?tab=agents`,
  model: `${AI_PATH}?tab=connection`,
  autonomous_model: `${AI_PATH}?tab=connection`,
  approver: `${AI_PATH}?tab=agents`,
}

const DOUBTFUL = new Set(['suggested', 'not_found'])

function doubtful(decisions: AiDecision[]): string[] {
  const latest = new Map<string, AiDecision>()
  for (const decision of decisions) {
    const current = latest.get(decision.field_key)
    if (!current || decision.created_at > current.created_at) latest.set(decision.field_key, decision)
  }
  return [...latest.values()].filter((decision) => DOUBTFUL.has(decision.status)).map((decision) => decision.field_key)
}

function titleKey(check: CopilotCheck): string {
  if (check.key === 'mode') return `copilot.why.mode.${check.detail ?? 'assisted'}`
  return `copilot.why.${check.key}.${check.ok ? 'ok' : 'missing'}`
}

export function WhyPanel({
  checks,
  recordType,
  recordId,
  gap = null,
}: {
  checks: CopilotCheck[]
  recordType: string
  recordId: string
  gap?: string | null
}) {
  const t = useModuleTranslation(AI_AGENTS_KEY)
  const decisions = useRecordDecisions(recordType, recordId)
  if (checks.length === 0) return null
  const blocked = checks.some((check) => !check.ok)
  const serviceCheck = checks.find((check) => check.key === 'service')
  const doubtfulFields = doubtful(decisions.data ?? [])
  return (
    <>
    {serviceCheck && (
      <Slot name="ai.record.teach" props={{ recordType, recordId, serviceMissing: !serviceCheck.ok, doubtfulFields, gap }} />
    )}
    <details className="rounded-md border bg-card px-3 text-sm" open={blocked}>
      <summary className="cursor-pointer select-none py-2 font-medium">{t(blocked ? 'copilot.why.titleBlocked' : 'copilot.why.title')}</summary>
      <ol className="divide-y border-t">
        {checks.map((check) => {
          const link = LINKS[check.key]
          const help = t(`${titleKey(check)}Help`, { defaultValue: '' })
          return (
            <SetupStep
              key={check.key}
              state={check.ok ? 'done' : 'todo'}
              title={t(titleKey(check), { name: check.detail ?? '' })}
              detail={help || undefined}
              action={
                !check.ok &&
                link && (
                  <Link to={link} className="text-sm text-primary underline-offset-4 hover:underline">
                    {t('copilot.why.fix')}
                  </Link>
                )
              }
            />
          )
        })}
      </ol>
    </details>
    </>
  )
}
