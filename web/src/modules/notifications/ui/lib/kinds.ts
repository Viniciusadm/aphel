import type { NotificationChannel } from '@/modules/notifications/ui/api'

export const NOTIFICATION_KINDS: readonly string[] = [
  'task_assigned',
  'task_due',
  'ticket_assigned',
  'subticket_resolved',
  'deal_assigned',
  'deal_stage_changed',
  'note_mention',
  'daily_digest',
  'export_ready',
  'export_failed',
  'import_finished',
  'import_failed',
  'webhook_endpoint_disabled',
  'ai_rule_changed',
  'reminder',
  'automation_message',
  'automation_email',
  'automation_skipped',
  'approval_requested',
  'approval_decided',
  'approval_overdue',
  'followed_record_activity',
]

export type NotificationKind = string

export const NOTIFICATION_GROUPS: readonly { key: string; kinds: readonly string[] }[] = [
  {
    key: 'work',
    kinds: ['ticket_assigned', 'subticket_resolved', 'task_assigned', 'task_due', 'reminder', 'daily_digest', 'note_mention', 'followed_record_activity'],
  },
  { key: 'sales', kinds: ['deal_assigned', 'deal_stage_changed'] },
  { key: 'approvals', kinds: ['approval_requested', 'approval_decided', 'approval_overdue'] },
  { key: 'automation', kinds: ['automation_message', 'automation_email', 'automation_skipped', 'ai_rule_changed'] },
  { key: 'data', kinds: ['export_ready', 'export_failed', 'import_finished', 'import_failed', 'webhook_endpoint_disabled'] },
]

export function groupNotificationKinds(kinds: Iterable<string>): { key: string; kinds: NotificationKind[] }[] {
  const ordered = orderedNotificationKinds(kinds)
  const known = new Set(NOTIFICATION_GROUPS.flatMap((group) => group.kinds))
  return [
    ...NOTIFICATION_GROUPS.map((group) => ({ key: group.key, kinds: ordered.filter((kind) => group.kinds.includes(kind)) })),
    { key: 'other', kinds: ordered.filter((kind) => !known.has(kind)) },
  ].filter((group) => group.kinds.length > 0)
}

export function orderedNotificationKinds(kinds: Iterable<string>): NotificationKind[] {
  const unique = [...new Set(kinds)]
  const rank = (kind: string) => {
    const position = NOTIFICATION_KINDS.indexOf(kind)
    return position === -1 ? NOTIFICATION_KINDS.length : position
  }
  return unique
    .map((kind, index) => ({ kind, index }))
    .sort((left, right) => rank(left.kind) - rank(right.kind) || left.index - right.index)
    .map(({ kind }) => kind)
}

export const NOTIFICATION_CHANNELS: NotificationChannel[] = ['in_app', 'email', 'push', 'message']
