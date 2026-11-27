import { Landmark, ListTree, Repeat, Receipt, Wallet } from 'lucide-react'
import { registerRecordResource } from '@/sdk'

export const FINANCE_KEY = 'finance'
export const FINANCE_READ = 'finance.read'
export const FINANCE_MANAGE = 'finance.manage'
export const ENTRY_RECORD_TYPE = 'finance.entry'
export const PAYMENT_RECORD_TYPE = 'finance.payment'
export const ACCOUNT_RECORD_TYPE = 'finance.account'
export const CATEGORY_RECORD_TYPE = 'finance.category'
export const PLAN_RECORD_TYPE = 'finance.plan'
export const FINANCE_PATH = '/finance'

export function entryPath(id: string) {
  return `${FINANCE_PATH}/${encodeURIComponent(id)}`
}

registerRecordResource({
  icon: Receipt,
  relatable: true,
  recordType: ENTRY_RECORD_TYPE,
  createPermission: FINANCE_MANAGE,
  updatePermission: FINANCE_MANAGE,
  basePath: `/v1/entities/${ENTRY_RECORD_TYPE}/records`,
  titleField: 'name',
  subtitleField: 'due_on',
  summaryFields: ['direction', 'amount', 'paid_amount', 'due_on', 'status', 'overdue'],
  defaultColumns: ['name', 'direction', 'company_id', 'amount', 'paid_amount', 'due_on', 'status', 'overdue'],
  detailPath: entryPath,
})

registerRecordResource({
  icon: Wallet,
  recordType: PAYMENT_RECORD_TYPE,
  basePath: `/v1/entities/${PAYMENT_RECORD_TYPE}/records`,
  titleField: 'name',
  defaultColumns: ['paid_on', 'amount', 'method', 'account_id', 'notes'],
})

registerRecordResource({
  icon: Landmark,
  recordType: ACCOUNT_RECORD_TYPE,
  createPermission: FINANCE_MANAGE,
  updatePermission: FINANCE_MANAGE,
  basePath: `/v1/entities/${ACCOUNT_RECORD_TYPE}/records`,
  titleField: 'name',
  defaultColumns: ['name', 'kind', 'details', 'opening_balance', 'is_active'],
})

registerRecordResource({
  icon: ListTree,
  recordType: CATEGORY_RECORD_TYPE,
  createPermission: FINANCE_MANAGE,
  updatePermission: FINANCE_MANAGE,
  basePath: `/v1/entities/${CATEGORY_RECORD_TYPE}/records`,
  titleField: 'name',
  defaultColumns: ['name', 'direction', 'is_active'],
})

registerRecordResource({
  icon: Repeat,
  recordType: PLAN_RECORD_TYPE,
  createPermission: FINANCE_MANAGE,
  updatePermission: FINANCE_MANAGE,
  basePath: `/v1/entities/${PLAN_RECORD_TYPE}/records`,
  titleField: 'name',
  defaultColumns: ['name', 'amount_field', 'day_field', 'default_day', 'days_ahead', 'category_id', 'is_active'],
})

export const ENTRY_LAYOUT = ['name', 'direction', 'company_id', 'person_id', 'counterparty', 'amount', 'due_on', 'competence', 'category_id', 'account_id', 'document_number', 'notes']
export const ENTRY_READ_ONLY_KEYS = ['id', 'created_at', 'updated_at', 'paid_amount', 'status', 'overdue', 'paid_on', 'charge_url', 'charge_code']

export interface ConfigKind {
  key: 'accounts' | 'categories' | 'plans'
  recordType: string
  layout: string[]
  defaults: Record<string, unknown>
}

export const CONFIG_KINDS: ConfigKind[] = [
  { key: 'accounts', recordType: ACCOUNT_RECORD_TYPE, layout: ['name', 'kind', 'details', 'opening_balance', 'is_active'], defaults: { kind: 'bank', is_active: true, opening_balance: 0 } },
  { key: 'categories', recordType: CATEGORY_RECORD_TYPE, layout: ['name', 'direction', 'is_active'], defaults: { direction: 'in', is_active: true } },
  { key: 'plans', recordType: PLAN_RECORD_TYPE, layout: ['name', 'amount_field', 'day_field', 'default_day', 'days_ahead', 'category_id', 'account_id', 'is_active'], defaults: { amount_field: 'honorarios', day_field: 'dia_vencimento', default_day: 10, days_ahead: 10, is_active: true } },
]
