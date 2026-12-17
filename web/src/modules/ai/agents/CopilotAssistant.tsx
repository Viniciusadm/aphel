import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Bot, Copy, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { useSession } from '@/app/session/session-context'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting, type RecordAssistantProps } from '@/sdk'
import { WhyPanel } from './WhyPanel'
import { AI_KEY, runErrorText } from '../api'
import { AI_AGENTS_KEY, USE_PERMISSION, agentsApi, agentsKeys, useCopilot, type CopilotRun } from './api'
import { Spinner } from '@/components/ui/spinner'

function CopyButton({ text }: { text: string }) {
  const t = useModuleTranslation(AI_AGENTS_KEY)
  return (
    <Button
      type="button"
      size="sm"
      variant="ghost"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text)
          notifySuccess(t('copilot.copied'))
        } catch (error) {
          notifyError(error)
        }
      }}
    >
      <Copy aria-hidden="true" />
      {t('copilot.copy')}
    </Button>
  )
}

function RunView({ run }: { run: CopilotRun }) {
  const t = useModuleTranslation(AI_AGENTS_KEY)
  const translate = useModuleTranslation(AI_KEY)
  const formatting = useRecordFormatting()
  const output = run.output
  return (
    <div className="grid gap-4">
      <p className="text-xs text-muted-foreground">
        {t('copilot.lastRun', { date: formatDateTime(run.started_at, formatting), agent: run.agent_name })}
      </p>
      {run.status === 'failed' && <Alert className="text-destructive">{t('copilot.failed', { error: runErrorText(run.error, translate) })}</Alert>}
      {run.status === 'waiting' && <Alert>{t('copilot.waiting')}</Alert>}
      {run.result && (
        <section className="grid gap-2" aria-label={t('copilot.autonomous')}>
          <h4 className="flex items-center gap-2 text-sm font-semibold">
            {t('copilot.autonomous')}
            <Badge variant={run.result.outcome === 'resolved' ? 'secondary' : 'outline'}>{t(`copilot.outcomes.${run.result.outcome}`, { defaultValue: run.result.outcome })}</Badge>
          </h4>
          <p className="whitespace-pre-line text-sm">{run.result.summary}</p>
          {run.result.note.trim() && <p className="whitespace-pre-line rounded-md border bg-muted/40 p-3 text-sm">{run.result.note}</p>}
        </section>
      )}
      {output && (
        <>
          <section className="grid gap-1" aria-label={t('copilot.summary')}>
            <h4 className="text-sm font-semibold">{t('copilot.summary')}</h4>
            <p className="whitespace-pre-line text-sm">{output.summary}</p>
          </section>
          <section className="grid gap-1" aria-label={t('copilot.reply')}>
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-sm font-semibold">{t('copilot.reply')}</h4>
              {output.reply.trim() && <CopyButton text={output.reply} />}
            </div>
            {output.reply.trim() ? (
              <>
                <p className="whitespace-pre-line rounded-md border bg-muted/40 p-3 text-sm">{output.reply}</p>
                <p className="text-xs text-muted-foreground">{t('copilot.replyHint')}</p>
              </>
            ) : (
              <p className="text-sm text-muted-foreground">{t('copilot.noReply')}</p>
            )}
          </section>
          <section className="grid gap-1" aria-label={t('copilot.missing')}>
            <h4 className="text-sm font-semibold">{t('copilot.missing')}</h4>
            {output.missing_information.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('copilot.noMissing')}</p>
            ) : (
              <ul className="grid gap-1.5">
                {output.missing_information.map((item) => (
                  <li key={item.item} className="grid gap-0.5 rounded-md border px-3 py-2 text-sm">
                    <span className="font-medium">{item.item}</span>
                    <span className="text-muted-foreground">{t('copilot.ask', { question: item.question })}</span>
                  </li>
                ))}
              </ul>
            )}
          </section>
          {output.next_steps.length > 0 && (
            <section className="grid gap-1" aria-label={t('copilot.nextSteps')}>
              <h4 className="text-sm font-semibold">{t('copilot.nextSteps')}</h4>
              <ol className="grid list-decimal gap-1 pl-5 text-sm">
                {output.next_steps.map((step) => (
                  <li key={step.title}>
                    <span className="font-medium">{step.title}</span>
                    {step.reason && <span className="text-muted-foreground"> — {step.reason}</span>}
                  </li>
                ))}
              </ol>
            </section>
          )}
        </>
      )}
      {run.steps.length > 0 && (
        <details className="text-sm">
          <summary className="cursor-pointer select-none text-muted-foreground">{t('copilot.steps', { count: run.steps.length })}</summary>
          <ol className="mt-2 grid gap-1">
            {run.steps.map((step) => (
              <li key={step.position} className="flex flex-wrap items-center gap-2 text-xs">
                <span>{step.kind === 'tool' ? t('copilot.stepTool', { tool: step.tool_label ?? step.tool ?? '' }) : t('copilot.stepModel')}</span>
                <Badge variant={step.status === 'done' || step.status === 'approved' ? 'secondary' : 'destructive'}>
                  {t(`copilot.stepStatus.${step.status}`, { defaultValue: step.status })}
                </Badge>
                <span className="text-muted-foreground">{step.duration_ms} ms</span>
                {step.model && <span className="text-muted-foreground">{step.model}</span>}
                {step.error && <span className="text-destructive">{t(`copilot.stepErrors.${step.error}`, { defaultValue: runErrorText(step.error, translate) })}</span>}
              </li>
            ))}
          </ol>
        </details>
      )}
    </div>
  )
}

