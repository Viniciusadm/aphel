import { useMutation } from '@tanstack/react-query'
import { Ban, HandCoins, QrCode } from 'lucide-react'
import { useState } from 'react'
import { useParams } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordDetailPage, type RecordItem } from '@/sdk'
import { financeApi, useInvalidateFinance, useProviders } from './api'
import { ENTRY_READ_ONLY_KEYS, ENTRY_RECORD_TYPE, FINANCE_KEY, FINANCE_MANAGE, FINANCE_PATH } from './resource'

const METHODS = ['pix', 'boleto', 'transfer', 'cash', 'card', 'other'] as const

function PaymentDialog({ record, onClose }: { record: RecordItem; onClose: () => void }) {
  const t = useModuleTranslation(FINANCE_KEY)
  const invalidate = useInvalidateFinance()
  const open = Number(record.amount ?? 0) - Number(record.paid_amount ?? 0)
  const [amount, setAmount] = useState(open.toFixed(2))
  const [paidOn, setPaidOn] = useState(new Date().toISOString().slice(0, 10))
  const [method, setMethod] = useState<string>('pix')
  const [notes, setNotes] = useState('')
  const pay = useMutation({
    mutationFn: () => financeApi.pay(record.id, { amount: Number(amount.replace(',', '.')), paid_on: paidOn, method, notes: notes || undefined }),
    onSuccess: async () => {
      notifySuccess(t('payment.saved'))
      await invalidate()
      onClose()
    },
    onError: (error) => notifyError(error),
  })
  return (
    <Dialog open onOpenChange={(value) => !value && onClose()}>
      <DialogContent>
        <DialogForm
          title={t('payment.title')}
          description={t('payment.description')}
          cancelLabel={t('common.cancel')}
          submitLabel={t('payment.submit')}
          onCancel={onClose}
          pending={pay.isPending}
          onSubmit={(event) => {
            event.preventDefault()
            pay.mutate()
          }}
        >
          <Field id="payment-amount" label={t('payment.amount')}>
            <Input id="payment-amount" inputMode="decimal" value={amount} onChange={(event) => setAmount(event.target.value)} />
          </Field>
          <Field id="payment-date" label={t('payment.paidOn')}>
            <Input id="payment-date" type="date" value={paidOn} onChange={(event) => setPaidOn(event.target.value)} />
          </Field>
          <Field id="payment-method" label={t('payment.method')}>
            <NativeSelect id="payment-method" value={method} onValueChange={setMethod}>
              {METHODS.map((value) => (
                <option key={value} value={value}>{t(`methods.${value}`)}</option>
              ))}
            </NativeSelect>
          </Field>
          <Field id="payment-notes" label={t('payment.notes')}>
            <Input id="payment-notes" value={notes} maxLength={500} onChange={(event) => setNotes(event.target.value)} />
          </Field>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}

function EntryActions({ record }: { record: RecordItem }) {
  const t = useModuleTranslation(FINANCE_KEY)
  const { hasPermission } = useSession()
  const invalidate = useInvalidateFinance()
  const providers = useProviders()
  const [paying, setPaying] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const cancel = useMutation({
    mutationFn: () => financeApi.cancel(record.id),
    onSuccess: async () => {
      notifySuccess(t('entry.cancelled'))
      setCancelling(false)
      await invalidate()
    },
    onError: (error) => notifyError(error),
  })
  const charge = useMutation({
    mutationFn: () => financeApi.charge(record.id),
    onSuccess: async () => {
      notifySuccess(t('entry.charged'))
      await invalidate()
    },
    onError: (error) => notifyError(error),
  })
  if (!hasPermission(FINANCE_MANAGE)) return null
  const status = String(record.status ?? '')
  const open = status === 'open' || status === 'partial'
  return (
    <div className="flex flex-wrap gap-2">
      {open && (
        <Button size="sm" onClick={() => setPaying(true)}>
          <HandCoins aria-hidden="true" />
          {t('entry.pay')}
        </Button>
      )}
      {open && record.direction === 'in' && (providers.data?.length ?? 0) > 0 && (
        <Button size="sm" variant="outline" disabled={charge.isPending} onClick={() => charge.mutate()}>
          <QrCode aria-hidden="true" />
          {t('entry.charge')}
        </Button>
      )}
      {status === 'open' && (
        <Button size="sm" variant="ghost" onClick={() => setCancelling(true)}>
          <Ban aria-hidden="true" />
          {t('entry.cancel')}
        </Button>
      )}
      {paying && <PaymentDialog record={record} onClose={() => setPaying(false)} />}
      <ConfirmDialog
        open={cancelling}
        onOpenChange={(value) => !value && setCancelling(false)}
        title={t('entry.cancelTitle')}
        description={t('entry.cancelDescription')}
        confirmLabel={t('entry.cancel')}
        cancelLabel={t('common.cancel')}
        variant="destructive"
        pending={cancel.isPending}
        onConfirm={() => cancel.mutate()}
      />
    </div>
  )
}

export function EntryDetailPage() {
  const t = useModuleTranslation(FINANCE_KEY)
  const { id = '' } = useParams()
  const { hasPermission } = useSession()
  return (
    <RecordDetailPage
      key={id}
      recordType={ENTRY_RECORD_TYPE}
      recordId={id}
      back={{ to: FINANCE_PATH, label: t('entry.back') }}
      readOnly={!hasPermission(FINANCE_MANAGE)}
      readOnlyFieldKeys={ENTRY_READ_ONLY_KEYS}
      actions={(record) => <EntryActions record={record} />}
    />
  )
}
