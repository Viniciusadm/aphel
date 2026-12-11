import { ClipboardCheck } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useSession } from '@/app/session/session-context'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { UrlTabs } from '@/components/ui/url-tabs'
import { NO_FILTER_CONTEXT, useFilters } from '@/kernel/modules/filters'
import { useLabelTranslator, useModuleTranslation } from '@/kernel/modules/i18n'
import { cn } from '@/lib/utils'
import { AI_KEY } from './api'
import { NO_REVIEW_TABS, type AiReviewTab } from './review'

function useReviewTabs(): AiReviewTab[] {
  const { hasPermission } = useSession()
  const tabs = useFilters('ai.review.tabs', NO_REVIEW_TABS, NO_FILTER_CONTEXT)
  return useMemo(
    () => tabs.filter((tab) => !tab.permission || hasPermission(tab.permission)).sort((left, right) => left.order - right.order),
    [tabs, hasPermission],
  )
}

function CountProbe({ tab, onCount }: { tab: AiReviewTab; onCount: (key: string, count: number) => void }) {
  const count = tab.useCount() ?? 0
  useEffect(() => onCount(tab.key, count), [count, onCount, tab.key])
  return null
}

function useCounts() {
  const [counts, setCounts] = useState<Record<string, number>>({})
  const report = useCallback(
    (key: string, count: number) => setCounts((current) => (current[key] === count ? current : { ...current, [key]: count })),
    [],
  )
  return [counts, report] as const
}

export function AiReviewPage() {
  const t = useModuleTranslation(AI_KEY)
  const translate = useLabelTranslator()
  const tabs = useReviewTabs()
  const [counts, report] = useCounts()
  return (
    <Page>
      <PageHeader title={t('review.title')} description={t('review.description')} />
      {tabs.map((tab) => (
        <CountProbe key={tab.key} tab={tab} onCount={report} />
      ))}
      {tabs.length === 0 ? (
        <EmptyState icon={ClipboardCheck} title={t('review.emptyTitle')} description={t('review.emptyDescription')} />
      ) : (
        <UrlTabs
          tabs={tabs.map((tab) => {
            const label = translate(tab.label.ns, tab.label.key)
            const count = counts[tab.key] ?? 0
            return { key: tab.key, label: count > 0 ? `${label} (${count > 99 ? '99+' : count})` : label, content: <tab.Content /> }
          })}
        />
      )}
    </Page>
  )
}

export function AiReviewNavBadge({ collapsed = false }: { collapsed?: boolean }) {
  const t = useModuleTranslation(AI_KEY)
  const tabs = useReviewTabs().filter((tab) => tab.actionable)
  const [counts, report] = useCounts()
  const value = tabs.reduce((total, tab) => total + (counts[tab.key] ?? 0), 0)
  return (
    <>
      {tabs.map((tab) => (
        <CountProbe key={tab.key} tab={tab} onCount={report} />
      ))}
      {value > 0 && (
        <Badge count size="sm" aria-label={t('review.pending', { count: value })} className={cn(collapsed ? 'absolute top-0.5 right-0.5' : 'ml-auto')}>
          {value > 99 ? '99+' : String(value)}
        </Badge>
      )}
    </>
  )
}
