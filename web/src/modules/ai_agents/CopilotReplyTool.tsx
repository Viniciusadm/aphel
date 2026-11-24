import { useQueries } from '@tanstack/react-query'
import { Bot } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import type { SlotProps } from '@/kernel/modules/slots'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import { AI_AGENTS_KEY, agentsApi, agentsKeys } from './api'

const MAX_RECORDS = 3

export function CopilotReplyTool({ records, value, onChange }: SlotProps<'composer.tools'>) {
  const t = useModuleTranslation(AI_AGENTS_KEY)
  const formatting = useRecordFormatting()
  const targets = (records ?? []).slice(0, MAX_RECORDS)
  const states = useQueries({
    queries: targets.map((record) => ({
      queryKey: agentsKeys.copilot(record.recordType, record.recordId),
      queryFn: () => agentsApi.copilot(record.recordType, record.recordId),
      staleTime: 30_000,
      retry: false,
    })),
  })
  const run = states
    .map((state) => state.data?.last_run)
    .filter((candidate) => candidate?.status === 'done' && candidate.output?.reply.trim())
    .sort((left, right) => (right?.started_at ?? '').localeCompare(left?.started_at ?? ''))[0]
  if (!run?.output) return null
  const reply = run.output.reply.trim()
  return (
    <Button
      type="button"
      size="sm"
      variant="ghost"
      title={t('reply.from', { agent: run.agent_name, date: formatDateTime(run.started_at, formatting) })}
      onClick={() => onChange(value.trim() ? `${value.trimEnd()}\n\n${reply}` : reply)}
    >
      <Bot aria-hidden="true" />
      {t('reply.use')}
    </Button>
  )
}
