import { useState } from 'react'
import { LookupFiltersContext } from '@/components/fields/lookup-filters'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordFormDialog, type RecordItem } from '@/sdk'
import { INTERNAL_CREATE_LAYOUT, KIND_INTERNAL, TICKET_CREATE_LAYOUT, TICKET_RECORD_TYPE, serviceFilter } from './resource'

type Kind = 'request' | typeof KIND_INTERNAL

export interface NewTicketDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated?: (record: RecordItem) => void
  initialKind?: Kind
}

export function NewTicketDialog({ open, onOpenChange, onCreated, initialKind = 'request' }: NewTicketDialogProps) {
  const t = useModuleTranslation('tickets')
  const [chosen, setChosen] = useState<Kind | null>(null)
  const kind = chosen ?? initialKind
  const internal = kind === KIND_INTERNAL
  return (
    <LookupFiltersContext value={serviceFilter(internal)}>
      <RecordFormDialog
        recordType={TICKET_RECORD_TYPE}
        open={open}
        onOpenChange={(next) => {
          if (!next) setChosen(null)
          onOpenChange(next)
        }}
        layout={internal ? INTERNAL_CREATE_LAYOUT : TICKET_CREATE_LAYOUT}
        presetValues={{ kind, ...(internal ? { organization_id: null, requester_id: null } : {}) }}
        title={t('dialog.title')}
        description={t(internal ? 'dialog.internalDescription' : 'dialog.description')}
        header={
          <SegmentedControl<Kind>
            aria-label={t('kind.label')}
            value={kind}
            onValueChange={setChosen}
            mobile="chips"
            options={[
              { value: 'request', label: t('kind.request') },
              { value: KIND_INTERNAL, label: t('kind.internal') },
            ]}
          />
        }
        onCreated={onCreated}
      />
    </LookupFiltersContext>
  )
}
