import { Building2 } from 'lucide-react'
import { registerRecordResource } from '@/sdk'
export const COMPANY_RECORD_TYPE = 'organizations.organization'
export const COMPANIES_PATH = '/organizations'

export const companyResource = registerRecordResource({
  relatable: true,
  icon: Building2,
  checkIn: true,
  recordType: COMPANY_RECORD_TYPE,
  createPermission: 'organizations.create',
  updatePermission: 'organizations.update',
  basePath: '/v1/organizations',
  summaryFields: ['tax_id', 'domain', 'website', 'email', 'phone', 'owner_id', 'industry'],
  titleField: 'name',
  subtitleField: 'domain',
  detailPath: (id) => `${COMPANIES_PATH}/${encodeURIComponent(id)}`,
})

export const COMPANY_CREATE_LAYOUT = ['name', 'tax_id', 'domain', 'website', 'email', 'phone', 'owner_id']
