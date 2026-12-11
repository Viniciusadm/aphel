import { NativeSelect } from '@/components/ui/native-select'
import { ChevronLeft, ChevronRight, Lock, Sparkles } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useSession } from '@/app/session/session-context'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDateTime, useOrganizationUsers, useRecordFormatting } from '@/sdk'
import { activeLocale } from '@/lib/locale'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import {
  AI_FEATURES,
  AI_KEY,
  CALLS_PER_PAGE,
  USE_PERMISSION,
  VIEW_USAGE_PERMISSION,
  featureReady,
  useAiCalls,
  useAiStatus,
  type AiCallFilters,
  type AiStatus,
  type AiTaskStatus,
} from './api'
import { DataDisclosure } from './DataDisclosure'
import { ProvidersPanel } from './ProvidersPanel'
import { RoutingPanel } from './RoutingPanel'
import { AgentsPanel } from './agents/AgentsPanel'
import { useAgents } from './agents/api'
import { AI_INBOUND_SLOT, AI_SETUP_SLOT } from './setup'
import { Slot } from '@/kernel/modules/Slot'
import { useSlotEntries } from '@/kernel/modules/slots'
import { MANAGE_PERMISSION as AGENTS_MANAGE_PERMISSION } from './agents/api'
import { RulesPanel } from './fields/RulesPanel'
import { MANAGE_PERMISSION as FIELDS_MANAGE_PERMISSION, REVIEW_PATH } from './fields/api'
import { AGENT_ACTION_MOMENT } from './agents/slots'
import { PageHeader } from '@/components/ui/page-header'
import { Page } from '@/components/ui/page'
import { UrlTabs, type UrlTab } from '@/components/ui/url-tabs'
import { SETTINGS_MANAGE } from '@/sdk'
import { useIsModuleActive } from '@/kernel/modules/registry'
import { Link, Navigate, useSearchParams } from 'react-router'



const ALL = 'all'

export function AiPage() {
  const t = useModuleTranslation(AI_KEY)
  const { hasPermission } = useSession()
  const canUse = hasPermission(USE_PERMISSION)
  const canViewUsage = hasPermission(VIEW_USAGE_PERMISSION)
  const canManage = hasPermission(SETTINGS_MANAGE)
  const status = useAiStatus(canUse || canViewUsage || canManage)
  const [search] = useSearchParams()
  const inbound = useSlotEntries(AI_INBOUND_SLOT)

  if (search.get('tab') === 'triage') return <Navigate to="?tab=classification" replace />

  if (!canUse && !canViewUsage && !canManage) {
    return <EmptyState icon={Lock} title={t('page.noAccessTitle')} description={t('page.noAccessDescription')} />
  }

  const overview = status.isPending ? (
    <Skeleton className="h-40 w-full" />
  ) : status.isError ? (
    <ErrorState onRetry={() => void status.refetch()} />
  ) : (
    <div className="grid gap-4">
      <StatusCard status={status.data} />
      {canManage ? <SetupChecklist /> : <HowItWorks />}
      <WhereToUse status={status.data} />
      <DataDisclosure status={status.data} />
    </div>
  )
  const tabs: UrlTab[] = [{ key: 'overview', label: t('tabs.overview'), content: overview }]
  if (canManage) {
    tabs.push({
      key: 'connection',
      label: t('tabs.connection'),
      content: (
        <div className="grid gap-8">
          <ProvidersPanel />
          <RoutingPanel />
        </div>
      ),
    })
  }
  if (canManage && inbound.length > 0) {
    tabs.push({ key: 'inbound', label: t('tabs.inbound'), content: <Slot name={AI_INBOUND_SLOT} props={{}} /> })
  }
  if (hasPermission(FIELDS_MANAGE_PERMISSION)) tabs.push({ key: 'classification', label: t('tabs.classification'), content: <RulesPanel /> })
  if (hasPermission(AGENTS_MANAGE_PERMISSION)) {
    tabs.push({
      key: 'agents',
      label: t('tabs.agents'),
      content: <AgentsPanel />,
    })
  }
  if (canViewUsage) tabs.push({ key: 'usage', label: t('tabs.usage'), content: <CallLog tasks={status.data?.tasks ?? []} /> })

  return (
    <Page>
      <PageHeader title={t('page.title')} description={t('page.description')} />
      <UrlTabs tabs={tabs} />
    </Page>
  )
}


function SetupChecklist() {
  const t = useModuleTranslation(AI_KEY)
  const { hasPermission } = useSession()
  const agents = useAgents(hasPermission(AGENTS_MANAGE_PERMISSION))
  const approvalRecordTypes = useMemo(
    () => [...new Set((agents.data ?? []).filter((agent) => agent.enabled && agent.requires_approval).map((agent) => agent.record_type))],
    [agents.data],
  )
  return (
    <section className="grid gap-1 rounded-md border bg-card p-4" aria-labelledby="ai-setup-title">
      <h2 id="ai-setup-title" className="text-base font-semibold">
        {t('setup.title')}
      </h2>
      <p className="text-sm text-muted-foreground">{t('setup.description')}</p>
      <ol className="divide-y">
        <Slot name={AI_SETUP_SLOT} props={{ approvalRecordTypes }} />
      </ol>
    </section>
  )
}

