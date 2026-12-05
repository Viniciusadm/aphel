import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useSession } from '@/app/session/session-context'
import { Button } from '@/components/ui/button'
import { PageHeader } from '@/components/ui/page-header'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordFormDialog, RecordListView, type RecordItem } from '@/sdk'
import { SERVICE_DEFAULTS, SERVICE_LAYOUT, SERVICE_MANAGE, SERVICE_RECORD_TYPE } from './resource'
import { PageAction } from '@/components/ui/page-action'

export function ServicesPage() {
  const t = useModuleTranslation('service_catalog')
  const { hasPermission } = useSession()
  const canManage = hasPermission(SERVICE_MANAGE)
  const [creating, setCreating] = useState(false)
  const [editing, setEditing] = useState<RecordItem | null>(null)
  const newButton = canManage ? (
    <Button size="sm" onClick={() => setCreating(true)}>
      <Plus aria-hidden="true" />
      {t('list.new')}
    </Button>
  ) : undefined
  const newAction = canManage ? <PageAction icon={<Plus aria-hidden="true" />} label={t('list.new')} onClick={() => setCreating(true)} /> : undefined

  return (
    <div className="grid gap-4">
      <PageHeader title={t('list.title')} description={t('list.description')} actions={newAction} />
      <RecordListView
        recordType={SERVICE_RECORD_TYPE}
        emptyAction={newButton}
        emptyTitle={t('list.emptyTitle')}
        emptyDescription={t('list.emptyDescription')}
        onRowClick={canManage ? (record) => setEditing(record) : undefined}
        archivedFilter
      />
      {canManage && (
        <RecordFormDialog
          recordType={SERVICE_RECORD_TYPE}
          open={creating}
          onOpenChange={setCreating}
          layout={SERVICE_LAYOUT}
          defaultValues={SERVICE_DEFAULTS}
          title={t('dialog.createTitle')}
          description={t('dialog.description')}
        />
      )}
      {editing && (
        <RecordFormDialog
          recordType={SERVICE_RECORD_TYPE}
          open
          onOpenChange={(open) => !open && setEditing(null)}
          record={editing}
          layout={SERVICE_LAYOUT}
          title={t('dialog.editTitle')}
          description={t('dialog.description')}
          onUpdated={() => setEditing(null)}
        />
      )}
    </div>
  )
}
