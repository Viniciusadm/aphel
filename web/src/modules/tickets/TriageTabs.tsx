import { Ban, BellRing, Building2, Inbox, MessageSquare, Paperclip, ShieldCheck, Ticket, Trash2, UserPlus, Users } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { notifyError, notifySuccess } from '@/components/feedback'
import { RecordFieldInput } from '@/components/fields/RecordFieldInput'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { ExpandableText } from '@/components/ui/expandable-text'
import { Input } from '@/components/ui/input'
import { ItemList } from '@/components/ui/item-list'
import { NativeSelect } from '@/components/ui/native-select'
import { Notice } from '@/components/ui/notice'
import { Pagination } from '@/components/ui/pagination'
import { PaginationSummary } from '@/components/ui/pagination-summary'
import { ReviewActions, ReviewCard, ReviewChoice, ReviewListSkeleton, ReviewReason } from '@/components/ui/review-card'
import { Slot } from '@/kernel/modules/Slot'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordFormDialog, formatDateTime, type RecordItem, useRecordFormatting } from '@/sdk'
import {
  AWAITING_CONTACT,
  INBOUND_RECORD_TYPE,
  NOT_TICKET,
  TRIAGE_PAGE_SIZE,
  type NoticeKind,
  type RejectCategory,
  type SenderRule,
  type TriageTab,
  useConvert,
  useDeleteSender,
  useDismiss,
  useReject,
  TICKETS_TRIAGE,
  useSaveSender,
  useSenders,
  useTriageItems,
  useTriageMessage,
} from './triage-api'
import { IdentifyDialog, IdentifyTrigger } from './IdentifyDialog'

const CONTACT_RECORD_TYPE = 'people.person'
const REJECT_CATEGORIES: RejectCategory[] = ['spam', 'promotion', 'unrelated']

function value(record: RecordItem, key: string): string {
  const raw = record[key]
  return typeof raw === 'string' ? raw : ''
}

function domainOf(sender: string): string | null {
  const at = sender.lastIndexOf('@')
  return at > 0 ? sender.slice(at) : null
}

function contactDefaults(record: RecordItem): Record<string, unknown> {
  const sender = value(record, 'sender')
  const [first, ...rest] = value(record, 'sender_name').trim().split(/\s+/)
  const defaults: Record<string, unknown> = {}
  if (first) defaults.first_name = first
  if (rest.length > 0) defaults.last_name = rest.join(' ')
  if (sender.includes('@')) defaults.email = sender
  else if (sender) defaults.phone = sender
  return defaults
}

function TriageList({ tab }: { tab: TriageTab }) {
  const t = useModuleTranslation('tickets')
  const [sendersOpen, setSendersOpen] = useState(false)
  const [identifying, setIdentifying] = useState<string | null>(null)
  const [page, setPage] = useState(1)
  const items = useTriageItems(tab, page)
  const total = items.data?.meta.total ?? 0
  const lastPage = Math.max(1, Math.ceil(total / TRIAGE_PAGE_SIZE))
  if (items.data && page > lastPage) setPage(lastPage)

  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">{t(tab === NOT_TICKET ? 'triage.help.notTicket' : 'triage.help.awaitingContact')}</p>
        <Button type="button" size="sm" variant="outline" onClick={() => setSendersOpen(true)}>
          <ShieldCheck aria-hidden="true" />
          {t('triage.senders.open')}
        </Button>
      </div>
      {items.isPending ? (
        <ReviewListSkeleton />
      ) : items.isError ? (
        <ErrorState title={t('triage.error')} onRetry={() => void items.refetch()} />
      ) : items.data.data.length === 0 ? (
        <EmptyState
          icon={Inbox}
          title={t(tab === NOT_TICKET ? 'triage.empty.notTicket' : 'triage.empty.awaitingContact')}
          description={t('triage.empty.description')}
        />
      ) : (
        <>
          <PaginationSummary page={page} perPage={TRIAGE_PAGE_SIZE} total={total} />
          <ItemList aria-label={t(tab === NOT_TICKET ? 'triage.tabs.notTicket' : 'triage.tabs.awaitingContact')}>
            {items.data.data.map((record) => (
              <TriageItem key={record.id} record={record} tab={tab} onIdentify={() => setIdentifying(record.id)} />
            ))}
          </ItemList>
          <Pagination page={page} perPage={TRIAGE_PAGE_SIZE} total={total} onPageChange={setPage} />
        </>
      )}
      <SendersDialog open={sendersOpen} onOpenChange={setSendersOpen} />
      {identifying && (
        <IdentifyDialog
          subject="inbound"
          id={identifying}
          open
          onOpenChange={(next) => {
            if (!next) setIdentifying(null)
          }}
        />
      )}
    </div>
  )
}

export function SeparatedMessages() {
  return <TriageList tab={NOT_TICKET} />
}

export function RequestsWithoutContact() {
  return <TriageList tab={AWAITING_CONTACT} />
}

