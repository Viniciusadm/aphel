import { BookOpenCheck, FlaskConical, GraduationCap, Pencil, Trash2, Undo2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { ExpandableText } from '@/components/ui/expandable-text'
import { Field } from '@/components/ui/field'
import { FilterBar } from '@/components/ui/filter-bar'
import { ItemList } from '@/components/ui/item-list'
import { NativeSelect } from '@/components/ui/native-select'
import { Notice } from '@/components/ui/notice'
import { Page } from '@/components/ui/page'
import { PageAction } from '@/components/ui/page-action'
import { PageHeader } from '@/components/ui/page-header'
import { ReviewActions, ReviewCard, ReviewListSkeleton, ReviewReason } from '@/components/ui/review-card'
import { SectionTitle } from '@/components/ui/section-title'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import { UrlTabs } from '@/components/ui/url-tabs'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, recordDetailHref, useRecordFormatting } from '@/sdk'
import { AiErrorMessage } from '../AiNotice'
import {
  AI_KNOWLEDGE_KEY,
  KINDS,
  knowledgeApi,
  useAttention,
  useChanges,
  useItems,
  useKnowledgeMutation,
  useRules,
  type KnowledgeItem,
  type KnowledgeKind,
  type KnowledgeRule,
} from './api'
import { TeachAiDialog } from './TeachDialog'

const PAGE = 50

type Entry = { key: string; kind: KnowledgeKind; search: string; author: string; scope: string } & (
  | { rule: KnowledgeRule; item?: undefined }
  | { item: KnowledgeItem; rule?: undefined }
)

function fold(text: string): string {
  return text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
}

function kindOf(value: string): KnowledgeKind {
  return (KINDS as readonly string[]).includes(value) ? (value as KnowledgeKind) : 'rule'
}

function RuleCard({ rule }: { rule: KnowledgeRule }) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const formatting = useRecordFormatting()
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const remove = useKnowledgeMutation(() => knowledgeApi.remove(rule.id))
  const from = rule.source_record_type && rule.source_record_id ? recordDetailHref(rule.source_record_type, rule.source_record_id) : null
  return (
    <ReviewCard
      badge={t('kinds.rule')}
      title={rule.text}
      meta={
        <>
          {rule.scope_missing ? t('list.scopeMissing') : rule.scope_label}
          {' · '}
          {rule.from_package ? t('list.fromPackage') : t('list.by', { name: rule.created_by_name ?? t('list.someone'), date: formatDateTime(rule.created_at, formatting) })}
          {' · '}
          {rule.used_count > 0 ? t('list.used', { count: rule.used_count }) : t('list.neverUsed')}
          {from && (
            <>
              {' · '}
              <Link className="text-primary underline-offset-4 hover:underline" to={from}>
                {t('list.source')}
              </Link>
            </>
          )}
        </>
      }
      action={
        <ReviewActions>
          <Button size="sm" variant="ghost" onClick={() => setEditing(true)}>
            <Pencil aria-hidden="true" />
            {t('list.edit')}
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setRemoving(true)}>
            <Trash2 aria-hidden="true" />
            {t('list.remove')}
          </Button>
        </ReviewActions>
      }
    >
      {editing && <TeachAiDialog open onOpenChange={setEditing} rule={rule} />}
      <ConfirmDialog
        open={removing}
        onOpenChange={setRemoving}
        title={t('list.removeTitle')}
        description={t('list.removeDescription')}
        confirmLabel={t('list.removeConfirm')}
        onConfirm={async () => {
          await remove.mutateAsync(undefined)
          notifySuccess(t('list.removed'))
        }}
      />
    </ReviewCard>
  )
}

function ItemCard({ item }: { item: KnowledgeItem }) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const formatting = useRecordFormatting()
  const kind = kindOf(item.kind)
  return (
    <ReviewCard
      badge={t(`kinds.${kind}`)}
      title={item.title || t(`kinds.${kind}`)}
      meta={[t(`origins.${item.origin}`, { defaultValue: '' }), item.scope, item.updated_at && formatDateTime(item.updated_at, formatting)].filter(Boolean).join(' · ')}
      action={
        item.path && (
          <Button asChild size="sm" variant="ghost">
            <Link to={item.path}>{t('list.open')}</Link>
          </Button>
        )
      }
    >
      {item.text.trim() && <ExpandableText label={t('list.content')} text={item.text} />}
    </ReviewCard>
  )
}

