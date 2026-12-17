import { useQuery } from '@tanstack/react-query'
import { Bot, CheckCircle2, CircleAlert, Clock, MessageCircleQuestion, Users } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { Badge, type BadgeTone } from '@/components/ui/badge'
import type { RecordSlotProps } from '@/kernel/modules/slots'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import { AI_AGENTS_KEY, agentsApi, agentsKeys, type CopilotState } from './api'
import { AI_KEY, runErrorText } from '../api'
import { AGENT_APPROVALS_ANCHOR } from './slots'
import { Spinner } from '@/components/ui/spinner'

const REFRESH_MS = 5_000
const WAITING_REFRESH_MS = 30_000
const QUEUE_WINDOW_MS = 10 * 60_000

type Phase = 'queued' | 'running' | 'waiting' | 'waiting_reply' | 'resolved' | 'handoff' | 'failed'

const PHASES: Record<Phase, { tone: BadgeTone; icon: ReactNode }> = {
  queued: { tone: 'neutral', icon: <Clock aria-hidden="true" /> },
  running: { tone: 'primary', icon: <Spinner /> },
  waiting: { tone: 'warning', icon: <Clock aria-hidden="true" /> },
  waiting_reply: { tone: 'neutral', icon: <MessageCircleQuestion aria-hidden="true" /> },
  resolved: { tone: 'success', icon: <CheckCircle2 aria-hidden="true" /> },
  handoff: { tone: 'warning', icon: <Users aria-hidden="true" /> },
  failed: { tone: 'destructive', icon: <CircleAlert aria-hidden="true" /> },
}

function recent(createdAt: unknown): boolean {
  if (typeof createdAt !== 'string') return false
  const created = Date.parse(createdAt)
  return Number.isFinite(created) && Date.now() - created < QUEUE_WINDOW_MS
}

function phaseOf(state: CopilotState | undefined, createdAt: unknown): Phase | null {
  const run = state?.last_run
  if (!run) return state?.available && state.mode === 'autonomous' && recent(createdAt) ? 'queued' : null
  if (run.status === 'running') return 'running'
  if (run.status === 'waiting') return 'waiting'
  if (run.status === 'failed') return 'failed'
  if (run.result?.outcome === 'resolved') return 'resolved'
  if (run.result?.outcome === 'handoff') return 'handoff'
  if (run.result?.outcome === 'waiting_reply') return 'waiting_reply'
  return null
}

export function AgentStatus({ recordType, record }: RecordSlotProps) {
  const t = useModuleTranslation(AI_AGENTS_KEY)
  const translate = useModuleTranslation(AI_KEY)
  const formatting = useRecordFormatting()
  const createdAt = record.created_at
  const { data } = useQuery({
    queryKey: agentsKeys.copilot(recordType, record.id),
    queryFn: () => agentsApi.copilot(recordType, record.id),
    refetchInterval: (query) => {
      const phase = phaseOf(query.state.data, createdAt)
      if (phase === 'queued' || phase === 'running') return REFRESH_MS
      return phase === 'waiting' ? WAITING_REFRESH_MS : false
    },
  })
  const phase = phaseOf(data, createdAt)
  if (!phase) return null
  const run = data?.last_run
  const { tone, icon } = PHASES[phase]
  const detail = phase === 'failed' ? runErrorText(run?.error, translate) : run?.result?.summary
  return (
    <section
      aria-label={t('status.label')}
      aria-live="polite"
      className="grid gap-1.5 rounded-md border bg-muted/30 px-3 py-2 max-md:gap-1"
    >
      <div className="flex flex-wrap items-center gap-2">
        <Bot aria-hidden="true" className="size-4 text-muted-foreground" />
        <Badge tone={tone} icon={icon}>
          {t(`status.phases.${phase}`)}
        </Badge>
        {run && (
          <span className="text-xs text-muted-foreground max-md:hidden">
            {t('status.meta', { agent: run.agent_name, date: formatDateTime(run.finished_at ?? run.started_at, formatting) })}
          </span>
        )}
        <span className="ms-auto flex items-center gap-3 text-xs">
          {phase === 'waiting' && (
            <Link to={{ search: '?tab=ai.assistant', hash: AGENT_APPROVALS_ANCHOR }} className="font-medium text-primary underline-offset-4 hover:underline">
              {t('status.openApprovals')}
            </Link>
          )}
          {run && (
            <Link to={{ search: '?tab=ai.assistant' }} className="text-muted-foreground underline-offset-4 hover:underline">
              <span className="max-md:hidden">{t('status.details')}</span>
              <span className="md:hidden">{t('status.detailsShort')}</span>
            </Link>
          )}
        </span>
      </div>
      {detail?.trim() && <p className="line-clamp-2 whitespace-pre-line text-sm max-md:line-clamp-1">{detail}</p>}
    </section>
  )
}
