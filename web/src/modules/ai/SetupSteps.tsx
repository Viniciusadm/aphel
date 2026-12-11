import { Link } from 'react-router'
import { Button } from '@/components/ui/button'
import { SetupStep } from '@/components/ui/setup-step'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { useIsModuleActive } from '@/kernel/modules/registry'
import { activeLocale } from '@/lib/locale'
import { AI_KEY, useAiStatus } from './api'
import { useAgentTools, useAgents } from './agents/api'
import { aiFieldsApi, aiFieldsKeys } from './fields/api'
import { useQuery } from '@tanstack/react-query'

const KNOWLEDGE_TOOL = 'knowledge.search'

function Go({ to, label }: { to: string; label: string }) {
  return (
    <Button asChild size="sm" variant="outline">
      <Link to={to}>{label}</Link>
    </Button>
  )
}

export function ProviderStep() {
  const t = useModuleTranslation(AI_KEY)
  const status = useAiStatus()
  if (status.isPending) return <SetupStep state="loading" title={t('setup.provider.title')} />
  const ready = (status.data?.providers.length ?? 0) > 0
  return (
    <SetupStep
      state={ready ? 'done' : 'todo'}
      title={t('setup.provider.title')}
      detail={ready ? status.data?.providers.map((provider) => provider.name).join(', ') : t('setup.provider.missing')}
      action={!ready && <Go to="?tab=connection" label={t('setup.configure')} />}
    />
  )
}

export function ModelsStep() {
  const t = useModuleTranslation(AI_KEY)
  const status = useAiStatus()
  if (status.isPending) return <SetupStep state="loading" title={t('setup.models.title')} />
  const locale = activeLocale()
  const missing = (status.data?.tasks ?? []).filter((task) => task.enabled && !task.routed)
  return (
    <SetupStep
      state={missing.length === 0 ? 'done' : 'todo'}
      title={t('setup.models.title')}
      detail={
        missing.length === 0
          ? t('setup.models.ready')
          : t('setup.models.missing', { tasks: missing.map((task) => task.labels[locale] ?? task.labels['pt-BR'] ?? task.key).join(', ') })
      }
      action={missing.length > 0 && <Go to="?tab=connection" label={t('setup.configure')} />}
    />
  )
}

export function ClassificationStep() {
  const t = useModuleTranslation(AI_KEY)
  const rules = useQuery({ queryKey: aiFieldsKeys.rules(), queryFn: aiFieldsApi.rules })
  if (rules.isPending) return <SetupStep state="loading" title={t('setup.classification.title')} />
  const enabled = (rules.data ?? []).filter((rule) => rule.enabled)
  return (
    <SetupStep
      state={enabled.length > 0 ? 'done' : 'todo'}
      title={t('setup.classification.title')}
      detail={
        enabled.length > 0
          ? t('setup.classification.ready', { fields: enabled.map((rule) => `${rule.field_label} (${rule.record_label})`).join(', ') })
          : t('setup.classification.missing')
      }
      action={<Go to="?tab=classification" label={t(enabled.length > 0 ? 'setup.review' : 'setup.configure')} />}
    />
  )
}

export function AgentStep() {
  const t = useModuleTranslation(AI_KEY)
  const agents = useAgents()
  if (agents.isPending) return <SetupStep state="loading" title={t('setup.agents.title')} />
  const enabled = (agents.data ?? []).filter((agent) => agent.enabled)
  return (
    <SetupStep
      state={enabled.length > 0 ? 'done' : 'todo'}
      title={t('setup.agents.title')}
      detail={enabled.length > 0 ? enabled.map((agent) => agent.name).join(', ') : t('setup.agents.missing')}
      action={<Go to="?tab=agents" label={t(enabled.length > 0 ? 'setup.review' : 'setup.configure')} />}
    />
  )
}

export function KnowledgeToolStep() {
  const t = useModuleTranslation(AI_KEY)
  const knowledgeActive = useIsModuleActive('knowledge')
  const agents = useAgents()
  const tools = useAgentTools()
  if (!knowledgeActive) return null
  if (agents.isPending || tools.isPending) return <SetupStep state="loading" title={t('setup.knowledgeTool.title')} />
  if (!(tools.data ?? []).some((tool) => tool.key === KNOWLEDGE_TOOL)) return null
  const enabled = (agents.data ?? []).filter((agent) => agent.enabled)
  if (enabled.length === 0) return null
  const without = enabled.filter((agent) => !agent.tools.includes(KNOWLEDGE_TOOL))
  return (
    <SetupStep
      state={without.length === 0 ? 'done' : 'todo'}
      title={t('setup.knowledgeTool.title')}
      detail={
        without.length === 0
          ? t('setup.knowledgeTool.ready')
          : t('setup.knowledgeTool.missing', { agents: without.map((agent) => agent.name).join(', ') })
      }
      action={without.length > 0 && <Go to="?tab=agents" label={t('setup.configure')} />}
    />
  )
}
