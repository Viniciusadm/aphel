import { WorkspaceOptions } from '@/components/ui/workspace-options'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Avatar } from '@/components/ui/avatar'
import { NativeSelect } from '@/components/ui/native-select'
import { Inbox, Lock, MessageCircle, Search, Settings2 } from 'lucide-react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Input } from '@/components/ui/input'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { useRecordFormatting } from '@/sdk'
import { cn } from '@/lib/utils'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import {
  CONVERSATIONS_PER_PAGE,
  MESSAGING_KEY,
  MANAGE_CHANNELS_PERMISSION,
  VIEW_PERMISSION,
  peerLabel,
  useChannels,
  useConversations,
  useMessagingLiveUpdates,
  type AssigneeFilter,
  type Conversation,
  type ConversationFilters,
  type ConversationStatus,
} from './api'
import { ConversationPanel } from './ConversationPanel'
import { ChannelIcon, StatusBadge } from './shared'
import { PageHeader } from '@/components/ui/page-header'
import { Page } from '@/components/ui/page'
import { PageAction } from '@/components/ui/page-action'
import { UnstyledButton } from '@/components/ui/unstyled-button'

const ALL = '__all__'
const ASSIGNEE_FILTERS: AssigneeFilter[] = ['any', 'me', 'none']

const SKELETON_ROWS = 8

