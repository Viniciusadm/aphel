import { Building2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { RecordName, getRecordResource } from '@/sdk'
import { cn } from '@/lib/utils'
import { COMPANY_RECORD_TYPE } from '../resource'

export interface CompanyReference {
  id: string
  name?: string | null
  code?: string | null
}

export function CompanyChip({ company, className }: { company: CompanyReference; className?: string }) {
  const { t } = useTranslation('tasks')
  const href = getRecordResource(COMPANY_RECORD_TYPE)?.detailPath?.(company.id)
  const name = <RecordName title={company.name || t('row.relatedRecord')} code={company.code} />
  return (
    <span className={cn('inline-flex min-w-0 max-w-full items-center gap-1 font-medium text-foreground/85', className)}>
      <Building2 className="size-3 shrink-0" aria-label={t('row.company')} role="img" />
      {href ? (
        <Link to={href} className="min-w-0 truncate underline-offset-4 hover:underline">
          {name}
        </Link>
      ) : (
        name
      )}
    </span>
  )
}
