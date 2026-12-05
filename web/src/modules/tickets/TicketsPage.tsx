import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { Button } from '@/components/ui/button'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordFormDialog, RecordListView } from '@/sdk'
import { TICKET_CREATE_LAYOUT, TICKET_RECORD_TYPE, TICKETS_CREATE, ticketResource } from './resource'
import { PageAction } from '@/components/ui/page-action'

export function TicketsPage() {
  const t = useModuleTranslation('tickets')
  const navigate = useNavigate()
  const { hasPermission } = useSession()
  const [creating, setCreating] = useState(false)
  const canCreate = hasPermission(TICKETS_CREATE)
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
        recordType={TICKET_RECORD_TYPE}
        emptyAction={newButton}
        emptyTitle={t('list.emptyTitle')}
        emptyDescription={t('list.emptyDescription')}
        onRowClick={(record) => navigate(ticketResource.detailPath!(record.id))}
        archivedFilter
      />
      {canCreate && (
        <RecordFormDialog
          recordType={TICKET_RECORD_TYPE}
          open={creating}
          onOpenChange={setCreating}
          layout={TICKET_CREATE_LAYOUT}
          title={t('dialog.title')}
          description={t('dialog.description')}
          onCreated={(record) => navigate(ticketResource.detailPath!(record.id))}
        />
      )}
    </Page>
  )
}
