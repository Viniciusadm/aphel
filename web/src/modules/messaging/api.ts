import type { components } from '@/api/schema'
import i18n from '@/i18n'
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import { useLiveInvalidation } from '@/sdk'

export const MESSAGING_KEY = 'messaging'
export const VIEW_PERMISSION = 'messaging.view'
export const REPLY_PERMISSION = 'messaging.reply'
export const MANAGE_CHANNELS_PERMISSION = 'messaging.manage_channels'
export const CONVERSATIONS_PER_PAGE = 25
export const CONVERSATION_STATUSES = ['open', 'pending', 'resolved'] as const

export type ChannelKind = string
export type ConversationStatus = (typeof CONVERSATION_STATUSES)[number]
export type AssigneeFilter = 'any' | 'me' | 'none'

export interface ListMeta {
  total: number
  page: number
  per_page: number
}

export interface Channel {
  id: string
  kind: ChannelKind
  name: string
  address: string
  is_active: boolean
  status: string
  last_error?: string | null
  last_checked_at?: string | null
  last_polled_at?: string | null
  acting_user_id?: string | null
  created_by: string
  config?: Record<string, unknown> | null
  secrets?: Record<string, boolean> | null
  webhook_url?: string | null
  notices?: ChannelNotices
  team_ids?: string[]
  created_at: string
  updated_at: string
}

export interface ChannelNotices {
  enabled: boolean
  template_name?: string | null
  template_language?: string | null
}

export interface ChannelBody {
  kind?: ChannelKind
  name: string
  is_active?: boolean
  acting_user_id?: string | null
  config: Record<string, unknown>
  secrets: Record<string, string>
  clear_secrets?: string[]
  notices?: ChannelNotices
  team_ids?: string[]
}

export interface ChannelTestResult {
  ok: boolean
  detail?: string | null
  error_code?: string | null
  message?: string | null
}

export interface LinkedRecord {
  record_type: string
  id: string
  title?: string | null
  accessible: boolean
}

export interface ConversationChannel {
  available: boolean
  uses_references: boolean
  max_body_chars: number
  reply_window_seconds: number | null
  id: string
  name: string
  kind: ChannelKind
  address: string
  is_active: boolean
}

export interface Conversation {
  id: string
  channel: ConversationChannel
  peer: string
  peer_name?: string | null
  subject?: string | null
  status: ConversationStatus
  assignee_user_id?: string | null
  handler?: string | null
  unread_count: number
  last_message_at: string
  last_message_preview?: string | null
  last_message_direction?: string | null
  links: LinkedRecord[]
  reply_window_ends_at?: string | null
  created_at: string
}

export interface Message {
  id: string
  direction: 'in' | 'out'
  sender: string
  sender_name?: string | null
  subject?: string | null
  body: string
  quote_line?: number | null
  html?: 'designed' | 'simple' | null
  message_type: string
  status: string
  error_code?: string | null
  error_message?: string | null
  sent_by_user_id?: string | null
  sent_by_service?: string | null
  provider_timestamp?: string | null
  sent_at?: string | null
  delivered_at?: string | null
  read_at?: string | null
  created_at: string
  option_id?: string | null
  content?: Record<string, unknown> | null
  attachments: Attachment[]
}

export interface Attachment {
  id: string
  kind: string
  mime_type?: string | null
  filename?: string | null
  size?: number | null
  status: 'pending' | 'stored' | 'failed' | 'removed'
  downloadable: boolean
  transcript?: string | null
  transcript_status?: string | null
}

export interface LinkTarget {
  record_type: string
  record_id: string
}

export interface ConversationDetail {
  conversation: Conversation
  messages: Message[]
  total_messages: number
  transfer?: TransferInfo | null
}

export interface ChannelReference {
  id: string
  name: string
  address: string
  kind: ChannelKind
}

export interface TransferInfo {
  received_in: ChannelReference
  reason?: string | null
  moved_by?: string | null
  moved_at: string
}

export interface TransferResult {
  channel: ChannelReference
  visible: boolean
  undo_until: string
}

export interface ConversationFilters {
  channelId: string | null
  status: ConversationStatus | null
  assignee: AssigneeFilter
  unread: boolean
  search: string
  linked?: LinkTarget
  page: number
}

