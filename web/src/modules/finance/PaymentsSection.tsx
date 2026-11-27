import { useMutation } from '@tanstack/react-query'
import { Undo2 } from 'lucide-react'
import { useSession } from '@/app/session/session-context'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import type { RecordTabRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { RecordListView } from '@/sdk'
import { financeApi, useInvalidateFinance } from './api'
import { FINANCE_KEY, FINANCE_MANAGE, PAYMENT_RECORD_TYPE } from './resource'

export function PaymentsSection({ recordId }: RecordTabRenderProps) {
  const t = useModuleTranslation(FINANCE_KEY)
  const { hasPermission } = useSession()
  const invalidate = useInvalidateFinance()
  const reverse = useMutation({
    mutationFn: (paymentId: string) => financeApi.reverse(paymentId),
    onSuccess: async () => {
      notifySuccess(t('payment.reversed'))
      await invalidate()
    },
    onError: (error) => notifyError(error),
  })
  return (
    <RecordListView
      recordType={PAYMENT_RECORD_TYPE}
      baseFilter={{ field: 'entry_id', operator: 'eq', value: recordId }}
      defaultColumns={['paid_on', 'amount', 'method', 'notes']}
      calendar={false}
      emptyTitle={t('payment.emptyTitle')}
      emptyDescription={t('payment.emptyDescription')}
      titleAddon={(record) =>
        hasPermission(FINANCE_MANAGE) ? (
          <Button size="sm" variant="ghost" aria-label={t('payment.reverse')} disabled={reverse.isPending} onClick={(event) => { event.stopPropagation(); reverse.mutate(record.id) }}>
            <Undo2 aria-hidden="true" />
          </Button>
        ) : null
      }
    />
  )
}

export function CompanyFinanceSection({ recordId }: RecordTabRenderProps) {
  const t = useModuleTranslation(FINANCE_KEY)
  return (
    <RecordListView
      recordType="finance.entry"
      baseFilter={{ field: 'company_id', operator: 'eq', value: recordId }}
      defaultColumns={['name', 'direction', 'amount', 'paid_amount', 'due_on', 'status', 'overdue']}
      calendar={false}
      emptyTitle={t('list.emptyTitle')}
      emptyDescription={t('company.emptyDescription')}
    />
  )
}
