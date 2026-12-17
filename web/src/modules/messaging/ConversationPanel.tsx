import { FieldError as SharedFieldError } from '@/components/ui/field-error'
import { useQueryClient } from '@tanstack/react-query'
import { AlertCircle, ArrowLeft, ArrowRightLeft, Bot, Check, CheckCheck, Clock, Maximize2, PanelLeftClose, PanelLeftOpen, PanelRightClose, PanelRightOpen, Send } from 'lucide-react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { useSession } from '@/app/session/session-context'
import { notifyError } from '@/components/feedback'
import { isApiError } from '@/api'
import { Avatar } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { ErrorState } from '@/components/ui/error-state'
import { Textarea } from '@/components/ui/textarea'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { dayKey, formatDateTime, useOrganizationUsers, useRecordFormatting } from '@/sdk'
import { HtmlFrame } from '@/sdk/email'
import { splitHistory } from '@/lib/message-history'
import { cn } from '@/lib/utils'
import { readStorage, writeStorage } from '@/lib/storage'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { Slot } from '@/kernel/modules/Slot'
import { chordText, useActionKeys, useKeybindingProps } from '@/kernel/keybindings'
import {
  MESSAGING_KEY,
  REPLY_PERMISSION,
  messagingApi,
  messagingKeys,
  peerLabel,
  messageShowsBody,
  primaryContact,
  useConversation,
  useMessageHtml,
  type Conversation,
  type Message,
  type TransferInfo,
} from './api'
import { KNOWN_ERRORS, errorText } from './errors'
import { MessageAttachments } from './Attachments'
import { ConversationDetails } from './ConversationDetails'
import { ConversationPanelSkeleton } from './ConversationPanelSkeleton'
import { ChannelIcon, StatusBadge } from './shared'
import { TransferDialog } from './TransferDialog'
import { Field } from '@/components/ui/field'
import { linkify } from '@/components/markdown/parse'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { UnstyledButton } from '@/components/ui/unstyled-button'

const DETAILS_STORAGE_KEY = 'messaging.details.open'
const WIDE_QUERY = '(min-width: 100rem)'
const GROUP_GAP_MS = 5 * 60 * 1000
const COMPOSER_MAX_HEIGHT = 192

function subscribeWide(onChange: () => void) {
  const media = window.matchMedia(WIDE_QUERY)
  media.addEventListener('change', onChange)
  return () => media.removeEventListener('change', onChange)
}

function useWide() {
  return useSyncExternalStore(
    subscribeWide,
    () => window.matchMedia(WIDE_QUERY).matches,
    () => false,
  )
}

export interface ConversationPanelProps {
  conversationId: string
  onBack: () => void
  listHidden: boolean
  onToggleList: () => void
}