export function InboxPage() {
  const t = useModuleTranslation(MESSAGING_KEY)
  const { hasPermission } = useSession()
  const [searchParams, setSearchParams] = useSearchParams()
  const selected = searchParams.get('conversation')
  const [filters, setFilters] = useState<ConversationFilters>({
    channelId: null,
    status: 'open',
    assignee: 'any',
    unread: false,
    search: '',
    page: 1,
  })
  const canView = hasPermission(VIEW_PERMISSION)
  const channels = useChannels(canView)
  const conversations = useConversations(filters, canView)
  useMessagingLiveUpdates(canView)

  if (!canView) {
    return <EmptyState icon={Lock} title={t('inbox.noAccessTitle')} description={t('inbox.noAccessDescription')} />
  }

  const update = (patch: Partial<ConversationFilters>) => setFilters((current) => ({ ...current, page: 1, ...patch }))
  const select = (id: string | null) => {
    const next = new URLSearchParams(searchParams)
    if (id) next.set('conversation', id)
    else next.delete('conversation')
    setSearchParams(next)
  }
  const total = conversations.data?.meta.total ?? 0
  const pages = Math.max(1, Math.ceil(total / CONVERSATIONS_PER_PAGE))

  return (
    <Page className={cn(selected && "max-md:[&>[data-slot=page-header]]:hidden")}>
<PageHeader title={t('inbox.title')} description={t('inbox.description')} actions={hasPermission(MANAGE_CHANNELS_PERMISSION) && (
        <PageAction variant="outline" to="/integrations/channels" icon={<Settings2 aria-hidden="true" />} label={t('inbox.manageChannels')} />
      )} />

      <div className="grid gap-3 md:h-[calc(100dvh-11rem)] md:min-h-[520px] md:grid-cols-[minmax(260px,340px)_minmax(0,1fr)]">
        <aside
          className={cn('min-h-0 flex-col gap-2 rounded-md border bg-card p-2', selected ? 'hidden md:flex' : 'flex')}
          aria-label={t('inbox.listLabel')}
        >
          <div className="flex items-center gap-2">
            <div className="relative min-w-0 flex-1">
              <Search
                className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                value={filters.search}
                onChange={(event) => update({ search: event.target.value })}
                placeholder={t('inbox.search')}
                aria-label={t('inbox.search')}
                className="pl-8"
              />
            </div>
            <WorkspaceOptions compact label={t('inbox.filters.title')} count={Number(filters.assignee !== 'any') + Number(Boolean(filters.channelId)) + Number(filters.unread)}>
            <NativeSelect value={filters.assignee} onValueChange={(value) => update({ assignee: value as AssigneeFilter })} aria-label={t('inbox.filters.assignee')}>
                {ASSIGNEE_FILTERS.map((assignee) => (
                  <option key={assignee} value={assignee}>
                    {t(`inbox.filters.assignees.${assignee}`)}
                  </option>
                ))}
              </NativeSelect>
            <NativeSelect value={filters.channelId ?? ALL}
              onValueChange={(value) => update({ channelId: value === ALL ? null : value })} aria-label={t('inbox.filters.channel')}>
                <option value={ALL}>{t('inbox.filters.allChannels')}</option>
                {(channels.data?.data ?? []).map((channel) => (
                  <option key={channel.id} value={channel.id}>
                    {channel.name}
                  </option>
                ))}
              </NativeSelect>
            <Button
              type="button"
              variant={filters.unread ? 'secondary' : 'outline'}
              aria-pressed={filters.unread}
              onClick={() => update({ unread: !filters.unread })}
            >
              {t('inbox.filters.unread')}
            </Button>
          </WorkspaceOptions>
          </div>
          <SegmentedControl
            mobile="chips"
            aria-label={t('inbox.filters.status')}
            className="w-full [&>button]:flex-1"
            value={filters.status ?? ALL}
            onValueChange={(value) => update({ status: value === ALL ? null : (value as ConversationStatus) })}
            options={[
              { value: 'open', label: t('inbox.statusTabs.open') },
              { value: 'pending', label: t('inbox.statusTabs.pending') },
              { value: 'resolved', label: t('inbox.statusTabs.resolved') },
              { value: ALL, label: t('inbox.statusTabs.all') },
            ]}
          />
          <div className="min-h-0 flex-1 overflow-y-auto">
            {conversations.isPending ? (
              <ul className="grid gap-1" aria-busy="true">
                {Array.from({ length: SKELETON_ROWS }, (_, index) => (
                  <li key={index} className="flex items-start gap-3 border-l-2 border-transparent px-2.5 py-2.5">
                    <Skeleton className="size-10 shrink-0 rounded-full" />
                    <span className="grid min-w-0 flex-1 gap-0.5">
                      <span className="flex min-w-0 items-center gap-2">
                        <SkeletonLine line="h-5 flex-1" className="h-3.5 w-32 max-w-full" />
                        <SkeletonLine line="h-4" className="h-3 w-8" />
                      </span>
                      <span className={cn('flex min-w-0 items-center gap-2', !filters.status && 'h-5.5')}>
                        <Skeleton className="size-3 shrink-0 rounded-sm" />
                        <SkeletonLine line="h-4 flex-1" className="h-3 w-40 max-w-full" />
                        {!filters.status && <Skeleton className="h-5.5 w-14" />}
                      </span>
                    </span>
                  </li>
                ))}
              </ul>
            ) : conversations.isError ? (
              <ErrorState onRetry={() => void conversations.refetch()} />
            ) : conversations.data.data.length === 0 ? (
              channels.data?.data.length === 0 ? (
                <EmptyState
                  icon={Inbox}
                  title={t('inbox.noChannelsTitle')}
                  description={t('inbox.noChannelsDescription')}
                  action={
                    hasPermission(MANAGE_CHANNELS_PERMISSION) ? (
                      <Button asChild size="sm">
                        <Link to="/integrations/channels">{t('inbox.connectChannel')}</Link>
                      </Button>
                    ) : undefined
                  }
                />
              ) : (
                <EmptyState icon={Inbox} title={t('inbox.emptyTitle')} description={t('inbox.emptyDescription')} />
              )
            ) : (
              <ul className="grid gap-1">
                {conversations.data.data.map((conversation) => (
                  <ConversationRow
                    key={conversation.id}
                    conversation={conversation}
                    active={conversation.id === selected}
                    showStatus={!filters.status}
                    onSelect={() => select(conversation.id)}
                  />
                ))}
              </ul>
            )}
          </div>
          {pages > 1 && (
            <div className="flex items-center justify-between gap-2 border-t pt-2 text-xs text-muted-foreground">
              <Button
                size="sm"
                variant="ghost"
                disabled={filters.page <= 1}
                onClick={() => setFilters((current) => ({ ...current, page: current.page - 1 }))}
              >
                {t('inbox.previous')}
              </Button>
              <span>{t('inbox.page', { page: filters.page, pages })}</span>
              <Button
                size="sm"
                variant="ghost"
                disabled={filters.page >= pages}
                onClick={() => setFilters((current) => ({ ...current, page: current.page + 1 }))}
              >
                {t('inbox.next')}
              </Button>
            </div>
          )}
        </aside>

        <div className={cn('min-h-0 min-w-0 overflow-hidden rounded-md border bg-card', selected ? 'flex' : 'hidden md:flex')}>
          {selected ? (
            <ConversationPanel key={selected} conversationId={selected} onBack={() => select(null)} />
          ) : (
            <EmptyState
              className="m-4 flex-1 border-none"
              icon={MessageCircle}
              title={t('inbox.selectTitle')}
              description={t('inbox.selectDescription')}
            />
          )}
        </div>
      </div>
    </Page>
  )
}

