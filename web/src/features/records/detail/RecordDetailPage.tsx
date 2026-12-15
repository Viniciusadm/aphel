import { Lock, SearchX } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Button } from '@/components/ui/button'
import { useUiLabels } from '@/components/ui/labels-context'
import { useReturnLink } from '@/lib/navigation-trail'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import type { RecordItem } from '../types'
import { recordManagement, useManagedRecordPolicies } from '../managed'
import { DEFAULT_READ_ONLY_FIELD_KEYS } from './types'
import { RecordDetailSkeleton } from './RecordDetailSkeleton'
import { RecordPageLayout, type RecordPageLayoutProps } from './RecordPageLayout'
import { useRecordDetailData } from './use-record-detail-data'

export interface RecordDetailPageProps
  extends Omit<RecordPageLayoutProps, 'recordType' | 'record' | 'schema' | 'actions' | 'primaryAction'> {
  recordType: string
  recordId: string
  actions?: ReactNode | ((record: RecordItem) => ReactNode)
  primaryAction?: ReactNode | ((record: RecordItem) => ReactNode)
}

export function RecordDetailPage({ recordType, recordId, actions, primaryAction, back, ...layout }: RecordDetailPageProps) {
  const { t } = useTranslation('records-detail')
  const labels = useUiLabels()
  const returnTo = useReturnLink(back, labels.backTo ?? ((page) => page))
  const data = useRecordDetailData(recordType, recordId)
  const policies = useManagedRecordPolicies()

  if (data.status === 'not-found' || data.status === 'forbidden') {
    const forbidden = data.status === 'forbidden'
    return (
      <EmptyState
        icon={forbidden ? Lock : SearchX}
        title={t(forbidden ? 'states.forbiddenTitle' : 'states.notFoundTitle')}
        description={t(forbidden ? 'states.forbiddenDescription' : 'states.notFoundDescription')}
        action={
          returnTo && (
            <Button variant="outline" asChild>
              <Link to={returnTo.to}>{returnTo.label ?? t('header.back')}</Link>
            </Button>
          )
        }
      />
    )
  }

  if (data.status === 'error') {
    return (
      <ErrorState
        title={t('states.errorTitle')}
        onRetry={data.retry}
      />
    )
  }

  if (data.status === 'loading') {
    return (
      <RecordDetailSkeleton
        recordType={recordType}
        recordId={recordId}
        back={back}
        fieldKeys={layout.fieldKeys}
        readOnlyFieldKeys={layout.readOnlyFieldKeys}
        buttons={(primaryAction ? 1 : 0) + (layout.readOnly ? 0 : 1) + 1}
      />
    )
  }

  const management = recordManagement(policies, recordType, data.record)
  const readOnly = layout.readOnly || Boolean(management?.allFields)
  const readOnlyFieldKeys = management
    ? [...(layout.readOnlyFieldKeys ?? DEFAULT_READ_ONLY_FIELD_KEYS), ...management.lockedFields]
    : layout.readOnlyFieldKeys

  return (
    <RecordPageLayout
      {...layout}
      readOnly={readOnly}
      readOnlyFieldKeys={readOnlyFieldKeys}
      recordType={recordType}
      record={data.record}
      schema={data.schema}
      back={back}
      actions={typeof actions === 'function' ? actions(data.record) : actions}
      primaryAction={typeof primaryAction === 'function' ? primaryAction(data.record) : primaryAction}
    />
  )
}
