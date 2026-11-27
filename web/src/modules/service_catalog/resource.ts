import { ConciergeBell } from 'lucide-react'
import { registerRecordResource } from '@/sdk'

export const SERVICE_RECORD_TYPE = 'service_catalog.service'
export const SERVICE_MANAGE = 'service_catalog.manage'
export const SERVICES_PATH = '/settings/services'

export const serviceResource = registerRecordResource({
  icon: ConciergeBell,
  relatable: true,
  recordType: SERVICE_RECORD_TYPE,
  createPermission: SERVICE_MANAGE,
  updatePermission: SERVICE_MANAGE,
  basePath: `/v1/entities/${SERVICE_RECORD_TYPE}/records`,
  titleField: 'name',
  subtitleField: 'team_id',
  summaryFields: ['team_id', 'default_priority', 'execution_mode'],
  defaultColumns: ['name', 'team_id', 'default_priority', 'execution_mode'],
})

export const SERVICE_LAYOUT = [
  'name',
  'description',
  'team_id',
  'default_priority',
  'execution_mode',
  'required_info',
  'ai_instructions',
  'customer_requestable',
]

export const SERVICE_DEFAULTS = { default_priority: 'normal', execution_mode: 'manual' }