function ReceivedText({ record }: { record: RecordItem }) {
  const t = useModuleTranslation('tickets')
  const formatting = useRecordFormatting()
  const [wanted, setWanted] = useState(false)
  const full = useTriageMessage(record.id, wanted)
  const several = (full.data?.messages.length ?? 0) > 1
  const excerpt = value(record, 'excerpt')
  return (
    <ExpandableText
      label={t('triage.message.label')}
      text={excerpt || t('triage.message.empty')}
      hasMore={Boolean(value(record, 'conversation_id'))}
      loading={full.isFetching}
      failed={full.isError && !full.isFetching}
      notice={full.data && !full.data.complete ? t('triage.message.excerptOnly') : undefined}
      onExpand={() => {
        setWanted(true)
        if (full.isError) void full.refetch()
      }}
      parts={full.data?.messages.map((message) => ({
        text: message.body.trim() ? message.body : t('triage.message.empty'),
        historyLine: message.quote_line,
        heading: several ? formatDateTime(message.at, formatting) : undefined,
        footer:
          message.files.length > 0 ? (
            <span className="flex min-w-0 items-start gap-1 text-xs text-muted-foreground">
              <Paperclip aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
              <span className="min-w-0 [overflow-wrap:anywhere]">{t('triage.message.files', { files: message.files.join(', ') })}</span>
            </span>
          ) : undefined,
      }))}
    />
  )
}

function useManagesSenders() {
  return useSession().permissionScope(TICKETS_TRIAGE) === 'organization'
}