function Everything() {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const [params, setParams] = useSearchParams()
  const rules = useRules()
  const items = useItems()
  const [search, setSearch] = useState('')
  const [kind, setKind] = useState<KnowledgeKind | ''>('')
  const [scope, setScope] = useState('')
  const [author, setAuthor] = useState('')
  const [shown, setShown] = useState(PAGE)
  const only = params.get('rule')
  const entries = useMemo<Entry[]>(
    () => [
      ...(rules.data ?? []).map((rule) => ({
        key: rule.id,
        kind: 'rule' as const,
        search: fold(`${rule.text} ${rule.scope_label}`),
        author: rule.created_by_name ?? '',
        scope: rule.scope_label,
        rule,
      })),
      ...(items.data ?? []).map((item) => ({
        key: `${item.origin}:${item.id}`,
        kind: kindOf(item.kind),
        search: fold(`${item.title} ${item.text} ${item.scope ?? ''}`),
        author: '',
        scope: item.scope ?? '',
        item,
      })),
    ],
    [rules.data, items.data],
  )
  const scopes = useMemo(() => [...new Set(entries.map((entry) => entry.scope).filter(Boolean))].sort((a, b) => a.localeCompare(b)), [entries])
  const authors = useMemo(() => [...new Set(entries.map((entry) => entry.author).filter(Boolean))].sort((a, b) => a.localeCompare(b)), [entries])
  if (rules.isPending || items.isPending) return <ReviewListSkeleton />
  if (rules.isError || items.isError) {
    return (
      <ErrorState
        onRetry={() => {
          void rules.refetch()
          void items.refetch()
        }}
      />
    )
  }
  const terms = fold(search).split(/\s+/).filter(Boolean)
  const found = entries.filter(
    (entry) =>
      (!only || entry.key === only) &&
      (!kind || entry.kind === kind) &&
      (!scope || entry.scope === scope) &&
      (!author || entry.author === author) &&
      terms.every((term) => entry.search.includes(term)),
  )
  return (
    <div className="grid gap-4">
      {only ? (
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="text-muted-foreground">{t('list.onlyOne')}</span>
          <Button size="sm" variant="outline" onClick={() => setParams({})}>
            {t('list.showAll')}
          </Button>
        </div>
      ) : (
        <FilterBar
          search={{ value: search, onValueChange: setSearch, placeholder: t('list.search') }}
          shortcutsLabel={t('form.kind')}
          shortcuts={[
            { key: 'all', label: t('list.all'), active: kind === '', onSelect: () => setKind('') },
            ...KINDS.map((value) => ({ key: value, label: t(`kinds.${value}Plural`), active: kind === value, onSelect: () => setKind(value) })),
          ]}
          filters={[
            {
              key: 'scope',
              label: t('form.scope'),
              active: scope !== '',
              control: (
                <NativeSelect aria-label={t('form.scope')} value={scope} onValueChange={setScope}>
                  <option value="">{t('list.anyScope')}</option>
                  {scopes.map((value) => (
                    <option key={value} value={value}>
                      {value}
                    </option>
                  ))}
                </NativeSelect>
              ),
            },
            {
              key: 'author',
              label: t('list.author'),
              active: author !== '',
              control: (
                <NativeSelect aria-label={t('list.author')} value={author} onValueChange={setAuthor}>
                  <option value="">{t('list.anyAuthor')}</option>
                  {authors.map((value) => (
                    <option key={value} value={value}>
                      {value}
                    </option>
                  ))}
                </NativeSelect>
              ),
            },
          ]}
        />
      )}
      {found.length === 0 ? (
        <EmptyState icon={BookOpenCheck} title={t('list.emptyTitle')} description={t('list.emptyDescription')} />
      ) : (
        <>
          <p className="text-sm text-muted-foreground">{t('list.count', { count: found.length })}</p>
          <ItemList aria-label={t('page.title')}>
            {found.slice(0, shown).map((entry) => (entry.rule ? <RuleCard key={entry.key} rule={entry.rule} /> : <ItemCard key={entry.key} item={entry.item} />))}
          </ItemList>
          {found.length > shown && (
            <Button className="justify-self-center" variant="outline" onClick={() => setShown(shown + PAGE)}>
              {t('list.more')}
            </Button>
          )}
        </>
      )}
    </div>
  )
}

