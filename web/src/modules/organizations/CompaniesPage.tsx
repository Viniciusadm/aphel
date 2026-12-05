import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { Button } from '@/components/ui/button'
import { RecordFormDialog, RecordListView, useCreateReserved } from '@/sdk'
import { COMPANY_CREATE_LAYOUT, COMPANY_RECORD_TYPE, companyResource } from './resource'
import { PageHeader } from '@/components/ui/page-header'
import { Page } from '@/components/ui/page'
import { PageAction } from '@/components/ui/page-action'

export function CompaniesPage() {
  const { t } = useTranslation('organizations')
  const navigate = useNavigate()
  const { hasPermission } = useSession()
  const [creating, setCreating] = useState(false)
  const createReserved = useCreateReserved(COMPANY_RECORD_TYPE)
  const canCreate = hasPermission('organizations.create') && !createReserved
  const newButton = canCreate ? (
    <Button size="sm" onClick={() => setCreating(true)}>
      <Plus aria-hidden="true" />
      {t('list.new')}
    </Button>
  ) : undefined
  const newAction = canCreate ? <PageAction icon={<Plus aria-hidden="true" />} label={t('list.new')} onClick={() => setCreating(true)} /> : undefined

  return (
    <Page>
      <PageHeader title={t('list.title')} description={t('list.description')} actions={newAction} />
      <RecordListView
        recordType={COMPANY_RECORD_TYPE}
        emptyAction={newButton}
        emptyTitle={t('list.emptyTitle')}
        emptyDescription={t('list.emptyDescription')}
        onRowClick={(record) => navigate(companyResource.detailPath!(record.id))}
        archivedFilter
      />
      {canCreate && (
        <RecordFormDialog
          recordType={COMPANY_RECORD_TYPE}
          open={creating}
          onOpenChange={setCreating}
          layout={COMPANY_CREATE_LAYOUT}
          title={t('dialog.title')}
          description={t('dialog.description')}
          onCreated={(record) => {
            navigate(companyResource.detailPath!(record.id))
          }}
        />
      )}
    </Page>
  )
}