export function ConversationPanel({ conversationId, onBack, listHidden, onToggleList }: ConversationPanelProps) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const queryClient = useQueryClient()
  const detail = useConversation(conversationId)
  const { hasPermission } = useSession()
  const markedRead = useRef(false)
  const unread = detail.data?.conversation.unread_count ?? 0
  const wide = useWide()
  const [docked, setDocked] = useState(() => readStorage(DETAILS_STORAGE_KEY) !== '0')
  const [overlay, setOverlay] = useState(false)
  const detailsVisible = wide ? docked : overlay

  const gone = detail.isError && isApiError(detail.error) && detail.error.status === 404
  useEffect(() => {
    if (gone) onBack()
  }, [gone, onBack])

  useEffect(() => {
    if (unread === 0 || markedRead.current) return
    markedRead.current = true
    void messagingApi
      .markRead(conversationId)
      .then(() => queryClient.invalidateQueries({ queryKey: messagingKeys.conversations() }))
      .catch(() => undefined)
  }, [unread, conversationId, queryClient])

  useEffect(() => {
    if (wide || !overlay) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOverlay(false)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [wide, overlay])

  const setDetails = (open: boolean) => {
    if (wide) {
      setDocked(open)
      writeStorage(DETAILS_STORAGE_KEY, open ? '1' : '0')
    } else {
      setOverlay(open)
    }
  }

  if (detail.isPending) {
    return <ConversationPanelSkeleton canReply={hasPermission(REPLY_PERMISSION)} />
  }
  if (detail.isError) {
    return (
      <div className="w-full p-4">
        <ErrorState onRetry={() => void detail.refetch()} />
      </div>
    )
  }
  const { conversation, messages, total_messages, transfer } = detail.data
  return (
    <div className="relative flex min-h-0 w-full">
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <ConversationHeader
          conversation={conversation}
          transfer={transfer ?? null}
          onBack={onBack}
          listHidden={listHidden}
          onToggleList={onToggleList}
          detailsOpen={detailsVisible}
          onToggleDetails={() => setDetails(!detailsVisible)}
          onShowDetails={() => setDetails(true)}
        />
        <MessageList conversationId={conversationId} messages={messages} hiddenCount={Math.max(0, total_messages - messages.length)} />
        <Composer conversation={conversation} />
        <span className="sr-only">{t('panel.title', { name: peerLabel(conversation) })}</span>
      </div>
      {detailsVisible && (
        <aside
          aria-label={t('details.title')}
          className={cn(
            'min-h-0 shrink-0 overflow-y-auto border-l bg-card',
            wide ? 'w-80' : 'absolute inset-y-0 right-0 z-20 w-full shadow-lg sm:w-80',
          )}
        >
          <ConversationDetails conversation={conversation} transfer={transfer ?? null} onClose={() => setDetails(false)} />
        </aside>
      )}
    </div>
  )
}

function ConversationHeader({
  conversation,
  transfer,
  onBack,
  listHidden,
  onToggleList,
  detailsOpen,
  onToggleDetails,
  onShowDetails,
}: {
  conversation: Conversation
  transfer: TransferInfo | null
  onBack: () => void
  listHidden: boolean
  onToggleList: () => void
  detailsOpen: boolean
  onToggleDetails: () => void
  onShowDetails: () => void
}) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const users = useOrganizationUsers()
  const { hasPermission } = useSession()
  const [moving, setMoving] = useState(false)
  const mover = transfer?.moved_by ? users.data?.find((user) => user.id === transfer.moved_by)?.display_name : undefined
  const received = transfer?.received_in ?? conversation.channel
  const moved = received.id !== conversation.channel.id
  const canMove = conversation.channel.uses_references && hasPermission(REPLY_PERMISSION)
  const origin = [
    t('panel.receivedAt', { address: received.address || received.name }),
    moved && (mover ? t('transfer.movedToBy', { name: conversation.channel.name, person: mover }) : t('transfer.movedTo', { name: conversation.channel.name })),
  ]
    .filter(Boolean)
    .join(' · ')
  return (
    <header className="flex min-w-0 items-center gap-2 border-b bg-muted/30 px-3 py-2">
      <Button variant="ghost" size="icon" className="md:hidden" onClick={onBack} aria-label={t('panel.back')}>
        <ArrowLeft />
      </Button>
      <Button
        variant="ghost"
        size="icon"
        className="max-md:hidden"
        onClick={onToggleList}
        aria-expanded={!listHidden}
        aria-label={t(listHidden ? 'panel.showList' : 'panel.hideList')}
        title={t(listHidden ? 'panel.showList' : 'panel.hideList')}
      >
        {listHidden ? <PanelLeftOpen /> : <PanelLeftClose />}
      </Button>
      <Avatar name={peerLabel(conversation)} size="md" />
      <div className="grid min-w-0 flex-1">
        <div className="flex min-w-0 items-baseline gap-2 max-md:flex-col max-md:items-stretch max-md:gap-0">
          <h2 className="truncate text-sm font-semibold">{peerLabel(conversation)}</h2>
          <span className="truncate text-xs text-muted-foreground" title={moved && transfer?.reason ? `${origin}: ${transfer.reason}` : origin}>
            {origin}
          </span>
        </div>
        <p className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
          <ChannelIcon kind={conversation.channel.kind} className="size-3.5" />
          <span className="truncate">
            {[conversation.peer, conversation.subject].filter(Boolean).join(' · ')}
          </span>
        </p>
      </div>
      {conversation.handler && (
        <UnstyledButton className="rounded-(--badge-radius) focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none" onClick={onShowDetails}>
          <Badge tone="primary" icon={<Bot aria-hidden="true" />}>
            {t('handler.chip')}
          </Badge>
        </UnstyledButton>
      )}
      <StatusBadge status={conversation.status} />
      {canMove && (
        <>
          <Button variant="ghost" size="icon" className="max-md:hidden" onClick={() => setMoving(true)} aria-label={t('transfer.open')} title={t('transfer.open')}>
            <ArrowRightLeft />
          </Button>
          <TransferDialog conversationId={conversation.id} currentChannelId={conversation.channel.id} open={moving} onOpenChange={setMoving} />
        </>
      )}
      <Button
        variant="ghost"
        size="icon"
        onClick={onToggleDetails}
        aria-expanded={detailsOpen}
        aria-label={t(detailsOpen ? 'details.hide' : 'details.show')}
        title={t(detailsOpen ? 'details.hide' : 'details.show')}
      >
        {detailsOpen ? <PanelRightClose /> : <PanelRightOpen />}
      </Button>
    </header>
  )
}