function TryIt() {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const [text, setText] = useState('')
  const items = useItems()
  const types = useMemo(() => {
    const found = new Map<string, string>()
    for (const item of items.data ?? []) {
      if (item.origin === 'field' && item.scope) found.set(item.id.slice(0, item.id.lastIndexOf('.')), item.scope)
    }
    return [...found].sort((a, b) => a[1].localeCompare(b[1]))
  }, [items.data])
  const [chosen, setType] = useState<string | null>(null)
  const type = chosen ?? types[0]?.[0] ?? ''
  const trial = useMutation({ mutationFn: () => knowledgeApi.trial(text, type) })
  return (
    <div className="grid gap-4">
      <form
        className="grid gap-3 rounded-md border bg-card p-4"
        onSubmit={(event) => {
          event.preventDefault()
          trial.mutate()
        }}
      >
        <Field label={t('trial.message')} description={t('trial.help')}>
          {(control) => <Textarea {...control} rows={6} maxLength={8000} value={text} onChange={(event) => setText(event.target.value)} />}
        </Field>
        <div className="flex flex-wrap items-end justify-between gap-3">
          <Field label={t('trial.as')}>
            {(control) => (
              <NativeSelect {...control} value={type} onValueChange={setType}>
                {types.map(([value, label]) => (
                  <option key={value} value={value}>
                    {label}
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          <Button type="submit" disabled={trial.isPending || !text.trim() || !type}>
            {trial.isPending ? <Spinner /> : <FlaskConical aria-hidden="true" />}
            {t('trial.run')}
          </Button>
        </div>
      </form>
      {trial.isError && <AiErrorMessage error={trial.error} />}
      {trial.data && (
        <div className="grid gap-6">
          <section className="grid gap-2">
            <SectionTitle>{t('trial.decides')}</SectionTitle>
            {trial.data.decisions.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('trial.nothing')}</p>
            ) : (
              <ItemList>
                {trial.data.decisions.map((decision) => (
                  <ReviewCard
                    key={decision.field}
                    title={`${decision.label}: ${decision.value_label ?? t('trial.noAnswer')}`}
                    action={<Badge tone={decision.sure ? 'success' : 'warning'}>{t(decision.sure ? 'trial.sure' : 'trial.unsure', { value: decision.confidence })}</Badge>}
                  >
                    {decision.rationale && <ReviewReason label={t('trial.because')}>{decision.rationale}</ReviewReason>}
                  </ReviewCard>
                ))}
              </ItemList>
            )}
          </section>
          <section className="grid gap-2">
            <SectionTitle>{t('trial.rules')}</SectionTitle>
            {trial.data.rules.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('trial.noRules')}</p>
            ) : (
              <ItemList>
                {trial.data.rules.map((rule) => (
                  <ReviewCard key={rule.id} title={rule.text} meta={rule.scope_label} />
                ))}
              </ItemList>
            )}
          </section>
          {trial.data.found.length > 0 && (
            <section className="grid gap-2">
              <SectionTitle>{t('trial.found')}</SectionTitle>
              <ItemList>
                {trial.data.found.map((item) => (
                  <ReviewCard
                    key={`${item.kind}:${item.id}`}
                    badge={t(`kinds.${kindOf(item.kind)}`)}
                    title={item.title}
                    action={
                      item.path && (
                        <Button asChild size="sm" variant="ghost">
                          <Link to={item.path}>{t('list.open')}</Link>
                        </Button>
                      )
                    }
                  />
                ))}
              </ItemList>
            </section>
          )}
        </div>
      )}
    </div>
  )
}

function RuleLink({ id }: { id: string }) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  return (
    <Button asChild size="sm" variant="ghost">
      <Link to={`?rule=${encodeURIComponent(id)}`}>{t('list.open')}</Link>
    </Button>
  )
}