const BASE = '/v1/messaging'

export const messagingKeys = {
  all: [MESSAGING_KEY] as const,
  channels: () => [...messagingKeys.all, 'channels'] as const,
  conversations: () => [...messagingKeys.all, 'conversations'] as const,
  conversationList: (filters: ConversationFilters) => [...messagingKeys.conversations(), 'list', filters] as const,
  conversation: (id: string) => [...messagingKeys.conversations(), 'detail', id] as const,
}

function conversationPath(id: string, action?: string) {
  const base = `${BASE}/conversations/${encodeURIComponent(id)}`
  return action ? `${base}/${action}` : base
}

function channelPath(id: string, action?: string) {
  const base = `${BASE}/channels/${encodeURIComponent(id)}`
  return action ? `${base}/${action}` : base
}

export const messagingApi = {
  channels: () => api.get<{ data: Channel[]; meta: ListMeta }>(`${BASE}/channels`),
  createChannel: (body: ChannelBody) => api.post<Channel>(`${BASE}/channels`, body),
  updateChannel: (id: string, body: ChannelBody) => api.put<Channel>(channelPath(id), body),
  deleteChannel: (id: string) => api.delete<void>(channelPath(id)),
  testChannel: (id: string) => api.post<ChannelTestResult>(channelPath(id, 'test')),
  conversations: (filters: ConversationFilters) =>
    api.get<{ data: Conversation[]; meta: ListMeta }>(`${BASE}/conversations`, {
      query: {
        channel_id: filters.channelId ?? undefined,
        status: filters.status ?? undefined,
        assignee: filters.assignee === 'any' ? undefined : filters.assignee,
        unread: filters.unread ? 'true' : undefined,
        search: filters.search.trim() || undefined,
        record_type: filters.linked?.record_type,
        record_id: filters.linked?.record_id,
        page: filters.page,
        per_page: CONVERSATIONS_PER_PAGE,
      },
    }),
  conversation: (id: string) => api.get<ConversationDetail>(conversationPath(id)),
  html: (id: string, messageId: string) =>
    api.get<{ html: string }>(`${conversationPath(id, 'messages')}/${encodeURIComponent(messageId)}/html`),
  reply: (id: string, body: string) => api.post<Message>(conversationPath(id, 'messages'), { body }),
  assign: (id: string, userId: string | null) =>
    api.put<Conversation>(conversationPath(id, 'assignee'), { user_id: userId }),
  setStatus: (id: string, status: ConversationStatus) =>
    api.put<Conversation>(conversationPath(id, 'status'), { status }),
  link: (id: string, links: LinkTarget[]) => api.put<Conversation>(conversationPath(id, 'links'), { links }),
  markRead: (id: string) => api.post<void>(conversationPath(id, 'read')),
  transferTargets: () => api.get<ChannelReference[]>(`${BASE}/transfer-targets`),
  transfer: (id: string, body: { channel_id: string; reason: string | null }) =>
    api.post<TransferResult>(conversationPath(id, 'transfer'), body),
  undoTransfer: (id: string) => api.post<TransferResult>(conversationPath(id, 'transfer/undo')),
  takeOver: (id: string) => api.post<Conversation>(conversationPath(id, 'take-over')),
}

export function useChannels(enabled = true) {
  return useQuery({ queryKey: messagingKeys.channels(), queryFn: messagingApi.channels, enabled, staleTime: 30_000 })
}

export function useTransferTargets(enabled = true) {
  return useQuery({ queryKey: [...messagingKeys.all, 'transfer-targets'] as const, queryFn: messagingApi.transferTargets, enabled, staleTime: 30_000 })
}

export function useConversations(filters: ConversationFilters, enabled = true) {
  return useQuery({
    queryKey: messagingKeys.conversationList(filters),
    queryFn: () => messagingApi.conversations(filters),
    enabled,
    placeholderData: keepPreviousData,
  })
}

const DOWNLOADING_REFRESH_MS = 4_000

function downloading(conversation: ConversationDetail | undefined): boolean {
  return Boolean(conversation?.messages.some((message) => message.attachments.some((attachment) => attachment.status === 'pending')))
}

