import { useMutation } from '@tanstack/react-query'
import { CheckCircle2, GraduationCap } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { notifyError } from '@/components/feedback'
import { Alert } from '@/components/ui/alert'
import { Button, type ButtonProps } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Notice } from '@/components/ui/notice'
import { Textarea } from '@/components/ui/textarea'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { Slot } from '@/kernel/modules/Slot'
import { useSlotEntries } from '@/kernel/modules/slots'
import { AiErrorMessage } from '../AiNotice'
import {
  AI_KNOWLEDGE_KEY,
  KNOWLEDGE_PATH,
  SCOPE_ALL,
  knowledgeApi,
  useKnowledgeMutation,
  useScopes,
  type KnowledgeProposal,
  type KnowledgeRule,
  type TeachSource,
} from './api'
import { TEACH_SERVICE_SLOT } from './slots'

const MAX_RULE = 1000

export interface Draft {
  kind: 'rule' | 'procedure'
  text: string
  scopeKind: string
  scopeId: string
  title: string
  summary: string
  body: string
}

const EMPTY: Draft = { kind: 'rule', text: '', scopeKind: SCOPE_ALL, scopeId: '', title: '', summary: '', body: '' }

function draftOf(proposal: KnowledgeProposal): Draft {
  return {
    kind: proposal.kind === 'procedure' ? 'procedure' : 'rule',
    text: proposal.text,
    scopeKind: proposal.scope_kind,
    scopeId: proposal.scope_id ?? '',
    title: proposal.title,
    summary: proposal.summary,
    body: proposal.body,
  }
}

function Related({ title, rules }: { title: string; rules: KnowledgeProposal['duplicates'] }) {
  if (rules.length === 0) return null
  return (
    <Alert>
      <p className="font-medium">{title}</p>
      <ul className="mt-1 grid list-disc gap-1 pl-5">
        {rules.map((rule) => (
          <li key={rule.id}>
            {rule.text} <span className="text-muted-foreground">({rule.scope_label})</span>
            {rule.reason && <span className="block">{rule.reason}</span>}
          </li>
        ))}
      </ul>
    </Alert>
  )
}

