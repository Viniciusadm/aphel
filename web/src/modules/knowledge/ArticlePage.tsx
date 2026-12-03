import { useMutation, useQueryClient } from '@tanstack/react-query'
import { History, Save, Send, Undo2 } from 'lucide-react'
import { lazy, Suspense, useEffect, useState } from 'react'
import { useParams } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Markdown } from '@/components/markdown'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { ArticleEditorSkeleton, ArticleReaderSkeleton, RichTextSkeleton } from './ArticleSkeleton'
import { StatusBadge } from '@/components/ui/status-badge'
import { Textarea } from '@/components/ui/textarea'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { DOCUMENT_STATE_TONES, VersionsDialog, documentState, useOrganizationTeams, type VersionsSubject } from '@/sdk'
import {
  ARTICLE,
  KNOWLEDGE_KEY,
  KNOWLEDGE_PATH,
  PUBLISH_PERMISSION,
  UPDATE_PERMISSION,
  knowledgeApi,
  knowledgeKeys,
  publication,
  useArticle,
  useArticleStatus,
  type Article,
  type ArticleChanges,
} from './api'

const RichTextEditor = lazy(() => import('@/sdk/blocks/RichTextEditor'))

const SUBJECT: VersionsSubject = {
  recordType: ARTICLE,
  updatePermission: UPDATE_PERMISSION,
  get: knowledgeApi.get,
  texts: { namespace: KNOWLEDGE_KEY, scope: 'versions' },
}

interface Draft {
  title: string
  summary: string
  body: string
  team: string
}

function draftOf(article: Article): Draft {
  return {
    title: article.draft_title ?? '',
    summary: article.draft_summary ?? '',
    body: article.draft_body ?? '',
    team: article.team_id ?? '',
  }
}

function changesOf(article: Article, draft: Draft): ArticleChanges {
  const changes: ArticleChanges = {}
  if (draft.title !== (article.draft_title ?? '')) changes.draft_title = draft.title
  if (draft.summary !== (article.draft_summary ?? '')) changes.draft_summary = draft.summary || null
  if (draft.body !== (article.draft_body ?? '')) changes.draft_body = draft.body || null
  if (draft.team !== (article.team_id ?? '')) changes.team_id = draft.team || null
  return changes
}

function Reader({ article }: { article: Article }) {
  const t = useModuleTranslation(KNOWLEDGE_KEY)
  if (article.publication_state !== 'published') return <Alert>{t('editor.notPublished')}</Alert>
  return (
    <article className="grid max-w-prose gap-3">
      {article.summary && <p className="text-muted-foreground">{article.summary}</p>}
      {article.body && <Markdown source={article.body} />}
    </article>
  )
}

