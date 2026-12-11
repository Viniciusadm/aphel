import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, GraduationCap, Loader2, Send } from 'lucide-react'
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { notifyError } from '@/components/feedback'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { teachApi, type TeachLine, type TeachProposal, type TeachReply, type TeachResult } from './teach-api'

interface Entry {
  role: 'assistant' | 'user'
  text: string
  sent: string
}

function ArticleView({ proposal }: { proposal: TeachProposal }) {
  const t = useModuleTranslation('tickets')
  if (!proposal.article.title.trim()) return null
  return (
    <section className="grid gap-1 rounded-md border bg-card p-3 text-sm" aria-label={t('teach.article')}>
      <h4 className="font-semibold">{t('teach.newArticle', { title: proposal.article.title })}</h4>
      {proposal.article.summary.trim() && <p className="text-muted-foreground">{proposal.article.summary}</p>}
      <details>
        <summary className="cursor-pointer select-none text-primary">{t('teach.readArticle')}</summary>
        <p className="mt-2 whitespace-pre-line">{proposal.article.body}</p>
      </details>
    </section>
  )
}

function ProposalView({ proposal }: { proposal: TeachProposal }) {
  const t = useModuleTranslation('tickets')
  const service = proposal.service
  if (proposal.existing_service_id) {
    return (
      <div className="grid gap-3">
      <section className="grid gap-2 rounded-md border bg-card p-3 text-sm" aria-label={t('teach.service')}>
        <h4 className="font-semibold">{t('teach.useExisting', { name: proposal.existing_service_name })}</h4>
        {service.ai_instructions.trim() && (
          <p>
            <span className="text-muted-foreground">{t('teach.addInstructions')} </span>
            {service.ai_instructions}
          </p>
        )}
      </section>
      <ArticleView proposal={proposal} />
      </div>
    )
  }
  return (
    <div className="grid gap-3">
      <section className="grid gap-2 rounded-md border bg-card p-3 text-sm" aria-label={t('teach.service')}>
        <h4 className="font-semibold">{t('teach.newService', { name: service.name })}</h4>
        {service.description.trim() && <p>{service.description}</p>}
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
          <dt className="text-muted-foreground">{t('teach.team')}</dt>
          <dd>{proposal.team_name || t('teach.noTeam')}</dd>
          <dt className="text-muted-foreground">{t('teach.priority')}</dt>
          <dd>{t(`teach.priorities.${service.default_priority}`, { defaultValue: service.default_priority })}</dd>
          <dt className="text-muted-foreground">{t('teach.mode')}</dt>
          <dd>{t(`teach.modes.${service.execution_mode}`, { defaultValue: service.execution_mode })}</dd>
        </dl>
        {service.required_info.length > 0 && (
          <div>
            <p className="text-muted-foreground">{t('teach.requiredInfo')}</p>
            <ul className="list-disc pl-5">
              {service.required_info.map((item) => (
                <li key={item}>{item}</li>
              ))}
            </ul>
          </div>
        )}
        {service.tasks.length > 0 && (
          <div>
            <p className="text-muted-foreground">{t('teach.tasks')}</p>
            <ol className="list-decimal pl-5">
              {service.tasks.map((task) => (
                <li key={task}>{task}</li>
              ))}
            </ol>
          </div>
        )}
        {service.ai_instructions.trim() && (
          <p>
            <span className="text-muted-foreground">{t('teach.instructions')} </span>
            {service.ai_instructions}
          </p>
        )}
      </section>
      <ArticleView proposal={proposal} />
    </div>
  )
}

function DoneView({ result, proposal }: { result: TeachResult; proposal: TeachProposal }) {
  const t = useModuleTranslation('tickets')
  const name = proposal.existing_service_id ? proposal.existing_service_name : proposal.service.name
  return (
    <div className="grid justify-items-center gap-3 py-4 text-center">
      <CheckCircle2 className="size-10 text-success" aria-hidden="true" />
      <p className="font-semibold">{t('teach.doneTitle')}</p>
      <ul className="grid gap-1 text-sm">
        {result.service_created ? (
          <li>{t('teach.doneService', { name })}</li>
        ) : (
          proposal.service.ai_instructions.trim() && <li>{t('teach.doneExisting', { name })}</li>
        )}
        {result.article_id && <li>{t('teach.doneArticle', { title: proposal.article.title })}</li>}
        <li>{t('teach.doneTicket', { name })}</li>
      </ul>
      <p className="max-w-prose text-sm text-muted-foreground">{t('teach.doneNext')}</p>
    </div>
  )
}