function StatusIcon({ message }: { message: Message }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const label = t(`messageStatus.${message.status}`)
  const className = 'size-3.5'
  switch (message.status) {
    case 'queued':
    case 'sending':
      return <Clock className={className} aria-label={label} />
    case 'sent':
      return <Check className={className} aria-label={label} />
    case 'delivered':
      return <CheckCheck className={className} aria-label={label} />
    case 'read':
      return <CheckCheck className={cn(className, 'text-primary')} aria-label={label} />
    case 'failed':
      return <AlertCircle className={cn(className, 'text-destructive')} aria-label={label} />
    default:
      return null
  }
}

function authorKey(message: Message): string {
  if (message.direction === 'in') return `in:${message.sender}`
  return `out:${message.sent_by_user_id ?? (message.sent_by_service ? 'service' : 'team')}`
}

type MessageRow = { message: Message; day: string | null; startsDay: boolean; startsGroup: boolean }

function buildRows(messages: Message[], timeZone: string): MessageRow[] {
  let previous: Message | null = null
  let previousDay: string | null = null
  return messages.map((message) => {
    const day = dayKey(message.created_at, timeZone)
    const startsDay = previous === null || day !== previousDay
    const startsGroup =
      startsDay ||
      previous === null ||
      authorKey(previous) !== authorKey(message) ||
      Date.parse(message.created_at) - Date.parse(previous.created_at) > GROUP_GAP_MS
    previous = message
    previousDay = day
    return { message, day, startsDay, startsGroup }
  })
}

function DaySeparator({ iso, day, now }: { iso: string; day: string | null; now: Date }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const formatting = useRecordFormatting()
  let label: string
  if (day && day === dayKey(now, formatting.timezone)) label = t('panel.today')
  else if (day && day === dayKey(new Date(now.getTime() - 86_400_000), formatting.timezone)) label = t('panel.yesterday')
  else {
    const sameYear = new Date(iso).getFullYear() === now.getFullYear()
    const text = new Intl.DateTimeFormat(formatting.locale, {
      timeZone: formatting.timezone,
      weekday: 'long',
      day: 'numeric',
      month: 'long',
      ...(sameYear ? {} : { year: 'numeric' }),
    }).format(new Date(iso))
    label = text.charAt(0).toLocaleUpperCase(formatting.locale) + text.slice(1)
  }
  return (
    <li role="separator" className="mt-5 mb-1 flex items-center gap-3 text-xs font-medium text-muted-foreground first:mt-0">
      <span className="h-px flex-1 bg-border" />
      <span className="rounded-full border bg-card px-2.5 py-0.5">{label}</span>
      <span className="h-px flex-1 bg-border" />
    </li>
  )
}