export function ScopeFields({ draft, onChange }: { draft: Pick<Draft, 'scopeKind' | 'scopeId'>; onChange: (next: Pick<Draft, 'scopeKind' | 'scopeId'>) => void }) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const scopes = useScopes()
  const kinds = scopes.data ?? []
  const targets = kinds.find((kind) => kind.kind === draft.scopeKind)?.targets ?? []
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <Field label={t('form.scope')}>
        {(control) => (
          <NativeSelect
            {...control}
            value={draft.scopeKind}
            disabled={!scopes.data}
            onValueChange={(kind) => onChange({ scopeKind: kind, scopeId: kinds.find((item) => item.kind === kind)?.targets[0]?.id ?? '' })}
          >
            {kinds.map((kind) => (
              <option key={kind.kind} value={kind.kind}>
                {kind.label}
              </option>
            ))}
          </NativeSelect>
        )}
      </Field>
      {draft.scopeKind !== SCOPE_ALL && (
        <Field label={t('form.target')}>
          {(control) => (
            <NativeSelect {...control} value={draft.scopeId} onValueChange={(id) => onChange({ scopeKind: draft.scopeKind, scopeId: id })}>
              {targets.map((target) => (
                <option key={target.id} value={target.id}>
                  {target.label}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
      )}
    </div>
  )
}

interface Saved {
  title: string
  path: string
}

function ItemForm({
  initial,
  proposal,
  ruleId,
  source,
  title,
  onCancel,
  onSaved,
}: {
  initial: Draft
  proposal: KnowledgeProposal | null
  ruleId: string | null
  source: TeachSource
  title: string
  onCancel: () => void
  onSaved: (saved: Saved) => void
}) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const [draft, setDraft] = useState(initial)
  const set = (changes: Partial<Draft>) => setDraft((current) => ({ ...current, ...changes }))
  const everywhere = draft.kind === 'rule' && draft.scopeKind === SCOPE_ALL
  const save = useKnowledgeMutation(async (value: Draft): Promise<Saved> => {
    if (value.kind === 'procedure') {
      const saved = await knowledgeApi.procedure({ title: value.title, summary: value.summary, body: value.body })
      return { title: value.title, path: saved.path }
    }
    const saved = await knowledgeApi.save(ruleId, {
      text: value.text,
      scope_kind: value.scopeKind,
      scope_id: value.scopeId || null,
      record_type: source.recordType ?? null,
      record_id: source.recordId ?? null,
      confirmed: value.scopeKind === SCOPE_ALL,
    })
    return { title: saved.text, path: `${KNOWLEDGE_PATH}?rule=${encodeURIComponent(saved.id)}` }
  })
  const incomplete =
    draft.kind === 'procedure' ? !draft.title.trim() || !draft.body.trim() : draft.text.trim().length < 5 || (!everywhere && !draft.scopeId)
  return (
    <DialogForm
      title={title}
      description={proposal?.message || t('form.description')}
      pending={save.isPending}
      submitDisabled={incomplete}
      submitLabel={t(draft.kind === 'procedure' ? 'form.saveProcedure' : everywhere ? 'form.saveAll' : 'form.save')}
      cancelLabel={t('form.back')}
      onCancel={onCancel}
      onSubmit={() => save.mutate(draft, { onSuccess: onSaved, onError: (error) => notifyError(error) })}
    >
      <Related title={t('form.contradicts')} rules={proposal?.contradictions ?? []} />
      <Related title={t('form.repeats')} rules={proposal?.duplicates ?? []} />
      {!ruleId && (
        <Field label={t('form.kind')}>
          {(control) => (
            <NativeSelect {...control} value={draft.kind} onValueChange={(kind) => set({ kind: kind === 'procedure' ? 'procedure' : 'rule' })}>
              <option value="rule">{t('kinds.ruleHelp')}</option>
              <option value="procedure">{t('kinds.procedureHelp')}</option>
            </NativeSelect>
          )}
        </Field>
      )}
      {draft.kind === 'rule' ? (
        <>
          <Field label={t('form.text')}>
            {(control) => <Textarea {...control} rows={4} maxLength={MAX_RULE} value={draft.text} onChange={(event) => set({ text: event.target.value })} />}
          </Field>
          <ScopeFields draft={draft} onChange={set} />
          {everywhere && <Notice>{t('form.allHelp')}</Notice>}
        </>
      ) : (
        <>
          <Field label={t('form.title')}>
            {(control) => <Input {...control} maxLength={200} value={draft.title} onChange={(event) => set({ title: event.target.value })} />}
          </Field>
          <Field label={t('form.summary')}>
            {(control) => <Textarea {...control} rows={2} maxLength={600} value={draft.summary} onChange={(event) => set({ summary: event.target.value })} />}
          </Field>
          <Field label={t('form.body')}>
            {(control) => <Textarea {...control} rows={8} value={draft.body} onChange={(event) => set({ body: event.target.value })} />}
          </Field>
        </>
      )}
    </DialogForm>
  )
}

function WriteStep({
  text,
  onText,
  pending,
  error,
  onCancel,
  onSubmit,
  onManual,
}: {
  text: string
  onText: (text: string) => void
  pending: boolean
  error: unknown
  onCancel: () => void
  onSubmit: () => void
  onManual: () => void
}) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  return (
    <DialogForm
      title={t('teach.title')}
      description={t('teach.description')}
      pending={pending}
      submitDisabled={text.trim().length < 5}
      submitLabel={t(pending ? 'teach.reading' : 'teach.continue')}
      cancelLabel={t('teach.cancel')}
      onCancel={onCancel}
      onSubmit={onSubmit}
    >
      <Field label={t('teach.label')}>
        {(control) => (
          <Textarea {...control} autoFocus rows={5} maxLength={4000} placeholder={t('teach.placeholder')} value={text} onChange={(event) => onText(event.target.value)} />
        )}
      </Field>
      {error !== null && error !== undefined && (
        <div className="grid justify-items-start gap-2">
          <AiErrorMessage error={error} />
          <Button type="button" size="sm" variant="outline" onClick={onManual}>
            {t('teach.manual')}
          </Button>
        </div>
      )}
    </DialogForm>
  )
}

function DoneStep({ saved, onAgain, onClose }: { saved: Saved; onAgain: () => void; onClose: () => void }) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  return (
    <>
      <DialogHeader>
        <DialogTitle className="flex items-center gap-2">
          <CheckCircle2 className="size-5 text-success" aria-hidden="true" />
          {t('teach.doneTitle')}
        </DialogTitle>
        <DialogDescription>{t('teach.doneDescription')}</DialogDescription>
      </DialogHeader>
      <p className="text-sm [overflow-wrap:anywhere]">{saved.title}</p>
      <DialogFooter>
        <Button variant="outline" onClick={onAgain}>
          {t('teach.again')}
        </Button>
        <Button asChild variant="outline">
          <Link to={saved.path} onClick={onClose}>
            {t('teach.see')}
          </Link>
        </Button>
        <Button onClick={onClose}>{t('teach.close')}</Button>
      </DialogFooter>
    </>
  )
}

