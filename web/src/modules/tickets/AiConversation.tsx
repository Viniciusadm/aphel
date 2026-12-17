import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Send, type LucideIcon } from 'lucide-react'
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { notifyError } from '@/components/feedback'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import { useModuleTranslation } from '@/kernel/modules/i18n'

export interface ConversationLine {
  role: 'assistant' | 'user'
  text: string
}

export interface ConversationReply<P> {
  message: string
  options: string[]
  proposal: P | null
}

interface Entry extends ConversationLine {
  sent: string
}

function lineOf(entry: Entry): ConversationLine {
  return { role: entry.role, text: entry.sent }
}

export function AiConversationDialog<P, R>({
  open,
  onOpenChange,
  icon: Icon,
  title,
  description,
  reading,
  converse,
  apply,
  applyLabel,
  renderProposal,
  renderDone,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  icon: LucideIcon
  title: string
  description: string
  reading: string
  converse: (lines: ConversationLine[]) => Promise<ConversationReply<P>>
  apply: (proposal: P) => Promise<R>
  applyLabel: (proposal: P) => string
  renderProposal: (proposal: P) => ReactNode
  renderDone: (result: R, proposal: P) => ReactNode
}) {
  const t = useModuleTranslation('tickets')
  const queryClient = useQueryClient()
  const [entries, setEntries] = useState<Entry[]>([])
  const [reply, setReply] = useState<ConversationReply<P> | null>(null)
  const [draft, setDraft] = useState('')
  const [result, setResult] = useState<R | null>(null)
  const started = useRef(false)
  const bottom = useRef<HTMLDivElement>(null)

  const turn = useMutation({
    mutationFn: converse,
    onSuccess: (answer) => {
      setReply(answer)
      const sent = answer.proposal ? `${answer.message}\n\n${JSON.stringify(answer.proposal)}` : answer.message
      setEntries((current) => [...current, { role: 'assistant', text: answer.message, sent }])
    },
    onError: (error) => notifyError(error),
  })
  const confirm = useMutation({
    mutationFn: apply,
    onSuccess: (done) => {
      setResult(done)
      void queryClient.invalidateQueries()
    },
    onError: (error) => notifyError(error),
  })

  useEffect(() => {
    if (!open || started.current) return
    started.current = true
    turn.mutate([])
  }, [open, turn])

  useEffect(() => {
    bottom.current?.scrollIntoView({ block: 'end' })
  }, [entries, turn.isPending])

  function send(text: string) {
    const answer = text.trim()
    if (!answer || turn.isPending) return
    const next: Entry[] = [...entries, { role: 'user', text: answer, sent: answer }]
    setEntries(next)
    setDraft('')
    setReply(null)
    turn.mutate(next.map(lineOf))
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
      turn.reset()
      confirm.reset()
    }
  }

  const proposal = reply?.proposal ?? null
  const busy = turn.isPending || confirm.isPending

  return (
    <Dialog movable open={open} onOpenChange={reset}>
      <DialogContent size="xl" aria-busy={busy || undefined}>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Icon className="size-5" aria-hidden="true" />
            {title}
          </DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {result !== null && proposal ? (
          renderDone(result, proposal)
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
            {turn.isPending && (
              <p className="flex items-center gap-2 text-sm text-muted-foreground">
                <Spinner className="size-4" />
                {entries.length === 0 ? reading : t('conversation.thinking')}
              </p>
            )}
            {turn.isError && !turn.isPending && (
              <Alert className="flex flex-wrap items-center justify-between gap-2">
                <span>{t('conversation.failed')}</span>
                <Button size="sm" variant="outline" onClick={() => turn.mutate(entries.map(lineOf))}>
                  {t('conversation.retry')}
                </Button>
              </Alert>
            )}
            {proposal && renderProposal(proposal)}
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
          {result !== null ? (
            <Button onClick={() => reset(false)}>{t('conversation.close')}</Button>
          ) : (
            <>
              <div className="flex items-end gap-2">
                <Textarea
                  value={draft}
                  rows={2}
                  disabled={busy || entries.length === 0}
                  placeholder={t(proposal ? 'conversation.changePlaceholder' : 'conversation.answerPlaceholder')}
                  aria-label={t(proposal ? 'conversation.changePlaceholder' : 'conversation.answerPlaceholder')}
                  onChange={(event) => setDraft(event.target.value)}
                  onKeyDown={onKeyDown}
                />
                <Button size="icon" variant="outline" aria-label={t('conversation.send')} disabled={busy || !draft.trim()} onClick={() => send(draft)}>
                  <Send aria-hidden="true" />
                </Button>
              </div>
              <div className="flex flex-wrap justify-end gap-2">
                {!proposal && entries.length > 1 && (
                  <Button variant="ghost" disabled={busy} onClick={() => send(t('conversation.finishNow'))}>
                    {t('conversation.finish')}
                  </Button>
                )}
                {proposal && (
                  <Button disabled={busy} onClick={() => confirm.mutate(proposal)}>
                    {confirm.isPending ? <Spinner /> : <CheckCircle2 aria-hidden="true" />}
                    {applyLabel(proposal)}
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

export function DoneSummary({ title, items, note }: { title: string; items: ReactNode[]; note?: ReactNode }) {
  return (
    <div className="grid justify-items-center gap-3 py-4 text-center">
      <CheckCircle2 className="size-10 text-success" aria-hidden="true" />
      <p className="font-semibold">{title}</p>
      <ul className="grid gap-1 text-sm">
        {items.filter(Boolean).map((item, index) => (
          <li key={index}>{item}</li>
        ))}
      </ul>
      {note && <p className="max-w-prose text-sm text-muted-foreground">{note}</p>}
    </div>
  )
}