function MessageBody({ body, quoteLine }: { body: string; quoteLine: number | null }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const [showQuote, setShowQuote] = useState(false)
  const { reply, history } = splitHistory(body, quoteLine)
  return (
    <div className="grid min-w-0 gap-1">
      <p className="min-w-0 text-[15px] leading-relaxed [overflow-wrap:anywhere] whitespace-pre-wrap">{linkify(reply)}</p>
      {history !== null && (
        <>
          <Button
            type="button"
            variant="link"
            size="sm"
            className="h-auto justify-self-start p-0 text-xs"
            aria-expanded={showQuote}
            onClick={() => setShowQuote((current) => !current)}
          >
            {t(showQuote ? 'panel.hideQuote' : 'panel.showQuote')}
          </Button>
          {showQuote && (
            <p className="min-w-0 border-l-2 pl-2 text-sm text-muted-foreground [overflow-wrap:anywhere] whitespace-pre-wrap">
              {linkify(history)}
            </p>
          )}
        </>
      )}
    </div>
  )
}

function MessageTime({ message }: { message: Message }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const formatting = useRecordFormatting()
  const time = new Intl.DateTimeFormat(formatting.locale, { timeZone: formatting.timezone, timeStyle: 'short' }).format(
    new Date(message.created_at),
  )
  const details = [
    formatDateTime(message.created_at, formatting),
    message.sent_at ? `${t('messageStatus.sent')}: ${formatDateTime(message.sent_at, formatting)}` : null,
    message.delivered_at ? `${t('messageStatus.delivered')}: ${formatDateTime(message.delivered_at, formatting)}` : null,
    message.read_at ? `${t('messageStatus.read')}: ${formatDateTime(message.read_at, formatting)}` : null,
  ].filter((line): line is string => line !== null)
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <time dateTime={message.created_at} tabIndex={0} className="cursor-default rounded-sm tabular-nums focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
          {time}
        </time>
      </TooltipTrigger>
      <TooltipContent>
        {details.map((line) => (
          <div key={line}>{line}</div>
        ))}
      </TooltipContent>
    </Tooltip>
  )
}

