import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, ClipboardCheck, ExternalLink, Pencil, Sparkles, X } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { isApiError } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { ItemList, ItemRow } from '@/components/ui/item-list'
import { Pagination } from '@/components/ui/pagination'
import { PaginationSummary } from '@/components/ui/pagination-summary'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Textarea } from '@/components/ui/textarea'
import { notifyError, notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { Slot } from '@/kernel/modules/Slot'
import {
  InlineFieldEditor,
  formatDateTime,
  getFieldValue,
  getRecordResource,
  recordDetailHref,
  useEntityLabel,
  useFieldSchema,
  useRecord,
  useRecordFormatting,
  useSaveRecordField,
} from '@/sdk'
import { SkeletonLine } from '@/components/ui/skeleton'
import {
  AI_FIELDS_KEY,
  EXAMPLE_STATUSES,
  aiFieldsApi,
  aiFieldsKeys,
  useSuggestions,
  type AiDecision,
  type AiExample,
  type ExampleStatus,
} from './api'
import { ExamplesSkeleton, SuggestionsSkeleton } from './Skeletons'
import { useDecisionActions } from './DecisionsSection'

function certaintyTone(decision: AiDecision): 'warning' | 'neutral' {
  return decision.confidence < decision.threshold - 20 ? 'warning' : 'neutral'
}

function InputText({ text }: { text: string }) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const [expanded, setExpanded] = useState(false)
  const long = text.length > 280 || text.split('\n').length > 5
  return (
    <div className="grid gap-1">
      <span className="text-xs font-medium text-muted-foreground">{t('review.whatAiRead')}</span>
      <div className={`rounded-md bg-muted/40 p-2 ${expanded ? 'max-h-96 overflow-auto' : ''}`}>
        <p className={`whitespace-pre-line text-sm ${expanded ? '' : 'line-clamp-5'}`}>{text}</p>
      </div>
      {long && (
        <Button size="sm" variant="link" className="h-auto justify-self-start p-0" onClick={() => setExpanded((current) => !current)}>
          {t(expanded ? 'review.showLess' : 'review.showMore')}
        </Button>
      )}
    </div>
  )
}

function FieldChooser({ decision, focus, onCancel }: { decision: AiDecision; focus: boolean; onCancel?: () => void }) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const queryClient = useQueryClient()
  const record = useRecord(decision.record_type, decision.record_id)
  const schema = useFieldSchema(decision.record_type)
  const { saveField } = useSaveRecordField(decision.record_type, decision.record_id)
  const field = schema.data?.fields.find((candidate) => candidate.key === decision.field_key)
  if (record.isPending || schema.isPending) return <SkeletonLine line="h-9" className="h-8 w-64 max-w-full" />
  if (!record.data || !field || field.access === 'hidden' || field.access === 'read_only') return null
  return (
    <div className="grid gap-1 rounded-md border bg-background p-2">
      <span className="text-xs font-medium text-muted-foreground">{t('review.chooseLabel', { field: decision.field_label })}</span>
      <InlineFieldEditor
        field={field}
        value={getFieldValue(record.data, field)}
        knownFields={schema.data?.fields}
        defaultEditing
        autoFocus={focus}
        onCancel={onCancel}
        onSave={async (next) => {
          await saveField(field, next)
          notifySuccess(t('review.chosen'))
          void queryClient.invalidateQueries({ queryKey: aiFieldsKeys.all })
        }}
      />
      <span className="text-xs text-muted-foreground">{t('review.chooseHelp')}</span>
    </div>
  )
}

