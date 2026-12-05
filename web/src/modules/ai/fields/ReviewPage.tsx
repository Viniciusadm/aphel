import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ClipboardCheck, ExternalLink, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { isApiError } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { ItemList, ItemRow } from '@/components/ui/item-list'
import { Pagination } from '@/components/ui/pagination'
import { PaginationSummary } from '@/components/ui/pagination-summary'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { notifyError, notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { recordDetailHref, useEntityLabel } from '@/sdk'
import {
  AI_FIELDS_KEY,
  EXAMPLE_STATUSES,
  REVIEW_PERMISSION,
  aiFieldsApi,
  aiFieldsKeys,
  useSuggestions,
  type AiDecision,
  type AiExample,
  type ExampleStatus,
} from './api'
import { ExamplesSkeleton, SuggestionsSkeleton } from './Skeletons'
import { DecisionLine, SuggestionActions, useDecisionActions } from './DecisionsSection'

function SuggestionItem({ decision }: { decision: AiDecision }) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const typeLabel = useEntityLabel(decision.record_type)
  const { accept, dismiss } = useDecisionActions(decision.record_type, decision.record_id)
  const href = recordDetailHref(decision.record_type, decision.record_id)
  return (
    <ItemRow className="grid gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="flex min-w-0 flex-wrap items-center gap-2">
          <Badge tone="neutral">{typeLabel}</Badge>
          <span className="truncate text-sm font-medium">{decision.record_label ?? '—'}</span>
        </span>
        {href && (
          <Button asChild size="sm" variant="ghost">
            <Link to={href}>
              <ExternalLink aria-hidden="true" />
              {t('review.open')}
            </Link>
          </Button>
        )}
      </div>
      <DecisionLine decision={decision} actions={<SuggestionActions decision={decision} accept={accept} dismiss={dismiss} />} />
    </ItemRow>
  )
}

function Suggestions() {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const suggestions = useSuggestions()
  if (suggestions.isPending) return <SuggestionsSkeleton />
  if (suggestions.isError) return <ErrorState onRetry={() => void suggestions.refetch()} />
  if (suggestions.data.length === 0) {
    return <EmptyState icon={ClipboardCheck} title={t('review.emptySuggestionsTitle')} description={t('review.emptySuggestionsDescription')} />
  }
  return (
    <ItemList aria-label={t('review.suggestions')}>
      {suggestions.data.map((decision) => (
        <SuggestionItem key={decision.id} decision={decision} />
      ))}
    </ItemList>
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

function Examples() {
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

export function ReviewPage() {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const { hasPermission } = useSession()
  const canReview = hasPermission(REVIEW_PERMISSION)
  return (
    <Page>
      <PageHeader title={t('review.title')} description={t('review.description')} />
      {canReview ? (
        <Tabs defaultValue="suggestions" className="flex flex-col gap-6 max-md:gap-4">
          <TabsList aria-label={t('review.title')}>
            <TabsTrigger value="suggestions">{t('review.suggestions')}</TabsTrigger>
            <TabsTrigger value="examples">{t('review.examples')}</TabsTrigger>
          </TabsList>
          <TabsContent value="suggestions">
            <Suggestions />
          </TabsContent>
          <TabsContent value="examples">
            <Examples />
          </TabsContent>
        </Tabs>
      ) : (
        <Suggestions />
      )}
    </Page>
  )
}
