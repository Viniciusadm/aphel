import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useSession } from '@/app/session/session-context'
import { Button } from '@/components/ui/button'
import { PageHeader } from '@/components/ui/page-header'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordFormDialog, RecordListView, type RecordItem } from '@/sdk'
import { type ConfigKind, FINANCE_KEY, FINANCE_MANAGE } from './resource'

export function ConfigPage({ kind }: { kind: ConfigKind }) {
  const t = useModuleTranslation(FINANCE_KEY)
  const { hasPermission } = useSession()
  const canManage = hasPermission(FINANCE_MANAGE)
  const [creating, setCreating] = useState(false)
  const [editing, setEditing] = useState<RecordItem | null>(null)
  const newButton = canManage ? (
    <Button size="sm" onClick={() => setCreating(true)}>
      <Plus aria-hidden="true" />
      {t(`config.${kind.key}.new`)}
    </Button>
  ) : undefined
  return (
    <div className="grid gap-4">
      <PageHeader title={t(`config.${kind.key}.title`)} description={t(`config.${kind.key}.description`)} actions={newButton} />
      <RecordListView
        recordType={kind.recordType}
        calendar={false}
        emptyAction={newButton}
        emptyTitle={t(`config.${kind.key}.emptyTitle`)}
        emptyDescription={t(`config.${kind.key}.description`)}
        onRowClick={canManage ? (record) => setEditing(record) : undefined}
      />
      {canManage && (
        <RecordFormDialog recordType={kind.recordType} open={creating} onOpenChange={setCreating} layout={kind.layout} defaultValues={kind.defaults} title={t(`config.${kind.key}.new`)} />
      )}
      {editing && (
        <RecordFormDialog
          recordType={kind.recordType}
          open
          onOpenChange={(value) => !value && setEditing(null)}
          record={editing}
          layout={kind.layout}
          title={t(`config.${kind.key}.title`)}
          onUpdated={() => setEditing(null)}
        />
      )}
    </div>
  )
}

