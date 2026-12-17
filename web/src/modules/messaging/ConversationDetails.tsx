import { useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, Bot, Link2, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useSession } from '@/app/session/session-context'
import { notifyError, notifySuccess } from '@/components/feedback'
import { UserFieldInput } from '@/components/fields'
import { Avatar } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { formatDateTime, useOrganizationUsers, useRecordFormatting } from '@/sdk'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import {
  CONVERSATION_STATUSES,
  MESSAGING_KEY,
  REPLY_PERMISSION,
  messagingApi,
  messagingKeys,
  peerLabel,
  type Conversation,
  type ConversationStatus,
  type TransferInfo,
} from './api'
import { errorText } from './errors'
import { LinkDialog } from './LinkDialog'
import { LinkedRecordRow } from './LinkedRecordRow'
import { linksWithPage } from './linked-records'
import { ChannelIcon, StatusBadge } from './shared'
import { TransferDialog } from './TransferDialog'

function Section({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="grid gap-2 border-b px-4 py-3 last:border-b-0">
      <div className="flex min-h-(--control-height-sm) items-center justify-between gap-2">
        <h3 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">{title}</h3>
        {action}
      </div>
      {children}
    </section>
  )
}

function Info({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-0.5 text-sm">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </div>
  )
}

export function ConversationDetails({ conversation, transfer, onClose }: { conversation: Conversation; transfer: TransferInfo | null; onClose: () => void }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const queryClient = useQueryClient()
  const formatting = useRecordFormatting()
  const users = useOrganizationUsers()
  const { hasPermission } = useSession()
  const canReply = hasPermission(REPLY_PERMISSION)
  const [linking, setLinking] = useState(false)
  const [moving, setMoving] = useState(false)
  const links = linksWithPage(conversation.links)
  const moved = transfer && transfer.received_in.id !== conversation.channel.id ? transfer : null
  const [busy, setBusy] = useState(false)

  const run = async (action: () => Promise<unknown>, success: string) => {
    setBusy(true)
    try {
      await action()
      notifySuccess(success)
      await queryClient.invalidateQueries({ queryKey: messagingKeys.conversations() })
    } catch (error) {
      const known = errorText(t, error)
      if (known) notifyError(error, { title: known })
      else notifyError(error)
    } finally {
      setBusy(false)
    }
  }

  const assignee = conversation.assignee_user_id
    ? (users.data?.find((user) => user.id === conversation.assignee_user_id)?.display_name ?? t('details.unknownUser'))
    : t('details.nobody')

  return (
    <div className="grid content-start">
      <div className="flex items-center justify-between gap-2 border-b px-4 py-2">
        <h2 className="text-sm font-semibold">{t('details.title')}</h2>
        <Button variant="ghost" size="icon" onClick={onClose} aria-label={t('details.close')}>
          <X />
        </Button>
      </div>

      <Section title={t('details.contact')}>
        <div className="flex min-w-0 items-center gap-3">
          <Avatar name={peerLabel(conversation)} size="lg" className="size-10 text-sm" />
          <div className="grid min-w-0 gap-0.5">
            <p className="truncate font-medium">{peerLabel(conversation)}</p>
            <p className="truncate text-xs text-muted-foreground">{conversation.peer}</p>
          </div>
        </div>
        <dl className="grid gap-2">
          <Info label={t('details.channel')}>
            <span className="flex min-w-0 items-center gap-1.5">
              <ChannelIcon kind={conversation.channel.kind} className="size-3.5 text-muted-foreground" />
              <span className="truncate">{conversation.channel.name}</span>
            </span>
          </Info>
          {moved && <Info label={t('transfer.receivedIn')}>{moved.received_in.address || moved.received_in.name}</Info>}
          {moved?.reason && <Info label={t('transfer.reasonLabel')}>{moved.reason}</Info>}
          {conversation.subject && <Info label={t('details.subject')}>{conversation.subject}</Info>}
          <Info label={t('details.createdAt')}>{formatDateTime(conversation.created_at, formatting)}</Info>
          {conversation.reply_window_ends_at && (
            <Info label={t('details.replyWindow')}>{formatDateTime(conversation.reply_window_ends_at, formatting)}</Info>
          )}
        </dl>
        {canReply && conversation.channel.uses_references && (
          <>
            <Button size="sm" variant="outline" className="justify-self-start" onClick={() => setMoving(true)}>
              <ArrowRightLeft aria-hidden="true" />
              {t('transfer.title')}
            </Button>
            <TransferDialog conversationId={conversation.id} currentChannelId={conversation.channel.id} open={moving} onOpenChange={setMoving} />
          </>
        )}
      </Section>

      {conversation.handler && (
        <Section title={t('details.automation')}>
          <div role="status" className="grid gap-2 rounded-md border border-dashed bg-background p-3 text-sm">
            <span className="flex items-start gap-2">
              <Bot className="mt-0.5 size-4 shrink-0 text-primary" aria-hidden="true" />
              {t('handler.active')}
            </span>
            {canReply && (
              <Button
                size="sm"
                className="justify-self-start"
                disabled={busy}
                onClick={() => void run(() => messagingApi.takeOver(conversation.id), t('handler.takenOver'))}
              >
                {t('handler.takeOver')}
              </Button>
            )}
          </div>
        </Section>
      )}

      <Section title={t('details.handling')}>
        {canReply ? (
          <div className="grid gap-3">
            <Field label={t('panel.status')}>
              {(fieldControl) => (
                <NativeSelect
                  id={fieldControl.id}
                  value={conversation.status}
                  disabled={busy}
                  onValueChange={(value) =>
                    void run(
                      () => messagingApi.setStatus(conversation.id, value as ConversationStatus),
                      t('panel.statusChanged', { status: t(`status.${value}`) }),
                    )
                  }
                >
                  {CONVERSATION_STATUSES.map((status) => (
                    <option key={status} value={status}>
                      {t(`status.${status}`)}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            <Field label={t('panel.assignee')}>
              {(fieldControl) => (
                <UserFieldInput
                  id={fieldControl.id}
                  value={conversation.assignee_user_id ?? null}
                  disabled={busy}
                  onChange={(userId) =>
                    void run(() => messagingApi.assign(conversation.id, userId), userId ? t('panel.assigned') : t('panel.unassigned'))
                  }
                />
              )}
            </Field>
          </div>
        ) : (
          <dl className="grid gap-2">
            <Info label={t('panel.status')}>
              <StatusBadge status={conversation.status} />
            </Info>
            <Info label={t('panel.assignee')}>{assignee}</Info>
          </dl>
        )}
      </Section>

      <Section
        title={t('details.links')}
        action={
          canReply ? (
            <Button size="sm" variant="ghost" onClick={() => setLinking(true)}>
              <Link2 aria-hidden="true" />
              {t('links.edit')}
            </Button>
          ) : undefined
        }
      >
        {links.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('links.empty')}</p>
        ) : (
          <ul className="grid gap-2">
            {links.map((link) => (
              <li key={`${link.record_type}:${link.id}`} className="min-w-0">
                <LinkedRecordRow record={link} />
              </li>
            ))}
          </ul>
        )}
      </Section>

      {canReply && <LinkDialog conversation={conversation} open={linking} onOpenChange={setLinking} />}
    </div>
  )
}