function Editor({ article }: { article: Article }) {
  const t = useModuleTranslation(KNOWLEDGE_KEY)
  const { hasPermission } = useSession()
  const queryClient = useQueryClient()
  const teams = useOrganizationTeams()
  const status = useArticleStatus(article.id)
  const [draft, setDraft] = useState<Draft>(() => draftOf(article))
  const [versions, setVersions] = useState(false)
  useEffect(() => setDraft(draftOf(article)), [article])
  const changes = changesOf(article, draft)
  const dirty = Object.keys(changes).length > 0
  const state = documentState(article)
  const awaiting = (status.data?.requests ?? []).some((request) => request.status === 'awaiting_approval')
  const refresh = (updated?: Article) => {
    if (updated) queryClient.setQueryData(knowledgeKeys.article(article.id), updated)
    void queryClient.invalidateQueries({ queryKey: knowledgeKeys.all })
  }
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((current) => ({ ...current, [key]: value }))
  const save = useMutation({
    mutationFn: () => knowledgeApi.update(article.id, changes),
    onSuccess: (updated) => {
      notifySuccess(t('editor.saved'))
      refresh(updated)
    },
    onError: (error) => notifyError(error),
  })
  const publish = useMutation({
    mutationFn: async () => {
      const latest = dirty ? await knowledgeApi.update(article.id, changes) : article
      await publication.publish(latest)
      return latest
    },
    onSuccess: (latest) => {
      notifySuccess(t('editor.published'))
      refresh(latest)
    },
    onError: (error) => notifyError(error),
  })
  const withdraw = useMutation({
    mutationFn: () => publication.withdraw(article.id),
    onSuccess: () => {
      notifySuccess(t('editor.withdrawn'))
      refresh()
    },
    onError: (error) => notifyError(error),
  })
  const busy = save.isPending || publish.isPending || withdraw.isPending
  const canPublish = hasPermission(PUBLISH_PERMISSION)

  return (
    <form
      className="grid gap-4"
      onSubmit={(event) => {
        event.preventDefault()
        if (dirty && !busy) save.mutate()
      }}
    >
      <div className="flex flex-wrap items-center gap-2">
        <StatusBadge tone={DOCUMENT_STATE_TONES[state]}>{t(`states.${state}`)}</StatusBadge>
        {awaiting && <StatusBadge tone="warning">{t('states.awaiting')}</StatusBadge>}
        <span className="flex-1" />
        <Button type="button" size="sm" variant="ghost" onClick={() => setVersions(true)}>
          <History aria-hidden="true" />
          {t('editor.versions')}
        </Button>
        {canPublish && article.publication_state === 'published' && (
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => withdraw.mutate()}>
            <Undo2 aria-hidden="true" />
            {t('editor.withdraw')}
          </Button>
        )}
        <Button type="submit" size="sm" variant="outline" disabled={!dirty || busy}>
          <Save aria-hidden="true" />
          {save.isPending ? t('editor.saving') : t('editor.save')}
        </Button>
        {canPublish && (
          <Button type="button" size="sm" disabled={busy || !draft.title.trim() || (!dirty && state === 'published')} onClick={() => publish.mutate()}>
            <Send aria-hidden="true" />
            {publish.isPending ? t('editor.publishing') : t('editor.publish')}
          </Button>
        )}
      </div>
      {awaiting && <Alert>{t('editor.awaitingApproval')}</Alert>}
      <div className="grid gap-3 sm:grid-cols-[1fr_16rem]">
        <Field label={t('editor.title')} required>
          {(control) => <Input {...control} maxLength={200} value={draft.title} onChange={(event) => set('title', event.target.value)} />}
        </Field>
        <Field label={t('editor.team')} description={t('editor.teamHelp')}>
          {(control) => (
            <NativeSelect {...control} value={draft.team} onValueChange={(value) => set('team', value)}>
              <option value="">{t('editor.noTeam')}</option>
              {(teams.data ?? []).map((team) => (
                <option key={team.id} value={team.id}>
                  {team.name}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
      </div>
      <Field label={t('editor.summary')} description={t('editor.summaryHelp')}>
        {(control) => <Textarea {...control} rows={2} maxLength={600} value={draft.summary} onChange={(event) => set('summary', event.target.value)} />}
      </Field>
      <Field label={t('editor.body')}>
        {(control) => (
          <Suspense fallback={<RichTextSkeleton />}>
            <RichTextEditor
              id={control.id}
              label={t('editor.body')}
              value={draft.body}
              describedBy={control['aria-describedby']}
              onChange={(next) => set('body', next.slice(0, 65535))}
            />
          </Suspense>
        )}
      </Field>
      <VersionsDialog
        open={versions}
        record={article}
        subject={SUBJECT}
        activeRevisionId={status.data?.active_revision?.id ?? null}
        onOpenChange={setVersions}
        beforeRestore={async () => true}
        onChanged={(updated) => refresh(updated as Article)}
      />
    </form>
  )
}

export function ArticlePage() {
  const t = useModuleTranslation(KNOWLEDGE_KEY)
  const { id = '' } = useParams()
  const { hasPermission } = useSession()
  const article = useArticle(id)
  if (article.isPending) {
    const editing = hasPermission(UPDATE_PERMISSION)
    return (
      <Page width="form">
        <PageHeader
          title={<span className="inline-block h-5 w-72 max-w-full animate-pulse rounded-md bg-muted align-middle" />}
          back={{ to: KNOWLEDGE_PATH, label: t('editor.back') }}
        />
        {editing ? <ArticleEditorSkeleton canPublish={hasPermission(PUBLISH_PERMISSION)} /> : <ArticleReaderSkeleton />}
      </Page>
    )
  }
  if (article.isError) return <ErrorState onRetry={() => void article.refetch()} />
  const canEdit = hasPermission(UPDATE_PERMISSION)
  const title = (canEdit ? article.data.draft_title : article.data.title) || t('list.untitled')
  return (
    <Page width="form">
      <PageHeader title={title} back={{ to: KNOWLEDGE_PATH, label: t('editor.back') }} />
      {canEdit ? <Editor article={article.data} /> : <Reader article={article.data} />}
    </Page>
  )
}
