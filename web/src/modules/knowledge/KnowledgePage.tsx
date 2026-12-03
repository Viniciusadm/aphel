import { useMutation, useQuery } from '@tanstack/react-query'
import { BookOpen, Plus } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { notifyError } from '@/components/feedback'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { SearchInput } from '@/components/ui/search-input'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { StatusBadge } from '@/components/ui/status-badge'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { DOCUMENT_STATE_TONES, documentState, formatDateTime, useDebounced, useRecordFormatting } from '@/sdk'
import { CREATE_PERMISSION, KNOWLEDGE_KEY, KNOWLEDGE_PATH, MIN_SEARCH_CHARS, knowledgeApi, knowledgeKeys } from './api'

function CreateArticleDialog({ onClose }: { onClose: () => void }) {
  const t = useModuleTranslation(KNOWLEDGE_KEY)
  const navigate = useNavigate()
  const [title, setTitle] = useState('')
  const [error, setError] = useState<string | null>(null)
  const create = useMutation({
    mutationFn: () => knowledgeApi.create(title.trim()),
    onSuccess: (article) => navigate(`${KNOWLEDGE_PATH}/${article.id}`),
    onError: (failure) => notifyError(failure),
  })
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogForm
          noValidate
          title={t('editor.createTitle')}
          description={t('editor.createDescription')}
          cancelLabel={t('editor.cancel')}
          submitLabel={t('editor.create')}
          onCancel={onClose}
          pending={create.isPending}
          onSubmit={() => {
            if (!title.trim()) return setError(t('editor.titleRequired'))
            create.mutate()
          }}
        >
          {error && <Alert className="text-destructive">{error}</Alert>}
          <Field label={t('editor.title')} required>
            {(control) => <Input {...control} autoFocus maxLength={200} value={title} onChange={(event) => setTitle(event.target.value)} />}
          </Field>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}

const SKELETON_ROWS = 6

function SearchResults({ query }: { query: string }) {
  const t = useModuleTranslation(KNOWLEDGE_KEY)
  const results = useQuery({ queryKey: knowledgeKeys.search(query), queryFn: () => knowledgeApi.search(query) })
  if (results.isPending) {
    return (
      <div className="grid gap-2" aria-busy="true">
        <Skeleton className="h-5.5 w-28" />
        <ul className="grid gap-2">
          {[0, 1, 2].map((index) => (
            <li key={index} className="grid gap-1 rounded-md border bg-card px-3 py-2">
              <SkeletonLine line="h-5" className="h-3.5 w-56 max-w-full" />
              <SkeletonLine line="h-4" className="h-3 w-2/3" />
            </li>
          ))}
        </ul>
      </div>
    )
  }
  if (results.isError) return <ErrorState onRetry={() => void results.refetch()} />
  if (results.data.items.length === 0) {
    return <EmptyState icon={BookOpen} title={t('list.noResultsTitle')} description={t('list.noResultsDescription')} />
  }
  return (
    <div className="grid gap-2">
      <Badge variant="outline" className="w-fit">
        {results.data.mode === 'meaning' ? t('list.byMeaning') : t('list.byWords')}
      </Badge>
      <ul className="grid gap-2">
        {results.data.items.map((item) => (
          <li key={item.article_id}>
            <Link to={`${KNOWLEDGE_PATH}/${item.article_id}`} className="grid gap-1 rounded-md border bg-card px-3 py-2 hover:bg-accent">
              <span className="text-sm font-medium">{item.title}</span>
              <span className="line-clamp-3 whitespace-pre-line text-xs text-muted-foreground">{item.excerpt}</span>
            </Link>
          </li>
        ))}
      </ul>
    </div>
  )
}

function ArticleList() {
  const t = useModuleTranslation(KNOWLEDGE_KEY)
  const formatting = useRecordFormatting()
  const articles = useQuery({ queryKey: knowledgeKeys.list(''), queryFn: () => knowledgeApi.list('') })
  if (articles.isPending) {
    return (
      <ul className="grid gap-2" aria-busy="true">
        {Array.from({ length: SKELETON_ROWS }, (_, index) => (
          <li key={index} className="flex items-center gap-3 rounded-md border bg-card px-3 py-2">
            <span className="grid min-w-0 flex-1 gap-0.5">
              <SkeletonLine line="h-5" className="h-3.5 w-56 max-w-full" />
              <SkeletonLine line="h-4" className="h-3 w-80 max-w-full" />
            </span>
            <Skeleton className="h-5.5 w-18" />
            <SkeletonLine line="h-4" className="h-3 w-24" />
          </li>
        ))}
      </ul>
    )
  }
  if (articles.isError) return <ErrorState onRetry={() => void articles.refetch()} />
  if (articles.data.length === 0) return <EmptyState icon={BookOpen} title={t('list.emptyTitle')} description={t('list.emptyDescription')} />
  return (
    <ul className="grid gap-2">
      {articles.data.map((article) => {
        const state = documentState(article)
        return (
          <li key={article.id}>
            <Link to={`${KNOWLEDGE_PATH}/${article.id}`} className="flex flex-wrap items-center gap-3 rounded-md border bg-card px-3 py-2 hover:bg-accent">
              <span className="grid min-w-0 flex-1 gap-0.5">
                <span className="truncate text-sm font-medium">{article.draft_title || t('list.untitled')}</span>
                {article.draft_summary && <span className="line-clamp-1 text-xs text-muted-foreground">{article.draft_summary}</span>}
              </span>
              <StatusBadge tone={DOCUMENT_STATE_TONES[state]}>{t(`states.${state}`)}</StatusBadge>
              {article.updated_at && <span className="text-xs text-muted-foreground">{formatDateTime(article.updated_at, formatting)}</span>}
            </Link>
          </li>
        )
      })}
    </ul>
  )
}

export function KnowledgePage() {
  const t = useModuleTranslation(KNOWLEDGE_KEY)
  const { hasPermission } = useSession()
  const [search, setSearch] = useState('')
  const query = useDebounced(search.trim(), 400)
  const [creating, setCreating] = useState(false)
  return (
    <Page>
      <PageHeader
        title={t('list.title')}
        description={t('list.description')}
        actions={
          hasPermission(CREATE_PERMISSION) && (
            <Button size="sm" onClick={() => setCreating(true)}>
              <Plus aria-hidden="true" />
              {t('list.new')}
            </Button>
          )
        }
      />
      <SearchInput
        aria-label={t('list.search')}
        placeholder={t('list.searchPlaceholder')}
        value={search}
        onValueChange={setSearch}
        autoFocus
      />
      {query.length >= MIN_SEARCH_CHARS ? <SearchResults query={query} /> : <ArticleList />}
      {creating && <CreateArticleDialog onClose={() => setCreating(false)} />}
    </Page>
  )
}