function TriageItem({ record, tab, onIdentify }: { record: RecordItem; tab: TriageTab; onIdentify: () => void }) {
  const t = useModuleTranslation('tickets')
  const { hasPermission } = useSession()
  const managesSenders = useManagesSenders()
  const formatting = useRecordFormatting()
  const convert = useConvert()
  const reject = useReject()
  const dismiss = useDismiss()
  const saveSender = useSaveSender()
  const [contactId, setContactId] = useState<string | null>(null)
  const [creatingContact, setCreatingContact] = useState(false)
  const sender = value(record, 'sender')
  const senderName = value(record, 'sender_name')
  const category = value(record, 'category')
  const reason = value(record, 'reason')
  const conversation = value(record, 'conversation_id')
  const domain = domainOf(sender)
  const busy = convert.isPending || reject.isPending || dismiss.isPending || saveSender.isPending

  const openTicket = (id: string | null) =>
    convert.mutate(
      { id: record.id, contactId: id },
      {
        onSuccess: (updated) =>
          notifySuccess(t(updated.status === 'converted' ? 'triage.done.converted' : 'triage.done.awaitingContact')),
        onError: (error) => notifyError(error),
      },
    )

  const openNotice = (notice: NoticeKind) =>
    convert.mutate(
      { id: record.id, notice },
      { onSuccess: () => notifySuccess(t(`triage.done.${notice}`)), onError: (error) => notifyError(error) },
    )

  const block = (pattern: string) =>
    saveSender.mutate(
      { pattern, verdict: 'block' },
      {
        onSuccess: () => notifySuccess(t('triage.done.blocked', { pattern })),
        onError: (error) => notifyError(error),
      },
    )

  return (
    <ReviewCard
      badge={category ? t(`triage.categories.${category}`) : undefined}
      title={value(record, 'subject') || t('triage.message.noSubject')}
      meta={[senderName, sender, formatDateTime(value(record, 'created_at'), formatting)].filter(Boolean).join(' · ')}
      origin={<Slot name="record.mailbox" props={{ recordType: INBOUND_RECORD_TYPE, recordId: record.id }} />}
      action={
        conversation && (
          <Button size="sm" variant="ghost" asChild>
            <Link to={`/messaging?conversation=${encodeURIComponent(conversation)}`}>
              <MessageSquare aria-hidden="true" />
              {t('triage.actions.conversation')}
            </Link>
          </Button>
        )
      }
    >
      <ReceivedText record={record} />
      {reason && <ReviewReason label={t('triage.why')}>{t(`triage.reasons.${reason}`, { defaultValue: reason })}</ReviewReason>}
      {tab === AWAITING_CONTACT && (
        <ReviewChoice label={t('triage.actions.pickContact')} help={t('triage.contactHelp')}>
          <div className="flex flex-wrap items-center gap-2">
            <div className="min-w-56 flex-1">
              <RecordFieldInput
                targetRecordType={CONTACT_RECORD_TYPE}
                value={contactId}
                onChange={setContactId}
                aria-label={t('triage.actions.pickContact')}
              />
            </div>
            <Button size="sm" variant="outline" disabled={!contactId || busy} onClick={() => openTicket(contactId)}>
              <Ticket aria-hidden="true" />
              {t('triage.actions.openTicket')}
            </Button>
          </div>
        </ReviewChoice>
      )}
      <ReviewActions>
        {tab === NOT_TICKET && (
          <Button size="sm" disabled={busy} onClick={() => openTicket(null)}>
            <Ticket aria-hidden="true" />
            {t('triage.actions.isTicket')}
          </Button>
        )}
        {tab === AWAITING_CONTACT && (
          <>
            <IdentifyTrigger onClick={onIdentify} disabled={busy} />
            {hasPermission('people.create') && (
              <Button size="sm" variant="outline" disabled={busy} onClick={() => setCreatingContact(true)}>
                <UserPlus aria-hidden="true" />
                {t('triage.actions.createContact')}
              </Button>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size="sm" variant="outline" disabled={busy}>
                  {t('triage.actions.notTicket')}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start">
                {REJECT_CATEGORIES.map((option) => (
                  <DropdownMenuItem
                    key={option}
                    onSelect={() =>
                      reject.mutate(
                        { id: record.id, category: option },
                        { onSuccess: () => notifySuccess(t('triage.done.rejected')), onError: (error) => notifyError(error) },
                      )
                    }
                  >
                    {t(`triage.categories.${option}`)}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          </>
        )}
        <Button size="sm" variant="outline" disabled={busy} title={t('triage.actions.internalHelp')} onClick={() => openNotice('internal')}>
          <BellRing aria-hidden="true" />
          {t('triage.actions.internal')}
        </Button>
        <Button size="sm" variant="outline" disabled={busy} title={t('triage.actions.noticeHelp')} onClick={() => openNotice('notice')}>
          <Building2 aria-hidden="true" />
          {t('triage.actions.notice')}
        </Button>
        {sender && managesSenders && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="sm" variant="outline" disabled={busy}>
                <Ban aria-hidden="true" />
                {t('triage.actions.block')}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
              <DropdownMenuItem onSelect={() => block(sender)}>{t('triage.actions.blockSender', { sender })}</DropdownMenuItem>
              {domain && (
                <>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem onSelect={() => block(domain)}>{t('triage.actions.blockDomain', { domain })}</DropdownMenuItem>
                </>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        <Button
          size="sm"
          variant="ghost"
          disabled={busy}
          onClick={() =>
            dismiss.mutate(record.id, { onSuccess: () => notifySuccess(t('triage.done.dismissed')), onError: (error) => notifyError(error) })
          }
        >
          <Trash2 aria-hidden="true" />
          {t('triage.actions.dismiss')}
        </Button>
      </ReviewActions>
      {creatingContact && (
        <RecordFormDialog
          movable
          recordType={CONTACT_RECORD_TYPE}
          open={creatingContact}
          onOpenChange={setCreatingContact}
          defaultValues={contactDefaults(record)}
          title={t('triage.actions.createContact')}
          onCreated={(contact) => openTicket(contact.id)}
        />
      )}
    </ReviewCard>
  )
}

function SendersDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useModuleTranslation('tickets')
  const senders = useSenders(open)
  const manages = useManagesSenders()
  const save = useSaveSender()
  const remove = useDeleteSender()
  const [pattern, setPattern] = useState('')
  const [verdict, setVerdict] = useState<SenderRule['verdict']>('block')

  const submit = () =>
    save.mutate(
      { pattern: pattern.trim(), verdict },
      { onSuccess: () => setPattern(''), onError: (error) => notifyError(error) },
    )

  return (
    <Dialog movable open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg">
        <DialogHeader>
          <DialogTitle>{t('triage.senders.title')}</DialogTitle>
          <DialogDescription>{t('triage.senders.description')}</DialogDescription>
        </DialogHeader>
        {!manages && <Notice>{t('triage.senders.readOnly')}</Notice>}
        {manages && <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            if (pattern.trim()) submit()
          }}
        >
          <Input
            className="min-w-56 flex-1"
            value={pattern}
            onChange={(event) => setPattern(event.target.value)}
            placeholder={t('triage.senders.placeholder')}
            aria-label={t('triage.senders.pattern')}
          />
          <NativeSelect
            aria-label={t('triage.senders.verdict')}
            value={verdict}
            onValueChange={(next) => setVerdict(next as SenderRule['verdict'])}
          >
            <option value="block">{t('triage.senders.block')}</option>
            <option value="allow">{t('triage.senders.allow')}</option>
          </NativeSelect>
          <Button type="submit" size="sm" disabled={!pattern.trim() || save.isPending}>
            {t('triage.senders.add')}
          </Button>
        </form>}
        {senders.data && senders.data.length === 0 && (
          <EmptyState icon={Users} title={t('triage.senders.empty')} />
        )}
        <ul className="grid gap-1">
          {(senders.data ?? []).map((rule) => (
            <li key={rule.id} className="flex items-center justify-between gap-2 rounded-md border px-3 py-2 text-sm">
              <span className="truncate">{rule.pattern}</span>
              <span className="flex items-center gap-2">
                <Badge tone={rule.verdict === 'block' ? 'destructive' : 'success'}>
                  {t(rule.verdict === 'block' ? 'triage.senders.block' : 'triage.senders.allow')}
                </Badge>
                {manages && <Button
                  size="sm"
                  variant="ghost"
                  aria-label={t('triage.senders.remove')}
                  onClick={() => remove.mutate(rule.id, { onError: (error) => notifyError(error) })}
                >
                  <Trash2 aria-hidden="true" />
                </Button>}
              </span>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  )
}
