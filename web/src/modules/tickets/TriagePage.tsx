import { Ban, Inbox, MessageSquare, ShieldCheck, Ticket, Trash2, UserPlus, Users } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { notifyError, notifySuccess } from '@/components/feedback'
import { RecordFieldInput } from '@/components/fields/RecordFieldInput'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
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
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { PageLoader } from '@/components/ui/page-loader'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordFormDialog, formatDateTime, type RecordItem, useRecordFormatting } from '@/sdk'
import {
  AWAITING_CONTACT,
  NOT_TICKET,
  type RejectCategory,
  type SenderRule,
  type TriageTab,
  useConvert,
  useDeleteSender,
  useDismiss,
  useReject,
  useSaveSender,
  useSenders,
  useTriageCount,
  useTriageItems,
} from './triage-api'
import { PageAction } from '@/components/ui/page-action'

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

export function TriagePage() {
  const t = useModuleTranslation('tickets')
  const [tab, setTab] = useState<TriageTab>(NOT_TICKET)
  const [sendersOpen, setSendersOpen] = useState(false)
  const notTicket = useTriageCount(NOT_TICKET)
  const awaiting = useTriageCount(AWAITING_CONTACT)
  const items = useTriageItems(tab)

  const label = (key: string, count?: number) => (count ? `${t(key)} (${count})` : t(key))

  return (
    <Page>
      <PageHeader
        title={t('triage.title')}
        description={t('triage.description')}
        actions={
          <PageAction variant="outline" icon={<ShieldCheck aria-hidden="true" />} label={t('triage.senders.open')} onClick={() => setSendersOpen(true)} />
        }
      />
      <SegmentedControl
        mobile="chips"
        aria-label={t('triage.title')}
        value={tab}
        onValueChange={setTab}
        options={[
          { value: NOT_TICKET, label: label('triage.tabs.notTicket', notTicket.data) },
          { value: AWAITING_CONTACT, label: label('triage.tabs.awaitingContact', awaiting.data) },
        ]}
      />
      {items.isPending ? (
        <PageLoader />
      ) : items.isError ? (
        <ErrorState title={t('triage.error')} onRetry={() => void items.refetch()} />
      ) : items.data.data.length === 0 ? (
        <EmptyState
          icon={Inbox}
          title={t(tab === NOT_TICKET ? 'triage.empty.notTicket' : 'triage.empty.awaitingContact')}
          description={t('triage.empty.description')}
        />
      ) : (
        <div className="grid gap-3">
          {items.data.data.map((record) => (
            <TriageItem key={record.id} record={record} tab={tab} />
          ))}
        </div>
      )}
      <SendersDialog open={sendersOpen} onOpenChange={setSendersOpen} />
    </Page>
  )
}

function TriageItem({ record, tab }: { record: RecordItem; tab: TriageTab }) {
  const t = useModuleTranslation('tickets')
  const { hasPermission } = useSession()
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

  const block = (pattern: string) =>
    saveSender.mutate(
      { pattern, verdict: 'block' },
      {
        onSuccess: () => {
          notifySuccess(t('triage.done.blocked', { pattern }))
          if (tab === AWAITING_CONTACT) reject.mutate({ id: record.id, category: 'spam' })
        },
        onError: (error) => notifyError(error),
      },
    )

  return (
    <Card>
      <CardContent className="grid gap-3 p-4">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="grid min-w-0 gap-1">
            <p className="truncate font-medium">{value(record, 'subject')}</p>
            <p className="truncate text-sm text-muted-foreground">
              {senderName ? `${senderName} · ${sender}` : sender}
              {' · '}
              {formatDateTime(value(record, 'created_at'), formatting)}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-1">
            {category && <Badge tone="neutral">{t(`triage.categories.${category}`)}</Badge>}
            {reason && <Badge tone="neutral">{t(`triage.reasons.${reason}`, { defaultValue: reason })}</Badge>}
          </div>
        </div>
        {value(record, 'excerpt') && (
          <p className="line-clamp-4 text-sm whitespace-pre-line text-muted-foreground">{value(record, 'excerpt')}</p>
        )}
        {tab === AWAITING_CONTACT && (
          <div className="flex flex-wrap items-center gap-2">
            <div className="min-w-64 flex-1">
              <RecordFieldInput
                targetRecordType={CONTACT_RECORD_TYPE}
                value={contactId}
                onChange={setContactId}
                aria-label={t('triage.actions.pickContact')}
              />
            </div>
            <Button size="sm" disabled={!contactId || busy} onClick={() => openTicket(contactId)}>
              <Ticket aria-hidden="true" />
              {t('triage.actions.openTicket')}
            </Button>
            {hasPermission('people.create') && (
              <Button size="sm" variant="outline" disabled={busy} onClick={() => setCreatingContact(true)}>
                <UserPlus aria-hidden="true" />
                {t('triage.actions.createContact')}
              </Button>
            )}
          </div>
        )}
        <div className="flex flex-wrap items-center gap-2">
          {tab === NOT_TICKET && (
            <Button size="sm" disabled={busy} onClick={() => openTicket(null)}>
              <Ticket aria-hidden="true" />
              {t('triage.actions.isTicket')}
            </Button>
          )}
          {tab === AWAITING_CONTACT && (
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
          )}
          {sender && (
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
          {conversation && (
            <Button size="sm" variant="ghost" asChild>
              <Link to={`/messaging?conversation=${encodeURIComponent(conversation)}`}>
                <MessageSquare aria-hidden="true" />
                {t('triage.actions.conversation')}
              </Link>
            </Button>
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
        </div>
      </CardContent>
      {creatingContact && (
        <RecordFormDialog
          recordType={CONTACT_RECORD_TYPE}
          open={creatingContact}
          onOpenChange={setCreatingContact}
          defaultValues={contactDefaults(record)}
          title={t('triage.actions.createContact')}
          onCreated={(contact) => openTicket(contact.id)}
        />
      )}
    </Card>
  )
}

function SendersDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useModuleTranslation('tickets')
  const senders = useSenders(open)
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
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg">
        <DialogHeader>
          <DialogTitle>{t('triage.senders.title')}</DialogTitle>
          <DialogDescription>{t('triage.senders.description')}</DialogDescription>
        </DialogHeader>
        <form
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
        </form>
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
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label={t('triage.senders.remove')}
                  onClick={() => remove.mutate(rule.id, { onError: (error) => notifyError(error) })}
                >
                  <Trash2 aria-hidden="true" />
                </Button>
              </span>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  )
}