function SuggestionField({ decision, editable }: { decision: AiDecision; editable: boolean }) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const found = decision.value !== null && decision.value !== undefined
  const [choosing, setChoosing] = useState(!found && editable)
  const { accept, dismiss } = useDecisionActions(decision.record_type, decision.record_id)
  const busy = accept.isPending || dismiss.isPending
  return (
    <li className="grid gap-2 py-3 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-semibold">{decision.field_label}</span>
        <Badge tone={certaintyTone(decision)}>{t('review.certainty', { value: decision.confidence, threshold: decision.threshold })}</Badge>
      </div>
      <p className="text-sm">
        {found ? (
          <>
            {t('review.aiSuggests')} <strong>{decision.value_label ?? '—'}</strong>
          </>
        ) : (
          <span className="text-muted-foreground">{t('review.aiFoundNothing')}</span>
        )}
      </p>
      {decision.rationale && (
        <p className="text-sm text-muted-foreground">
          <span className="font-medium text-foreground">{t('review.because')}</span> {decision.rationale}
        </p>
      )}
      {choosing && <FieldChooser decision={decision} focus={found} onCancel={found ? () => setChoosing(false) : undefined} />}
      <div className="flex flex-wrap items-center gap-2">
        {found && (
          <Button size="sm" disabled={busy} onClick={() => accept.mutate(decision.id)}>
            <Check aria-hidden="true" />
            {t('review.use', { value: decision.value_label ?? '' })}
          </Button>
        )}
        {editable && !choosing && (
          <Button size="sm" variant="outline" disabled={busy} onClick={() => setChoosing(true)}>
            <Pencil aria-hidden="true" />
            {t('review.chooseOther')}
          </Button>
        )}
        <Button size="sm" variant="ghost" disabled={busy} onClick={() => dismiss.mutate(decision.id)}>
          <X aria-hidden="true" />
          {t('review.ignore')}
        </Button>
        <Slot name="ai.review.decision" props={{ recordType: decision.record_type, recordId: decision.record_id, fieldKey: decision.field_key }} />
      </div>
    </li>
  )
}

function SuggestionGroup({ decisions }: { decisions: AiDecision[] }) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const first = decisions[0]
  const typeLabel = useEntityLabel(first.record_type)
  const formatting = useRecordFormatting()
  const href = recordDetailHref(first.record_type, first.record_id)
  const editable = Boolean(getRecordResource(first.record_type))
  const text = decisions.find((decision) => decision.input_text)?.input_text
  return (
    <ItemRow className="grid gap-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="grid min-w-0 gap-1">
          <span className="flex min-w-0 flex-wrap items-center gap-2">
            <Badge tone="neutral">{typeLabel}</Badge>
            {href ? (
              <Link to={href} className="truncate font-medium hover:underline">
                {first.record_label ?? '—'}
              </Link>
            ) : (
              <span className="truncate font-medium">{first.record_label ?? '—'}</span>
            )}
          </span>
          <span className="text-xs text-muted-foreground">{formatDateTime(first.created_at, formatting)}</span>
        </div>
        {href && (
          <Button asChild size="sm" variant="ghost">
            <Link to={href}>
              <ExternalLink aria-hidden="true" />
              {t('review.open')}
            </Link>
          </Button>
        )}
      </div>
      {text && <InputText text={text} />}
      <ul className="grid divide-y" aria-label={t('review.fieldsToConfirm')}>
        {decisions.map((decision) => (
          <SuggestionField key={decision.id} decision={decision} editable={editable} />
        ))}
      </ul>
    </ItemRow>
  )
}

function groupByRecord(decisions: AiDecision[]): AiDecision[][] {
  const groups = new Map<string, AiDecision[]>()
  for (const decision of decisions) {
    const key = `${decision.record_type}:${decision.record_id}`
    const group = groups.get(key)
    if (group) group.push(decision)
    else groups.set(key, [decision])
  }
  return [...groups.values()]
}

export function Suggestions() {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const suggestions = useSuggestions()
  if (suggestions.isPending) return <SuggestionsSkeleton />
  if (suggestions.isError) return <ErrorState onRetry={() => void suggestions.refetch()} />
  if (suggestions.data.length === 0) {
    return <EmptyState icon={ClipboardCheck} title={t('review.emptySuggestionsTitle')} description={t('review.emptySuggestionsDescription')} />
  }
  return (
    <div className="grid gap-4">
      <p className="text-sm text-muted-foreground">{t('review.suggestionsHelp')}</p>
      <ItemList aria-label={t('review.suggestions')}>
        {groupByRecord(suggestions.data).map((group) => (
          <SuggestionGroup key={`${group[0].record_type}:${group[0].record_id}`} decisions={group} />
        ))}
      </ItemList>
    </div>
  )
}

function value(label: string | null | undefined, raw: unknown): string {
  if (label) return label
  if (raw === null || raw === undefined) return '—'
  return typeof raw === 'string' ? raw : JSON.stringify(raw)
}