function AttentionTab() {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const formatting = useRecordFormatting()
  const attention = useAttention()
  const check = useMutation({ mutationFn: knowledgeApi.disagreements })
  const [teaching, setTeaching] = useState<{ recordType: string; recordId: string; about: string } | null>(null)
  if (attention.isPending) return <ReviewListSkeleton />
  if (attention.isError) return <ErrorState onRetry={() => void attention.refetch()} />
  const data = attention.data
  const groups = [
    { key: 'repeated', rules: data.repeated },
    { key: 'withoutPlace', rules: data.without_place },
    { key: 'unused', rules: data.unused },
  ].filter((group) => group.rules.length > 0)
  const quiet = groups.length === 0 && data.gaps.length === 0 && !data.general_rules_full
  return (
    <div className="grid gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border bg-card p-4">
        <div className="grid gap-0.5 text-sm">
          <p className="font-medium">{t('attention.checkTitle')}</p>
          <p className="text-muted-foreground">{t('attention.checkHelp')}</p>
        </div>
        <Button size="sm" variant="outline" disabled={check.isPending} onClick={() => check.mutate()}>
          {check.isPending && <Spinner />}
          {t('attention.check')}
        </Button>
      </div>
      {check.isError && <AiErrorMessage error={check.error} />}
      {check.data && check.data.length === 0 && <Notice>{t('attention.agree')}</Notice>}
      {check.data && check.data.length > 0 && (
        <section className="grid gap-2">
          <SectionTitle>{t('attention.disagree')}</SectionTitle>
          <ItemList>
            {check.data.map((pair) => (
              <ReviewCard key={`${pair.first.id}:${pair.second.id}`} title={pair.reason}>
                {[pair.first, pair.second].map((rule) => (
                  <div key={rule.id} className="flex flex-wrap items-center justify-between gap-2 text-sm">
                    <span className="min-w-0 [overflow-wrap:anywhere]">
                      {rule.text} <span className="text-muted-foreground">({rule.scope_label})</span>
                    </span>
                    <RuleLink id={rule.id} />
                  </div>
                ))}
              </ReviewCard>
            ))}
          </ItemList>
        </section>
      )}
      {data.general_rules_full && <Notice>{t('attention.full')}</Notice>}
      {groups.map((group) => (
        <section key={group.key} className="grid gap-2">
          <SectionTitle>{t(`attention.${group.key}`)}</SectionTitle>
          <ItemList>
            {group.rules.map((rule) => (
              <ReviewCard key={rule.id} title={rule.text} meta={rule.scope_label || t('list.scopeMissing')} action={<RuleLink id={rule.id} />}>
                {rule.other_text && <ReviewReason label={t('attention.same')}>{rule.other_text}</ReviewReason>}
              </ReviewCard>
            ))}
          </ItemList>
        </section>
      ))}
      {data.gaps.length > 0 && (
        <section className="grid gap-2">
          <SectionTitle>{t('attention.gaps')}</SectionTitle>
          <ItemList>
            {data.gaps.map((gap) => {
              const href = recordDetailHref(gap.record_type, gap.record_id)
              return (
                <ReviewCard
                  key={`${gap.record_id}:${gap.at}`}
                  title={gap.text || t('attention.noReason')}
                  meta={`${gap.agent} · ${formatDateTime(gap.at, formatting)}`}
                  action={
                    <ReviewActions>
                      {href && (
                        <Button asChild size="sm" variant="ghost">
                          <Link to={href}>{t('list.open')}</Link>
                        </Button>
                      )}
                      <Button size="sm" variant="outline" onClick={() => setTeaching({ recordType: gap.record_type, recordId: gap.record_id, about: gap.text })}>
                        <GraduationCap aria-hidden="true" />
                        {t('teach.open')}
                      </Button>
                    </ReviewActions>
                  }
                />
              )
            })}
          </ItemList>
        </section>
      )}
      {quiet && !check.data?.length && <EmptyState icon={BookOpenCheck} title={t('attention.emptyTitle')} description={t('attention.emptyDescription')} />}
      {teaching && <TeachAiDialog open onOpenChange={(open) => !open && setTeaching(null)} source={teaching} />}
    </div>
  )
}

function HistoryTab() {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const formatting = useRecordFormatting()
  const changes = useChanges()
  const undo = useKnowledgeMutation((id: string) => knowledgeApi.undo(id))
  if (changes.isPending) return <ReviewListSkeleton />
  if (changes.isError) return <ErrorState onRetry={() => void changes.refetch()} />
  if (changes.data.length === 0) return <EmptyState icon={BookOpenCheck} title={t('changes.emptyTitle')} description={t('changes.emptyDescription')} />
  return (
    <ItemList aria-label={t('tabs.changes')}>
      {changes.data.map((change) => (
        <ReviewCard
          key={change.id}
          badge={t(`changes.${change.action}`, { defaultValue: change.action })}
          title={(change.after ?? change.before)?.text ?? ''}
          meta={[(change.after ?? change.before)?.scope_label, change.changed_by_name ?? t('list.fromPackage'), formatDateTime(change.created_at, formatting)].filter(Boolean).join(' · ')}
          action={
            change.can_undo && (
              <Button
                size="sm"
                variant="outline"
                disabled={undo.isPending}
                onClick={() => undo.mutate(change.id, { onSuccess: () => notifySuccess(t('changes.undone')), onError: (error) => notifyError(error) })}
              >
                <Undo2 aria-hidden="true" />
                {t('changes.undo')}
              </Button>
            )
          }
        >
          {change.before && change.after && change.before.text !== change.after.text && (
            <ReviewReason label={t('changes.before')}>{change.before.text}</ReviewReason>
          )}
          {change.before && change.after && change.before.scope_label !== change.after.scope_label && (
            <ReviewReason label={t('changes.beforeScope')}>{change.before.scope_label}</ReviewReason>
          )}
        </ReviewCard>
      ))}
    </ItemList>
  )
}

export function KnowledgePage() {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const [teaching, setTeaching] = useState(false)
  return (
    <Page>
      <PageHeader
        title={t('page.title')}
        description={t('page.description')}
        actions={<PageAction icon={<GraduationCap aria-hidden="true" />} label={t('teach.open')} onClick={() => setTeaching(true)} />}
      />
      <UrlTabs
        tabs={[
          { key: 'all', label: t('tabs.all'), content: <Everything /> },
          { key: 'try', label: t('tabs.try'), content: <TryIt /> },
          { key: 'attention', label: t('tabs.attention'), content: <AttentionTab /> },
          { key: 'changes', label: t('tabs.changes'), content: <HistoryTab /> },
        ]}
      />
      {teaching && <TeachAiDialog open onOpenChange={setTeaching} />}
    </Page>
  )
}