function ServiceStep({ message, onOpen, onRule, canOpen }: { message: string; onOpen: () => void; onRule: () => void; canOpen: boolean }) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t('teach.serviceTitle')}</DialogTitle>
        <DialogDescription>{message || t('teach.serviceDescription')}</DialogDescription>
      </DialogHeader>
      {!canOpen && <Notice>{t('teach.serviceElsewhere')}</Notice>}
      <DialogFooter>
        <Button variant="outline" onClick={onRule}>
          {t('teach.asRule')}
        </Button>
        {canOpen && <Button onClick={onOpen}>{t('teach.createService')}</Button>}
      </DialogFooter>
    </>
  )
}

export function TeachAiDialog({
  open,
  onOpenChange,
  source = {},
  initialText = '',
  rule = null,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  source?: TeachSource
  initialText?: string
  rule?: KnowledgeRule | null
}) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const [text, setText] = useState(initialText)
  const [proposal, setProposal] = useState<KnowledgeProposal | null>(null)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [saved, setSaved] = useState<Saved | null>(null)
  const [service, setService] = useState(false)
  const services = useSlotEntries(TEACH_SERVICE_SLOT, source.recordType ?? undefined)
  const propose = useMutation({
    mutationFn: () => knowledgeApi.propose(text, source),
    onSuccess: (answer) => {
      setProposal(answer)
      if (answer.kind !== 'service') setDraft(draftOf(answer))
    },
  })
  const restart = () => {
    setText('')
    setProposal(null)
    setDraft(null)
    setSaved(null)
    propose.reset()
  }
  const close = () => onOpenChange(false)
  if (service && source.recordType && source.recordId) {
    return (
      <Slot
        name="ai.teach.service"
        props={{ recordType: source.recordType, recordId: source.recordId, gap: text, open, onOpenChange }}
      />
    )
  }
  const canOpenService = Boolean(source.recordType && source.recordId && services.length > 0)
  return (
    <Dialog movable open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        {rule ? (
          <ItemForm
            title={t('form.editTitle')}
            ruleId={rule.id}
            proposal={null}
            source={source}
            initial={{ ...EMPTY, text: rule.text, scopeKind: rule.scope_kind, scopeId: rule.scope_id ?? '' }}
            onCancel={close}
            onSaved={close}
          />
        ) : saved ? (
          <DoneStep saved={saved} onAgain={restart} onClose={close} />
        ) : draft ? (
          <ItemForm
            title={t('form.checkTitle')}
            ruleId={null}
            proposal={proposal}
            source={source}
            initial={draft}
            onCancel={() => setDraft(null)}
            onSaved={setSaved}
          />
        ) : proposal?.kind === 'service' ? (
          <ServiceStep message={proposal.message} canOpen={canOpenService} onOpen={() => setService(true)} onRule={() => setDraft(draftOf(proposal))} />
        ) : (
          <WriteStep
            text={text}
            onText={setText}
            pending={propose.isPending}
            error={propose.error}
            onCancel={close}
            onSubmit={() => propose.mutate()}
            onManual={() => setDraft({ ...EMPTY, text: text.slice(0, MAX_RULE) })}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

export function TeachAiButton({
  source,
  text = '',
  label,
  variant = 'outline',
  size = 'sm',
}: {
  source?: TeachSource
  text?: string
  label?: ReactNode
  variant?: ButtonProps['variant']
  size?: ButtonProps['size']
}) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button type="button" size={size} variant={variant} onClick={() => setOpen(true)}>
        <GraduationCap aria-hidden="true" />
        {label ?? t('teach.open')}
      </Button>
      {open && <TeachAiDialog open onOpenChange={setOpen} source={source} initialText={text} />}
    </>
  )
}