function ExampleItem({ example }: { example: AiExample }) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const queryClient = useQueryClient()
  const [note, setNote] = useState(example.note ?? '')
  const refresh = () => void queryClient.invalidateQueries({ queryKey: [...aiFieldsKeys.all, 'examples'] })
  const onError = (error: unknown) => {
    if (isApiError(error) && error.code === 'ai_fields_example_changed') {
      notifyError(t('review.conflict'))
      refresh()
    } else notifyError(error)
  }
  const saveNote = useMutation({
    mutationFn: () => aiFieldsApi.editExample(example, note),
    onSuccess: () => {
      notifySuccess(t('review.noteSaved'))
      refresh()
    },
    onError,
  })
  const review = useMutation({
    mutationFn: async (approve: boolean) => {
      const current = note !== (example.note ?? '') ? await aiFieldsApi.editExample(example, note) : example
      return approve ? aiFieldsApi.approve(current) : aiFieldsApi.reject(current)
    },
    onSuccess: (_, approve) => {
      notifySuccess(t(approve ? 'review.approvedToast' : 'review.rejectedToast'))
      refresh()
    },
    onError,
  })
  const busy = saveNote.isPending || review.isPending
  return (
    <ItemRow className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Badge tone="neutral">{example.record_label}</Badge>
        <span className="text-sm font-medium">{example.field_label}</span>
        <span className="text-xs text-muted-foreground">{t('review.version', { version: example.version })}</span>
      </div>
      <div className="grid gap-1">
        <span className="text-xs font-medium text-muted-foreground">{t('review.text')}</span>
        <p className="max-h-40 overflow-auto whitespace-pre-line rounded-md bg-muted/40 p-2 text-sm">{example.input_text}</p>
      </div>
      <dl className="grid gap-2 text-sm sm:grid-cols-2">
        <div>
          <dt className="text-xs text-muted-foreground">{t('review.aiValue')}</dt>
          <dd className="line-through decoration-destructive/60">{value(example.ai_label, example.ai_value)}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground">{t('review.correctValue')}</dt>
          <dd className="font-medium">{value(example.correct_label, example.correct_value)}</dd>
        </div>
      </dl>
      {example.status === 'pending' ? (
        <>
          <Field label={t('review.note')} description={t('review.noteHelp')}>
            {(control) => <Textarea {...control} rows={2} maxLength={500} value={note} onChange={(event) => setNote(event.target.value)} />}
          </Field>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" disabled={busy || example.correct_value === null} onClick={() => review.mutate(true)}>
              {t('review.approve')}
            </Button>
            <Button size="sm" variant="outline" disabled={busy} onClick={() => review.mutate(false)}>
              {t('review.reject')}
            </Button>
            {note !== (example.note ?? '') && (
              <Button size="sm" variant="ghost" disabled={busy} onClick={() => saveNote.mutate()}>
                {t('review.saveNote')}
              </Button>
            )}
          </div>
        </>
      ) : (
        example.note && <p className="text-sm">“{example.note}”</p>
      )}
    </ItemRow>
  )
}

export function Examples() {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const [status, setStatus] = useState<ExampleStatus>('pending')
  const [page, setPage] = useState(1)
  const examples = useQuery({ queryKey: aiFieldsKeys.examples(status, page), queryFn: () => aiFieldsApi.examples(status, page) })
  return (
    <div className="grid gap-4">
      <SegmentedControl
        mobile="chips"
        aria-label={t('review.examples')}
        size="sm"
        className="self-start"
        value={status}
        onValueChange={(next) => {
          setStatus(next)
          setPage(1)
        }}
        options={EXAMPLE_STATUSES.map((item) => ({ value: item, label: t(`review.${item}`) }))}
      />
      {examples.isPending ? (
        <ExamplesSkeleton pending={status === 'pending'} />
      ) : examples.isError ? (
        <ErrorState onRetry={() => void examples.refetch()} />
      ) : examples.data.data.length === 0 ? (
        <EmptyState icon={Sparkles} title={t('review.emptyExamplesTitle')} description={t('review.emptyExamplesDescription')} />
      ) : (
        <>
          <PaginationSummary page={page} perPage={examples.data.meta.per_page} total={examples.data.meta.total} />
          <ItemList aria-label={t('review.examples')}>
            {examples.data.data.map((example) => (
              <ExampleItem key={`${example.id}:${example.version}`} example={example} />
            ))}
          </ItemList>
          <Pagination page={page} perPage={examples.data.meta.per_page} total={examples.data.meta.total} onPageChange={setPage} />
        </>
      )}
    </div>
  )
}