export function useConversation(id: string | null) {
  return useQuery({
    queryKey: messagingKeys.conversation(id ?? ''),
    queryFn: () => messagingApi.conversation(id ?? ''),
    enabled: id !== null,
    refetchInterval: (query) => (downloading(query.state.data) ? DOWNLOADING_REFRESH_MS : false),
  })
}

export interface ReceivingMailbox {
  record_type: string
  record_id: string
  name: string
  address: string
  kind: Conversation['channel']['kind']
  conversation_id: string
  channel_id: string
  moved_to?: ChannelReference | null
  can_transfer: boolean
}

const MAILBOX_BATCH = 50
const MAILBOX_WAIT_MS = 15
let waiting: { key: string; resolve: (mailbox: ReceivingMailbox | null) => void; reject: (error: unknown) => void }[] = []

function flushMailboxes() {
  const all = waiting
  waiting = []
  for (let start = 0; start < all.length; start += MAILBOX_BATCH) {
    const batch = all.slice(start, start + MAILBOX_BATCH)
    api
      .get<ReceivingMailbox[]>(`${BASE}/mailboxes`, { query: { records: [...new Set(batch.map((item) => item.key))].join(',') } })
      .then((found) => {
        for (const item of batch) item.resolve(found.find((mailbox) => `${mailbox.record_type}:${mailbox.record_id}` === item.key) ?? null)
      })
      .catch((error: unknown) => batch.forEach((item) => item.reject(error)))
  }
}

export function useReceivingMailbox(recordType: string, recordId: string) {
  const key = `${recordType}:${recordId}`
  return useQuery({
    queryKey: [...messagingKeys.all, 'mailbox', key] as const,
    queryFn: () =>
      new Promise<ReceivingMailbox | null>((resolve, reject) => {
        if (waiting.length === 0) setTimeout(flushMailboxes, MAILBOX_WAIT_MS)
        waiting.push({ key, resolve, reject })
      }),
    staleTime: Infinity,
  })
}

export function useMessageHtml(conversationId: string, messageId: string, enabled: boolean) {
  return useQuery({
    queryKey: [...messagingKeys.all, 'html', messageId] as const,
    queryFn: () => messagingApi.html(conversationId, messageId),
    enabled,
    staleTime: Infinity,
  })
}

export const LIVE_EVENTS = ['message.', 'conversation.'] as const

export function useMessagingLiveUpdates(enabled = true) {
  const queryClient = useQueryClient()
  useLiveInvalidation(LIVE_EVENTS, () => void queryClient.invalidateQueries({ queryKey: messagingKeys.conversations() }), {
    enabled,
  })
}

export function useInvalidateMessaging() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: messagingKeys.all })
}

export function messageShowsBody(body: string, attachments: Attachment[]) {
  const text = body.trim()
  return text !== '' && !attachments.some((attachment) => attachment.transcript?.trim() === text)
}

export function attachmentUrl(id: string) {
  return `/api${BASE}/attachments/${encodeURIComponent(id)}`
}

export function primaryContact(conversation: Pick<Conversation, 'links'>) {
  return conversation.links.find((link) => link.record_type === CONTACT_RECORD_TYPE && link.accessible) ?? null
}

export const CONTACT_RECORD_TYPE = 'people.person'

export function inboxPath(conversationId?: string) {
  return conversationId ? `/messaging?conversation=${encodeURIComponent(conversationId)}` : '/messaging'
}

export function peerLabel(conversation: Pick<Conversation, 'peer' | 'peer_name'>) {
  return conversation.peer_name?.trim() || conversation.peer
}

export type ChannelDefinition = components['schemas']['ChannelDefinition']
export function useChannelProviders(enabled = true) {
  return useQuery({ queryKey: [...messagingKeys.all, 'providers'], queryFn: () => api.get<ChannelDefinition[]>(`${BASE}/providers`), enabled, staleTime: 30_000 })
}
export function channelText(labels: Record<string,string>): string {
  return labels[i18n.resolvedLanguage ?? i18n.language] ?? labels.en ?? Object.values(labels)[0] ?? ''
}
