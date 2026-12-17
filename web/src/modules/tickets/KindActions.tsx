import { Building2, UserRound } from 'lucide-react'
import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { RecordFieldInput } from '@/components/fields/RecordFieldInput'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { recordsKeys, type RecordItem } from '@/sdk'
import { COMPANY_RECORD_TYPE, KIND_INTERNAL, TICKET_RECORD_TYPE, isInternal, ticketResource } from './resource'

const CONTACT_RECORD_TYPE = 'people.person'

export function KindActions({ record }: { record: RecordItem }) {
  const t = useModuleTranslation('tickets')
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [company, setCompany] = useState<string | null>(null)
  const [contact, setContact] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const internal = isInternal(record)

  const save = async (changes: Record<string, unknown>) => {
    const updated = await api.patch<RecordItem>(`${ticketResource.basePath}/${encodeURIComponent(record.id)}`, changes)
    queryClient.setQueryData(recordsKeys.detail(TICKET_RECORD_TYPE, record.id), updated)
    void queryClient.invalidateQueries({ queryKey: recordsKeys.list(TICKET_RECORD_TYPE) })
    notifySuccess(t(changes.kind === KIND_INTERNAL ? 'kind.madeInternal' : 'kind.madeCustomer'))
    setOpen(false)
  }

  const toCustomer = async () => {
    setSaving(true)
    try {
      await save({ kind: 'request', organization_id: company, requester_id: contact })
    } catch (error) {
      notifyError(error)
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        {internal ? <UserRound aria-hidden="true" /> : <Building2 aria-hidden="true" />}
        {t(internal ? 'kind.toCustomer' : 'kind.toInternal')}
      </Button>
      {internal ? (
        <Dialog open={open} onOpenChange={setOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{t('kind.toCustomer')}</DialogTitle>
              <DialogDescription>{t('kind.toCustomerHelp')}</DialogDescription>
            </DialogHeader>
            <Field label={t('kind.company')}>
              <RecordFieldInput targetRecordType={COMPANY_RECORD_TYPE} value={company} onChange={setCompany} />
            </Field>
            <Field label={t('kind.requester')}>
              <RecordFieldInput targetRecordType={CONTACT_RECORD_TYPE} value={contact} onChange={setContact} />
            </Field>
            <DialogFooter>
              <Button variant="outline" onClick={() => setOpen(false)}>
                {t('kind.cancel')}
              </Button>
              <Button disabled={saving} onClick={() => void toCustomer()}>
                {t('kind.save')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      ) : (
        <ConfirmDialog
          open={open}
          onOpenChange={setOpen}
          title={t('kind.toInternal')}
          description={t('kind.toInternalHelp')}
          confirmLabel={t('kind.toInternal')}
          onConfirm={() => save({ kind: KIND_INTERNAL })}
        />
      )}
    </>
  )
}
