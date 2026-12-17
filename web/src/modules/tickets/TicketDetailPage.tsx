import { GitBranchPlus } from 'lucide-react'
import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { Button } from '@/components/ui/button'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import {
  DEFAULT_READ_ONLY_FIELD_KEYS,
  RecordDetailPage,
  RecordFormDialog,
  RecordLifecycleActions,
  usePipelines,
} from '@/sdk'
import { KindActions } from './KindActions'
import {
  CUSTOMER_SUMMARY,
  INTERNAL_SUMMARY,
  READ_ONLY_KEYS,
  SUBTICKET_LAYOUT,
  TICKET_RECORD_TYPE,
  TICKETS_CREATE,
  TICKETS_DELETE,
  TICKETS_PATH,
  TICKETS_UPDATE,
  isInternal,
  ticketResource,
} from './resource'

const READ_ONLY = [...DEFAULT_READ_ONLY_FIELD_KEYS, ...READ_ONLY_KEYS]

export function TicketDetailPage() {
  const t = useModuleTranslation('tickets')
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const { hasPermission } = useSession()
  const [opening, setOpening] = useState(false)
  const readOnly = !hasPermission(TICKETS_UPDATE)
  const pipelines = usePipelines(TICKET_RECORD_TYPE)
  const isOpen = (stageId: unknown) =>
    (pipelines.data ?? []).some((pipeline) =>
      pipeline.stages.some((stage) => stage.id === stageId && stage.kind === 'open'),
    )

  return (
    <>
      <RecordDetailPage
        key={id}
        recordType={TICKET_RECORD_TYPE}
        recordId={id}
        back={{ to: TICKETS_PATH, label: t('detail.back') }}
        readOnly={readOnly}
        readOnlyFieldKeys={READ_ONLY}
        summaryFields={(record) => (isInternal(record) ? INTERNAL_SUMMARY : record.sender ? [...CUSTOMER_SUMMARY, 'sender'] : CUSTOMER_SUMMARY)}
        actions={(record) => (
          <div className="flex flex-wrap gap-2">
            {hasPermission(TICKETS_CREATE) && isOpen(record.stage_id) && (
              <Button size="sm" variant="outline" onClick={() => setOpening(true)}>
                <GitBranchPlus aria-hidden="true" />
                {t('detail.subticket')}
              </Button>
            )}
            {!readOnly && !record.parent_id && <KindActions record={record} />}
            <RecordLifecycleActions
              recordType={TICKET_RECORD_TYPE}
              record={record}
              listPath={TICKETS_PATH}
              archivePermission={TICKETS_UPDATE}
              deletePermission={TICKETS_DELETE}
            />
          </div>
        )}
      />
      <RecordFormDialog
        recordType={TICKET_RECORD_TYPE}
        open={opening}
        onOpenChange={setOpening}
        layout={SUBTICKET_LAYOUT}
        presetValues={{ parent_id: id }}
        title={t('subticket.title')}
        description={t('subticket.description')}
        onCreated={(record) => navigate(ticketResource.detailPath!(record.id))}
      />
    </>
  )
}