function lineOf(entry: Entry): TeachLine {
  return { role: entry.role, text: entry.sent }
}

export function TeachDialog({
  ticketId,
  open,
  onOpenChange,
  gap = null,
}: {
  ticketId: string
  open: boolean
  onOpenChange: (open: boolean) => void
  gap?: string | null
}) {
  const t = useModuleTranslation('tickets')
  const queryClient = useQueryClient()
  const [entries, setEntries] = useState<Entry[]>([])
  const [reply, setReply] = useState<TeachReply | null>(null)
  const [draft, setDraft] = useState('')
  const [result, setResult] = useState<TeachResult | null>(null)
  const started = useRef(false)
  const bottom = useRef<HTMLDivElement>(null)

  const converse = useMutation({
    mutationFn: (lines: TeachLine[]) => teachApi.converse(ticketId, lines, gap),
    onSuccess: (answer) => {
      setReply(answer)
      const sent = answer.proposal ? `${answer.message}\n\n${JSON.stringify(answer.proposal)}` : answer.message
      setEntries((current) => [...current, { role: 'assistant', text: answer.message, sent }])
    },
    onError: (error) => notifyError(error),
  })
  const apply = useMutation({
    mutationFn: (proposal: TeachProposal) => teachApi.apply(ticketId, proposal),
    onSuccess: (done) => {
      setResult(done)
      void queryClient.invalidateQueries()
    },
    onError: (error) => notifyError(error),
  })

  useEffect(() => {
    if (!open || started.current) return
    started.current = true
    converse.mutate([])
  }, [open, converse])

  useEffect(() => {
    bottom.current?.scrollIntoView({ block: 'end' })
  }, [entries, converse.isPending])

  function send(text: string) {
    const answer = text.trim()
    if (!answer || converse.isPending) return
    const next: Entry[] = [...entries, { role: 'user', text: answer, sent: answer }]
    setEntries(next)
    setDraft('')
    setReply(null)
    converse.mutate(next.map(lineOf))
  }

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault()
      send(draft)
    }
  }

  function reset(next: boolean) {
    onOpenChange(next)
    if (!next) {
      started.current = false
      setEntries([])
      setReply(null)
      setDraft('')
      setResult(null)
      converse.reset()
      apply.reset()
    }
  }

  const proposal = reply?.proposal ?? null
  const busy = converse.isPending || apply.isPending

  return (
    <Dialog open={open} onOpenChange={reset}>
      <DialogContent size="xl" aria-busy={busy || undefined}>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <GraduationCap className="size-5" aria-hidden="true" />
            {t('teach.title')}
          </DialogTitle>
          <DialogDescription>{t('teach.description')}</DialogDescription>
        </DialogHeader>
        {result && proposal ? (
          <DoneView result={result} proposal={proposal} />
        ) : (
          <div className="grid gap-3" aria-live="polite">
            {entries.map((entry, index) => (
              <div key={index} className={entry.role === 'user' ? 'flex justify-end' : 'flex justify-start'}>
                <p
                  className={
                    entry.role === 'user'
                      ? 'max-w-[85%] whitespace-pre-line rounded-lg bg-primary px-3 py-2 text-sm text-primary-foreground'
                      : 'max-w-[85%] whitespace-pre-line rounded-lg bg-muted px-3 py-2 text-sm'
                  }
                >
                  {entry.text}
                </p>
              </div>
            ))}
            {converse.isPending && (
              <p className="flex items-center gap-2 text-sm text-muted-foreground">
                <Loader2 className="size-4 animate-spin" aria-hidden="true" />
                {t(entries.length === 0 ? 'teach.reading' : 'teach.thinking')}
              </p>
            )}
            {converse.isError && !converse.isPending && (
              <Alert className="flex flex-wrap items-center justify-between gap-2">
                <span>{t('teach.failed')}</span>
                <Button size="sm" variant="outline" onClick={() => converse.mutate(entries.map(lineOf))}>
                  {t('teach.retry')}
                </Button>
              </Alert>
            )}
            {proposal && <ProposalView proposal={proposal} />}
            {reply && !proposal && reply.options.length > 0 && (
              <div className="flex flex-wrap gap-2">
                {reply.options.map((option) => (
                  <Button key={option} size="sm" variant="outline" disabled={busy} onClick={() => send(option)}>
                    {option}
                  </Button>
                ))}
              </div>
            )}
            <div ref={bottom} />
          </div>
        )}
        <DialogFooter className="flex-col items-stretch sm:flex-col sm:items-stretch">
          {result ? (
            <Button onClick={() => reset(false)}>{t('teach.close')}</Button>
          ) : (
            <>
              <div className="flex items-end gap-2">
                <Textarea
                  value={draft}
                  rows={2}
                  disabled={busy || entries.length === 0}
                  placeholder={t(proposal ? 'teach.changePlaceholder' : 'teach.answerPlaceholder')}
                  aria-label={t(proposal ? 'teach.changePlaceholder' : 'teach.answerPlaceholder')}
                  onChange={(event) => setDraft(event.target.value)}
                  onKeyDown={onKeyDown}
                />
                <Button size="icon" variant="outline" aria-label={t('teach.send')} disabled={busy || !draft.trim()} onClick={() => send(draft)}>
                  <Send aria-hidden="true" />
                </Button>
              </div>
              <div className="flex flex-wrap justify-end gap-2">
                {!proposal && entries.length > 1 && (
                  <Button variant="ghost" disabled={busy} onClick={() => send(t('teach.finishNow'))}>
                    {t('teach.finish')}
                  </Button>
                )}
                {proposal && (
                  <Button disabled={busy} onClick={() => apply.mutate(proposal)}>
                    {apply.isPending ? <Loader2 className="animate-spin" aria-hidden="true" /> : <CheckCircle2 aria-hidden="true" />}
                    {t(proposal.existing_service_id ? 'teach.applyExisting' : 'teach.apply')}
                  </Button>
                )}
              </div>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function TeachCard({
  recordId,
  serviceMissing,
  doubtfulFields,
  gap,
}: {
  recordType: string
  recordId: string
  serviceMissing: boolean
  doubtfulFields: string[]
  gap: string | null
}) {
  const t = useModuleTranslation('tickets')
  const [open, setOpen] = useState(false)
  const doubt = doubtfulFields.includes('service_id')
  if (!serviceMissing && !doubt && !gap) return null
  const reason = serviceMissing ? 'card' : doubt ? 'doubt' : 'gap'
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-primary/30 bg-primary/5 p-3">
      <div className="grid gap-0.5 text-sm">
        <p className="font-medium">{t(`teach.${reason}Title`)}</p>
        <p className="text-muted-foreground">{t(`teach.${reason}Description`)}</p>
      </div>
      <Button size="sm" onClick={() => setOpen(true)}>
        <GraduationCap aria-hidden="true" />
        {t('teach.open')}
      </Button>
      <TeachDialog ticketId={recordId} open={open} onOpenChange={setOpen} gap={gap} />
    </div>
  )
}

export function TeachReviewButton({ recordId, fieldKey }: { recordType: string; recordId: string; fieldKey: string }) {
  const t = useModuleTranslation('tickets')
  const [open, setOpen] = useState(false)
  if (fieldKey !== 'service_id') return null
  return (
    <>
      <Button size="sm" variant="ghost" onClick={() => setOpen(true)}>
        <GraduationCap aria-hidden="true" />
        {t('teach.open')}
      </Button>
      <TeachDialog ticketId={recordId} open={open} onOpenChange={setOpen} />
    </>
  )
}