interface HowItWorksItem {
  key: string
  to: string
}

function HowItWorks() {
  const t = useModuleTranslation(AI_KEY)
  const { hasPermission } = useSession()
  const knowledgeActive = useIsModuleActive('knowledge')
  const approvalsActive = useIsModuleActive('approvals')
  const items: HowItWorksItem[] = [
    { key: 'fields', to: hasPermission(FIELDS_MANAGE_PERMISSION) ? '?tab=classification' : REVIEW_PATH },
    { key: 'agents', to: hasPermission(AGENTS_MANAGE_PERMISSION) ? '?tab=agents' : '' },
  ]
  if (knowledgeActive) items.push({ key: 'knowledge', to: '/knowledge' })
  if (approvalsActive) items.push({ key: 'approvals', to: `/approvals?moment=${AGENT_ACTION_MOMENT}` })
  return (
    <section className="grid gap-3" aria-label={t('how.title')}>
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold">{t('how.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('how.description')}</p>
      </div>
      <ul className="grid gap-2 sm:grid-cols-2">
        {items.map((item) => (
          <li key={item.key} className="grid content-start gap-0.5 rounded-md border bg-card px-3 py-2">
            {item.to ? (
              <Link to={item.to} className="text-sm font-medium text-primary underline-offset-4 hover:underline">
                {t(`how.items.${item.key}.title`)}
              </Link>
            ) : (
              <span className="text-sm font-medium">{t(`how.items.${item.key}.title`)}</span>
            )}
            <span className="text-sm text-muted-foreground">{t(`how.items.${item.key}.description`)}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function WhereToUse({ status }: { status: AiStatus }) {
  const t = useModuleTranslation(AI_KEY)
  const features = AI_FEATURES.filter((feature) => featureReady(status, feature))
  if (features.length === 0) return null
  return (
    <section className="grid gap-3" aria-label={t('where.title')}>
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold">{t('where.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('where.description')}</p>
      </div>
      <ul className="grid gap-2 sm:grid-cols-2">
        {features.map((feature) => (
          <li key={feature} className="grid gap-0.5 rounded-md border bg-card px-3 py-2">
            <span className="text-sm font-medium">{t(`features.${feature}`)}</span>
            <span className="text-sm text-muted-foreground">{t(`where.items.${feature}`)}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function StatusCard({ status }: { status: AiStatus }) {
  const t = useModuleTranslation(AI_KEY)
  const percent = status.daily_limit > 0 ? Math.min(100, Math.round((status.used_today / status.daily_limit) * 100)) : 0
  return (
    <div className="grid gap-3 rounded-md border bg-card p-4">
      <div className="flex flex-wrap items-center gap-2">
        <Sparkles className="size-4 text-muted-foreground" aria-hidden="true" />
        <span className="text-sm font-semibold">{t('page.status')}</span>
        <Badge variant={status.configured ? 'success' : 'warning'}>
          {t(status.configured ? 'page.configured' : 'page.notConfigured')}
        </Badge>
      </div>
      {!status.configured && <p className="text-sm text-muted-foreground">{t('page.notConfiguredHelp')}</p>}
      <div className="grid gap-1">
        <div className="flex justify-between text-sm">
          <span>{t('page.usedToday')}</span>
          <span className="tabular-nums">
            {t('page.usage', { used: status.used_today, limit: status.daily_limit })}
          </span>
        </div>
        <div
          className="h-2 overflow-hidden rounded-full bg-muted"
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={status.daily_limit}
          aria-valuenow={status.used_today}
          aria-label={t('page.usedToday')}
        >
          <div className="h-full bg-primary transition-all" style={{ width: `${percent}%` }} />
        </div>
        <p className="text-xs text-muted-foreground">{t('page.userLimit', { count: status.user_hourly_limit })}</p>
      </div>
    </div>
  )
}

function CallLog({ tasks }: { tasks: AiTaskStatus[] }) {
  const t = useModuleTranslation(AI_KEY)
  const locale = activeLocale()
  const taskLabel = (key: string) => {
    const task = tasks.find((item) => item.key === key)
    return task?.labels[locale] ?? task?.labels['pt-BR'] ?? key
  }
  const money = (value: string | null | undefined) =>
    value == null
      ? '—'
      : Number(value).toLocaleString(locale, { style: 'currency', currency: 'USD', maximumFractionDigits: 4 })
  const formatting = useRecordFormatting()
  const users = useOrganizationUsers()
  const [filters, setFilters] = useState<AiCallFilters>({ task: null, status: null, page: 1 })
  const calls = useAiCalls(filters)
  const userName = (id: string | null) =>
    (id && users.data?.find((user) => user.id === id)?.display_name) || t('log.unknownUser')
  const pages = calls.data ? Math.max(1, Math.ceil(calls.data.meta.total / CALLS_PER_PAGE)) : 1

  return (
    <section className="grid gap-3" aria-label={t('log.title')}>
      <div className="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('log.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('log.description')}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          {tasks.length > 0 && (
            <NativeSelect value={filters.task ?? ALL}
              onValueChange={(value) =>
                setFilters((current) => ({ ...current, page: 1, task: value === ALL ? null : value }))
              } className="w-56" aria-label={t('log.feature')}>
              <option value={ALL}>{t('log.allFeatures')}</option>
              {tasks.map((task) => (
                <option key={task.key} value={task.key}>
                  {taskLabel(task.key)}
                </option>
              ))}
            </NativeSelect>
          )}
          <NativeSelect value={filters.status ?? ALL}
            onValueChange={(value) =>
              setFilters((current) => ({
                ...current,
                page: 1,
                status: value === ALL ? null : (value as 'success' | 'error'),
              }))
            } className="w-36" aria-label={t('log.status')}>
              <option value={ALL}>{t('log.allStatuses')}</option>
              <option value="success">{t('log.statuses.success')}</option>
              <option value="error">{t('log.statuses.error')}</option>
            </NativeSelect>
        </div>
      </div>
      {calls.data && (
        <dl className="grid grid-cols-2 gap-2 sm:grid-cols-5">
          {(
            [
              ['calls', calls.data.meta.last_30_days.calls],
              ['errors', calls.data.meta.last_30_days.errors],
              ['inputTokens', calls.data.meta.last_30_days.input_tokens],
              ['outputTokens', calls.data.meta.last_30_days.output_tokens],
            ] as const
          ).map(([key, value]) => (
            <div key={key} className="rounded-md border bg-card px-3 py-2">
              <dt className="text-xs text-muted-foreground">{t(`log.totals.${key}`)}</dt>
              <dd className="text-lg font-semibold tabular-nums">{value.toLocaleString(locale)}</dd>
            </div>
          ))}
          <div className="rounded-md border bg-card px-3 py-2">
            <dt className="text-xs text-muted-foreground">{t('log.totals.cost')}</dt>
            <dd className="text-lg font-semibold tabular-nums">{money(calls.data.meta.last_30_days.cost_usd)}</dd>
          </div>
        </dl>
      )}
      {calls.isPending ? (
        <div className="grid gap-2" aria-busy="true">
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
        </div>
      ) : calls.isError ? (
        <ErrorState onRetry={() => void calls.refetch()} />
      ) : calls.data.data.length === 0 ? (
        <EmptyState icon={Sparkles} title={t('log.emptyTitle')} description={t('log.emptyDescription')} />
      ) : (
        <ul className="grid gap-2">
          {calls.data.data.map((call) => (
            <li key={call.id} className="grid gap-1 rounded-md border bg-card px-3 py-2 text-sm sm:grid-cols-[1fr_auto] sm:items-center">
              <div className="grid min-w-0 gap-0.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium">{taskLabel(call.task)}</span>
                  {call.attempt > 1 && <Badge variant="outline">{t('log.fallback', { attempt: call.attempt })}</Badge>}
                  <Badge variant={call.status === 'success' ? 'secondary' : 'destructive'}>
                    {t(`log.statuses.${call.status}`)}
                  </Badge>
                  {call.error_code && <code className="text-xs text-muted-foreground">{call.error_code}</code>}
                </div>
                <p className="truncate text-xs text-muted-foreground">
                  {userName(call.user_id)} · {formatDateTime(call.created_at, formatting)} · {call.provider} · {call.model}
                </p>
              </div>
              <p className="text-xs text-muted-foreground tabular-nums sm:text-right">
                {t('log.tokens', { input: call.input_tokens ?? '—', output: call.output_tokens ?? '—' })}
                {' · '}
                {t('log.duration', { seconds: (call.duration_ms / 1000).toFixed(1) })}
                {' · '}
                {money(call.cost_usd)}
              </p>
            </li>
          ))}
        </ul>
      )}
      {calls.data && pages > 1 && (
        <div className="flex items-center justify-end gap-2">
          <Button
            size="sm"
            variant="outline"
            disabled={filters.page <= 1}
            onClick={() => setFilters((current) => ({ ...current, page: current.page - 1 }))}
            aria-label={t('log.previous')}
          >
            <ChevronLeft aria-hidden="true" />
          </Button>
          <span className="text-sm tabular-nums">{t('log.page', { page: filters.page, pages })}</span>
          <Button
            size="sm"
            variant="outline"
            disabled={filters.page >= pages}
            onClick={() => setFilters((current) => ({ ...current, page: current.page + 1 }))}
            aria-label={t('log.next')}
          >
            <ChevronRight aria-hidden="true" />
          </Button>
        </div>
      )}
    </section>
  )
}
