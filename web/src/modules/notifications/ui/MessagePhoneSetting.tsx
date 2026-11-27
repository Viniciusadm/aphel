import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { Field } from '@/components/ui/field'
import { PhoneFieldInput } from '@/components/fields/LazyPhoneFieldInput'
import { notificationsApi, notificationsKeys, type NotificationPhone } from '@/modules/notifications/ui/api'
import { useRecordFormatting } from '@/sdk'

export function MessagePhoneSetting({ phone }: { phone: NotificationPhone }) {
  const { t } = useTranslation('notifications')
  const queryClient = useQueryClient()
  const formatting = useRecordFormatting()
  const [value, setValue] = useState<string | null>(phone.phone ?? null)
  const save = useMutation({
    mutationFn: () => notificationsApi.savePhone(value?.trim() ? value.trim() : null),
    onSuccess: (data) => {
      queryClient.setQueryData(notificationsKeys.phone(), data)
      notifySuccess(t('phone.saved'))
    },
    onError: (error) => notifyError(error, { title: t('phone.error') }),
  })
  return (
    <form
      className="flex flex-wrap items-end gap-2 rounded-lg border p-4"
      onSubmit={(event) => {
        event.preventDefault()
        save.mutate()
      }}
    >
      <Field id="notification-phone" label={t('phone.label')} description={t('phone.help')} className="min-w-64 flex-1">
        <PhoneFieldInput
          id="notification-phone"
          locale={formatting.locale}
          fieldLabel={t('phone.label')}
          value={value}
          onChange={setValue}
        />
      </Field>
      <Button type="submit" variant="outline" disabled={save.isPending}>
        {t('phone.save')}
      </Button>
    </form>
  )
}