export function CopilotAssistant({ fallback: Fallback, ...props }: RecordAssistantProps) {
  const { recordType, recordId } = props
  const t = useModuleTranslation(AI_AGENTS_KEY)
  const { hasPermission } = useSession()
  const state = useCopilot(recordType, recordId)
  const queryClient = useQueryClient()
  const [agentId, setAgentId] = useState<string | null>(null)
  const analyze = useMutation({
    mutationFn: () => agentsApi.run(recordType, recordId, agentId),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: agentsKeys.copilot(recordType, recordId) }),
    onError: (error) => notifyError(error),
  })

  if (!hasPermission(USE_PERMISSION)) return <Fallback {...props} />
  if (state.isPending) return <Skeleton className="h-32 w-full" />
  if (state.isError) return <ErrorState onRetry={() => void state.refetch()} />
  const copilot = state.data
  if (copilot.reason === 'no_agent' && !copilot.last_run) {
    return (
      <div className="grid gap-4">
        <WhyPanel checks={copilot.checks} recordType={recordType} recordId={recordId} />
        <Fallback {...props} />
      </div>
    )
  }
  if (copilot.reason === 'manual_mode') {
    return (
      <div className="grid gap-4">
        <EmptyState icon={Bot} title={t('copilot.manualTitle')} description={t('copilot.manualDescription')} />
        <WhyPanel checks={copilot.checks} recordType={recordType} recordId={recordId} />
      </div>
    )
  }
  if (copilot.reason === 'ai_not_configured') {
    return (
      <div className="grid gap-4">
        <EmptyState icon={Sparkles} title={t('copilot.notConfiguredTitle')} description={t('copilot.notConfiguredDescription')} />
        <WhyPanel checks={copilot.checks} recordType={recordType} recordId={recordId} />
      </div>
    )
  }
  const run = analyze.data ?? copilot.last_run
  const gap = run?.result?.outcome === 'handoff' ? run.result.note || run.result.summary : null

  return (
    <section className="grid gap-4" aria-label={t('copilot.title')} aria-busy={analyze.isPending || undefined}>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <p className="max-w-prose text-sm text-muted-foreground">{t(copilot.mode === 'autonomous' ? 'copilot.introAutonomous' : 'copilot.intro')}</p>
        <div className="flex flex-wrap items-end gap-2">
          {copilot.agents.length > 1 && (
            <Field label={t('copilot.agent')} inline>
              {(control) => (
                <NativeSelect {...control} value={agentId ?? copilot.agents[0].id} onValueChange={setAgentId}>
                  {copilot.agents.map((agent) => (
                    <option key={agent.id} value={agent.id}>
                      {agent.name}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
          )}
          <Button size="sm" disabled={!copilot.available || analyze.isPending} onClick={() => analyze.mutate()}>
            {analyze.isPending ? <Spinner /> : <Sparkles aria-hidden="true" />}
            {analyze.isPending ? t('copilot.analyzing') : run ? t('copilot.reanalyze') : t('copilot.analyze')}
          </Button>
        </div>
      </div>
      <WhyPanel checks={copilot.checks} recordType={recordType} recordId={recordId} gap={gap} />
      {!copilot.available && <Alert>{t('copilot.unavailable')}</Alert>}
      {run && <RunView run={run} />}
    </section>
  )
}
