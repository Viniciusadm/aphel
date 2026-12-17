import { GraduationCap } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { AiConversationDialog, DoneSummary } from './AiConversation'
import { teachApi, type TeachProposal, type TeachResult } from './teach-api'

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
    <DoneSummary
      title={t('teach.doneTitle')}
      items={[
        result.service_created
          ? t('teach.doneService', { name })
          : proposal.service.ai_instructions.trim() && t('teach.doneExisting', { name }),
        result.article_id && t('teach.doneArticle', { title: proposal.article.title }),
        t('teach.doneTicket', { name }),
      ]}
      note={t('teach.doneNext')}
    />
  )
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
  return (
    <AiConversationDialog<TeachProposal, TeachResult>
      open={open}
      onOpenChange={onOpenChange}
      icon={GraduationCap}
      title={t('teach.title')}
      description={t('teach.description')}
      reading={t('teach.reading')}
      converse={(lines) => teachApi.converse(ticketId, lines, gap)}
      apply={(proposal) => teachApi.apply(ticketId, proposal)}
      applyLabel={(proposal) => t(proposal.existing_service_id ? 'teach.applyExisting' : 'teach.apply')}
      renderProposal={(proposal) => <ProposalView proposal={proposal} />}
      renderDone={(result, proposal) => <DoneView result={result} proposal={proposal} />}
    />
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

export function TeachService({ recordId, gap, open, onOpenChange }: { recordType: string; recordId: string; gap: string; open: boolean; onOpenChange: (open: boolean) => void }) {
  return <TeachDialog ticketId={recordId} open={open} onOpenChange={onOpenChange} gap={gap || null} />
}
