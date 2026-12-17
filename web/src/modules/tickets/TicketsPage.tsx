import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { Button } from '@/components/ui/button'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { Badge } from '@/components/ui/badge'
import { RecordListView } from '@/sdk'
import { NewTicketDialog } from './NewTicketDialog'
import { KIND_INTERNAL, TICKET_RECORD_TYPE, isInternal, TICKETS_CREATE, ticketResource } from './resource'
import { PageAction } from '@/components/ui/page-action'

export function TicketsPage() {
  const t = useModuleTranslation('tickets')
  const navigate = useNavigate()
  const { hasPermission } = useSession()
  const [searchParams] = useSearchParams()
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
        presets={[
          { key: 'all', label: t('kind.all'), filter: null },
          { key: 'request', label: t('kind.customers'), filter: { field: 'kind', operator: 'eq', value: 'request' } },
          { key: KIND_INTERNAL, label: t('kind.internals'), filter: { field: 'kind', operator: 'eq', value: KIND_INTERNAL } },
        ]}
        defaultPreset="all"
        titleAddon={(record) =>
          isInternal(record) ? (
            <Badge tone="neutral">
              {t('kind.internal')}
            </Badge>
          ) : null
        }
      />
      {canCreate && (
        <NewTicketDialog
          open={creating}
          onOpenChange={setCreating}
          initialKind={searchParams.get('preset') === KIND_INTERNAL ? KIND_INTERNAL : 'request'}
          onCreated={(record) => navigate(ticketResource.detailPath!(record.id))}
        />
      )}
    </Page>
  )
}
