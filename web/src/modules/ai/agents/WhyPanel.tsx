import { Link } from 'react-router'
import { SetupStep } from '@/components/ui/setup-step'
import { Slot } from '@/kernel/modules/Slot'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { AI_PATH } from '../api'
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

function titleKey(check: CopilotCheck): string {
  if (check.key === 'mode') return `copilot.why.mode.${check.detail ?? 'assisted'}`
  return `copilot.why.${check.key}.${check.ok ? 'ok' : 'missing'}`
}

export function WhyPanel({ checks, recordType, recordId }: { checks: CopilotCheck[]; recordType: string; recordId: string }) {
  const t = useModuleTranslation(AI_AGENTS_KEY)
  if (checks.length === 0) return null
  const blocked = checks.some((check) => !check.ok)
  const withoutService = checks.some((check) => check.key === 'service' && !check.ok)
  return (
    <>
    {withoutService && <Slot name="ai.record.teach" props={{ recordType, recordId }} />}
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
