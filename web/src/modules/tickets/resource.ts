import { LifeBuoy } from 'lucide-react'
import { registerRecordResource } from '@/sdk'

export const TICKET_RECORD_TYPE = 'tickets.ticket'
export const COMPANY_RECORD_TYPE = 'organizations.organization'
export const TICKETS_PATH = '/tickets'
export const TICKETS_CREATE = 'tickets.create'
export const TICKETS_UPDATE = 'tickets.update'
export const TICKETS_READ = 'tickets.read'
export const TICKETS_DELETE = 'tickets.delete'

export const ticketResource = registerRecordResource({
  relatable: true,
  icon: LifeBuoy,
  recordType: TICKET_RECORD_TYPE,
  createPermission: TICKETS_CREATE,
  updatePermission: TICKETS_UPDATE,
  basePath: `/v1/entities/${TICKET_RECORD_TYPE}/records`,
  titleField: 'subject',
  referenceField: 'number',
  contextField: 'organization_id',
  summaryFields: [
    'number',
    'stage_id',
    'priority',
    'service_id',
    'team_id',
    'owner_id',
    'requester_id',
    'organization_id',
    'channel',
    'no_reply',
    'parent_id',
    'created_at',
  ],
  defaultColumns: ['number', 'subject', 'organization_id', 'stage_id', 'priority', 'team_id', 'owner_id', 'service_id', 'requester_id', 'created_at'],
  detailPath: (id) => `${TICKETS_PATH}/${encodeURIComponent(id)}`,
})

export const TICKET_CREATE_LAYOUT = [
  'subject',
  'description',
  'requester_id',
  'organization_id',
  'channel',
  'service_id',
  'priority',
  'team_id',
  'owner_id',
]

export const TICKET_PHONE_LAYOUT = ['requester_id', 'organization_id', 'subject', 'description', 'service_id', 'priority']

export const SUBTICKET_LAYOUT = ['subject', 'description', 'service_id', 'team_id', 'owner_id', 'priority']

export const READ_ONLY_KEYS = [
  'number',
  'root_id',
  'parent_id',
  'stage_entered_at',
  'first_response_at',
  'resolved_at',
  'closed_at',
  'reopened_count',
  'created_by',
]