function shortTime(iso: string, locale: string, timeZone: string): string {
  const date = new Date(iso)
  const dayKey = (value: Date) => new Intl.DateTimeFormat('en-CA', { timeZone }).format(value)
  const sameDay = dayKey(date) === dayKey(new Date())
  return new Intl.DateTimeFormat(
    locale,
    sameDay ? { hour: '2-digit', minute: '2-digit', timeZone } : { day: '2-digit', month: '2-digit', timeZone },
  ).format(date)
}

function ConversationRow({
  conversation,
  active,
  showStatus,
  onSelect,
}: {
  conversation: Conversation
  active: boolean
  showStatus: boolean
  onSelect: () => void
}) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const formatting = useRecordFormatting()
  const unread = conversation.unread_count > 0
  const name = peerLabel(conversation)
  return (
    <li>
      <UnstyledButton
        onClick={onSelect}
        aria-current={active ? 'true' : undefined}
        className={cn(
          'flex w-full items-start gap-3 rounded-lg border-l-2 border-transparent px-2.5 py-2.5 text-left transition-colors hover:bg-accent/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
          active && 'border-primary bg-accent',
        )}
      >
        <Avatar name={name} size="lg" className="size-10 text-sm" />
        <span className="grid min-w-0 flex-1 gap-0.5">
          <span className="flex min-w-0 items-baseline gap-2">
            <span className={cn('min-w-0 flex-1 truncate text-sm', unread ? 'font-semibold' : 'font-medium')}>{name}</span>
            <time dateTime={conversation.last_message_at} className={cn('shrink-0 text-xs', unread ? 'font-medium text-primary' : 'text-muted-foreground')}>
              {shortTime(conversation.last_message_at, formatting.locale, formatting.timezone)}
            </time>
          </span>
          {conversation.subject && <span className="truncate text-xs font-medium">{conversation.subject}</span>}
          <span className="flex min-w-0 items-center gap-2">
            <ChannelIcon kind={conversation.channel.kind} className="size-3 text-muted-foreground" />
            <span className={cn('min-w-0 flex-1 truncate text-xs', unread ? 'text-foreground' : 'text-muted-foreground')}>
              {conversation.last_message_direction === 'out' && `${conversation.handler ? t('panel.automatic') : t('inbox.you')}: `}
              {conversation.last_message_preview ?? ''}
            </span>
            {unread && (
              <Badge aria-label={t('inbox.unreadCount', { count: conversation.unread_count })}>{conversation.unread_count}</Badge>
            )}
            {showStatus && <StatusBadge status={conversation.status} />}
          </span>
        </span>
      </UnstyledButton>
    </li>
  )
}