function EmailBody({ conversationId, message }: { conversationId: string; message: Message }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const [formatted, setFormatted] = useState(message.html === 'designed')
  const [full, setFull] = useState(false)
  const html = useMessageHtml(conversationId, message.id, formatted)
  const title = message.subject ?? t('panel.emailTitle')
  return (
    <div className="grid min-w-0 gap-1.5">
      {!formatted || html.isError ? (
        <MessageBody body={message.body} quoteLine={message.quote_line ?? null} />
      ) : html.data ? (
        <HtmlFrame html={html.data.html} title={title} />
      ) : (
        <Skeleton className="h-40 w-full" />
      )}
      {html.isError && formatted && <span className="text-xs text-muted-foreground">{t('panel.formattedFailed')}</span>}
      <div className="flex flex-wrap items-center gap-3">
      <Button
        type="button"
        variant="link"
        size="sm"
        className="h-auto justify-self-start p-0 text-xs"
        onClick={() => {
          if (html.isError) void html.refetch()
          setFormatted((current) => !current || html.isError)
        }}
      >
        {t(formatted && !html.isError ? 'panel.showText' : 'panel.showFormatted')}
      </Button>
      {formatted && html.data && (
        <Button type="button" variant="link" size="sm" className="h-auto justify-self-start p-0 text-xs" onClick={() => setFull(true)}>
          <Maximize2 className="size-3.5" aria-hidden="true" />
          {t('panel.fullScreen')}
        </Button>
      )}
      </div>
      {html.data && (
        <Dialog open={full} onOpenChange={setFull}>
          <DialogContent size="3xl" className="h-[calc(100dvh-2rem)]">
            <DialogHeader>
              <DialogTitle>{title}</DialogTitle>
              <DialogDescription>{t('panel.receivedFrom', { sender: message.sender_name || message.sender })}</DialogDescription>
            </DialogHeader>
            <HtmlFrame html={html.data.html} title={title} />
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}

function MessageBubble({ conversationId, message, startsGroup }: { conversationId: string; message: Message; startsGroup: boolean }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const users = useOrganizationUsers()
  const outgoing = message.direction === 'out'
  const automatic = outgoing && !message.sent_by_user_id && Boolean(message.sent_by_service)
  const author = outgoing
    ? (users.data?.find((user) => user.id === message.sent_by_user_id)?.display_name ?? (message.sent_by_service ? t('panel.automatic') : t('panel.team')))
    : message.sender_name || message.sender
  const placeholder =
    message.body.trim() === '' && message.attachments.length === 0 ? t(`messageTypes.${message.message_type}`, { defaultValue: t('messageTypes.other') }) : null
  return (
    <li className={cn('flex flex-col', outgoing ? 'items-end' : 'items-start', startsGroup ? 'mt-3 first:mt-0' : 'mt-0.5')}>
      {startsGroup && (
        <span className={cn('mb-1 flex items-center gap-1 px-1 text-xs font-medium text-muted-foreground', automatic && 'text-primary')}>
          {automatic && <Bot className="size-3.5" aria-hidden="true" />}
          {author}
        </span>
      )}
      <div
        className={cn(
          'grid min-w-0 max-w-[85%] grid-cols-[minmax(0,1fr)] gap-1 rounded-2xl border px-3 py-2 sm:max-w-[min(75%,70ch)]',
          message.html && 'sm:max-w-full',
          message.html === 'designed' && 'w-full max-w-full',
          outgoing ? 'border-primary/20 bg-primary/10' : 'border-transparent bg-muted',
          automatic && 'border-dashed border-primary/40 bg-primary/5',
          startsGroup && (outgoing ? 'rounded-tr-md' : 'rounded-tl-md'),
        )}
      >
        {message.subject && <span className="text-xs font-semibold [overflow-wrap:anywhere]">{message.subject}</span>}
        <MessageAttachments attachments={message.attachments} />
        {placeholder ? (
          <span className="text-sm text-muted-foreground italic">{placeholder}</span>
        ) : message.html ? (
          <EmailBody conversationId={conversationId} message={message} />
        ) : (
          messageShowsBody(message.body, message.attachments) && (
            <MessageBody body={message.body} quoteLine={message.quote_line ?? null} />
          )
        )}
        <span className="flex items-center justify-end gap-1 text-[11px] text-muted-foreground">
          <MessageTime message={message} />
          {outgoing && <StatusIcon message={message} />}
        </span>
        {message.status === 'failed' && (
          <span className="text-xs text-destructive">
            {message.error_code && KNOWN_ERRORS.includes(message.error_code)
              ? t(`errors.${message.error_code}`)
              : t('panel.sendFailed', { reason: message.error_message ?? message.error_code ?? '' })}
          </span>
        )}
      </div>
    </li>
  )
}

function MessageList({ conversationId, messages, hiddenCount }: { conversationId: string; messages: Message[]; hiddenCount: number }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const formatting = useRecordFormatting()
  const end = useRef<HTMLDivElement>(null)
  const last = messages.at(-1)?.id
  const [now] = useState(() => new Date())
  const rows = useMemo(() => buildRows(messages, formatting.timezone), [messages, formatting.timezone])

  useEffect(() => {
    end.current?.scrollIntoView({ block: 'end' })
  }, [last])

  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-3 py-3 max-md:min-h-[240px]" aria-live="polite">
      <div className="mx-auto max-w-5xl">
        {hiddenCount > 0 && (
          <p className="mb-4 flex items-center gap-3 text-xs text-muted-foreground">
            <span className="h-px flex-1 bg-border" />
            {t('panel.olderHidden', { count: hiddenCount })}
            <span className="h-px flex-1 bg-border" />
          </p>
        )}
        <ul className="flex flex-col" aria-label={t('panel.messages')}>
          {rows.flatMap((row) => {
            const items = []
            if (row.startsDay) items.push(<DaySeparator key={`day:${row.message.id}`} iso={row.message.created_at} day={row.day} now={now} />)
            items.push(<MessageBubble key={row.message.id} conversationId={conversationId} message={row.message} startsGroup={row.startsGroup} />)
            return items
          })}
        </ul>
        <div ref={end} />
      </div>
    </div>
  )
}

function Composer({ conversation }: { conversation: Conversation }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const formatting = useRecordFormatting()
  const queryClient = useQueryClient()
  const { hasPermission } = useSession()
  const [value, setValue] = useState('')
  const [sending, setSending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const textarea = useRef<HTMLTextAreaElement>(null)
  useLayoutEffect(() => {
    const element = textarea.current
    if (!element) return
    element.style.height = 'auto'
    element.style.height = `${Math.min(element.scrollHeight + 2, COMPOSER_MAX_HEIGHT)}px`
  }, [value])
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 10_000)
    return () => clearInterval(timer)
  }, [])

  const send = async () => {
    if (!value.trim()) return
    setSending(true)
    setError(null)
    try {
      await messagingApi.reply(conversation.id, value)
      setValue('')
      await queryClient.invalidateQueries({ queryKey: messagingKeys.conversations() })
    } catch (caught) {
      const known = errorText(t, caught)
      setError(known)
      if (!known) notifyError(caught)
    } finally {
      setSending(false)
    }
  }

  const sendKeys = useKeybindingProps<HTMLTextAreaElement>({ 'messaging.send': () => void send() })
  const sendChord = useActionKeys('messaging.send')[0]

  if (!hasPermission(REPLY_PERMISSION)) {
    return <p className="border-t p-3 text-sm text-muted-foreground">{t('composer.readOnly')}</p>
  }
  if (!conversation.channel.is_active || !conversation.channel.available) {
    return <p className="border-t p-3 text-sm text-muted-foreground">{t('composer.channelInactive')}</p>
  }
  const windowEnd = conversation.reply_window_ends_at ? Date.parse(conversation.reply_window_ends_at) : null
  const windowClosed = conversation.channel.reply_window_seconds !== null && (windowEnd === null || windowEnd < now)
  if (windowClosed) {
    return <p className="border-t p-3 text-sm text-muted-foreground">{t('composer.windowClosed')}</p>
  }
  const contact = primaryContact(conversation)

  return (
    <form
      className="flex flex-wrap items-end gap-2 border-t p-2"
      onSubmit={(event) => {
        event.preventDefault()
        void send()
      }}
    >
      <Field id={`reply-${conversation.id}`} label={t('composer.label')} hideLabel className="min-w-60 flex-1">
      <Textarea
        id={`reply-${conversation.id}`}
        value={value}
        ref={textarea}
        rows={1}
        className="min-h-10 resize-none"
        maxLength={conversation.channel.max_body_chars}
        placeholder={
          sendChord
            ? t(conversation.channel.uses_references ? 'composer.emailPlaceholder' : 'composer.placeholder', { keys: chordText(sendChord) })
            : t(conversation.channel.uses_references ? 'composer.emailPlaceholderPlain' : 'composer.placeholderPlain')
        }
        onChange={(event) => setValue(event.target.value)}
        onKeyDown={sendKeys.onKeyDown}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `reply-error-${conversation.id}` : undefined}
      />
      {error && (
        <SharedFieldError id={`reply-error-${conversation.id}`}>
          {error}
        </SharedFieldError>
      )}
      </Field>
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex flex-wrap items-center gap-1">
          <Slot
            name="composer.tools"
            props={{
              context: conversation.channel.uses_references ? 'email' : 'message',
              subject: contact ? { recordType: 'people.person', recordId: contact.id } : undefined,
              records: conversation.links
                .filter((link) => link.accessible)
                .map((link) => ({ recordType: link.record_type, recordId: link.id })),
              value,
              onChange: setValue,
            }}
          />
        </div>
        <div className="ml-auto flex items-center gap-2">
          {windowEnd !== null && (
            <span className="hidden text-xs text-muted-foreground 2xl:inline">
              {t('composer.windowUntil', { date: formatDateTime(new Date(windowEnd).toISOString(), formatting) })}
            </span>
          )}
          <Button type="submit" size="sm" disabled={sending || !value.trim()}>
            {sending ? <Spinner /> : <Send aria-hidden="true" />}
            {t('composer.send')}
          </Button>
        </div>
      </div>
    </form>
  )
}
